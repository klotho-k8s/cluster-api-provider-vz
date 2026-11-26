/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/cloudinit"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/control"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/registry"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
)

// hostBackend implements vz.Client on the macOS host. It holds ZERO VM objects:
// every VM is a launchd-supervised capvz-runner process, tracked in the registry
// and driven over a Unix control socket. This is the component that makes
// bouncing the daemon safe (launchd keeps runners alive) and gives adopt-by-name
// recovery (the registry + runner args carry cluster/machine identity).
type hostBackend struct {
	store     *registry.Store
	dataDir   string // base data dir (per-VM working files under vms/<vmid>)
	runDir    string // short dir for control sockets (sun_path length limit)
	runnerBin string // path to the capvz-runner binary
	logf      func(string, ...any)
}

var _ vz.Client = (*hostBackend)(nil)

// newHostBackend builds the backend and ensures its directories exist.
func newHostBackend(store *registry.Store, dataDir, runDir, runnerBin string, logf func(string, ...any)) (*hostBackend, error) {
	for _, d := range []string{filepath.Join(dataDir, "vms"), runDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("daemon: create %s: %w", d, err)
		}
	}
	return &hostBackend{store: store, dataDir: dataDir, runDir: runDir, runnerBin: runnerBin, logf: logf}, nil
}

// vmDir returns the per-VM working directory.
func (b *hostBackend) vmDir(vmid string) string { return filepath.Join(b.dataDir, "vms", vmid) }

// toVM builds the provider VM view for an entry, consulting the live runner for
// state when one is bootstrapped.
func (b *hostBackend) toVM(ctx context.Context, e *registry.Entry) *vz.VM {
	return &vz.VM{
		Name:        e.Name,
		ID:          e.VMID,
		State:       b.liveState(ctx, e),
		CPUCount:    e.CPUCount,
		MemoryBytes: e.MemoryBytes,
		DiskImage:   e.DiskImage,
		Notes:       e.Notes,
	}
}

// liveState asks the runner for its state over the control socket. If the socket
// is not answering, the VM is considered Stopped.
func (b *hostBackend) liveState(ctx context.Context, e *registry.Entry) string {
	resp, err := control.Query(e.ControlSocket, control.Request{Op: control.OpStatus}, 3*time.Second)
	if err != nil {
		return vz.StateStopped
	}
	if resp.State == "" {
		return vz.StateStopped
	}
	return resp.State
}

func (b *hostBackend) Exists(_ context.Context, name string) (bool, error) {
	e, err := b.store.Get(name)
	if err != nil {
		return false, err
	}
	return e != nil, nil
}

func (b *hostBackend) GetVM(ctx context.Context, name string) (*vz.VM, error) {
	e, err := b.store.Get(name)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, vz.ErrVMNotFound
	}
	return b.toVM(ctx, e), nil
}

func (b *hostBackend) CreateVM(_ context.Context, in vz.CreateVMInput) (*vz.VM, error) {
	if existing, err := b.store.Get(in.Name); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, fmt.Errorf("daemon: VM %q already exists", in.Name)
	}

	vmid := uuid.NewString()
	dir := b.vmDir(vmid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("daemon: create vm dir: %w", err)
	}

	disk := filepath.Join(dir, "disk.img")
	if err := copyFile(in.DiskImage, disk); err != nil {
		return nil, fmt.Errorf("daemon: copy base image %q: %w", in.DiskImage, err)
	}

	mac, err := randomLocalMAC()
	if err != nil {
		return nil, err
	}

	e := &registry.Entry{
		VMID:          vmid,
		Name:          in.Name,
		BaseImage:     in.DiskImage,
		DiskImage:     disk,
		EFIStore:      filepath.Join(dir, "efi-store"),
		LogPath:       filepath.Join(dir, "serial.log"),
		CPUCount:      in.CPUCount,
		MemoryBytes:   in.MemoryBytes,
		MAC:           mac,
		ControlSocket: filepath.Join(b.runDir, vmid+".sock"),
		PlistPath:     filepath.Join(dir, "runner.plist"),
		Label:         "io.klotho.capvz." + vmid,
		Notes:         in.Notes,
	}
	if err := b.store.Put(e); err != nil {
		return nil, err
	}
	b.logf("created VM %q vmid=%s disk=%s", e.Name, e.VMID, e.DiskImage)
	return &vz.VM{Name: e.Name, ID: e.VMID, State: vz.StateStopped, CPUCount: e.CPUCount, MemoryBytes: e.MemoryBytes, DiskImage: e.DiskImage, Notes: e.Notes}, nil
}

func (b *hostBackend) AttachCloudInit(_ context.Context, name string, userData []byte) error {
	e, err := b.store.Get(name)
	if err != nil {
		return err
	}
	if e == nil {
		return vz.ErrVMNotFound
	}
	seed := filepath.Join(b.vmDir(e.VMID), "seed.iso")
	meta := cloudinit.Metadata{InstanceID: e.VMID, Hostname: name}
	if err := cloudinit.WriteSeed(seed, userData, meta); err != nil {
		return err
	}
	e.SeedImage = seed
	if err := b.store.Put(e); err != nil {
		return err
	}
	b.logf("built cloud-init seed for VM %q at %s", name, seed)
	return nil
}

func (b *hostBackend) StartVM(ctx context.Context, name string) error {
	e, err := b.store.Get(name)
	if err != nil {
		return err
	}
	if e == nil {
		return vz.ErrVMNotFound
	}
	if serviceLoaded(ctx, e) {
		return nil // already running under launchd
	}
	if err := writeRunnerPlist(e, b.runnerBin); err != nil {
		return err
	}
	if err := bootstrapService(ctx, e); err != nil {
		return err
	}
	e.DesiredRunning = true
	if err := b.store.Put(e); err != nil {
		return err
	}
	b.logf("bootstrapped runner for VM %q (%s)", name, e.Label)
	return nil
}

func (b *hostBackend) StopVM(ctx context.Context, name string, force bool) error {
	e, err := b.store.Get(name)
	if err != nil {
		return err
	}
	if e == nil {
		return vz.ErrVMNotFound
	}
	if !force {
		// Ask the guest to shut down gracefully first; ignore errors (the runner
		// may already be gone) and fall through to bootout.
		if _, qerr := control.Query(e.ControlSocket, control.Request{Op: control.OpStop}, 5*time.Second); qerr != nil {
			b.logf("graceful stop of VM %q failed, booting out: %v", name, qerr)
		}
	}
	if err := bootoutService(ctx, e); err != nil {
		return err
	}
	e.DesiredRunning = false
	return b.store.Put(e)
}

func (b *hostBackend) RemoveVM(ctx context.Context, name string) error {
	e, err := b.store.Get(name)
	if err != nil {
		return err
	}
	if e == nil {
		return vz.ErrVMNotFound
	}
	if err := bootoutService(ctx, e); err != nil {
		return err
	}
	_ = os.Remove(e.ControlSocket)
	if err := os.RemoveAll(b.vmDir(e.VMID)); err != nil {
		return fmt.Errorf("daemon: remove vm dir: %w", err)
	}
	if err := b.store.Delete(name); err != nil {
		return err
	}
	b.logf("removed VM %q vmid=%s", name, e.VMID)
	return nil
}

func (b *hostBackend) GetIPAddresses(_ context.Context, name string) ([]string, error) {
	e, err := b.store.Get(name)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, vz.ErrVMNotFound
	}
	resp, qerr := control.Query(e.ControlSocket, control.Request{Op: control.OpStatus}, 3*time.Second)
	if qerr != nil {
		return nil, nil // runner not up yet; no addresses to report
	}
	return resp.IPs, nil
}

// reconcile re-adopts live runners after a daemon restart and re-bootstraps any
// VM that should be running but whose launchd service is gone. It never stops a
// running VM, so bouncing the daemon is safe.
func (b *hostBackend) reconcile(ctx context.Context) {
	entries, err := b.store.List()
	if err != nil {
		b.logf("reconcile: list registry: %v", err)
		return
	}
	for _, e := range entries {
		switch {
		case serviceLoaded(ctx, e):
			b.logf("reconcile: re-adopted live runner for VM %q (%s)", e.Name, e.Label)
		case e.DesiredRunning:
			b.logf("reconcile: VM %q should be running but its runner is gone; re-bootstrapping", e.Name)
			if err := writeRunnerPlist(e, b.runnerBin); err != nil {
				b.logf("reconcile: write plist for %q: %v", e.Name, err)
				continue
			}
			if err := bootstrapService(ctx, e); err != nil {
				b.logf("reconcile: re-bootstrap %q: %v", e.Name, err)
			}
		default:
			b.logf("reconcile: VM %q is registered and stopped", e.Name)
		}
	}
}

// copyFile copies src to dst, creating dst. For large cloud images this is a
// full byte copy; on APFS this could be replaced with a copy-on-write clonefile,
// which is left as an optimization.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// randomLocalMAC returns a random locally-administered unicast MAC (the
// second-least-significant bit of the first octet set, the least-significant
// clear), formatted as a colon-separated string. A stable MAC per VM gives a
// stable DHCP lease, which is how the runner discovers the guest IP.
func randomLocalMAC() (string, error) {
	mac := make([]byte, 6)
	if _, err := rand.Read(mac); err != nil {
		return "", fmt.Errorf("daemon: random mac: %w", err)
	}
	mac[0] = (mac[0] | 0x02) &^ 0x01
	return net.HardwareAddr(mac).String(), nil
}
