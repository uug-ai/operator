package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SiteSpec is the Hub site to provision.
type SiteSpec struct {
	HubObjectSpec `json:",inline"`
}

// Site is a Hub site, provisioned through the hub-api.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=hubsite,categories=hub
// +kubebuilder:printcolumn:name="Hub name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Hub id",type=string,JSONPath=`.status.id`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type Site struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SiteSpec        `json:"spec"`
	Status HubObjectStatus `json:"status,omitempty"`
}

// HubSpec returns the Hub fields of the site.
func (s *Site) HubSpec() *HubObjectSpec { return &s.Spec.HubObjectSpec }

// HubStatus returns the status of the site.
func (s *Site) HubStatus() *HubObjectStatus { return &s.Status }

// SiteList is a list of sites.
//
// +kubebuilder:object:root=true
type SiteList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Site `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Site{}, &SiteList{})
}
