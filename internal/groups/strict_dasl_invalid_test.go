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

type strictDASLInvalidRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	bodies           []string
	externalRequests int64
	restored         bool
}

func strictDASLInvalidFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true},
		HasDASL:   true,
		PlainHome: "/dav/",
		Allow:     map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLInvalidCase(t *testing.T, fake *strictDASLInvalidFake, features *discovery.Features) strictDASLInvalidRunResult {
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
	registerStrictDASLInvalid(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLInvalidCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods, bodies := fake.counters()
	return strictDASLInvalidRunResult{
		result: results[0], total: total, methods: methods, bodies: bodies,
		externalRequests: externalRequests.Load(), restored: fake.restored(),
	}
}

func strictDASLInvalidCheck(t *testing.T, run strictDASLInvalidRunResult, status harness.Status, detail string, total int, methods map[string]int) {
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

func strictDASLInvalidBaseMethods(search, checks int) map[string]int {
	methods := map[string]int{
		"DELETE": 10, "GET": 14 + 3*checks, "MKCOL": 2,
		"PROPFIND": 11 + 3*checks, "PUT": 3,
	}
	if search != 0 {
		methods["SEARCH"] = search
	}
	return methods
}

func strictDASLInvalidTotal(search, checks int) int {
	return 40 + search + 6*checks
}

func TestStrictDASLInvalidCompliant(t *testing.T) {
	fake := newStrictDASLInvalidFake("")
	run := runStrictDASLInvalidCase(t, fake, strictDASLInvalidFeatures())
	strictDASLInvalidCheck(t, run, harness.StatusPass, "verified 3 negative preconditions with 0 reduced and 2 valid controls", strictDASLInvalidTotal(5, 5), strictDASLInvalidBaseMethods(5, 5))
	strictDASLInvalidCheckWire(t, run)
	if !run.restored {
		t.Error("fake resources were not restored to their original baseline")
	}
}

func strictDASLInvalidCheckWire(t *testing.T, run strictDASLInvalidRunResult) {
	t.Helper()
	for _, want := range []string{
		"multiple scopes returned HTTP 403 with direct DAV:search-multiple-scope-supported",
		"invalid depth returned HTTP 409 with direct DAV:search-scope-valid",
		"unsupported grammar returned HTTP 422 with direct DAV:search-grammar-supported",
	} {
		if !strings.Contains(run.result.Detail, want) {
			t.Errorf("detail omitted actual status %q: %s", want, run.result.Detail)
		}
	}
	if len(run.bodies) != 5 {
		t.Fatalf("SEARCH bodies = %d, want 5", len(run.bodies))
	}
	for index, body := range run.bodies[:4] {
		root, err := strictParseXML([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		basic := strictXMLFirst(root, davNamespace, "basicsearch")
		from := strictXMLFirst(basic, davNamespace, "from")
		scopes := strictXMLChildren(from, davNamespace, "scope")
		wantScopes := 1
		wantDepth := "0"
		if index == 2 {
			wantScopes = 2
		}
		if index == 3 {
			wantDepth = "2"
		}
		if len(scopes) != wantScopes {
			t.Errorf("body %d scopes = %d, want %d", index, len(scopes), wantScopes)
		}
		for _, scope := range scopes {
			if depth := strictXMLText(strictXMLFirst(scope, davNamespace, "depth")); depth != wantDepth {
				t.Errorf("body %d depth = %q, want %q", index, depth, wantDepth)
			}
		}
	}
	grammar, err := strictParseXML([]byte(run.bodies[4]))
	if err != nil {
		t.Fatal(err)
	}
	children := strictXMLChildren(grammar, strictDASLInvalidGrammarSpace, strictDASLInvalidGrammarLocal)
	if len(children) != 1 {
		t.Errorf("grammar body expanded-name children = %d, want one", len(children))
	}
}

func TestStrictDASLInvalidAdaptiveProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		search int
		checks int
		detail string
	}{
		{name: "multiple-accepted", fault: "multiple-accepted", search: 5, checks: 5, detail: "verified 2 negative preconditions with 1 reduced and 2 valid controls"},
		{name: "cross-origin", fault: "cross-origin", search: 5, checks: 5, detail: "verified 2 negative preconditions with 1 reduced and 2 valid controls"},
		{name: "truncated", fault: "truncated", search: 5, checks: 5, detail: "verified 2 negative preconditions with 1 reduced and 2 valid controls"},
		{name: "grammar-advertised", fault: "grammar-advertised", search: 4, checks: 4, detail: "verified 2 negative preconditions with 1 reduced and 2 valid controls"},
		{name: "grammar-set-absent", fault: "grammar-set-absent", search: 4, checks: 4, detail: "verified 2 negative preconditions with 1 reduced and 2 valid controls"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLInvalidFake(test.fault)
			run := runStrictDASLInvalidCase(t, fake, strictDASLInvalidFeatures())
			t.Logf("status=%s detail=%s total=%d methods=%v", run.result.Status, run.result.Detail, run.total, run.methods)
			strictDASLInvalidCheck(t, run, harness.StatusPass, test.detail, strictDASLInvalidTotal(test.search, test.checks), strictDASLInvalidBaseMethods(test.search, test.checks))
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLInvalidTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		search int
		checks int
	}{
		{fault: "control-refused", detail: "valid control single scope A: SEARCH returned HTTP 403", search: 1, checks: 1},
		{fault: "control-mutation", detail: "changed membership or content", search: 1, checks: 1},
		{fault: "multiple-wrong-union", detail: "SEARCH returned 1 responses, want 2", search: 3, checks: 3},
		{fault: "multiple-wrong-precondition", detail: "0 direct DAV:search-multiple-scope-supported conditions", search: 3, checks: 3},
		{fault: "multiple-results", detail: "without a top-level DAV:error", search: 3, checks: 3},
		{fault: "multiple-mutation", detail: "changed membership or content", search: 3, checks: 3},
		{fault: "invalid-scope-accepted", detail: "invalid depth returned HTTP 207", search: 4, checks: 4},
		{fault: "invalid-scope-wrong-precondition", detail: "0 direct DAV:search-scope-valid conditions", search: 4, checks: 4},
		{fault: "invalid-scope-status", detail: "invalid depth returned HTTP 500", search: 4, checks: 4},
		{fault: "grammar-accepted", detail: "unsupported grammar returned HTTP 207", search: 5, checks: 5},
		{fault: "grammar-wrong-precondition", detail: "0 direct DAV:search-grammar-supported conditions", search: 5, checks: 5},
		{fault: "grammar-results", detail: "without a top-level DAV:error", search: 5, checks: 5},
		{fault: "grammar-mutation", detail: "changed membership or content", search: 5, checks: 5},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDASLInvalidFake(test.fault)
			run := runStrictDASLInvalidCase(t, fake, strictDASLInvalidFeatures())
			t.Logf("status=%s detail=%s total=%d methods=%v", run.result.Status, run.result.Detail, run.total, run.methods)
			strictDASLInvalidCheck(t, run, harness.StatusFail, test.detail, strictDASLInvalidTotal(test.search, test.checks), strictDASLInvalidBaseMethods(test.search, test.checks))
		})
	}
}

func TestStrictDASLInvalidStateFailures(t *testing.T) {
	t.Run("sentinel-mutation", func(t *testing.T) {
		fake := newStrictDASLInvalidFake("sentinel-mutation")
		run := runStrictDASLInvalidCase(t, fake, strictDASLInvalidFeatures())
		strictDASLInvalidCheck(t, run, harness.StatusFail, "unrelated sentinel changed", strictDASLInvalidTotal(5, 5), strictDASLInvalidBaseMethods(5, 5))
	})
	t.Run("cleanup-refused", func(t *testing.T) {
		fake := newStrictDASLInvalidFake("cleanup-refused")
		run := runStrictDASLInvalidCase(t, fake, strictDASLInvalidFeatures())
		methods := strictDASLInvalidBaseMethods(5, 5)
		methods["GET"] = 19
		strictDASLInvalidCheck(t, run, harness.StatusFail, "restored home members", 65, methods)
		if run.restored {
			t.Error("cleanup-refused profile unexpectedly restored the fake baseline")
		}
	})
}

func TestStrictDASLInvalidRegistrationGate(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLInvalidFake("")
			run := runStrictDASLInvalidCase(t, fake, test.features)
			strictDASLInvalidCheck(t, run, harness.StatusSkip, "not advertised", 0, map[string]int{})
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
