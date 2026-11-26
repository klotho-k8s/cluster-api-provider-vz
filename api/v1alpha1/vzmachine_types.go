/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

const (
	// VZMachineKind is the VZMachine kind.
	VZMachineKind = "VZMachine"
)

// VZMachineSpec defines the desired state of a VZMachine.
type VZMachineSpec struct {
	// providerID is the vz VM identity formatted as vz://<host>/<vmid>, where
	// <host> is VZCluster.spec.host and <vmid> is the UUID the daemon assigns the
	// VM. It is set by the controller once the VM exists.
	// +optional
	ProviderID string `json:"providerID,omitempty"`

	// vmName is the name the VM has (or will have) on the vz host. When set, the
	// provider looks up an existing VM by this exact name and adopts it if it
	// already exists; otherwise it creates one with this name. This is the key to
	// the "boot node zero out of band, then let the provider adopt it" workflow.
	// When empty, the provider derives the name from the owning Machine's name.
	// +optional
	// +kubebuilder:validation:MaxLength=100
	VMName string `json:"vmName,omitempty"`

	// image is the path, on the vz host (the Mac), to the Apple-Silicon (arm64)
	// cloud-init enabled base disk image used as the VM's operating system disk.
	// The daemon copies this image for each VM it creates. The file must exist on
	// the host; the provider does not download or build it. Use a raw/qcow2->raw
	// arm64 cloud image (for example an Ubuntu arm64 cloud image converted to
	// raw); Virtualization.framework boots it via an EFI boot loader.
	// +required
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`

	// cpuCount is the number of virtual CPUs assigned to the VM.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=2
	CPUCount int32 `json:"cpuCount,omitempty"`

	// memoryMiB is the memory of the VM, in MiB.
	// +optional
	// +kubebuilder:validation:Minimum=512
	// +kubebuilder:default=2048
	MemoryMiB int32 `json:"memoryMiB,omitempty"`
}

// VZMachineStatus defines the observed state of a VZMachine.
type VZMachineStatus struct {
	// conditions defines current service state of the VZMachine.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=32
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// initialization provides observations of the VZMachine initialization
	// process. NOTE: fields in this struct are part of the Cluster API contract.
	// +optional
	Initialization VZMachineInitializationStatus `json:"initialization,omitempty"`

	// addresses contains the associated addresses for the vz VM.
	// +optional
	// +listType=atomic
	Addresses []clusterv1.MachineAddress `json:"addresses,omitempty"`

	// vmState is the last observed provider view of the VM state.
	// +optional
	VMState VirtualMachineState `json:"vmState,omitempty"`

	// adopted is true when the VM backing this machine was pre-existing on the
	// host and adopted by the provider rather than created by it.
	// +optional
	Adopted *bool `json:"adopted,omitempty"`
}

// VZMachineInitializationStatus provides observations of the VZMachine
// initialization process.
// +kubebuilder:validation:MinProperties=1
type VZMachineInitializationStatus struct {
	// provisioned is true when the infrastructure provider reports that the
	// Machine's infrastructure is fully provisioned.
	// NOTE: this field is part of the Cluster API contract.
	// +optional
	Provisioned *bool `json:"provisioned,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=vzmachines,scope=Namespaced,categories=cluster-api,shortName=vzm
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".metadata.labels['cluster\\.x-k8s\\.io/cluster-name']",description="Cluster to which this VZMachine belongs"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.initialization.provisioned",description="Machine ready status"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".status.vmState",description="vz VM state"
// +kubebuilder:printcolumn:name="ProviderID",type="string",JSONPath=".spec.providerID",description="Provider ID"
// +kubebuilder:printcolumn:name="Machine",type="string",JSONPath=".metadata.ownerReferences[?(@.kind==\"Machine\")].name",description="Machine object which owns this VZMachine"

// VZMachine is the Schema for the vzmachines API.
type VZMachine struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZMachine spec.
	// +optional
	Spec VZMachineSpec `json:"spec,omitempty"`

	// status is the VZMachine status.
	// +optional
	Status VZMachineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// VZMachineList contains a list of VZMachine.
type VZMachineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VZMachine `json:"items"`
}

// GetConditions returns the observations of the operational state of the
// VZMachine resource.
func (m *VZMachine) GetConditions() []metav1.Condition {
	return m.Status.Conditions
}

// SetConditions sets the underlying service state of the VZMachine.
func (m *VZMachine) SetConditions(conditions []metav1.Condition) {
	m.Status.Conditions = conditions
}

func init() {
	objectTypes = append(objectTypes, &VZMachine{}, &VZMachineList{})
}
