/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// VZMachineTemplateKind is the VZMachineTemplate kind.
	VZMachineTemplateKind = "VZMachineTemplate"
)

// VZMachineTemplateResource describes the data needed to create a VZMachine
// from a template.
type VZMachineTemplateResource struct {
	// metadata is the standard object metadata for the templated machine.
	// +optional
	ObjectMeta metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZMachine spec to stamp out.
	// +required
	Spec VZMachineSpec `json:"spec"`
}

// VZMachineTemplateSpec defines the desired state of a VZMachineTemplate.
type VZMachineTemplateSpec struct {
	// template is the VZMachine template.
	// +required
	Template VZMachineTemplateResource `json:"template"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=vzmachinetemplates,scope=Namespaced,categories=cluster-api,shortName=vzmt
// +kubebuilder:storageversion

// VZMachineTemplate is the Schema for the vzmachinetemplates API.
type VZMachineTemplate struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the VZMachineTemplate spec.
	// +optional
	Spec VZMachineTemplateSpec `json:"spec,omitempty"`
}

// +kubebuilder:object:root=true

// VZMachineTemplateList contains a list of VZMachineTemplate.
type VZMachineTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VZMachineTemplate `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &VZMachineTemplate{}, &VZMachineTemplateList{})
}
