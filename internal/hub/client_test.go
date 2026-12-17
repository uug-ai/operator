package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/uug-ai/operator/internal/hub"
	"github.com/uug-ai/operator/internal/hub/hubtest"
)

func TestNewRejectsBadSettings(t *testing.T) {
	for _, tc := range []struct{ url, token string }{
		{"", "token"},
		{"api.example.com", "token"},
		{"ftp://api.example.com", "token"},
		{"https://api.example.com", "  "},
		// The token would cross the internet unencrypted.
		{"http://api.example.com", "token"},
		{"https://user:pass@api.example.com", "token"},
	} {
		_, err := hub.New(tc.url, tc.token, "")
		if err == nil {
			t.Errorf("New(%q, %q) accepted", tc.url, tc.token)
		} else if strings.Contains(err.Error(), "pass@") || strings.Contains(err.Error(), "example.com") {
			t.Errorf("the error repeats the URL: %v", err)
		}
	}
	for _, ok := range []string{
		" https://api.example.com/ \n",
		"http://hub-api-svc.staging.svc",
		"http://hub-api.hub.svc.cluster.local:8080",
		"http://127.0.0.1:8080",
		"http://localhost:8080",
	} {
		if _, err := hub.New(ok, " token\n", ""); err != nil {
			t.Errorf("New(%q): %v", ok, err)
		}
	}
}

func TestSiteRoundTrip(t *testing.T) {
	server := hubtest.New()
	defer server.Close()
	c, err := hub.New(server.URL+"/", hubtest.Token, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := c.CreateSite(ctx, hub.SiteFields{Name: "Gent", Initials: "GE"}); err != nil {
		t.Fatal(err)
	}
	sites, err := c.ListSites(ctx)
	if err != nil || len(sites) != 1 || sites[0].Name != "Gent" || sites[0].Initials != "GE" {
		t.Fatalf("ListSites = %+v, %v", sites, err)
	}

	// Hub lists a site under its username: a rename must set both.
	if err := c.UpdateSite(ctx, sites[0].ID, hub.SiteFields{Name: "Ghent", Initials: "GH"}); err != nil {
		t.Fatal(err)
	}
	sites, _ = c.ListSites(ctx)
	if sites[0].Name != "Ghent" {
		t.Fatalf("after the rename Hub lists %q", sites[0].Name)
	}

	err = c.CreateSite(ctx, hub.SiteFields{Name: "Ghent"})
	var refused *hub.Error
	if !errors.As(err, &refused) || refused.StatusCode != http.StatusBadRequest || !strings.Contains(refused.Message, "already exists") {
		t.Fatalf("creating a duplicate: %v", err)
	}

	if err := c.DeleteSite(ctx, sites[0].ID); err != nil {
		t.Fatal(err)
	}
	if server.SiteCount() != 0 {
		t.Fatal("site not deleted")
	}
}

func TestUpdateGroupSendsTheWholeGroup(t *testing.T) {
	var got map[string]map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/groups/g1" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`[]`))
	}))
	defer server.Close()
	c, _ := hub.New(server.URL, "secret", "")
	err := c.UpdateGroup(context.Background(), hub.Group{ID: "g1", Name: "Doors", GroupType: "t", Devices: []string{"d1"}, Sites: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	group := got["group"]
	if _, hasID := group["id"]; hasID {
		t.Error("the id is sent in the body")
	}
	if group["name"] != "Doors" || group["group_type"] != "t" || len(group["devices"].([]any)) != 1 || group["sites"] == nil {
		t.Errorf("body = %v", group)
	}
}

func TestErrorMessages(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":true,"message":"Site name is empty"}`:                              "Site name is empty",
		`{"message":"x","metadata":{"error":"access tokens cannot use this route"}}`: "access tokens cannot use this route",
		`{"data":"license expired"}`:                                                 "license expired",
		`upstream connect error`:                                                     "upstream connect error",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(body))
		}))
		c, _ := hub.New(server.URL, "token", "")
		_, err := c.ListSites(context.Background())
		server.Close()
		var refused *hub.Error
		if !errors.As(err, &refused) || refused.StatusCode != http.StatusForbidden || refused.Message != want {
			t.Errorf("body %s: got %v, want message %q", body, err, want)
		}
	}
}
