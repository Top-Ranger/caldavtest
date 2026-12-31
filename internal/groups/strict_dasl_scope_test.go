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

type strictDASLScopeRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	bodies           []string
	externalRequests int64
	restored         bool
}

func strictDASLScopeFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true},
		HasDASL:   true,
		PlainHome: "/dav/",
		Allow:     map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLScopeCase(t *testing.T, fake *strictDASLScopeFake, features *discovery.Features) strictDASLScopeRunResult {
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
	registerStrictDASLScope(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLScopeCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods, bodies := fake.counters()
	return strictDASLScopeRunResult{
		result: results[0], total: total, methods: methods, bodies: bodies,
		externalRequests: externalRequests.Load(), restored: fake.restored(),
	}
}

func strictDASLScopeCheck(t *testing.T, run strictDASLScopeRunResult, status harness.Status, detail string, total int, methods map[string]int) {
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

func strictDASLScopeBaseMethods(search int) map[string]int {
	return map[string]int{"DELETE": 14, "GET": 15, "MKCOL": 3, "PROPFIND": 9, "PUT": 4, "SEARCH": search}
}

func TestStrictDASLScopeCompliant(t *testing.T) {
	fake := newStrictDASLScopeFake("")
	run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
	strictDASLScopeCheck(t, run, harness.StatusPass, "verified 24 scope cells with 0 reduced", 69, strictDASLScopeBaseMethods(24))
	strictDASLScopeCheckWire(t, run.bodies)
	if !run.restored {
		t.Error("fake resources were not restored to their original baseline")
	}
}

func strictDASLScopeCheckWire(t *testing.T, bodies []string) {
	t.Helper()
	if len(bodies) != 24 {
		t.Fatalf("SEARCH bodies = %d, want 24", len(bodies))
	}
	absolute, relative := 0, 0
	collections, nonCollections := 0, 0
	depths := map[string]int{}
	for _, body := range bodies {
		root, err := strictParseXML([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		basic := strictXMLFirst(root, davNamespace, "basicsearch")
		selectNode := strictXMLFirst(basic, davNamespace, "select")
		prop := strictXMLFirst(selectNode, davNamespace, "prop")
		if strictXMLFirst(prop, davNamespace, "resourcetype") == nil {
			t.Error("SEARCH select omitted DAV:resourcetype")
		}
		from := strictXMLFirst(basic, davNamespace, "from")
		scope := strictXMLFirst(from, davNamespace, "scope")
		href := strictXMLText(strictXMLFirst(scope, davNamespace, "href"))
		if strings.HasPrefix(href, "http://") {
			absolute++
		} else {
			relative++
		}
		depth := strictXMLText(strictXMLFirst(scope, davNamespace, "depth"))
		depths[depth]++
		if strictXMLFirst(scope, davNamespace, "include-versions") != nil {
			t.Error("scope probe unexpectedly included include-versions")
		}
		where := strictXMLFirst(basic, davNamespace, "where")
		switch {
		case strictXMLFirst(where, davNamespace, "is-collection") != nil:
			collections++
		case strictXMLFirst(where, davNamespace, "not") != nil:
			nonCollections++
		default:
			t.Error("scope probe has an unexpected where operator")
		}
		if strictXMLFirst(basic, davNamespace, "orderby") != nil || strictXMLFirst(basic, davNamespace, "limit") != nil {
			t.Error("scope probe unexpectedly included ordering or truncation")
		}
	}
	if absolute != 12 || relative != 12 || collections != 12 || nonCollections != 12 {
		t.Errorf("wire forms absolute/relative = %d/%d, filters = %d/%d", absolute, relative, collections, nonCollections)
	}
	for _, depth := range []string{"0", "1", "infinity"} {
		if depths[depth] != 8 {
			t.Errorf("depth %s bodies = %d, want 8", depth, depths[depth])
		}
	}
}

func TestStrictDASLScopeTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		search int
	}{
		{fault: "depth-zero-includes-children", detail: "SEARCH returned 2 responses, want 1", search: 1},
		{fault: "depth-one-includes-progeny", detail: "SEARCH returned 3 responses, want 2", search: 5},
		{fault: "infinity-shallow", detail: "SEARCH returned 2 responses, want 3", search: 9},
		{fault: "noncollection-depth", detail: "SEARCH returned 1 responses, want 0", search: 17},
		{fault: "relative-misresolve", detail: "SEARCH returned HTTP 403", search: 3},
		{fault: "absolute-scope-ignored", detail: "SEARCH returned 1 responses, want 0", search: 13},
		{fault: "collection-blind", detail: "SEARCH returned 1 responses, want 0", search: 2},
		{fault: "missing-propstat", detail: "omitted DAV:propstat", search: 1},
		{fault: "wrong-resourcetype", detail: "changed DAV:resourcetype", search: 1},
		{fault: "duplicate-response", detail: "duplicate href", search: 1},
		{fault: "malformed", detail: "character data outside the XML root", search: 1},
		{fault: "search-status", detail: "SEARCH returned HTTP 500", search: 1},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDASLScopeFake(test.fault)
			run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
			t.Logf("status=%s detail=%s total=%d methods=%v", run.result.Status, run.result.Detail, run.total, run.methods)
			strictDASLScopeCheck(t, run, harness.StatusFail, test.detail, 45+test.search, strictDASLScopeBaseMethods(test.search))
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLScopeReducedAndSkip(t *testing.T) {
	t.Run("cross-origin", func(t *testing.T) {
		fake := newStrictDASLScopeFake("cross-origin")
		run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
		strictDASLScopeCheck(t, run, harness.StatusPass, "verified 8 scope cells with 16 reduced", 69, strictDASLScopeBaseMethods(24))
		if !run.restored {
			t.Error("fake resources were not restored to their original baseline")
		}
	})
	t.Run("truncated", func(t *testing.T) {
		fake := newStrictDASLScopeFake("truncated")
		run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
		strictDASLScopeCheck(t, run, harness.StatusSkip, "no scope cell completed; 24 reduced", 69, strictDASLScopeBaseMethods(24))
		if !run.restored {
			t.Error("fake resources were not restored to their original baseline")
		}
	})
}

func TestStrictDASLScopeStateFailures(t *testing.T) {
	t.Run("sentinel-mutation", func(t *testing.T) {
		fake := newStrictDASLScopeFake("sentinel-mutation")
		run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
		strictDASLScopeCheck(t, run, harness.StatusFail, "unrelated sentinel changed", 69, strictDASLScopeBaseMethods(24))
	})
	t.Run("cleanup-refused", func(t *testing.T) {
		fake := newStrictDASLScopeFake("cleanup-refused")
		run := runStrictDASLScopeCase(t, fake, strictDASLScopeFeatures())
		methods := strictDASLScopeBaseMethods(24)
		methods["GET"] = 1
		strictDASLScopeCheck(t, run, harness.StatusFail, "restored home members", 55, methods)
		if run.restored {
			t.Error("cleanup-refused profile unexpectedly restored the fake baseline")
		}
	})
}

func TestStrictDASLScopeRegistrationGate(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLScopeFake("")
			run := runStrictDASLScopeCase(t, fake, test.features)
			strictDASLScopeCheck(t, run, harness.StatusSkip, "not advertised", 0, map[string]int{})
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
