package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDASLLimitRunResult struct {
	result           harness.Result
	total            int
	methods          map[string]int
	bodies           []string
	externalRequests int64
	restored         bool
}

func strictDASLLimitFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "dav:basicsearch": true},
		HasDASL:   true,
		PlainHome: "/dav/",
		Allow:     map[string]bool{"SEARCH": true},
	}
}

func runStrictDASLLimitCase(t *testing.T, fake *strictDASLLimitFake, features *discovery.Features) strictDASLLimitRunResult {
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
	registerStrictDASLLimit(runner)
	results := runner.RunSelected(context.Background(), []string{strictDASLLimitCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	total, methods, bodies := fake.counters()
	return strictDASLLimitRunResult{
		result: results[0], total: total, methods: methods, bodies: bodies,
		externalRequests: externalRequests.Load(), restored: fake.restored(),
	}
}

func strictDASLLimitCheck(t *testing.T, run strictDASLLimitRunResult, status harness.Status, detail string) {
	t.Helper()
	t.Logf("status=%s detail=%s total=%d methods=%v", run.result.Status, run.result.Detail, run.total, run.methods)
	if run.result.Status != status || !strings.Contains(run.result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s, want %s substring %q", run.result.Status, run.result.Detail, status, detail)
	}
	if run.externalRequests != 0 {
		t.Errorf("cross-origin target received %d requests", run.externalRequests)
	}
}

func strictDASLLimitCounters(search int) (int, map[string]int) {
	methods := map[string]int{
		"DELETE": 12, "GET": 22 + 5*search, "MKCOL": 1,
		"PROPFIND": 8 + search, "PUT": 5,
	}
	if search != 0 {
		methods["SEARCH"] = search
	}
	return 48 + 7*search, methods
}

func strictDASLLimitCheckCounters(t *testing.T, run strictDASLLimitRunResult, total int, methods map[string]int) {
	t.Helper()
	if run.total != total {
		t.Errorf("requests = %d, want %d; methods = %v", run.total, total, run.methods)
	}
	for method, count := range methods {
		if run.methods[method] != count {
			t.Errorf("%s requests = %d, want %d; all methods = %v", method, run.methods[method], count, run.methods)
		}
	}
	if len(run.methods) != len(methods) {
		t.Errorf("methods = %v, want exactly %v", run.methods, methods)
	}
}

func TestStrictDASLLimitCompliant(t *testing.T) {
	fake := newStrictDASLLimitFake("")
	run := runStrictDASLLimitCase(t, fake, strictDASLLimitFeatures())
	strictDASLLimitCheck(t, run, harness.StatusPass, "verified 6 ordered cells with 5 nonempty, 3 complete, 3 partial, and 0 reduced")
	total, methods := strictDASLLimitCounters(6)
	strictDASLLimitCheckCounters(t, run, total, methods)
	for _, note := range []string{"MAY disregard", "SHOULD: 19f.8 descending nresults=1 truncation omitted partial results", "SHOULD: 19f.8 descending nresults=2 returned ordered but non-highest members"} {
		if !strings.Contains(run.result.Detail, note) {
			t.Errorf("detail omitted %q: %s", note, run.result.Detail)
		}
	}
	strictDASLLimitCheckWire(t, run.bodies)
	if !run.restored {
		t.Error("fake resources were not restored to their original baseline")
	}
}

func strictDASLLimitCheckWire(t *testing.T, bodies []string) {
	t.Helper()
	if len(bodies) != 6 {
		t.Fatalf("SEARCH bodies = %d, want 6", len(bodies))
	}
	wantDirections := []string{"ascending", "ascending", "ascending", "descending", "descending", "descending"}
	wantLimits := []int{0, 1, 2, 0, 1, 2}
	for index, body := range bodies {
		root, err := strictParseXML([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		basic := strictXMLFirst(root, davNamespace, "basicsearch")
		selectNode := strictXMLFirst(basic, davNamespace, "select")
		prop := strictXMLFirst(selectNode, davNamespace, "prop")
		if strictXMLFirst(prop, davNamespace, "getcontentlength") == nil {
			t.Errorf("body %d select omitted getcontentlength", index)
		}
		scope := strictXMLFirst(strictXMLFirst(basic, davNamespace, "from"), davNamespace, "scope")
		if depth := strictXMLText(strictXMLFirst(scope, davNamespace, "depth")); depth != "1" {
			t.Errorf("body %d depth = %q, want 1", index, depth)
		}
		where := strictXMLFirst(basic, davNamespace, "where")
		if strictXMLFirst(strictXMLFirst(where, davNamespace, "not"), davNamespace, "is-collection") == nil {
			t.Errorf("body %d where omitted non-collection filter", index)
		}
		order := strictXMLFirst(strictXMLFirst(basic, davNamespace, "orderby"), davNamespace, "order")
		orderProp := strictXMLFirst(order, davNamespace, "prop")
		if strictXMLFirst(orderProp, davNamespace, "getcontentlength") == nil {
			t.Errorf("body %d orderby omitted getcontentlength", index)
		}
		direction := "ascending"
		if strictXMLFirst(order, davNamespace, "descending") != nil {
			direction = "descending"
		}
		if direction != wantDirections[index] {
			t.Errorf("body %d direction = %s, want %s", index, direction, wantDirections[index])
		}
		limit := 0
		if limitNode := strictXMLFirst(basic, davNamespace, "limit"); limitNode != nil {
			limit, err = strconv.Atoi(strictXMLText(strictXMLFirst(limitNode, davNamespace, "nresults")))
			if err != nil {
				t.Fatal(err)
			}
		}
		if limit != wantLimits[index] {
			t.Errorf("body %d nresults = %d, want %d", index, limit, wantLimits[index])
		}
	}
}

func TestStrictDASLLimitAdaptiveProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
		note   string
	}{
		{name: "disregard-limit", fault: "disregard-limit", status: harness.StatusPass, detail: "verified 6 ordered cells with 6 nonempty, 6 complete, 0 partial, and 0 reduced", note: "MAY disregard"},
		{name: "empty-partial", fault: "empty-partial", status: harness.StatusPass, detail: "verified 6 ordered cells with 2 nonempty, 2 complete, 4 partial, and 0 reduced", note: "omitted partial results"},
		{name: "non-highest", fault: "non-highest", status: harness.StatusPass, detail: "verified 6 ordered cells with 6 nonempty, 2 complete, 4 partial, and 0 reduced", note: "ordered but non-highest"},
		{name: "over-limit", fault: "over-limit", status: harness.StatusPass, detail: "verified 6 ordered cells with 6 nonempty, 2 complete, 4 partial, and 0 reduced", note: "MAY disregard"},
		{name: "arbiter-propstat", fault: "arbiter-propstat", status: harness.StatusPass, detail: "verified 6 ordered cells with 6 nonempty, 2 complete, 4 partial, and 0 reduced"},
		{name: "cross-origin", fault: "cross-origin", status: harness.StatusPass, detail: "verified 2 ordered cells with 2 nonempty, 2 complete, 0 partial, and 4 reduced"},
		{name: "all-cross-origin", fault: "all-cross-origin", status: harness.StatusSkip, detail: "no ordered cell returned a meaningful result; 0 completed and 2 reduced"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLLimitFake(test.fault)
			run := runStrictDASLLimitCase(t, fake, strictDASLLimitFeatures())
			strictDASLLimitCheck(t, run, test.status, test.detail)
			search := 6
			if test.fault == "all-cross-origin" {
				search = 2
			}
			total, methods := strictDASLLimitCounters(search)
			strictDASLLimitCheckCounters(t, run, total, methods)
			if test.note != "" && !strings.Contains(run.result.Detail, test.note) {
				t.Errorf("detail omitted %q: %s", test.note, run.result.Detail)
			}
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLLimitTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "unordered-control", detail: "complete results are not in requested order"},
		{fault: "control-refused", detail: "SEARCH returned HTTP 403"},
		{fault: "unordered-partial", detail: "partial results are not an ordered subsequence"},
		{fault: "missing-507", detail: "partial result set with 1 of 4 members omitted search-arbiter 507"},
		{fault: "wrong-arbiter", detail: "truncation 507 is on non-arbiter href"},
		{fault: "complete-truncated", detail: "complete result set was marked truncated"},
		{fault: "duplicate-response", detail: "duplicate href"},
		{fault: "out-of-scope", detail: "non-matching or out-of-scope href"},
		{fault: "missing-propstat", detail: "omitted DAV:propstat"},
		{fault: "wrong-value", detail: "differs from baseline"},
		{fault: "malformed", detail: "character data outside the XML root"},
		{fault: "search-status", detail: "SEARCH returned HTTP 500"},
		{fault: "search-mutation", detail: "changed protected membership or content"},
		{fault: "sentinel-mutation", detail: "changed protected membership or content"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDASLLimitFake(test.fault)
			run := runStrictDASLLimitCase(t, fake, strictDASLLimitFeatures())
			strictDASLLimitCheck(t, run, harness.StatusFail, test.detail)
			search := 2
			switch test.fault {
			case "unordered-control", "control-refused", "search-mutation", "sentinel-mutation":
				search = 1
			}
			total, methods := strictDASLLimitCounters(search)
			strictDASLLimitCheckCounters(t, run, total, methods)
			if !run.restored {
				t.Error("fake resources were not restored to their original baseline")
			}
		})
	}
}

func TestStrictDASLLimitCleanupFailure(t *testing.T) {
	fake := newStrictDASLLimitFake("cleanup-refused")
	run := runStrictDASLLimitCase(t, fake, strictDASLLimitFeatures())
	strictDASLLimitCheck(t, run, harness.StatusFail, "restored home members")
	strictDASLLimitCheckCounters(t, run, 78, map[string]int{"DELETE": 12, "GET": 40, "MKCOL": 1, "PROPFIND": 14, "PUT": 5, "SEARCH": 6})
	if run.restored {
		t.Error("cleanup-refused profile unexpectedly restored the fake baseline")
	}
}

func TestStrictDASLLimitRegistrationGate(t *testing.T) {
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-dasl", features: &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}},
		{name: "no-basicsearch-token", features: &discovery.Features{DAVTokens: map[string]bool{}, HasDASL: true, PlainHome: "/dav/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictDASLLimitFake("")
			run := runStrictDASLLimitCase(t, fake, test.features)
			strictDASLLimitCheck(t, run, harness.StatusSkip, "not advertised")
			if run.total != 0 || len(run.methods) != 0 {
				t.Errorf("registration gate made requests: total=%d methods=%v", run.total, run.methods)
			}
			if !run.restored {
				t.Error("registration gate changed fake resources")
			}
		})
	}
}
