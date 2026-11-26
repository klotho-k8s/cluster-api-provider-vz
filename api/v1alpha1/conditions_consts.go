/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

const (
	// ClusterFinalizer allows cleaning up resources associated with a
	// VZCluster before removing it from the API server.
	ClusterFinalizer = "vzcluster.infrastructure.cluster.x-k8s.io"

	// MachineFinalizer allows cleaning up resources associated with a
	// VZMachine before removing it from the API server.
	MachineFinalizer = "vzmachine.infrastructure.cluster.x-k8s.io"
)

// Conditions and Reasons for VZCluster.
const (
	// VZClusterHostAvailableCondition documents the availability of the
	// underlying vz host used by the VZCluster.
	VZClusterHostAvailableCondition = "HostAvailable"

	// VZClusterHostAvailableMissingControlPlaneEndpointReason documents a
	// VZCluster that is waiting for a control plane endpoint to be provided.
	VZClusterHostAvailableMissingControlPlaneEndpointReason = "MissingControlPlaneEndpoint"

	// VZClusterHostAvailableDeletingReason documents a VZCluster being deleted.
	VZClusterHostAvailableDeletingReason = "Deleting"
)

// Conditions and Reasons for VZMachine.
const (
	// VZMachineVirtualMachineProvisionedCondition documents the status of the
	// provisioning of a VZMachine and its underlying virtual machine.
	VZMachineVirtualMachineProvisionedCondition = "VirtualMachineProvisioned"

	// VZMachineVirtualMachineProvisionedWaitingForClusterInfrastructureReason
	// documents a VZMachine waiting for the cluster infrastructure to be ready.
	VZMachineVirtualMachineProvisionedWaitingForClusterInfrastructureReason = "WaitingForClusterInfrastructure"

	// VZMachineVirtualMachineProvisionedWaitingForBootstrapDataReason documents
	// a VZMachine waiting for the bootstrap data secret to be available.
	VZMachineVirtualMachineProvisionedWaitingForBootstrapDataReason = "WaitingForBootstrapData"

	// VZMachineVirtualMachineProvisionedCreatingReason documents a VZMachine
	// whose VM is being created on the vz host.
	VZMachineVirtualMachineProvisionedCreatingReason = "Creating"

	// VZMachineVirtualMachineProvisionedAdoptedReason documents a VZMachine
	// that adopted a pre-existing VM found on the host by name.
	VZMachineVirtualMachineProvisionedAdoptedReason = "Adopted"

	// VZMachineVirtualMachineProvisionedWaitingForPowerOnReason documents a
	// VZMachine waiting for the VM to power on.
	VZMachineVirtualMachineProvisionedWaitingForPowerOnReason = "WaitingForPowerOn"

	// VZMachineVirtualMachineProvisionedWaitingForAddressesReason documents a
	// VZMachine waiting for the guest to report an address.
	VZMachineVirtualMachineProvisionedWaitingForAddressesReason = "WaitingForAddresses"

	// VZMachineVirtualMachineProvisionedProvisionFailedReason documents a
	// failure during virtual machine provisioning.
	VZMachineVirtualMachineProvisionedProvisionFailedReason = "VMProvisionFailed"

	// VZMachineVirtualMachineProvisionedDeletingReason documents a VZMachine
	// being deleted.
	VZMachineVirtualMachineProvisionedDeletingReason = "Deleting"
)
