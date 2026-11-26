/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package vz provides a small, fakeable abstraction over the subset of Apple's
// Virtualization.framework VM lifecycle used by the Cluster API provider. The
// controller talks to this interface; the production implementation is the
// gRPC client to capvz-daemon (pkg/agent.Client), which on the macOS host drives
// one launchd-managed capvz-runner process per VM. Tests inject a fake instead,
// so no macOS host is required to exercise the provider's logic.
package vz

import (
	"context"
	"errors"
)

// ErrVMNotFound is returned by GetVM when no VM with the requested name exists.
var ErrVMNotFound = errors.New("vz: virtual machine not found")

// Power states reported by the daemon, normalized to a small stable set. They
// correspond to Virtualization.framework's VZVirtualMachineState as observed by
// the per-VM runner and relayed by the daemon.
const (
	StateRunning  = "Running"
	StateStopped  = "Stopped"
	StateStarting = "Starting"
	StateStopping = "Stopping"
	StateError    = "Error"
)

// VM is the provider's view of a vz virtual machine.
type VM struct {
	// Name is the VM name on the host (unique within a host).
	Name string
	// ID is the vmid, a UUID the daemon assigns. It is the stable identity used
	// to build the Cluster API providerID (vz://<host>/<vmid>).
	ID string
	// State is the normalized power state, for example "Running" or "Stopped".
	State string
	// CPUCount is the number of virtual CPUs.
	CPUCount int
	// MemoryBytes is the configured memory, in bytes.
	MemoryBytes int64
	// DiskImage is the path, on the host, to the VM's boot disk.
	DiskImage string
	// Notes is a free-form ownership marker the provider stamps so externally
	// pre-created VMs can be recognized.
	Notes string
}

// IsRunning reports whether the VM is in the Running state.
func (v *VM) IsRunning() bool {
	return v != nil && v.State == StateRunning
}

// CreateVMInput is the set of parameters used to create a new VM.
type CreateVMInput struct {
	// Name is the VM name to create.
	Name string
	// MemoryBytes is the memory in bytes.
	MemoryBytes int64
	// CPUCount is the number of virtual CPUs.
	CPUCount int
	// DiskImage is the base cloud image path, on the host, that the daemon copies
	// to a per-VM boot disk.
	DiskImage string
	// Notes is written to the VM's notes marker.
	Notes string
}

// Client is the fakeable vz surface used by the provider. In production it is a
// gRPC client to capvz-daemon.
type Client interface {
	// Exists reports whether a VM with the given name exists on the host.
	Exists(ctx context.Context, name string) (bool, error)
	// GetVM returns the VM with the given name, or ErrVMNotFound.
	GetVM(ctx context.Context, name string) (*VM, error)
	// CreateVM registers a new VM (in the Stopped state) with the daemon; it does
	// not boot a runner yet (StartVM does).
	CreateVM(ctx context.Context, in CreateVMInput) (*VM, error)
	// StartVM boots the VM by bootstrapping its launchd-managed runner.
	StartVM(ctx context.Context, name string) error
	// StopVM stops the VM. When force is true the runner is killed (launchctl
	// bootout) instead of asked to shut the guest down gracefully.
	StopVM(ctx context.Context, name string, force bool) error
	// RemoveVM stops the runner and forgets the VM. It does not delete the base
	// image, but it does remove the per-VM working disk and seed image.
	RemoveVM(ctx context.Context, name string) error
	// AttachCloudInit builds a NoCloud "cidata" seed ISO from the given
	// cloud-init user-data on the host and records it for the runner to attach as
	// a second virtio-block device at boot. The meta-data (instance-id,
	// local-hostname) is derived from name. No ISO path crosses the
	// controller/host boundary.
	AttachCloudInit(ctx context.Context, name string, userData []byte) error
	// GetIPAddresses returns the guest IP addresses the runner discovered (from
	// the host's DHCP leases, matched by the VM's MAC).
	GetIPAddresses(ctx context.Context, name string) ([]string, error)
}
