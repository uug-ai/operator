package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// HubReference says which Hub to provision in, and with which credential.
type HubReference struct {
	// SecretName is a Secret in the resource's namespace with two keys:
	// "url", the hub-api base URL (for example https://api.cloud.kerberos.io),
	// and "token", a Hub access token. The token decides the organisation and
	// project the object is created in, and needs the read, create, update
	// and delete scopes of the object (for example sites.read, sites.create,
	// sites.update and sites.delete).
	//
	// It cannot be changed: the Hub object belongs to the Hub and project this
	// Secret points to. To rotate the token, change it inside the Secret.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="hubRef.secretName cannot be changed; rotate the token inside the Secret"
	SecretName string `json:"secretName"`
}

// DeletionPolicy says what happens to the Hub object when its resource is
// deleted.
// +kubebuilder:validation:Enum=Delete;Retain
type DeletionPolicy string

const (
	// DeletionPolicyDelete deletes the Hub object with its resource.
	DeletionPolicyDelete DeletionPolicy = "Delete"
	// DeletionPolicyRetain leaves the Hub object in place.
	DeletionPolicyRetain DeletionPolicy = "Retain"
)

// Address is the location shown for the object in Hub.
type Address struct {
	// FormattedAddress is the full address on one line.
	// +optional
	FormattedAddress string `json:"formattedAddress,omitempty"`
	// +optional
	Street string `json:"street,omitempty"`
	// +optional
	StreetNumber string `json:"streetNumber,omitempty"`
	// +optional
	PostalCode string `json:"postalCode,omitempty"`
	// +optional
	City string `json:"city,omitempty"`
	// +optional
	Region string `json:"region,omitempty"`
	// +optional
	Country string `json:"country,omitempty"`
	// CountryShort is the country code, for example BE.
	// +optional
	CountryShort string `json:"countryShort,omitempty"`
	// Latitude in decimal degrees, written as a string, for example "51.0543".
	// +kubebuilder:validation:Pattern=`^-?[0-9]{1,2}(\.[0-9]+)?$`
	// +kubebuilder:validation:XValidation:rule="double(self) >= -90.0 && double(self) <= 90.0",message="latitude must be between -90 and 90"
	// +optional
	Latitude string `json:"latitude,omitempty"`
	// Longitude in decimal degrees, written as a string, for example "3.7174".
	// +kubebuilder:validation:Pattern=`^-?[0-9]{1,3}(\.[0-9]+)?$`
	// +kubebuilder:validation:XValidation:rule="double(self) >= -180.0 && double(self) <= 180.0",message="longitude must be between -180 and 180"
	// +optional
	Longitude string `json:"longitude,omitempty"`
}

// HubObjectSpec holds the fields every provisioned Hub object shares. The
// operator owns these fields: a change made in the Hub UI is put back to the
// manifest at the next reconcile. Fields not listed here, such as the devices
// of a site or group, are left as they are in Hub.
type HubObjectSpec struct {
	// HubRef says which Hub to provision in.
	HubRef HubReference `json:"hubRef"`

	// Name is the name shown in Hub. It is unique within a project: when an
	// object with this name already exists, the operator takes it over
	// instead of creating a second one.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +optional
	Description string `json:"description,omitempty"`

	// Initials shown in the object's badge.
	// +optional
	Initials string `json:"initials,omitempty"`

	// Color of the object's badge, for example "#1f6feb".
	// +optional
	Color string `json:"color,omitempty"`

	// +optional
	Address *Address `json:"address,omitempty"`

	// DeletionPolicy says what happens to the Hub object when this resource
	// is deleted: Delete (the default) deletes it, Retain leaves it in Hub.
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// HubObjectStatus is what the operator reports about the Hub object.
type HubObjectStatus struct {
	// ID is the object's id in Hub.
	// +optional
	ID string `json:"id,omitempty"`

	// ObservedGeneration is the generation the status describes.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions: Ready is True once the Hub object matches the spec.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// HubObject is a resource the operator provisions in Hub.
// +kubebuilder:object:generate=false
type HubObject interface {
	metav1.Object
	HubSpec() *HubObjectSpec
	HubStatus() *HubObjectStatus
}
