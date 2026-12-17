// Package v1alpha1 holds the hub.uug.ai/v1alpha1 resources: Hub objects that
// the operator provisions through the hub-api REST API.
//
// +kubebuilder:object:generate=true
// +groupName=hub.uug.ai
package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	// GroupVersion is the API group and version of these resources.
	GroupVersion = schema.GroupVersion{Group: "hub.uug.ai", Version: "v1alpha1"}

	// SchemeBuilder registers the resources with a scheme.
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}

	// AddToScheme adds the resources of this group version to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)
