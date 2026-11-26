//go:build darwin

/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Code-Hex/vz/v3"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/control"
	vzclient "github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
)

// runVM boots the single Linux VM described by cfg on Virtualization.framework,
// serves the daemon control socket, and blocks until the VM stops (or a stop is
// requested). It is the darwin-only heart of the runner; everything else in this
// repository is deliberately free of the cgo vz dependency so the controller side
// builds on Linux.
func runVM(ctx context.Context, cfg runnerConfig) error {
	vmConfig, err := buildConfiguration(cfg)
	if err != nil {
		return err
	}
	if ok, err := vmConfig.Validate(); err != nil {
		return fmt.Errorf("validate configuration: %w", err)
	} else if !ok {
		return fmt.Errorf("virtual machine configuration is invalid")
	}

	machine, err := vz.NewVirtualMachine(vmConfig)
	if err != nil {
		return fmt.Errorf("create virtual machine: %w", err)
	}

	r := &vmRunner{
		cfg:     cfg,
		machine: machine,
		stopReq: make(chan bool, 1),
	}
	r.setState(vzclient.StateStarting)

	// Serve the control socket so the daemon can query status and ask us to stop.
	ctlCtx, ctlCancel := context.WithCancel(ctx)
	defer ctlCancel()
	go func() {
		if err := control.Serve(ctlCtx, cfg.ControlSocket, r); err != nil {
			fmt.Fprintln(os.Stderr, "capvz-runner: control server:", err)
		}
	}()

	if err := machine.Start(); err != nil {
		r.setState(vzclient.StateError)
		return fmt.Errorf("start virtual machine: %w", err)
	}

	return r.loop(ctx)
}

// buildConfiguration assembles the VZVirtualMachineConfiguration: EFI boot from
// the guest disk, the root disk plus the optional NoCloud seed as virtio-block
// devices, a NAT network with a stable MAC, entropy, a serial console logged to a
// file, and a memory balloon.
func buildConfiguration(cfg runnerConfig) (*vz.VirtualMachineConfiguration, error) {
	// EFI boot loader with a persistent variable store, so the guest's own
	// bootloader (GRUB in a cloud image) runs. Create the store on first boot,
	// reuse it afterwards.
	var store *vz.EFIVariableStore
	var err error
	if _, statErr := os.Stat(cfg.EFIStore); statErr == nil {
		store, err = vz.NewEFIVariableStore(cfg.EFIStore)
	} else {
		store, err = vz.NewEFIVariableStore(cfg.EFIStore, vz.WithCreatingEFIVariableStore())
	}
	if err != nil {
		return nil, fmt.Errorf("efi variable store: %w", err)
	}
	bootLoader, err := vz.NewEFIBootLoader(vz.WithEFIVariableStore(store))
	if err != nil {
		return nil, fmt.Errorf("efi boot loader: %w", err)
	}

	cpu := clampUint(uint(cfg.CPUCount),
		vz.VirtualMachineConfigurationMinimumAllowedCPUCount(),
		vz.VirtualMachineConfigurationMaximumAllowedCPUCount())
	mem := clampUint64(uint64(cfg.MemoryBytes),
		vz.VirtualMachineConfigurationMinimumAllowedMemorySize(),
		vz.VirtualMachineConfigurationMaximumAllowedMemorySize())

	config, err := vz.NewVirtualMachineConfiguration(bootLoader, cpu, mem)
	if err != nil {
		return nil, fmt.Errorf("vm configuration: %w", err)
	}

	// Serial console -> file, so the daemon's StandardOutPath/launchd log and this
	// file both capture early boot. Also handy for cloud-init debugging.
	serialAttachment, err := vz.NewFileSerialPortAttachment(cfg.DiskImage+".console.log", false)
	if err != nil {
		return nil, fmt.Errorf("serial attachment: %w", err)
	}
	serialPort, err := vz.NewVirtioConsoleDeviceSerialPortConfiguration(serialAttachment)
	if err != nil {
		return nil, fmt.Errorf("serial port: %w", err)
	}
	config.SetSerialPortsVirtualMachineConfiguration([]*vz.VirtioConsoleDeviceSerialPortConfiguration{serialPort})

	// Storage: root disk (read-write) + NoCloud seed (read-only), both virtio-block.
	storage, err := storageDevices(cfg)
	if err != nil {
		return nil, err
	}
	config.SetStorageDevicesVirtualMachineConfiguration(storage)

	// Network: NAT with a stable, locally-administered MAC.
	netDev, err := natNetworkDevice(cfg.MAC)
	if err != nil {
		return nil, err
	}
	config.SetNetworkDevicesVirtualMachineConfiguration([]*vz.VirtioNetworkDeviceConfiguration{netDev})

	// Entropy.
	entropy, err := vz.NewVirtioEntropyDeviceConfiguration()
	if err != nil {
		return nil, fmt.Errorf("entropy device: %w", err)
	}
	config.SetEntropyDevicesVirtualMachineConfiguration([]*vz.VirtioEntropyDeviceConfiguration{entropy})

	// Memory balloon.
	balloon, err := vz.NewVirtioTraditionalMemoryBalloonDeviceConfiguration()
	if err != nil {
		return nil, fmt.Errorf("memory balloon: %w", err)
	}
	config.SetMemoryBalloonDevicesVirtualMachineConfiguration([]vz.MemoryBalloonDeviceConfiguration{balloon})

	return config, nil
}

// storageDevices returns the virtio-block devices: the boot disk and, when set,
// the read-only NoCloud cloud-init seed.
func storageDevices(cfg runnerConfig) ([]vz.StorageDeviceConfiguration, error) {
	rootAttach, err := vz.NewDiskImageStorageDeviceAttachment(cfg.DiskImage, false)
	if err != nil {
		return nil, fmt.Errorf("root disk attachment: %w", err)
	}
	rootBlock, err := vz.NewVirtioBlockDeviceConfiguration(rootAttach)
	if err != nil {
		return nil, fmt.Errorf("root block device: %w", err)
	}
	devices := []vz.StorageDeviceConfiguration{rootBlock}

	if cfg.SeedImage != "" {
		seedAttach, err := vz.NewDiskImageStorageDeviceAttachment(cfg.SeedImage, true)
		if err != nil {
			return nil, fmt.Errorf("seed attachment: %w", err)
		}
		seedBlock, err := vz.NewVirtioBlockDeviceConfiguration(seedAttach)
		if err != nil {
			return nil, fmt.Errorf("seed block device: %w", err)
		}
		devices = append(devices, seedBlock)
	}
	return devices, nil
}

// natNetworkDevice builds a NAT virtio network device with the given MAC.
func natNetworkDevice(macStr string) (*vz.VirtioNetworkDeviceConfiguration, error) {
	natAttach, err := vz.NewNATNetworkDeviceAttachment()
	if err != nil {
		return nil, fmt.Errorf("nat attachment: %w", err)
	}
	netDev, err := vz.NewVirtioNetworkDeviceConfiguration(natAttach)
	if err != nil {
		return nil, fmt.Errorf("network device: %w", err)
	}
	if macStr != "" {
		hw, err := net.ParseMAC(macStr)
		if err != nil {
			return nil, fmt.Errorf("parse mac %q: %w", macStr, err)
		}
		mac, err := vz.NewMACAddress(hw)
		if err != nil {
			return nil, fmt.Errorf("mac address: %w", err)
		}
		netDev.SetMACAddress(mac)
	}
	return netDev, nil
}

// vmRunner owns the single VM and the shared state the control socket reports.
type vmRunner struct {
	cfg     runnerConfig
	machine *vz.VirtualMachine
	stopReq chan bool // true => force stop

	mu    sync.Mutex
	state string
	ips   []string
}

func (r *vmRunner) setState(s string) {
	r.mu.Lock()
	r.state = s
	r.mu.Unlock()
}

// Status implements control.Handler.
func (r *vmRunner) Status() (string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Refresh addresses opportunistically from the host DHCP leases.
	if ips := leasesForMAC(r.cfg.MAC); len(ips) > 0 {
		r.ips = ips
	}
	return r.state, append([]string(nil), r.ips...)
}

// Stop implements control.Handler. It never calls into vz directly (vz objects
// are run-loop affine); it hands the request to the main loop.
func (r *vmRunner) Stop(force bool) error {
	select {
	case r.stopReq <- force:
	default:
	}
	return nil
}

// loop blocks on VM state changes, the signal context, and daemon stop requests,
// performing all vz calls on this (main) goroutine. It returns when the VM is
// Stopped, exiting the process so launchd's KeepAlive(SuccessfulExit=false) does
// not relaunch it after a clean shutdown.
func (r *vmRunner) loop(ctx context.Context) error {
	changed := r.machine.StateChangedNotify()
	for {
		switch r.machine.State() {
		case vz.VirtualMachineStateStopped:
			r.setState(vzclient.StateStopped)
			return nil
		case vz.VirtualMachineStateError:
			r.setState(vzclient.StateError)
			return fmt.Errorf("virtual machine entered the error state")
		}

		select {
		case <-ctx.Done():
			r.requestStop(false)
		case force := <-r.stopReq:
			r.requestStop(force)
		case st := <-changed:
			r.setState(mapState(st))
		case <-time.After(5 * time.Second):
			// Periodic wakeup to refresh state even if no notification arrives.
		}
	}
}

// requestStop asks the guest to power off (force uses the immediate Stop).
func (r *vmRunner) requestStop(force bool) {
	if force {
		if r.machine.CanStop() {
			_ = r.machine.Stop()
		}
		return
	}
	if r.machine.CanRequestStop() {
		_, _ = r.machine.RequestStop()
	}
}

// mapState maps a vz state to the provider's normalized state string.
func mapState(s vz.VirtualMachineState) string {
	switch s {
	case vz.VirtualMachineStateRunning:
		return vzclient.StateRunning
	case vz.VirtualMachineStateStopped:
		return vzclient.StateStopped
	case vz.VirtualMachineStateStarting, vz.VirtualMachineStateResuming:
		return vzclient.StateStarting
	case vz.VirtualMachineStateStopping, vz.VirtualMachineStatePausing:
		return vzclient.StateStopping
	case vz.VirtualMachineStateError:
		return vzclient.StateError
	default:
		return vzclient.StateStarting
	}
}

func clampUint(v, min, max uint) uint {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func clampUint64(v, min, max uint64) uint64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
