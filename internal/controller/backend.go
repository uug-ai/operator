package controller

import (
	"context"
	"strconv"

	hubv1alpha1 "github.com/uug-ai/operator/api/v1alpha1"
	"github.com/uug-ai/operator/internal/hub"
)

// remoteObject is a Hub object as the reconciler compares it.
type remoteObject struct {
	ID   string
	Name string
	// raw is the object as the hub-api returned it, for the update.
	raw any
}

// backend is what differs between the Hub object kinds.
type backend interface {
	list(ctx context.Context, c *hub.Client) ([]remoteObject, error)
	create(ctx context.Context, c *hub.Client, spec *hubv1alpha1.HubObjectSpec) error
	// upToDate says whether the Hub object already matches the spec.
	upToDate(current remoteObject, spec *hubv1alpha1.HubObjectSpec) bool
	update(ctx context.Context, c *hub.Client, current remoteObject, spec *hubv1alpha1.HubObjectSpec) error
	remove(ctx context.Context, c *hub.Client, id string) error
}

type siteBackend struct{}

func (siteBackend) list(ctx context.Context, c *hub.Client) ([]remoteObject, error) {
	sites, err := c.ListSites(ctx)
	if err != nil {
		return nil, err
	}
	objects := make([]remoteObject, 0, len(sites))
	for _, site := range sites {
		objects = append(objects, remoteObject{ID: site.ID, Name: site.Name, raw: site})
	}
	return objects, nil
}

func (siteBackend) create(ctx context.Context, c *hub.Client, spec *hubv1alpha1.HubObjectSpec) error {
	return c.CreateSite(ctx, siteFields(spec))
}

func (siteBackend) upToDate(current remoteObject, spec *hubv1alpha1.HubObjectSpec) bool {
	site := current.raw.(hub.Site)
	want := siteFields(spec)
	return site.Name == want.Name &&
		site.Description == want.Description &&
		site.Initials == want.Initials &&
		site.Color == want.Color &&
		sameLocation(site.Address, want.Address)
}

func (siteBackend) update(ctx context.Context, c *hub.Client, current remoteObject, spec *hubv1alpha1.HubObjectSpec) error {
	fields := siteFields(spec)
	// The address's free-text description is not the operator's: keep it.
	fields.Address.Description = current.raw.(hub.Site).Address.Description
	return c.UpdateSite(ctx, current.ID, fields)
}

func (siteBackend) remove(ctx context.Context, c *hub.Client, id string) error {
	return c.DeleteSite(ctx, id)
}

func siteFields(spec *hubv1alpha1.HubObjectSpec) hub.SiteFields {
	return hub.SiteFields{
		Name:        spec.Name,
		Description: spec.Description,
		Initials:    spec.Initials,
		Color:       spec.Color,
		Address:     location(spec.Address),
	}
}

type groupBackend struct{}

func (groupBackend) list(ctx context.Context, c *hub.Client) ([]remoteObject, error) {
	groups, err := c.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	objects := make([]remoteObject, 0, len(groups))
	for _, group := range groups {
		objects = append(objects, remoteObject{ID: group.ID, Name: group.Name, raw: group})
	}
	return objects, nil
}

func (groupBackend) create(ctx context.Context, c *hub.Client, spec *hubv1alpha1.HubObjectSpec) error {
	return c.CreateGroup(ctx, applyGroup(hub.Group{}, spec))
}

func (groupBackend) upToDate(current remoteObject, spec *hubv1alpha1.HubObjectSpec) bool {
	group := current.raw.(hub.Group)
	want := applyGroup(group, spec)
	return group.Name == want.Name &&
		group.Description == want.Description &&
		group.Initials == want.Initials &&
		group.Color == want.Color &&
		sameLocation(group.Address, want.Address)
}

func (groupBackend) update(ctx context.Context, c *hub.Client, current remoteObject, spec *hubv1alpha1.HubObjectSpec) error {
	return c.UpdateGroup(ctx, applyGroup(current.raw.(hub.Group), spec))
}

func (groupBackend) remove(ctx context.Context, c *hub.Client, id string) error {
	return c.DeleteGroup(ctx, id)
}

// applyGroup sets the operator's fields on a group and keeps the rest.
func applyGroup(group hub.Group, spec *hubv1alpha1.HubObjectSpec) hub.Group {
	group.Name = spec.Name
	group.Description = spec.Description
	group.Initials = spec.Initials
	group.Color = spec.Color
	description := group.Address.Description
	group.Address = location(spec.Address)
	group.Address.Description = description
	if group.Devices == nil {
		group.Devices = []string{}
	}
	if group.Sites == nil {
		group.Sites = []string{}
	}
	return group
}

// location converts the spec's address; no address is an empty location.
func location(address *hubv1alpha1.Address) hub.Location {
	if address == nil {
		return hub.Location{}
	}
	return hub.Location{
		Geometry: hub.Geometry{Location: hub.LatLng{
			Lat: parseDegrees(address.Latitude),
			Lng: parseDegrees(address.Longitude),
		}},
		FormattedAddress: address.FormattedAddress,
		Country:          address.Country,
		CountryShort:     address.CountryShort,
		PostalCode:       address.PostalCode,
		Region:           address.Region,
		City:             address.City,
		Street:           address.Street,
		StreetNumber:     address.StreetNumber,
	}
}

// parseDegrees reads a coordinate the CRD already validated; empty is 0.
func parseDegrees(value string) float64 {
	degrees, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return degrees
}

// sameLocation compares the address fields the operator sets. The location's
// free-text description is not one of them.
func sameLocation(a, b hub.Location) bool {
	return a.Geometry == b.Geometry &&
		a.FormattedAddress == b.FormattedAddress &&
		a.Country == b.Country &&
		a.CountryShort == b.CountryShort &&
		a.PostalCode == b.PostalCode &&
		a.Region == b.Region &&
		a.City == b.City &&
		a.Street == b.Street &&
		a.StreetNumber == b.StreetNumber
}
