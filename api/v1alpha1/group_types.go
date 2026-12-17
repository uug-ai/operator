package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GroupSpec is the Hub group to provision.
type GroupSpec struct {
	HubObjectSpec `json:",inline"`
}

// Group is a Hub group, provisioned through the hub-api.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=hubgroup,categories=hub
// +kubebuilder:printcolumn:name="Hub name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Hub id",type=string,JSONPath=`.status.id`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type Group struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GroupSpec       `json:"spec"`
	Status HubObjectStatus `json:"status,omitempty"`
}

// HubSpec returns the Hub fields of the group.
func (g *Group) HubSpec() *HubObjectSpec { return &g.Spec.HubObjectSpec }

// HubStatus returns the status of the group.
func (g *Group) HubStatus() *HubObjectStatus { return &g.Status }

// GroupList is a list of groups.
//
// +kubebuilder:object:root=true
type GroupList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Group `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Group{}, &GroupList{})
}
