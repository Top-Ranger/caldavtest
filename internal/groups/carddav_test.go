package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestCardDAVQueryCasesUseDepthOne(t *testing.T) {
	depths := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case "REPORT":
			depths <- r.Header.Get("Depth")
			w.WriteHeader(http.StatusBadRequest)
		case "DELETE":
			w.WriteHeader(http.StatusNoContent)
		case "GET":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		HasAddressbook:     true,
		AddressbookHome:    "/addressbooks/alice/",
		AddressbookHomeSet: []string{"/addressbooks/alice/"},
		DAVTokens:          map[string]bool{"addressbook": true},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client:          cl,
		Features:        features,
		Results:         results,
		FixturePrefixes: features.HomeSetPaths(),
	})
	registerCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"8.13-prop-filter-unknown-400", "8.14-malformed-test-attr-400"})
	items := results.Snapshot()
	if len(items) != 2 {
		t.Fatalf("results = %+v, want two", items)
	}
	for _, item := range items {
		if item.Status != harness.StatusPass {
			t.Errorf("%s: result = %+v, want PASS", item.Case.ID, item)
		}
	}
	close(depths)
	count := 0
	for depth := range depths {
		count++
		if depth != "1" {
			t.Errorf("REPORT Depth = %q, want 1", depth)
		}
	}
	if count != 3 {
		t.Fatalf("REPORT count = %d, want 3", count)
	}
}

func TestCardDAVEmptyMultigetRequires400(t *testing.T) {
	for _, test := range []struct {
		status     int
		wantStatus harness.Status
	}{
		{status: 400, wantStatus: harness.StatusPass},
		{status: 207, wantStatus: harness.StatusFail},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case "MKCOL":
				w.WriteHeader(http.StatusCreated)
			case "REPORT":
				w.WriteHeader(test.status)
				if test.status == 207 {
					_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"/>`))
				}
			case "DELETE":
				w.WriteHeader(http.StatusNoContent)
			case "GET":
				w.WriteHeader(http.StatusNotFound)
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		}))
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		features := &discovery.Features{
			HasAddressbook: true, AddressbookHome: "/addressbooks/alice/",
			AddressbookHomeSet: []string{"/addressbooks/alice/"}, DAVTokens: map[string]bool{"addressbook": true},
		}
		runner := harness.New(harness.Options{Client: cl, Features: features, Results: &harness.Results{}, FixturePrefixes: features.HomeSetPaths()})
		registerCardDAV(runner)
		items := runner.RunSelected(context.Background(), []string{"8.27-multiget-empty-hrefs-400"}).Snapshot()
		server.Close()
		if len(items) != 1 || items[0].Status != test.wantStatus {
			t.Errorf("REPORT status %d: results = %+v, want %s", test.status, items, test.wantStatus)
		}
	}
}
