package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func newStrictLockCapabilityServer(t *testing.T, scope string, lockCalls *atomic.Int32) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			if r.Header.Get("Depth") != "0" {
				t.Errorf("PROPFIND Depth = %q, want 0", r.Header.Get("Depth"))
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop><D:supportedlock><D:lockentry><D:lockscope><D:%s/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, r.URL.EscapedPath(), scope)
		case "MKCOL", "PUT":
			w.WriteHeader(http.StatusCreated)
		case "DELETE":
			w.WriteHeader(http.StatusNoContent)
		case "LOCK":
			lockCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestStrictSharedLockCapability(t *testing.T) {
	for _, probe := range []struct {
		scope           string
		wantUnsupported bool
	}{
		{scope: "exclusive", wantUnsupported: true},
		{scope: "shared"},
	} {
		t.Run(probe.scope, func(t *testing.T) {
			var lockCalls atomic.Int32
			server := newStrictLockCapabilityServer(t, probe.scope, &lockCalls)
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			ht := &harness.T{Client: cl, Feats: &discovery.Features{}, Fixtures: fixtures.NewRun(cl, 1, []string{"/"})}
			err = strictSharedLockCapability(context.Background(), ht, "/resource", "test capability")
			if probe.wantUnsupported && !errors.Is(err, fixtures.ErrUnsupported) {
				t.Fatalf("error = %v, want ErrUnsupported", err)
			}
			if !probe.wantUnsupported && err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			if lockCalls.Load() != 0 {
				t.Fatalf("LOCK calls = %d, want 0", lockCalls.Load())
			}
		})
	}
}

func TestSharedLockFixturesSkipExclusiveOnly(t *testing.T) {
	var lockCalls atomic.Int32
	server := newStrictLockCapabilityServer(t, "exclusive", &lockCalls)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	features := &discovery.Features{PlainHome: "/", Allow: map[string]bool{"LOCK": true}}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, FixturePrefixes: []string{"/"}})
	registerLocking(runner)
	runner.RunSelected(context.Background(), []string{"2.5-shared-with-shared", "2.6-exclusive-over-shared-423"})
	items := results.Snapshot()
	if len(items) != 2 {
		t.Fatalf("results = %+v, want two", items)
	}
	for _, item := range items {
		if item.Status != harness.StatusSkip || !strings.Contains(item.Detail, "shared write lock capability is not advertised") {
			t.Errorf("%s result = %+v, want capability SKIP", item.Case.ID, item)
		}
	}
	if lockCalls.Load() != 0 {
		t.Fatalf("LOCK calls = %d, want 0", lockCalls.Load())
	}
}
