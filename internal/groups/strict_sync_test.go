package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictValidSyncToken(t *testing.T) {
	for _, valid := range []string{"urn:uuid:12345", "https://example.test/sync/1", "mailto:sync@example.test", "custom:/state/1"} {
		if !strictValidSyncToken(valid) {
			t.Errorf("valid sync token %q was rejected", valid)
		}
	}
	for _, invalid := range []string{"", "relative/token", "urn:", "http://", "https:///path", "urn:uuid:bad token", " urn:uuid:trimmed", "urn:uuid:bad\ntoken"} {
		if strictValidSyncToken(invalid) {
			t.Errorf("invalid sync token %q was accepted", invalid)
		}
	}
}

func TestStrictProtectedSyncTokenEndToEnd(t *testing.T) {
	var mu sync.Mutex
	collections := map[string]string{}
	dead := map[string]map[string]string{}
	created := 0
	patches := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := strings.TrimSuffix(r.URL.Path, "/")
		token, exists := collections[path]
		switch r.Method {
		case "MKCALENDAR", "MKCOL":
			created++
			collections[path] = fmt.Sprintf("urn:uuid:sync-%d", created)
			dead[path] = map[string]string{}
			w.WriteHeader(201)
		case "PROPFIND":
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href> %s </D:href>`, path)
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><D:supported-report-set><D:supported-report><D:report><D:sync-collection/></D:report></D:supported-report></D:supported-report-set><D:sync-token>`+token+`</D:sync-token></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
			for _, property := range []string{"before", "after"} {
				value, present := dead[path][property]
				status := "HTTP/1.1 404 Not Found"
				if present {
					status = "HTTP/1.1 200 OK"
				}
				_, _ = fmt.Fprintf(w, `<D:propstat><D:prop><X:%s>%s</X:%s></D:prop><D:status>%s</D:status></D:propstat>`, property, value, property, status)
			}
			_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
		case "PROPPATCH":
			patches++
			payload, _ := io.ReadAll(r.Body)
			body := string(payload)
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>%s</D:href>`, path)
			if strings.Contains(body, "sync-token") {
				_, _ = fmt.Fprint(w, `<D:propstat><D:prop><D:sync-token/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:cannot-modify-protected-property/></D:error></D:propstat>`)
				if strings.Contains(body, "X:before") {
					_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:before/></D:prop><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:propstat>`)
				}
				if strings.Contains(body, "X:after") {
					_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:after/></D:prop><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:propstat>`)
				}
			} else {
				dead[path]["before"] = "old"
				_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:before>old</X:before></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
			}
			_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
		case "GET":
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.WriteHeader(200)
		case "DELETE":
			delete(collections, path)
			delete(dead, path)
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}))
	defer srv.Close()
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"sync-collection": true},
		HasSync:   true, HasCalendar: true, CalendarHome: "/calendars/",
		HasAddressbook: true, AddressbookHome: "/addressbooks/", PlainHome: "/plain/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/addressbooks/", "/plain/"},
	})
	registerStrictSync(runner)
	runner.RunSelected(context.Background(), []string{"19d.34a-proppatch-sync-token-protected"})
	items := results.Snapshot()
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("protected sync-token result = %+v", items)
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 3 || patches != 12 {
		t.Fatalf("created collections = %d, PROPPATCH requests = %d; want 3 and 12", created, patches)
	}
	if len(collections) != 0 || len(dead) != 0 {
		t.Fatalf("fixtures leaked: collections=%v dead=%v", collections, dead)
	}
}
