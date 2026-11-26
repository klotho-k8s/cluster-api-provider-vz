/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// VZClusterTemplateKind is the VZClusterTemplate kind.
	VZClusterTemplateKind = "VZClusterTemplate"
)

// VZClusterTemplateResource describes the data needed to create a VZCluster
// from a template.
type VZClusterTemplateResource struct {
	// metadata is the standard object metadata for the templated cluster.
	// +optional
	ObjectMeta metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZCluster spec to stamp out.
	// +required
	Spec VZClusterSpec `json:"spec"`
}

// VZClusterTemplateSpec defines the desired state of a VZClusterTemplate.
type VZClusterTemplateSpec struct {
	// template is the VZCluster template.
	// +required
	Template VZClusterTemplateResource `json:"template"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=vzclustertemplates,scope=Namespaced,categories=cluster-api,shortName=vzct
// +kubebuilder:storageversion

// VZClusterTemplate is the Schema for the vzclustertemplates API.
type VZClusterTemplate struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZClusterTemplate spec.
	// +optional
	Spec VZClusterTemplateSpec `json:"spec,omitempty"`
}

// +kubebuilder:object:root=true

// VZClusterTemplateList contains a list of VZClusterTemplate.
type VZClusterTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VZClusterTemplate `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &VZClusterTemplate{}, &VZClusterTemplateList{})
}
