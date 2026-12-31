package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictDeadPropertyCase(t *testing.T, status int, body string) harness.Result {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: &discovery.Features{DAVTokens: map[string]bool{}, Allow: map[string]bool{}},
		Results: &harness.Results{}, FixturePrefixes: []string{"/dav/"}, Timeout: 10 * time.Second,
	})
	runner.Register(harness.Group{Name: "dead", Cases: []harness.Case{{ID: "dead", Group: "dead", Run: func(ctx context.Context, ht *harness.T) error {
		strictSetDeadProperty(ctx, ht, "dav/collection/", "color", "blue")
		return nil
	}}}})
	items := runner.Run(context.Background()).Snapshot()
	if len(items) != 1 {
		t.Fatalf("got %d results, want one", len(items))
	}
	return items[0]
}

func strictDeadPropertyBody(statuses ...int) string {
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>/dav/collection/</D:href>`)
	for _, status := range statuses {
		body.WriteString(`<D:propstat><D:prop><X:color/></D:prop><D:status>HTTP/1.1 `)
		body.WriteString(fmt.Sprintf("%d %s", status, http.StatusText(status)))
		body.WriteString(`</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response></D:multistatus>`)
	return body.String()
}

func TestStrictSetDeadPropertyOptionalRefusalSkips(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "high level forbidden", status: http.StatusForbidden},
		{name: "high level method not allowed", status: http.StatusMethodNotAllowed},
		{name: "propstat forbidden", status: http.StatusMultiStatus, body: strictDeadPropertyBody(http.StatusForbidden)},
		{name: "propstat failed dependency", status: http.StatusMultiStatus, body: strictDeadPropertyBody(http.StatusFailedDependency)},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictDeadPropertyCase(t, test.status, test.body)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "SHOULD") {
				t.Fatalf("detail = %q, want RFC SHOULD explanation", result.Detail)
			}
		})
	}
}

func TestStrictSetDeadPropertySuccessPasses(t *testing.T) {
	result := runStrictDeadPropertyCase(t, http.StatusMultiStatus, strictDeadPropertyBody(http.StatusOK))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
}

func TestStrictSetDeadPropertyInvalidResponsesFail(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "unexpected top level success", status: http.StatusOK},
		{name: "malformed XML", status: http.StatusMultiStatus, body: `<D:multistatus`},
		{name: "missing property", status: http.StatusMultiStatus, body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/collection/</D:href></D:response></D:multistatus>`},
		{name: "server error", status: http.StatusMultiStatus, body: strictDeadPropertyBody(http.StatusInternalServerError)},
		{name: "propstat method not allowed", status: http.StatusMultiStatus, body: strictDeadPropertyBody(http.StatusMethodNotAllowed)},
		{name: "conflicting results", status: http.StatusMultiStatus, body: strictDeadPropertyBody(http.StatusOK, http.StatusForbidden)},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictDeadPropertyCase(t, test.status, test.body)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
		})
	}
}

func TestStrictSetDeadPropertyTransportErrorFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	runner := harness.New(harness.Options{
		Client: cl, Features: &discovery.Features{DAVTokens: map[string]bool{}, Allow: map[string]bool{}},
		Results: &harness.Results{}, FixturePrefixes: []string{"/dav/"}, Timeout: 10 * time.Second,
	})
	runner.Register(harness.Group{Name: "dead", Cases: []harness.Case{{ID: "dead", Group: "dead", Run: func(ctx context.Context, ht *harness.T) error {
		strictSetDeadProperty(ctx, ht, "dav/collection/", "color", "blue")
		return nil
	}}}})
	items := runner.Run(context.Background()).Snapshot()
	if len(items) != 1 || items[0].Status != harness.StatusFail {
		t.Fatalf("result = %+v, want FAIL", items)
	}
}
