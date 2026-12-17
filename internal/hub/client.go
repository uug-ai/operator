// Package hub is a small client for the hub-api routes the operator uses:
// listing, creating, updating and deleting sites and groups.
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client calls the hub-api with one access token. The token decides the
// organisation and project every call acts in.
type Client struct {
	baseURL   string
	token     string
	userAgent string
	http      *http.Client
}

// New returns a client for the hub-api at baseURL.
func New(baseURL, token, userAgent string) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	// The URL is not echoed in errors: it could hold credentials.
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("hub url is not a valid URL without credentials, such as https://api.cloud.kerberos.io")
	}
	switch {
	case parsed.Scheme == "https":
	case parsed.Scheme == "http" && clusterInternal(parsed.Hostname()):
	default:
		return nil, errors.New("hub url must use https (plain http only for a cluster-internal service or localhost)")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("hub token is empty")
	}
	return &Client{
		baseURL:   baseURL,
		token:     token,
		userAgent: userAgent,
		http:      &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// clusterInternal says whether a host is reached without leaving the cluster
// or the machine, where plain HTTP does not expose the token.
func clusterInternal(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".svc") || strings.HasSuffix(host, ".svc.cluster.local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Location is an address as the hub-api stores it.
type Location struct {
	Geometry         Geometry `json:"geometry"`
	Description      string   `json:"description"`
	FormattedAddress string   `json:"formatted_address"`
	Country          string   `json:"country"`
	CountryShort     string   `json:"country_short"`
	PostalCode       string   `json:"postal_code"`
	Region           string   `json:"region"`
	City             string   `json:"city"`
	Street           string   `json:"street"`
	StreetNumber     string   `json:"street_number"`
}

// Geometry holds the coordinates of a Location.
type Geometry struct {
	Location LatLng `json:"location"`
}

// LatLng is a coordinate in decimal degrees.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Site is the part of a hub-api site the operator reads.
type Site struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Initials    string   `json:"initials"`
	Color       string   `json:"color"`
	Address     Location `json:"address"`
}

// SiteFields are the site fields the operator sets.
type SiteFields struct {
	Name        string
	Description string
	Initials    string
	Color       string
	Address     Location
}

// Group is a hub-api group with every field its update replaces: an update
// sends the whole group back, so the fields the operator does not manage
// (group type, devices, sites) are read first and sent back unchanged.
type Group struct {
	ID          string   `json:"id,omitempty"`
	Name        string   `json:"name"`
	GroupType   string   `json:"group_type"`
	Description string   `json:"description"`
	Initials    string   `json:"initials"`
	Color       string   `json:"color"`
	Address     Location `json:"address"`
	Devices     []string `json:"devices"`
	Sites       []string `json:"sites"`
}

// Error is a refused hub-api call.
type Error struct {
	Method     string
	Path       string
	StatusCode int
	Message    string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("hub-api %s %s: status %d", e.Method, e.Path, e.StatusCode)
	}
	return fmt.Sprintf("hub-api %s %s: status %d: %s", e.Method, e.Path, e.StatusCode, e.Message)
}

// ListSites returns the sites of the token's project. Site names come from
// the list as the Hub UI shows them.
func (c *Client) ListSites(ctx context.Context) ([]Site, error) {
	var sites []Site
	if err := c.do(ctx, http.MethodGet, "/sites", nil, &sites); err != nil {
		return nil, err
	}
	return sites, nil
}

// CreateSite creates a site. The hub-api answers with the list of sites, not
// the new one: find it by name with ListSites.
func (c *Client) CreateSite(ctx context.Context, fields SiteFields) error {
	body := map[string]any{"site": map[string]any{
		"name":        fields.Name,
		"description": fields.Description,
		"initials":    fields.Initials,
		"color":       fields.Color,
		"address":     fields.Address,
	}}
	return c.do(ctx, http.MethodPost, "/sites", body, nil)
}

// UpdateSite sets the operator's fields on a site and leaves its devices,
// groups and floor plans alone. Hub shows a site's name from its "username"
// field, so both are set.
func (c *Client) UpdateSite(ctx context.Context, id string, fields SiteFields) error {
	body := map[string]any{
		"name":        fields.Name,
		"username":    fields.Name,
		"description": fields.Description,
		"initials":    fields.Initials,
		"color":       fields.Color,
		"address":     fields.Address,
	}
	return c.do(ctx, http.MethodPatch, "/sites/"+url.PathEscape(id), body, nil)
}

// DeleteSite deletes a site.
func (c *Client) DeleteSite(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/sites/"+url.PathEscape(id), nil, nil)
}

// ListGroups returns the groups of the token's project.
func (c *Client) ListGroups(ctx context.Context) ([]Group, error) {
	var groups []Group
	if err := c.do(ctx, http.MethodGet, "/groups", nil, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}

// CreateGroup creates a group. Like CreateSite, the answer is the list of
// groups: find the new one by name with ListGroups.
func (c *Client) CreateGroup(ctx context.Context, group Group) error {
	group.ID = ""
	return c.do(ctx, http.MethodPost, "/groups", map[string]any{"group": group}, nil)
}

// UpdateGroup replaces a group: pass a group read from ListGroups with only
// the operator's fields changed.
func (c *Client) UpdateGroup(ctx context.Context, group Group) error {
	id := group.ID
	group.ID = ""
	return c.do(ctx, http.MethodPut, "/groups/"+url.PathEscape(id), map[string]any{"group": group}, nil)
}

// DeleteGroup deletes a group.
func (c *Client) DeleteGroup(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/groups/"+url.PathEscape(id), nil, nil)
}

// maxResponse bounds how much of a response is read.
const maxResponse = 16 << 20

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("hub-api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("hub-api %s %s: reading the answer: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Method: method, Path: path, StatusCode: resp.StatusCode, Message: errorMessage(data)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("hub-api %s %s: unexpected answer: %w", method, path, err)
	}
	return nil
}

// errorMessage takes the reason out of a hub-api error body. Older routes
// answer {"message": ...}, newer ones {"metadata": {"error": ...}}.
func errorMessage(data []byte) string {
	var body struct {
		Message  string `json:"message"`
		Data     any    `json:"data"`
		Metadata struct {
			Error string `json:"error"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &body); err == nil {
		switch {
		case body.Metadata.Error != "":
			return body.Metadata.Error
		case body.Message != "":
			return body.Message
		}
		if text, ok := body.Data.(string); ok && text != "" {
			return text
		}
	}
	text := strings.TrimSpace(string(data))
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}
