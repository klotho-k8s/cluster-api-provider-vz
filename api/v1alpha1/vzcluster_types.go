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
	// VZClusterKind is the VZCluster kind.
	VZClusterKind = "VZCluster"
)

// VZClusterSpec defines the desired state of a VZCluster.
type VZClusterSpec struct {
	// controlPlaneEndpoint represents the endpoint used to communicate with the
	// control plane.
	//
	// Virtualization.framework has no load balancer. For this experimental
	// single-node provider the endpoint is the address of the single control
	// plane VM (or a user-provided static address). The provider does not
	// provision a load balancer; it only validates and stores the endpoint.
	// +optional
	ControlPlaneEndpoint APIEndpoint `json:"controlPlaneEndpoint,omitempty"`

	// host is the name or address of the vz host (the Mac running capvz-daemon)
	// that VMs are created on. It is recorded in the machine providerID
	// (vz://<host>/<vmid>) and is informational for the single-host dev layout.
	// Defaults to "localhost" when empty.
	// +optional
	Host string `json:"host,omitempty"`

	// failureDomains is an optional list of failure domain names that machines
	// may be placed into. vz failure domains are purely informational in this
	// provider (there is only ever one host); the provider does not enforce
	// placement.
	// +optional
	// +listType=set
	FailureDomains []string `json:"failureDomains,omitempty"`
}

// VZClusterStatus defines the observed state of a VZCluster.
type VZClusterStatus struct {
	// conditions represents the observations of a VZCluster's current state.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=32
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// initialization provides observations of the VZCluster initialization
	// process. NOTE: fields in this struct are part of the Cluster API contract
	// and are used to orchestrate initial Cluster provisioning.
	// +optional
	Initialization VZClusterInitializationStatus `json:"initialization,omitempty"`

	// failureDomains is a list of failure domain information surfaced for the
	// Cluster API topology.
	// +optional
	FailureDomains []clusterv1.FailureDomain `json:"failureDomains,omitempty"`
}

// VZClusterInitializationStatus provides observations of the VZCluster
// initialization process.
// +kubebuilder:validation:MinProperties=1
type VZClusterInitializationStatus struct {
	// provisioned is true when the infrastructure provider reports that the
	// Cluster's infrastructure is fully provisioned.
	// NOTE: this field is part of the Cluster API contract.
	// +optional
	Provisioned *bool `json:"provisioned,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=vzclusters,scope=Namespaced,categories=cluster-api,shortName=vzc
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".metadata.labels['cluster\\.x-k8s\\.io/cluster-name']",description="Cluster"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.initialization.provisioned",description="Cluster infrastructure is ready"
// +kubebuilder:printcolumn:name="Endpoint",type="string",JSONPath=".spec.controlPlaneEndpoint.host",description="API Endpoint host"

// VZCluster is the Schema for the vzclusters API.
type VZCluster struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZCluster spec.
	// +optional
	Spec VZClusterSpec `json:"spec,omitempty"`

	// status is the VZCluster status.
	// +optional
	Status VZClusterStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// VZClusterList contains a list of VZCluster.
type VZClusterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VZCluster `json:"items"`
}

// GetConditions returns the observations of the operational state of the
// VZCluster resource.
func (c *VZCluster) GetConditions() []metav1.Condition {
	return c.Status.Conditions
}

// SetConditions sets the underlying service state of the VZCluster.
func (c *VZCluster) SetConditions(conditions []metav1.Condition) {
	c.Status.Conditions = conditions
}

func init() {
	objectTypes = append(objectTypes, &VZCluster{}, &VZClusterList{})
}
