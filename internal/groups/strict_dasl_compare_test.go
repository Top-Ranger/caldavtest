package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDASLCompareRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	bodies           []string
	externalRequests int64
	restored         bool
}

func strictDASLCompareFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true, "version-control": true, "version-history": true, "checkout-in-place": true},
		HasDASL:   true, HasVersioning: true, PlainHome: "/dav/",
		Allow: map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLCompareCase(t *testing.T, fake *strictDASLCompareFake, features *discovery.Features) strictDASLCompareRunResult {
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
		FixturePrefixes: []string{"/dav/"}, Timeout: 45 * time.Second,
	})
	registerStrictDASLCompare(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLCompareCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods, bodies := fake.counters()
	return strictDASLCompareRunResult{result: results[0], total: total, methods: methods, bodies: bodies, externalRequests: externalRequests.Load(), restored: fake.restored()}
}

func strictDASLCompareCellCounts(t *testing.T, detail string) (int, int) {
	t.Helper()
	index := strings.Index(detail, "19f.8a verified ")
	if index >= 0 {
		var full, reduced int
		if _, err := fmt.Sscanf(detail[index:], "19f.8a verified %d comparison/operator cells with %d reduced", &full, &reduced); err != nil {
			t.Fatalf("cannot parse cell counts from %q: %v", detail, err)
		}
		return full, reduced
	}
	index = strings.Index(detail, "19f.8a no comparison cell completed; ")
	if index < 0 {
		t.Fatalf("detail has no cell counts: %s", detail)
	}
	var reduced int
	if _, err := fmt.Sscanf(detail[index:], "19f.8a no comparison cell completed; %d reduced", &reduced); err != nil {
		t.Fatalf("cannot parse reduced cell count from %q: %v", detail, err)
	}
	return 0, reduced
}

func strictDASLCompareCheck(t *testing.T, run strictDASLCompareRunResult, status harness.Status, detail string) {
	t.Helper()
	if run.result.Status != status || !strings.Contains(run.result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", run.result.Status, run.result.Detail, status, detail)
	}
	if run.externalRequests != 0 {
		t.Fatalf("cross-origin target received %d requests", run.externalRequests)
	}
}

func TestStrictDASLCompareCompliant(t *testing.T) {
	fake := newStrictDASLCompareFake("")
	run := runStrictDASLCompareCase(t, fake, strictDASLCompareFeatures())
	strictDASLCompareCheck(t, run, harness.StatusPass, "19f.8a verified 51 comparison/operator cells with 0 reduced")
	full, reduced := strictDASLCompareCellCounts(t, run.result.Detail)
	if full != 51 || reduced != 0 {
		t.Fatalf("cells = %d full/%d reduced, want 51/0", full, reduced)
	}
	wantMethods := map[string]int{"CHECKIN": 1, "CHECKOUT": 1, "DELETE": 107, "GET": 523, "MKCOL": 9, "OPTIONS": 2, "PROPFIND": 139, "PROPPATCH": 60, "PUT": 45, "SEARCH": 52, "VERSION-CONTROL": 1}
	if run.total != 940 || !reflect.DeepEqual(run.methods, wantMethods) || len(run.bodies) != 52 {
		t.Fatalf("counters = total %d methods %v bodies %d, want 940 %v 52", run.total, run.methods, len(run.bodies), wantMethods)
	}
	if !run.restored {
		t.Fatal("fake resources were not restored to their original baseline")
	}
}

func TestStrictDASLCompareAdaptiveProfiles(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		full     int
		reduced  int
		features func() *discovery.Features
	}{
		{name: "typed-refused", fault: "typed-refused", full: 45, reduced: 6},
		{name: "include-refused", fault: "include-refused", full: 50, reduced: 1},
		{name: "version-refused", fault: "version-refused", full: 49, reduced: 1},
		{name: "checkin-refused", fault: "checkin-refused", full: 49, reduced: 1},
		{name: "no-versioning", full: 49, reduced: 1, features: func() *discovery.Features {
			features := strictDASLCompareFeatures()
			features.HasVersioning = false
			return features
		}},
		{name: "no-optional", fault: "no-optional", full: 27, reduced: 0},
		{name: "score-absent", fault: "score-absent", full: 51, reduced: 0},
		{name: "cross-origin", fault: "cross-origin", full: 50, reduced: 1},
		{name: "no-sortable", fault: "no-sortable", full: 50, reduced: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			features := strictDASLCompareFeatures()
			if test.features != nil {
				features = test.features()
			}
			run := runStrictDASLCompareCase(t, newStrictDASLCompareFake(test.fault), features)
			strictDASLCompareCheck(t, run, harness.StatusPass, "19f.8a verified ")
			full, reduced := strictDASLCompareCellCounts(t, run.result.Detail)
			if full != test.full || reduced != test.reduced {
				t.Errorf("cells = %d full/%d reduced, want %d/%d; detail=%s", full, reduced, test.full, test.reduced, run.result.Detail)
			}
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d full=%d reduced=%d", test.name, run.total, run.methods, len(run.bodies), full, reduced)
		})
	}
}

func TestStrictDASLCompareTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "comparison-wrong", detail: "comparisons lt beta"},
		{fault: "and-two-valued", detail: "logic not left"},
		{fault: "null-order-wrong", detail: "ordering NULL empty alpha beta"},
		{fault: "typed-lexical", detail: "typed integer lt"},
		{fault: "like-no-escape", detail: "like[0]"},
		{fault: "language-prefix-wrong", detail: "language-matches["},
		{fault: "contains-rejection", detail: "contains[2]"},
		{fault: "optional-refused", detail: "like[0]"},
		{fault: "include-ignored", detail: "versions include-versions"},
		{fault: "include-extra", detail: "versions include-versions"},
		{fault: "score-invalid", detail: "invalid score"},
		{fault: "missing-propstat", detail: "comparisons eq beta"},
		{fault: "duplicate-response", detail: "duplicate href"},
		{fault: "out-of-scope", detail: "comparisons eq beta"},
		{fault: "search-status", detail: "SEARCH returned HTTP 500"},
		{fault: "mutation", detail: "unrelated sentinel changed"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			run := runStrictDASLCompareCase(t, newStrictDASLCompareFake(test.fault), strictDASLCompareFeatures())
			strictDASLCompareCheck(t, run, harness.StatusFail, test.detail)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d detail=%s", test.fault, run.total, run.methods, len(run.bodies), run.result.Detail)
		})
	}
}

func TestStrictDASLCompareCleanupFailure(t *testing.T) {
	run := runStrictDASLCompareCase(t, newStrictDASLCompareFake("cleanup-refused"), strictDASLCompareFeatures())
	strictDASLCompareCheck(t, run, harness.StatusFail, "restored home")
	if run.restored {
		t.Fatal("cleanup-refused profile unexpectedly restored the fake baseline")
	}
	t.Logf("profile=cleanup-refused total=%d methods=%v bodies=%d detail=%s", run.total, run.methods, len(run.bodies), run.result.Detail)
}

func TestStrictDASLCompareSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name    string
		fault   string
		detail  string
		full    int
		reduced int
	}{
		{name: "qsd-refused", fault: "qsd-refused", detail: "query schema discovery", full: -1},
		{name: "no-any-other", fault: "no-any-other", detail: "any-other-property", full: -1},
		{name: "patch-refused-http", fault: "patch-refused-http", detail: "PROPPATCH", full: -1},
		{name: "all-cross-origin", fault: "all-cross-origin", detail: "no comparison cell completed", full: 0, reduced: 51},
		{name: "truncated", fault: "truncated", detail: "no comparison cell completed", full: 0, reduced: 51},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := runStrictDASLCompareCase(t, newStrictDASLCompareFake(test.fault), strictDASLCompareFeatures())
			strictDASLCompareCheck(t, run, harness.StatusSkip, test.detail)
			if test.full >= 0 {
				full, reduced := strictDASLCompareCellCounts(t, run.result.Detail)
				if full != test.full || reduced != test.reduced {
					t.Errorf("cells = %d/%d, want %d/%d", full, reduced, test.full, test.reduced)
				}
			}
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d detail=%s", test.name, run.total, run.methods, len(run.bodies), run.result.Detail)
		})
	}
}

func TestStrictDASLCompareRegistrationGates(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{"dav:basicsearch": true}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := runStrictDASLCompareCase(t, newStrictDASLCompareFake(""), test.features)
			strictDASLCompareCheck(t, run, harness.StatusSkip, "not advertised")
			if run.total != 0 || len(run.methods) != 0 || len(run.bodies) != 0 {
				t.Errorf("registration gate made requests: total=%d methods=%v bodies=%d", run.total, run.methods, len(run.bodies))
			}
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
