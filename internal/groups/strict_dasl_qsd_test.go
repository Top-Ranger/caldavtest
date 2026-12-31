package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDASLQSDRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	externalRequests int64
	restored         bool
}

func strictDASLQSDFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true},
		HasDASL:   true,
		PlainHome: "/dav/",
		Allow:     map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLQSDCase(t *testing.T, fake *strictDASLQSDFake, features *discovery.Features) strictDASLQSDRunResult {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	var externalRequests atomic.Int64
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(external.Close)
	fake.externalHref = external.URL
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 34,
		FixturePrefixes: []string{"/dav/"}, Timeout: 30 * time.Second,
	})
	registerStrictDASL(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLQSDCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods := fake.counters()
	return strictDASLQSDRunResult{
		result: results[0], total: total, methods: methods,
		externalRequests: externalRequests.Load(), restored: fake.restored(),
	}
}

func strictDASLQSDCheck(t *testing.T, run strictDASLQSDRunResult, status harness.Status, detail string, total int, methods map[string]int) {
	t.Helper()
	if run.result.Status != status || !strings.Contains(run.result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s, want %s substring %q", run.result.Status, run.result.Detail, status, detail)
	}
	if run.total != total {
		t.Errorf("requests = %d, want %d; methods = %v", run.total, total, run.methods)
	}
	if methods != nil {
		for method, count := range methods {
			if run.methods[method] != count {
				t.Errorf("%s requests = %d, want %d; all methods = %v", method, run.methods[method], count, run.methods)
			}
		}
		if len(run.methods) != len(methods) {
			t.Errorf("methods = %v, want exactly %v", run.methods, methods)
		}
	}
	if run.externalRequests != 0 {
		t.Errorf("cross-origin target received %d requests", run.externalRequests)
	}
}

func TestStrictDASLQSDCompliant(t *testing.T) {
	fake := newStrictDASLQSDFake("")
	run := runStrictDASLQSDCase(t, fake, strictDASLQSDFeatures())
	strictDASLQSDCheck(t, run, harness.StatusPass, "verified 12 capability/operator probes with 0 reduced", 45, strictDASLQSDBaseMethods(13))
	if !run.restored {
		t.Error("fake resources were not restored to their original baseline")
	}
}

func strictDASLQSDBaseMethods(search int) map[string]int {
	return map[string]int{
		"DELETE": 8, "GET": 11, "MKCOL": 1, "OPTIONS": 1, "PROPFIND": 6, "PROPPATCH": 2, "PUT": 3, "SEARCH": search,
	}
}

func TestStrictDASLQSDReducedAndSkip(t *testing.T) {
	for _, test := range []struct {
		name    string
		fault   string
		status  harness.Status
		detail  string
		total   int
		methods map[string]int
	}{
		{name: "patch-refused", fault: "patch-refused", status: harness.StatusPass, detail: "verified 5 capability/operator probes with 7 reduced", total: 38, methods: strictDASLQSDBaseMethods(6)},
		{name: "patch-refused-http", fault: "patch-refused-http", status: harness.StatusPass, detail: "verified 5 capability/operator probes with 7 reduced", total: 38, methods: strictDASLQSDBaseMethods(6)},
		{name: "qsd-refused", fault: "qsd-refused", status: harness.StatusSkip, detail: "query schema discovery is not supported", total: 31, methods: map[string]int{"DELETE": 8, "GET": 11, "MKCOL": 1, "OPTIONS": 1, "PROPFIND": 4, "PROPPATCH": 2, "PUT": 3, "SEARCH": 1}},
		{name: "qsd-cross-origin", fault: "qsd-cross-origin", status: harness.StatusSkip, detail: "cross-origin response href", total: 31, methods: map[string]int{"DELETE": 8, "GET": 11, "MKCOL": 1, "OPTIONS": 1, "PROPFIND": 4, "PROPPATCH": 2, "PUT": 3, "SEARCH": 1}},
		{name: "schema-empty", fault: "schema-empty", status: harness.StatusSkip, detail: "no advertised capability had a usable positive fixture", total: 33, methods: strictDASLQSDBaseMethods(1)},
		{name: "search-cross-origin", fault: "cross-origin", status: harness.StatusSkip, detail: "cross-origin response href", total: 34, methods: strictDASLQSDBaseMethods(2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLQSDFake(test.fault)
			run := runStrictDASLQSDCase(t, fake, strictDASLQSDFeatures())
			t.Logf("status=%s detail=%s total=%d methods=%v restored=%v", run.result.Status, run.result.Detail, run.total, run.methods, run.restored)
			strictDASLQSDCheck(t, run, test.status, test.detail, test.total, test.methods)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLQSDTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault   string
		detail  string
		total   int
		methods map[string]int
	}{
		{fault: "grammar-mismatch", detail: "supported-query-grammar-set omitted DAV:basicsearch", total: 45, methods: strictDASLQSDBaseMethods(13)},
		{fault: "qsd-missing-status", detail: "QSD response omitted DAV:status", total: 45, methods: strictDASLQSDBaseMethods(13)},
		{fault: "searchable-rejection", detail: "property displayname searchable", total: 37, methods: strictDASLQSDBaseMethods(5)},
		{fault: "selectable-mutation", detail: "selectable displayname", total: 38, methods: strictDASLQSDBaseMethods(6)},
		{fault: "sortable-wrong-order", detail: "sortable displayname", total: 39, methods: strictDASLQSDBaseMethods(7)},
		{fault: "like-rejection", detail: "SEARCH returned 0 responses", total: 40, methods: strictDASLQSDBaseMethods(8)},
		{fault: "contains-rejection", detail: "SEARCH returned 0 responses", total: 42, methods: strictDASLQSDBaseMethods(10)},
		{fault: "language-rejection", detail: "SEARCH returned 0 responses", total: 43, methods: strictDASLQSDBaseMethods(11)},
		{fault: "duplicate-response", detail: "duplicate href", total: 34, methods: strictDASLQSDBaseMethods(2)},
		{fault: "search-status", detail: "SEARCH returned HTTP 500", total: 34, methods: strictDASLQSDBaseMethods(2)},
		{fault: "sentinel-mutation", detail: "unrelated sentinel changed", total: 45, methods: strictDASLQSDBaseMethods(13)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDASLQSDFake(test.fault)
			run := runStrictDASLQSDCase(t, fake, strictDASLQSDFeatures())
			t.Logf("status=%s detail=%s total=%d methods=%v restored=%v", run.result.Status, run.result.Detail, run.total, run.methods, run.restored)
			strictDASLQSDCheck(t, run, harness.StatusFail, test.detail, test.total, test.methods)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLQSDUnexpectedOutcomes(t *testing.T) {
	t.Run("qsd-malformed", func(t *testing.T) {
		fake := newStrictDASLQSDFake("qsd-malformed")
		run := runStrictDASLQSDCase(t, fake, strictDASLQSDFeatures())
		t.Logf("status=%s detail=%s total=%d methods=%v restored=%v", run.result.Status, run.result.Detail, run.total, run.methods, run.restored)
		strictDASLQSDCheck(t, run, harness.StatusError, "character data outside the XML root", 31, map[string]int{"DELETE": 8, "GET": 11, "MKCOL": 1, "OPTIONS": 1, "PROPFIND": 4, "PROPPATCH": 2, "PUT": 3, "SEARCH": 1})
	})
	t.Run("cleanup-refused", func(t *testing.T) {
		fake := newStrictDASLQSDFake("cleanup-refused")
		run := runStrictDASLQSDCase(t, fake, strictDASLQSDFeatures())
		t.Logf("status=%s detail=%s total=%d methods=%v restored=%v", run.result.Status, run.result.Detail, run.total, run.methods, run.restored)
		methods := strictDASLQSDBaseMethods(13)
		methods["GET"] = 3
		strictDASLQSDCheck(t, run, harness.StatusFail, "restored home members", 37, methods)
		if run.restored {
			t.Error("cleanup-refused profile unexpectedly restored the fake baseline")
		}
	})
}

func TestStrictDASLQSDRegistrationGate(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLQSDFake("")
			run := runStrictDASLQSDCase(t, fake, test.features)
			strictDASLQSDCheck(t, run, harness.StatusSkip, "not advertised", 0, map[string]int{})
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
