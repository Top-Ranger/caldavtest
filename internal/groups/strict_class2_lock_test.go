package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictClass2LockCase(t *testing.T, fake *strictClass2Fake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 31,
		FixturePrefixes: []string{"/dav/"}, Timeout: 20 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictClass2LockCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictClass2FullCounters() strictClass2FakeCounters {
	return strictClass2FakeCounters{total: 79, options: 3, mkcol: 2, put: 3, get: 15, propfind: 21, proppatch: 1, lock: 11, unlock: 13, delete: 10}
}

func strictClass2Counters(total, options, mkcol, put, get, propfind, proppatch, lock, unlock, delete int) strictClass2FakeCounters {
	return strictClass2FakeCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, lock: lock, unlock: unlock, delete: delete}
}

func strictClass2CheckSnapshot(t *testing.T, fake *strictClass2Fake, want strictClass2FakeCounters, nodes int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes {
		t.Errorf("residual nodes = %d, want %d", snapshot.nodes, nodes)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func strictClass2CheckWire(t *testing.T, fake *strictClass2Fake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	options, creations, refreshes, conflicts, unlocks := 0, 0, 0, 0, 0
	for _, request := range fake.requests {
		switch request.method {
		case "OPTIONS":
			options++
		case "LOCK":
			if len(request.body) == 0 {
				refreshes++
				if request.header.Get("Content-Type") != "" {
					t.Errorf("refresh included a Content-Type header with no body")
				}
				if request.header.Get("Depth") != "infinity" {
					t.Errorf("refresh Depth = %q, want infinity to prove it is ignored", request.header.Get("Depth"))
				}
				if !strings.HasPrefix(request.header.Get("If"), "(<") || !strings.HasSuffix(request.header.Get("If"), ">)") || strings.Count(request.header.Get("If"), "<") != 1 {
					t.Errorf("refresh If header = %q, want one lock token", request.header.Get("If"))
				}
			} else if strings.Contains(string(request.body), "urn:example:conflict") {
				conflicts++
			} else {
				creations++
			}
		case "UNLOCK":
			unlocks++
			if strictClass2HeaderToken(request.header.Get("Lock-Token")) == "" {
				t.Errorf("UNLOCK %s omitted Lock-Token", request.path)
			}
		}
	}
	if options != 3 || creations != 5 || refreshes != 3 || conflicts != 3 || unlocks != 13 {
		t.Errorf("wire OPTIONS/creations/refreshes/conflicts/UNLOCK = %d/%d/%d/%d/%d, want 3/5/3/3/13", options, creations, refreshes, conflicts, unlocks)
	}
}

func TestStrictClass2LockCompliantDefault(t *testing.T) {
	fake := newStrictClass2Fake("default")
	result := runStrictClass2LockCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"completed Class 2 matrix with 5 lock creations, 3 refreshes, and 3 conflict rejections", "server selected response timeout"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictClass2CheckSnapshot(t, fake, strictClass2FullCounters(), 0)
	strictClass2CheckWire(t, fake)
}

func TestStrictClass2LockCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
	}{
		{fault: "infinite-choice", summaries: []string{"server selected response timeout \"Infinite\"", "completed Class 2 matrix"}},
		{fault: "owner-omitted", summaries: []string{"owner information was omitted", "completed Class 2 matrix"}},
		{fault: "lockroot-omitted", summaries: []string{"SHOULD:", "omitted DAV:lockroot", "completed Class 2 matrix"}},
		{fault: "alternate-timeout-header", summaries: []string{"alternate Timeout response header", "completed Class 2 matrix"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictClass2Fake(test.fault)
			result := runStrictClass2LockCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictClass2CheckSnapshot(t, fake, strictClass2FullCounters(), 0)
		})
	}
}

func TestStrictClass2OwnerNamespaceContext(t *testing.T) {
	expected, err := strictClass2OwnerCanonical(`<D:owner xml:lang="en">Owner <D:contact kind="email">mailto:owner@example.com</D:contact></D:owner>`)
	if err != nil {
		t.Fatal(err)
	}
	root, err := strictParseXML([]byte(`<D:owner xmlns:D="DAV:" xml:lang="en">Owner <D:contact xmlns:D="DAV:" kind="email">mailto:owner@example.com</D:contact></D:owner>`))
	if err != nil {
		t.Fatal(err)
	}
	if actual := strictLiveCanonical(strictClass2CanonicalXMLNode(root)); actual != expected {
		t.Errorf("namespace context changed owner canonical XML\nactual: %s\nwant: %s", actual, expected)
	}
	altered, err := strictParseXML([]byte(`<D:owner xmlns:D="DAV:" xml:lang="en">Owner <D:contact xmlns:D="DAV:" kind="phone">mailto:owner@example.com</D:contact></D:owner>`))
	if err != nil {
		t.Fatal(err)
	}
	if actual := strictLiveCanonical(strictClass2CanonicalXMLNode(altered)); actual == expected {
		t.Errorf("owner attribute alteration was not detected")
	}
}

func TestStrictClass2LockRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictClass2LockCaseID {
				continue
			}
			found++
			if testCase.Group != "webdav-core" || testCase.Kind != harness.Positive || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}

func TestStrictClass2LockReducedPass(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictClass2FakeCounters
	}{
		{fault: "shared-refused", detail: "first shared creation returned HTTP 403", want: strictClass2Counters(66, 3, 2, 3, 15, 16, 1, 8, 8, 10)},
		{fault: "refresh-refused", detail: "exclusive file refresh returned HTTP 403", want: strictClass2Counters(54, 3, 2, 3, 15, 11, 1, 5, 4, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictClass2Fake(test.fault)
			result := runStrictClass2LockCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want reduced PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range []string{test.detail, "reduced coverage: remaining Class 2 profiles"} {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictClass2CheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictClass2LockSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictClass2FakeCounters
	}{
		{fault: "options-no-class2", detail: "does not advertise both Class 1 and Class 2", want: strictClass2Counters(38, 3, 2, 3, 15, 4, 1, 0, 0, 10)},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictClass2Counters(38, 3, 2, 3, 15, 4, 1, 0, 0, 10)},
		{fault: "properties-refused", detail: "property readback returned HTTP 403", want: strictClass2Counters(41, 3, 2, 3, 15, 7, 1, 0, 0, 10)},
		{fault: "lock-refused", detail: "no Class 2 lock profile could be exercised", want: strictClass2Counters(42, 3, 2, 3, 15, 7, 1, 1, 0, 10)},
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictClass2Counters(1, 0, 1, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictClass2Counters(6, 0, 1, 1, 2, 0, 0, 0, 0, 2)},
		{fault: "resource-put-refused", detail: "fixture unsupported by server", want: strictClass2Counters(23, 0, 1, 2, 9, 4, 1, 0, 0, 6)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictClass2Fake(test.fault)
			result := runStrictClass2LockCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictClass2CheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictClass2LockTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictClass2FakeCounters
	}{
		{fault: "supportedlock-missing", detail: "omitted successful DAV:supportedlock", want: strictClass2Counters(37, 1, 2, 3, 15, 5, 1, 0, 0, 10)},
		{fault: "lockdiscovery-missing", detail: "omitted successful DAV:lockdiscovery", want: strictClass2Counters(37, 1, 2, 3, 15, 5, 1, 0, 0, 10)},
		{fault: "baseline-lock-present", detail: "lockdiscovery has 1 activelock elements, want 0", want: strictClass2Counters(38, 1, 2, 3, 15, 5, 1, 0, 1, 10)},
		{fault: "creation-missing-token-header", detail: "LOCK creation omitted the Lock-Token response header", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "creation-relative-token", detail: "not an absolute non-DAV URI", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "creation-token-mismatch", detail: "does not match the lockdiscovery activelock", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "duplicate-token", detail: "reused lock token URI", want: strictClass2Counters(60, 3, 2, 3, 15, 13, 1, 6, 7, 10)},
		{fault: "relock-token-reused", detail: "reused lock token URI", want: strictClass2Counters(53, 3, 2, 3, 15, 11, 1, 4, 4, 10)},
		{fault: "wrong-scope", detail: "activelock scope = \"shared\", want \"exclusive\"", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "owner-altered", detail: "owner XML was altered", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "timeout-mismatch", detail: "Time-Out response header \"Second-999\" differs from activelock timeout \"Second-60\"", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "timeout-header-missing", detail: "omitted the Class 2 Time-Out response header", want: strictClass2Counters(44, 3, 2, 3, 15, 7, 1, 1, 2, 10)},
		{fault: "refresh-token-header", detail: "refresh returned a forbidden Lock-Token response header", want: strictClass2Counters(55, 3, 2, 3, 15, 11, 1, 5, 5, 10)},
		{fault: "refresh-other-shared-changed", detail: "shared refresh restarted the other lock timeout from \"Second-240\" to \"Second-300\"", want: strictClass2Counters(75, 3, 2, 3, 15, 18, 1, 10, 13, 10)},
		{fault: "conflict-accepted", detail: "conflicting shared LOCK was accepted with HTTP 200", want: strictClass2Counters(48, 3, 2, 3, 15, 8, 1, 2, 4, 10)},
		{fault: "unlock-leaves-lock", detail: "exclusive file unlock readback lockdiscovery has 1 activelock elements, want 0", want: strictClass2Counters(51, 3, 2, 3, 15, 11, 1, 3, 3, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictClass2Fake(test.fault)
			result := runStrictClass2LockCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictClass2CheckSnapshot(t, fake, test.want, 0)
			if test.fault == "baseline-lock-present" && !strings.Contains(result.Detail, "cleanup UNLOCK") {
				t.Errorf("baseline residual lock was not explicitly cleaned: %s", result.Detail)
			}
		})
	}
}

func TestStrictClass2LockCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictClass2FakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictClass2Counters(79, 3, 2, 3, 10, 26, 1, 11, 13, 10)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictClass2Counters(89, 3, 2, 3, 15, 31, 1, 11, 13, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictClass2Fake(test.fault)
			result := runStrictClass2LockCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictClass2CheckSnapshot(t, fake, test.want, 5)
		})
	}
}
