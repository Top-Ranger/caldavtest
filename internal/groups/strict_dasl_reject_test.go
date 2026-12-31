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

type strictDASLRejectRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	bodies           []string
	externalRequests int64
	restored         bool
}

func strictDASLRejectFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true, "version-control": true, "version-history": true, "checkout-in-place": true},
		HasDASL:   true, HasVersioning: true, PlainHome: "/dav/",
		Allow: map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLRejectCase(t *testing.T, fake *strictDASLRejectFake, features *discovery.Features) strictDASLRejectRunResult {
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
	registerStrictDASLReject(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLRejectCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods, bodies := fake.counters()
	return strictDASLRejectRunResult{result: results[0], total: total, methods: methods, bodies: bodies, externalRequests: externalRequests.Load(), restored: fake.restored()}
}

func strictDASLRejectCheck(t *testing.T, run strictDASLRejectRunResult, status harness.Status, detail string) {
	t.Helper()
	if run.result.Status != status || !strings.Contains(run.result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", run.result.Status, run.result.Detail, status, detail)
	}
	if run.externalRequests != 0 {
		t.Fatalf("cross-origin target received %d requests", run.externalRequests)
	}
}

func strictDASLRejectCounts(t *testing.T, detail string) (int, int, int, int) {
	t.Helper()
	index := strings.Index(detail, "19f.8b verified ")
	if index < 0 {
		t.Fatalf("detail has no verified counts: %s", detail)
	}
	var full, should, reduced, controls int
	if _, err := fmt.Sscanf(detail[index:], "19f.8b verified %d mandatory rejections, %d SHOULD profiles, %d reduced, and %d valid controls", &full, &should, &reduced, &controls); err != nil {
		t.Fatalf("cannot parse counts from %q: %v", detail, err)
	}
	return full, should, reduced, controls
}

func strictDASLRejectWire(t *testing.T, bodies []string) {
	t.Helper()
	if len(bodies) != 21 {
		t.Fatalf("got %d SEARCH bodies, want 21", len(bodies))
	}
	root, err := strictParseXML([]byte(bodies[1]))
	if err != nil || root.Name.Local != "query-schema-discovery" {
		t.Fatalf("body 1 is not QSD: %v", err)
	}
	for index, want := range []string{"", "-1", "1.5", "abc", "1e2", "0x1"} {
		root, err := strictParseXML([]byte(bodies[index+3]))
		if err != nil {
			t.Fatal(err)
		}
		basic := strictXMLFirst(root, davNamespace, "basicsearch")
		nresults := strictXMLFirst(strictXMLFirst(basic, davNamespace, "limit"), davNamespace, "nresults")
		if nresults == nil || nresults.Text != want {
			t.Errorf("limit body %d nresults = %q, want %q", index+3, nresults.Text, want)
		}
	}
	for index, want := range []string{"xs:unknown", "ns:unknown"} {
		root, err := strictParseXML([]byte(bodies[index+10]))
		if err != nil {
			t.Fatal(err)
		}
		literal := strictDASLRejectFakeDescendant(root, davNamespace, "typed-literal")
		if actual := strictXMLAttr(literal, strictDASLXMLSchemaInstance, "type"); actual != want {
			t.Errorf("unknown type body %d = %q, want %q", index+10, actual, want)
		}
	}
	for index, want := range []struct{ space, local string }{{davNamespace, "like"}, {davNamespace, "contains"}, {davNamespace, "language-defined"}, {davNamespace, "language-matches"}, {strictDASLRejectNamespace, "unsupported"}} {
		root, err := strictParseXML([]byte(bodies[index+13]))
		if err != nil {
			t.Fatal(err)
		}
		if strictDASLRejectFakeDescendant(root, want.space, want.local) == nil {
			t.Errorf("operator body %d omitted %s %s", index+13, want.space, want.local)
		}
	}
	root, err = strictParseXML([]byte(bodies[19]))
	if err != nil {
		t.Fatal(err)
	}
	equation := strictDASLRejectFakeDescendant(root, davNamespace, "eq")
	if strictXMLAttr(equation, "", "caseless") != "yes" {
		t.Error("caseless body omitted caseless=yes")
	}
	root, err = strictParseXML([]byte(bodies[20]))
	if err != nil {
		t.Fatal(err)
	}
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	scope := strictXMLFirst(strictXMLFirst(basic, davNamespace, "from"), davNamespace, "scope")
	if strictXMLFirst(scope, davNamespace, "include-versions") == nil {
		t.Error("include-versions body omitted DAV:include-versions")
	}
}

func TestStrictDASLRejectCompliant(t *testing.T) {
	run := runStrictDASLRejectCase(t, newStrictDASLRejectFake(""), strictDASLRejectFeatures())
	strictDASLRejectCheck(t, run, harness.StatusPass, "19f.8b verified 14 mandatory rejections, 2 SHOULD profiles, 0 reduced, and 4 valid controls")
	full, should, reduced, controls := strictDASLRejectCounts(t, run.result.Detail)
	if full != 14 || should != 2 || reduced != 0 || controls != 4 {
		t.Fatalf("counts = %d/%d/%d/%d, want 14/2/0/4", full, should, reduced, controls)
	}
	for _, want := range []string{`invalid nresults "" rejected with HTTP 400`, `invalid nresults "-1" rejected with HTTP 422`, `invalid nresults "1.5" rejected with HTTP 400`, `invalid nresults "abc" rejected with HTTP 422`, `invalid nresults "1e2" rejected with HTTP 409`, `invalid nresults "0x1" rejected with HTTP 400`} {
		if !strings.Contains(run.result.Detail, want) {
			t.Errorf("detail omitted actual-status record %q", want)
		}
	}
	wantMethods := map[string]int{"DELETE": 8, "GET": 75, "MKCOL": 1, "OPTIONS": 1, "PROPFIND": 117, "PROPPATCH": 2, "PUT": 3, "SEARCH": 21}
	if run.total != 228 || !reflect.DeepEqual(run.methods, wantMethods) {
		t.Fatalf("counters = %d %v, want 228 %v", run.total, run.methods, wantMethods)
	}
	strictDASLRejectWire(t, run.bodies)
	if !run.restored {
		t.Fatal("fake resources were not restored to their original baseline")
	}
}

func TestStrictDASLRejectAdaptiveProfiles(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		full     int
		should   int
		reduced  int
		controls int
		features func() *discovery.Features
	}{
		{name: "typed-refused", fault: "typed-refused", full: 12, should: 1, reduced: 3, controls: 3},
		{name: "qsd-refused", fault: "qsd-refused", full: 9, should: 2, reduced: 5, controls: 4},
		{name: "qsd-cross-origin", fault: "qsd-cross-origin", full: 9, should: 2, reduced: 5, controls: 4},
		{name: "no-versioning", full: 13, should: 2, reduced: 1, controls: 4, features: func() *discovery.Features {
			features := strictDASLRejectFeatures()
			features.HasVersioning = false
			return features
		}},
		{name: "include-accepted", fault: "include-accepted", full: 13, should: 2, reduced: 1, controls: 4},
		{name: "include-cross-origin", fault: "include-cross-origin", full: 13, should: 2, reduced: 1, controls: 4},
		{name: "caseless-accepted", fault: "caseless-accepted", full: 14, should: 2, reduced: 0, controls: 4},
		{name: "caseless-other-status", fault: "caseless-other-status", full: 14, should: 2, reduced: 0, controls: 4},
		{name: "caseless-cross-origin", fault: "caseless-cross-origin", full: 14, should: 1, reduced: 1, controls: 4},
		{name: "uncastable-accepted", fault: "uncastable-accepted", full: 14, should: 2, reduced: 0, controls: 4},
		{name: "operator-advertised", fault: "operator-advertised", full: 13, should: 2, reduced: 1, controls: 4},
		{name: "nresults-truncated", fault: "nresults-truncated", full: 14, should: 2, reduced: 0, controls: 4},
		{name: "nresults-cross-origin", fault: "nresults-cross-origin", full: 8, should: 2, reduced: 6, controls: 3},
		{name: "nresults-redirect", fault: "nresults-redirect", full: 14, should: 2, reduced: 0, controls: 4},
		{name: "typed-cross-origin", fault: "typed-cross-origin", full: 12, should: 1, reduced: 3, controls: 3},
		{name: "typed-truncated", fault: "typed-truncated", full: 12, should: 1, reduced: 3, controls: 3},
		{name: "displayname-refused", fault: "displayname-refused", full: 14, should: 1, reduced: 1, controls: 3},
		{name: "displayname-control-refused", fault: "displayname-control-refused", full: 14, should: 1, reduced: 1, controls: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			features := strictDASLRejectFeatures()
			if test.features != nil {
				features = test.features()
			}
			run := runStrictDASLRejectCase(t, newStrictDASLRejectFake(test.fault), features)
			strictDASLRejectCheck(t, run, harness.StatusPass, "19f.8b verified ")
			full, should, reduced, controls := strictDASLRejectCounts(t, run.result.Detail)
			if full != test.full || should != test.should || reduced != test.reduced || controls != test.controls {
				t.Errorf("counts = %d/%d/%d/%d, want %d/%d/%d/%d", full, should, reduced, controls, test.full, test.should, test.reduced, test.controls)
			}
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d counts=%d/%d/%d/%d", test.name, run.total, run.methods, len(run.bodies), full, should, reduced, controls)
		})
	}
}

func TestStrictDASLRejectTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "basic-refused", detail: "basic valid control returned HTTP 403"},
		{fault: "basic-wrong-set", detail: "basic valid control"},
		{fault: "malformed-control", detail: "XML"},
		{fault: "duplicate-control", detail: "duplicate href"},
		{fault: "wrong-property", detail: "property differs from baseline"},
		{fault: "mutation", detail: "changed protected state"},
		{fault: "nresults-control-refused", detail: "valid nresults control returned HTTP 403"},
		{fault: "nresults-accepted", detail: "invalid nresults \"\" accepted"},
		{fault: "unknown-type-status", detail: "want 422"},
		{fault: "unknown-type-accepted", detail: "want 422"},
		{fault: "operator-status", detail: "unsupported like returned HTTP 400"},
		{fault: "operator-accepted", detail: "unsupported like returned HTTP 207"},
		{fault: "include-wrong-precondition", detail: "0 direct DAV:search-scope-valid"},
		{fault: "include-status", detail: "include-versions returned malformed error XML"},
		{fault: "include-wrong-set", detail: "include-versions accepted control"},
		{fault: "caseless-wrong-set", detail: "caseless attribute"},
		{fault: "uncastable-status", detail: "uncastable typed literal returned HTTP 500"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			run := runStrictDASLRejectCase(t, newStrictDASLRejectFake(test.fault), strictDASLRejectFeatures())
			strictDASLRejectCheck(t, run, harness.StatusFail, test.detail)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d", test.fault, run.total, run.methods, len(run.bodies))
		})
	}
}

func TestStrictDASLRejectCleanupFailure(t *testing.T) {
	run := runStrictDASLRejectCase(t, newStrictDASLRejectFake("cleanup-refused"), strictDASLRejectFeatures())
	strictDASLRejectCheck(t, run, harness.StatusFail, "explicit cleanup")
	if run.restored {
		t.Fatal("cleanup-refused profile unexpectedly restored the fake baseline")
	}
	t.Logf("profile=cleanup-refused total=%d methods=%v bodies=%d", run.total, run.methods, len(run.bodies))
}

func TestStrictDASLRejectSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "all-reduced", detail: "no mandatory negative cell completed; 15 reduced and 1 SHOULD profiles"},
		{fault: "basic-cross-origin", detail: "basic valid control"},
		{fault: "basic-truncated", detail: "basic valid control was truncated"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			run := runStrictDASLRejectCase(t, newStrictDASLRejectFake(test.fault), strictDASLRejectFeatures())
			strictDASLRejectCheck(t, run, harness.StatusSkip, test.detail)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
			t.Logf("profile=%s total=%d methods=%v bodies=%d", test.fault, run.total, run.methods, len(run.bodies))
		})
	}
}

func TestStrictDASLRejectRegistrationGates(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{"dav:basicsearch": true}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := runStrictDASLRejectCase(t, newStrictDASLRejectFake(""), test.features)
			strictDASLRejectCheck(t, run, harness.StatusSkip, "not advertised")
			if run.total != 0 || len(run.methods) != 0 || len(run.bodies) != 0 {
				t.Errorf("registration gate made requests: total=%d methods=%v bodies=%d", run.total, run.methods, len(run.bodies))
			}
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
