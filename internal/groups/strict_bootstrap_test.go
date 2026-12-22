package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictBootstrapCase(t *testing.T, profiles []strictBootstrapProfile) ([]harness.Result, int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	clientValue, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: clientValue, Features: &discovery.Features{}, Results: results, Seed: 45})
	runner.Register(harness.Group{
		Name:  "strict-service-discovery",
		Cases: []harness.Case{strictBootstrapCase(profiles)},
	})
	runner.RunSelected(context.Background(), []string{"19f.17-context-user-bootstrap"})
	return results.Snapshot(), requests.Load()
}

func TestStrictBootstrapControlledCompliant(t *testing.T) {
	items, requests := runStrictBootstrapCase(t, nil)
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	if requests != 0 {
		t.Errorf("HTTP requests = %d, want 0", requests)
	}
	for _, want := range []string{
		"controlled profiles=7",
		"CalDAV well-known mailbox attempts=1 principal=true",
		"CardDAV well-known local fallback attempts=2 principal=true",
		"CalDAV TXT path and final URL attempts=1 principal=true",
		"HTTP userinfo success attempts=1 principal=true",
	} {
		if !strings.Contains(items[0].Detail, want) {
			t.Errorf("detail missing %q: %s", want, items[0].Detail)
		}
	}
}

func TestStrictBootstrapControlledMutations(t *testing.T) {
	for _, profile := range []struct {
		name   string
		mutate func([]strictBootstrapProfile)
		want   harness.Status
	}{
		{
			name: "mailto case and headers remain semantic",
			mutate: func(profiles []strictBootstrapProfile) {
				profiles[1].address = "MAILTO:bob@cards.example.test?subject=ignored"
			},
			want: harness.StatusPass,
		},
		{
			name: "well-known path mutation",
			mutate: func(profiles []strictBootstrapProfile) {
				key := strictServiceDNSKey("_caldav._tcp.cal.example.test")
				result := profiles[0].resolver.txt[key]
				result.txt = []string{"path=/mutated/"}
				result.err = nil
				profiles[0].resolver.txt[key] = result
			},
			want: harness.StatusFail,
		},
		{
			name: "identifier order mutation",
			mutate: func(profiles []strictBootstrapProfile) {
				profiles[1].statuses["bob@cards.example.test"] = http.StatusMultiStatus
				profiles[1].statuses["bob"] = http.StatusUnauthorized
			},
			want: harness.StatusFail,
		},
		{
			name: "principal mutation",
			mutate: func(profiles []strictBootstrapProfile) {
				profiles[0].principal = "/mutated/"
			},
			want: harness.StatusFail,
		},
		{
			name: "TXT path mutation",
			mutate: func(profiles []strictBootstrapProfile) {
				key := strictServiceDNSKey("_caldav._tcp.redirect.example.test")
				result := profiles[2].resolver.txt[key]
				result.txt = []string{"path=/dav/other/"}
				profiles[2].resolver.txt[key] = result
			},
			want: harness.StatusFail,
		},
		{
			name: "HTTP identity form mutation",
			mutate: func(profiles []strictBootstrapProfile) {
				profiles[3].address = "mailto:dave@userinfo.example.test"
			},
			want: harness.StatusFail,
		},
		{
			name: "authorization status mutation permits fallback",
			mutate: func(profiles []strictBootstrapProfile) {
				profiles[6].statuses["grace@forbidden.example.test"] = http.StatusUnauthorized
			},
			want: harness.StatusFail,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			profiles := strictBootstrapProfiles()
			profile.mutate(profiles)
			items, requests := runStrictBootstrapCase(t, profiles)
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("results = %+v, want %s", items, profile.want)
			}
			if requests != 0 {
				t.Errorf("HTTP requests = %d, want 0", requests)
			}
		})
	}
}
