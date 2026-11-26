/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package vmservice contains the vz VM lifecycle logic used by the VZMachine
// controller: adopt-or-create on the normal path and stop-then-remove on delete.
// It operates on a Scope that bundles the Cluster API objects with a vz.Client,
// so it can be unit tested with a fake client and no real macOS host.
package vmservice

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-logr/logr"
	"k8s.io/utils/ptr"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-vz/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
)

// mibToBytes converts mebibytes to bytes.
const mibToBytes = 1024 * 1024

// Scope bundles everything the VM lifecycle needs. The controller builds it per
// reconcile; tests build it directly.
type Scope struct {
	// Client is the vz backend (a gRPC client to capvz-daemon in production).
	Client vz.Client
	// Cluster is the owning Cluster API Cluster.
	Cluster *clusterv1.Cluster
	// VZCluster is the infrastructure cluster.
	VZCluster *infrav1.VZCluster
	// Machine is the owning Cluster API Machine.
	Machine *clusterv1.Machine
	// VZMachine is the infrastructure machine being reconciled; ReconcileVM and
	// DeleteVM mutate its spec/status in place for the controller to persist.
	VZMachine *infrav1.VZMachine
	// BootstrapData is the decoded bootstrap secret, delivered to the guest as
	// cloud-init user-data. It is handed to the vz client, which has the daemon
	// build the NoCloud seed image on the host.
	BootstrapData []byte
	// Logger is the scoped logger.
	Logger logr.Logger
}

// VMName returns the name the VM has (or will have) on the host. Precedence:
// explicit spec.vmName, then the owning Machine name, then the VZMachine name.
// This is the name used for adoption lookups, so an external tool that
// pre-creates "node zero" must name the VM to match.
func (s *Scope) VMName() string {
	if s.VZMachine.Spec.VMName != "" {
		return s.VZMachine.Spec.VMName
	}
	if s.Machine != nil && s.Machine.Name != "" {
		return s.Machine.Name
	}
	return s.VZMachine.Name
}

// host returns the vz host recorded in the providerID. It defaults to
// "localhost" for the single-node dev layout.
func (s *Scope) host() string {
	if s.VZCluster != nil && s.VZCluster.Spec.Host != "" {
		return s.VZCluster.Spec.Host
	}
	return "localhost"
}

// ownershipNote is stamped into the VM's notes field on VMs the provider
// creates, so the lineage is visible on the host.
func (s *Scope) ownershipNote() string {
	cluster := ""
	if s.Cluster != nil {
		cluster = s.Cluster.Name
	}
	return fmt.Sprintf("cluster-api-provider-vz cluster=%s machine=%s", cluster, s.VZMachine.Name)
}

// ReconcileVM brings the VM to the desired running state and updates the
// VZMachine in place. It LOOKS UP the VM by name first and adopts it if it
// already exists (the external-pre-create workflow), creating one only when it
// is absent. It returns the current VM view.
func ReconcileVM(ctx context.Context, s *Scope) (*vz.VM, error) {
	name := s.VMName()

	vm, err := s.Client.GetVM(ctx, name)
	switch {
	case err == nil:
		// A VM with this name already exists: adopt it. Record adoption the first
		// time we see it so the distinction survives in status.
		if s.VZMachine.Status.Adopted == nil {
			s.Logger.Info("adopting pre-existing vz VM", "vmName", name)
			s.VZMachine.Status.Adopted = ptr.To(true)
		}
	case errors.Is(err, vz.ErrVMNotFound):
		// No VM yet: create and provision it.
		vm, err = createAndProvision(ctx, s, name)
		if err != nil {
			return nil, err
		}
		s.VZMachine.Status.Adopted = ptr.To(false)
	default:
		return nil, fmt.Errorf("looking up VM %q: %w", name, err)
	}

	// Ensure the VM is powered on (covers a freshly created VM and an adopted VM
	// that happens to be stopped).
	if vm.State != vz.StateRunning {
		s.Logger.Info("starting vz VM", "vmName", name, "state", vm.State)
		if err := s.Client.StartVM(ctx, name); err != nil {
			return nil, fmt.Errorf("starting VM %q: %w", name, err)
		}
		if vm, err = s.Client.GetVM(ctx, name); err != nil {
			return nil, fmt.Errorf("re-reading VM %q after start: %w", name, err)
		}
	}

	// Record identity and observed state.
	s.VZMachine.Spec.ProviderID = fmt.Sprintf("%s%s/%s", infrav1.ProviderIDPrefix, s.host(), vm.ID)

	addrs, err := s.Client.GetIPAddresses(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("getting addresses for VM %q: %w", name, err)
	}
	s.VZMachine.Status.Addresses = toMachineAddresses(addrs)

	if vm.IsRunning() && len(addrs) > 0 {
		s.VZMachine.Status.VMState = infrav1.VirtualMachineStateReady
	} else {
		s.VZMachine.Status.VMState = infrav1.VirtualMachineStatePending
	}

	return vm, nil
}

// createAndProvision creates the VM and applies the one-time provisioning that
// must happen before first boot: the NoCloud seed image carrying bootstrap data.
func createAndProvision(ctx context.Context, s *Scope, name string) (*vz.VM, error) {
	spec := s.VZMachine.Spec

	s.Logger.Info("creating vz VM", "vmName", name, "image", spec.Image)
	vm, err := s.Client.CreateVM(ctx, vz.CreateVMInput{
		Name:        name,
		MemoryBytes: int64(spec.MemoryMiB) * mibToBytes,
		CPUCount:    int(spec.CPUCount),
		DiskImage:   spec.Image,
		Notes:       s.ownershipNote(),
	})
	if err != nil {
		return nil, fmt.Errorf("creating VM %q: %w", name, err)
	}

	// Deliver bootstrap data via a NoCloud seed image. The user-data bytes are
	// handed to the vz client, which has the daemon build and record the seed on
	// the host (so nothing assumes a shared filesystem between controller and
	// host). The runner attaches it as a second read-only virtio-block device.
	if err := s.Client.AttachCloudInit(ctx, name, s.BootstrapData); err != nil {
		return nil, fmt.Errorf("attaching cloud-init seed to VM %q: %w", name, err)
	}

	return vm, nil
}

// DeleteVM stops then removes the VM. It returns done=true once the VM is gone.
// Each call makes at most one state transition so the controller can requeue
// between steps:
//   - running VM  -> force stop, done=false
//   - stopped VM  -> remove, done=false
//   - absent VM   -> done=true
func DeleteVM(ctx context.Context, s *Scope) (bool, error) {
	name := s.VMName()
	s.VZMachine.Status.VMState = infrav1.VirtualMachineStateDeleting

	vm, err := s.Client.GetVM(ctx, name)
	if errors.Is(err, vz.ErrVMNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("looking up VM %q for delete: %w", name, err)
	}

	if vm.State == vz.StateRunning || vm.State == vz.StateStarting {
		s.Logger.Info("stopping vz VM for deletion", "vmName", name)
		if err := s.Client.StopVM(ctx, name, true); err != nil {
			return false, fmt.Errorf("stopping VM %q: %w", name, err)
		}
		return false, nil
	}

	s.Logger.Info("removing vz VM", "vmName", name)
	if err := s.Client.RemoveVM(ctx, name); err != nil {
		return false, fmt.Errorf("removing VM %q: %w", name, err)
	}
	return false, nil
}

// toMachineAddresses converts raw IP strings to Cluster API machine addresses.
// The NAT network reports guest addresses without distinguishing internal from
// external, so they are surfaced as InternalIP, the conventional choice for a
// private virtualization backend.
func toMachineAddresses(ips []string) []clusterv1.MachineAddress {
	if len(ips) == 0 {
		return nil
	}
	out := make([]clusterv1.MachineAddress, 0, len(ips))
	for _, ip := range ips {
		out = append(out, clusterv1.MachineAddress{
			Type:    clusterv1.MachineInternalIP,
			Address: ip,
		})
	}
	return out
}
