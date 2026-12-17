// Package hubtest is an in-memory stand-in for the hub-api site and group
// routes, with the hub-api's quirks: create answers with the whole list,
// names are unique, a site's listed name comes from its "username", an
// unknown id is a 400, and a group update replaces every mutable field.
package hubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/uug-ai/operator/internal/hub"
)

// Token is the access token the server accepts.
const Token = "test-token"

// Site is a stored site.
type Site struct {
	ID          string
	Name        string
	Username    string
	Description string
	Initials    string
	Color       string
	Address     hub.Location
	Devices     []string
}

// Server is a fake hub-api.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	sites    map[string]*Site
	groups   map[string]*hub.Group
	requests []string
	// Fail, when set, answers every request with this status.
	Fail int
	// deleteDelay holds every DELETE this long before it is answered.
	deleteDelay time.Duration
}

// DelayDeletes holds every DELETE for d before it is answered.
func (s *Server) DelayDeletes(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteDelay = d
}

// New starts a fake hub-api; close it with Close.
func New() *Server {
	s := &Server{sites: map[string]*Site{}, groups: map[string]*hub.Group{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// AddSite stores a site as if it was made in the Hub UI and returns its id.
func (s *Server) AddSite(site Site) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	site.ID = s.newID()
	if site.Username == "" {
		site.Username = site.Name
	}
	s.sites[site.ID] = &site
	return site.ID
}

// AddGroup stores a group as if it was made in the Hub UI and returns its id.
func (s *Server) AddGroup(group hub.Group) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	group.ID = s.newID()
	s.groups[group.ID] = &group
	return group.ID
}

// Site returns a copy of a stored site.
func (s *Server) Site(id string) (Site, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	site, ok := s.sites[id]
	if !ok {
		return Site{}, false
	}
	return *site, true
}

// Group returns a copy of a stored group.
func (s *Server) Group(id string) (hub.Group, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	group, ok := s.groups[id]
	if !ok {
		return hub.Group{}, false
	}
	return *group, true
}

// SiteCount and GroupCount return how many objects are stored.
func (s *Server) SiteCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sites)
}

// GroupCount returns how many groups are stored.
func (s *Server) GroupCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.groups)
}

// EditSite changes a stored site, as an edit in the Hub UI would.
func (s *Server) EditSite(id string, edit func(*Site)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(s.sites[id])
}

// DeleteSiteNow removes a site, as a delete in the Hub UI would.
func (s *Server) DeleteSiteNow(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sites, id)
}

// Requests returns the "METHOD path" of every call so far.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Writes returns the calls so far that were not reads.
func (s *Server) Writes() []string {
	var writes []string
	for _, request := range s.Requests() {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			writes = append(writes, request)
		}
	}
	return writes
}

// lastID makes ids unique across servers, like the hub-api's ObjectIDs.
var lastID atomic.Int64

func (s *Server) newID() string {
	return fmt.Sprintf("%024x", lastID.Add(1))
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		s.mu.Lock()
		delay := s.deleteDelay
		s.mu.Unlock()
		time.Sleep(delay)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.Method+" "+r.URL.Path)
	if s.Fail != 0 {
		w.WriteHeader(s.Fail)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "token is invalid"})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case parts[0] == "sites" && len(parts) <= 2:
		s.serveSites(w, r, parts[1:])
	case parts[0] == "groups" && len(parts) <= 2:
		s.serveGroups(w, r, parts[1:])
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) serveSites(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case r.Method == http.MethodGet && len(rest) == 0:
		writeJSON(w, http.StatusOK, s.siteList())
	case r.Method == http.MethodPost && len(rest) == 0:
		var body struct {
			Site struct {
				Name        string       `json:"name"`
				Description string       `json:"description"`
				Initials    string       `json:"initials"`
				Color       string       `json:"color"`
				Address     hub.Location `json:"address"`
			} `json:"site"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Site.Name == "" {
			refuse(w, "Site name is empty")
			return
		}
		for _, site := range s.sites {
			if site.Name == body.Site.Name || site.Username == body.Site.Name {
				refuse(w, "A site with this name already exists")
				return
			}
		}
		id := s.newID()
		s.sites[id] = &Site{ID: id, Name: body.Site.Name, Username: body.Site.Name, Description: body.Site.Description,
			Initials: body.Site.Initials, Color: body.Site.Color, Address: body.Site.Address}
		writeJSON(w, http.StatusOK, s.siteList())
	case r.Method == http.MethodPatch && len(rest) == 1:
		site, ok := s.sites[rest[0]]
		if !ok {
			refuse(w, "mongo: no documents in result")
			return
		}
		var patch map[string]json.RawMessage
		if json.NewDecoder(r.Body).Decode(&patch) != nil {
			refuse(w, "invalid request payload")
			return
		}
		for key, value := range patch {
			var err error
			switch key {
			case "name":
				err = json.Unmarshal(value, &site.Name)
			case "username":
				err = json.Unmarshal(value, &site.Username)
			case "description":
				err = json.Unmarshal(value, &site.Description)
			case "initials":
				err = json.Unmarshal(value, &site.Initials)
			case "color":
				err = json.Unmarshal(value, &site.Color)
			case "address":
				err = json.Unmarshal(value, &site.Address)
			case "devices":
				err = json.Unmarshal(value, &site.Devices)
			}
			if err != nil {
				refuse(w, "invalid request payload")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": "Site updated"})
	case r.Method == http.MethodDelete && len(rest) == 1:
		if _, ok := s.sites[rest[0]]; !ok {
			refuse(w, "Something went wrong while deleting the site")
			return
		}
		delete(s.sites, rest[0])
		writeJSON(w, http.StatusOK, s.siteList())
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) serveGroups(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case r.Method == http.MethodGet && len(rest) == 0:
		writeJSON(w, http.StatusOK, s.groupList())
	case r.Method == http.MethodPost && len(rest) == 0:
		var body struct {
			Group hub.Group `json:"group"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || strings.TrimSpace(body.Group.Name) == "" {
			refuse(w, "Group name is empty")
			return
		}
		for _, group := range s.groups {
			if group.Name == body.Group.Name {
				refuse(w, "A group with this name already exists")
				return
			}
		}
		group := body.Group
		group.ID = s.newID()
		s.groups[group.ID] = &group
		writeJSON(w, http.StatusOK, s.groupList())
	case r.Method == http.MethodPut && len(rest) == 1:
		if _, ok := s.groups[rest[0]]; !ok {
			refuse(w, "Something went wrong while fetching group name")
			return
		}
		var body struct {
			Group hub.Group `json:"group"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			refuse(w, "Group is empty")
			return
		}
		// Like the hub-api, every mutable field is replaced.
		group := body.Group
		group.ID = rest[0]
		s.groups[rest[0]] = &group
		writeJSON(w, http.StatusOK, s.groupList())
	case r.Method == http.MethodDelete && len(rest) == 1:
		if _, ok := s.groups[rest[0]]; !ok {
			refuse(w, "Something went wrong while deleting the group")
			return
		}
		delete(s.groups, rest[0])
		writeJSON(w, http.StatusOK, s.groupList())
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// siteList answers like GET /sites: the name is read from "username".
func (s *Server) siteList() []map[string]any {
	list := []map[string]any{}
	for _, site := range s.sites {
		list = append(list, map[string]any{
			"id": site.ID, "name": site.Username, "username": site.Username, "description": site.Description,
			"initials": site.Initials, "color": site.Color, "address": site.Address, "devices": site.Devices,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["id"].(string) < list[j]["id"].(string) })
	return list
}

func (s *Server) groupList() []hub.Group {
	list := []hub.Group{}
	for _, group := range s.groups {
		list = append(list, *group)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

func refuse(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": true, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
