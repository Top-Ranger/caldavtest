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

func runStrictIfListCase(t *testing.T, fake *strictIfListFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 33,
		FixturePrefixes: []string{"/dav/"}, Timeout: 30 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictIfListCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictIfListCounters(total, options, mkcol, put, get, propfind, proppatch, lock, unlock, move, delete int) strictIfListFakeCounters {
	return strictIfListFakeCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, lock: lock, unlock: unlock, move: move, delete: delete}
}

func strictIfListFullCounters() strictIfListFakeCounters {
	return strictIfListCounters(386, 1, 2, 50, 135, 94, 28, 5, 10, 1, 60)
}

func strictIfListReducedCounters() strictIfListFakeCounters {
	return strictIfListCounters(232, 1, 2, 28, 81, 46, 18, 5, 10, 1, 40)
}

func strictIfListCheckSnapshot(t *testing.T, fake *strictIfListFake, want strictIfListFakeCounters, nodes int) {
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

func strictIfListCheckWire(t *testing.T, fake *strictIfListFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	expected := map[string]int{
		"scope/child.txt": 1, "exact.txt": 1, "stale-submission.txt": 1, "false-list-submission.txt": 1,
		"move-destination.txt": 2, "and.txt": 1, "or.txt": 1, "not.txt": 1, "not-or.txt": 1,
		"tagged-or.txt": 1, "tagged-association.txt": 1, "sticky.txt": 1, "strong.txt": 1, "weak.txt": 1, "weak-not.txt": 1,
		"unmapped-etag.txt": 1, "unmapped-not-etag.txt": 1, "unmapped-token.txt": 1, "unmapped-not-token.txt": 1,
		"mixed.txt": 1, "repeated.txt": 1,
	}
	actual := map[string]int{}
	conditionalPUT, conditionalMOVE, locks, unlocks, moves, repeated := 0, 0, 0, 0, 0, 0
	depthInfinity, depthZero := 0, 0
	for _, request := range fake.requests {
		values := request.header.Values("If")
		if len(values) != 0 {
			if request.header.Get("Cache-Control") != "no-cache" || request.header.Get("Pragma") != "no-cache" {
				t.Errorf("%s %s omitted anti-cache headers", request.method, request.path)
			}
			if request.header.Get("Lock-Token") != "" {
				t.Errorf("%s %s used Lock-Token instead of If submission", request.method, request.path)
			}
		}
		switch request.method {
		case "LOCK":
			locks++
			switch request.header.Get("Depth") {
			case "infinity":
				depthInfinity++
			case "0":
				depthZero++
			default:
				t.Errorf("LOCK %s Depth = %q", request.path, request.header.Get("Depth"))
			}
		case "UNLOCK":
			unlocks++
			if strictClass2HeaderToken(request.header.Get("Lock-Token")) == "" {
				t.Errorf("UNLOCK %s omitted Lock-Token", request.path)
			}
		case "PUT":
			if len(values) == 0 {
				continue
			}
			conditionalPUT++
			matched := false
			for label := range expected {
				if strings.HasSuffix(request.path, "/"+label) {
					actual[label]++
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("unexpected conditional PUT %s", request.path)
			}
			if strictIfListFakeScenario(request.path, "repeated.txt") {
				repeated++
				if len(values) != 2 {
					t.Errorf("repeated If values = %d, want 2", len(values))
				}
				continue
			}
			if len(values) != 1 {
				t.Errorf("PUT %s If values = %d, want 1", request.path, len(values))
				continue
			}
			parsed, err := strictIfListFakeParse(values[0])
			if strictIfListFakeScenario(request.path, "mixed.txt") {
				if err == nil {
					t.Errorf("mixed If header parsed successfully: %q", values[0])
				}
				continue
			}
			if err != nil {
				t.Errorf("PUT %s If header did not parse: %v", request.path, err)
				continue
			}
			if strictIfListFakeScenario(request.path, "false-list-submission.txt") && (len(parsed.productions) != 1 || len(parsed.productions[0].lists) != 2 || len(parsed.submitted) != 2) {
				t.Errorf("false-list submission wire header = %q", values[0])
			}
			if (strictIfListFakeScenario(request.path, "weak.txt") || strictIfListFakeScenario(request.path, "weak-not.txt")) && !strings.Contains(values[0], "W/") {
				t.Errorf("weak comparison probe omitted weak entity-tag: %q", values[0])
			}
		case "MOVE":
			moves++
			if len(values) == 0 {
				continue
			}
			conditionalMOVE++
			if !strings.HasSuffix(request.path, "/move-source.txt") || request.header.Get("Overwrite") != "T" || !strings.HasPrefix(request.header.Get("Destination"), "http") {
				t.Errorf("MOVE wire source/Destination/Overwrite = %s/%q/%q", request.path, request.header.Get("Destination"), request.header.Get("Overwrite"))
			}
			if len(values) != 1 {
				t.Errorf("MOVE If values = %d, want 1", len(values))
				continue
			}
			parsed, err := strictIfListFakeParse(values[0])
			if err != nil || len(parsed.productions) != 2 || len(parsed.productions[0].lists) != 2 || len(parsed.productions[1].lists) != 1 || len(parsed.submitted) != 3 {
				t.Errorf("MOVE If productions = %+v, err %v", parsed.productions, err)
			}
		}
	}
	for label, want := range expected {
		if actual[label] != want {
			t.Errorf("conditional PUT %s = %d, want %d", label, actual[label], want)
		}
	}
	if conditionalPUT != 22 || conditionalMOVE != 1 || locks != 5 || unlocks != 10 || moves != 1 || repeated != 1 || depthInfinity != 1 || depthZero != 4 {
		t.Errorf("wire PUT/MOVE/LOCK/UNLOCK/MOVE/repeated/depthI/depth0 = %d/%d/%d/%d/%d/%d/%d/%d", conditionalPUT, conditionalMOVE, locks, unlocks, moves, repeated, depthInfinity, depthZero)
	}
}

func TestStrictIfListCompliantDefault(t *testing.T) {
	fake := newStrictIfListFake("default")
	result := runStrictIfListCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"completed If-list matrix with 23 probes (12 successful, 11 rejected), 5 lock creations, and 1 MOVE", "entity-tags use weak comparison"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictIfListCheckSnapshot(t, fake, strictIfListFullCounters(), 0)
	strictIfListCheckWire(t, fake)
}

func TestStrictIfListCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault   string
		summary string
	}{
		{fault: "put-200", summary: "19b.20 scope returned HTTP 200"},
		{fault: "strong-comparison", summary: "entity-tags use strong comparison"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictIfListFake(test.fault)
			result := runStrictIfListCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.summary) || !strings.Contains(result.Detail, "23 probes (12 successful, 11 rejected)") {
				t.Errorf("detail omitted variant summary: %s", result.Detail)
			}
			strictIfListCheckSnapshot(t, fake, strictIfListFullCounters(), 0)
		})
	}
}

func TestStrictIfListReducedPass(t *testing.T) {
	for _, fault := range []string{"no-etag", "weak-etag"} {
		t.Run(fault, func(t *testing.T) {
			fake := newStrictIfListFake(fault)
			result := runStrictIfListCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want reduced PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range []string{"requires a strong GET ETag", "completed If-list matrix with 11 probes (6 successful, 5 rejected)"} {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictIfListCheckSnapshot(t, fake, strictIfListReducedCounters(), 0)
		})
	}
}

func TestStrictIfListSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictIfListFakeCounters
	}{
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictIfListCounters(1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictIfListCounters(6, 0, 1, 1, 2, 0, 0, 0, 0, 0, 2)},
		{fault: "options-no-class2", detail: "want Class 1 and Class 2", want: strictIfListCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 4)},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictIfListCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 4)},
		{fault: "lock-refused", detail: "no If-list lock profile could be exercised at scope", want: strictIfListCounters(31, 1, 2, 2, 11, 4, 2, 1, 0, 0, 8)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictIfListFake(test.fault)
			result := runStrictIfListCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictIfListCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictIfListTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictIfListFakeCounters
	}{
		{fault: "scope-rejected", detail: "19b.20 scope returned HTTP 412", want: strictIfListCounters(37, 1, 2, 3, 12, 6, 2, 1, 2, 0, 8)},
		{fault: "exact-accepted", detail: "19b.20 exact returned HTTP 204", want: strictIfListCounters(51, 1, 2, 5, 17, 10, 3, 1, 2, 0, 10)},
		{fault: "stale-token-authorized", detail: "19b.20 stale-submission returned HTTP 204", want: strictIfListCounters(68, 1, 2, 7, 22, 14, 4, 2, 4, 0, 12)},
		{fault: "false-list-token-ignored", detail: "19b.20 false-list-submission returned HTTP 423", want: strictIfListCounters(92, 1, 2, 10, 30, 18, 6, 3, 6, 0, 16)},
		{fault: "no-lock-matched", detail: "19b.20 stale-submission returned HTTP 412", want: strictIfListCounters(68, 1, 2, 7, 22, 14, 4, 2, 4, 0, 12)},
		{fault: "move-source-token-ignored", detail: "19b.20 move-source-destination returned HTTP 423", want: strictIfListCounters(124, 1, 2, 13, 40, 21, 9, 5, 10, 1, 22)},
		{fault: "move-destination-token-ignored", detail: "19b.20 move-source-destination returned HTTP 423", want: strictIfListCounters(124, 1, 2, 13, 40, 21, 9, 5, 10, 1, 22)},
		{fault: "move-old-source-authorized", detail: "19b.20 move-old-source returned HTTP 204", want: strictIfListCounters(131, 1, 2, 14, 43, 24, 9, 5, 10, 1, 22)},
		{fault: "move-source-remains", detail: "19b.20 MOVE source GET returned HTTP 200", want: strictIfListCounters(125, 1, 2, 13, 41, 21, 9, 5, 10, 1, 22)},
		{fault: "move-destination-body-wrong", detail: "body \"wrong-body\"", want: strictIfListCounters(126, 1, 2, 13, 42, 21, 9, 5, 10, 1, 22)},
		{fault: "and-accepted", detail: "19b.20 and returned HTTP 204", want: strictIfListCounters(152, 1, 2, 17, 50, 32, 10, 5, 10, 1, 24)},
		{fault: "or-rejected", detail: "19b.20 or returned HTTP 412", want: strictIfListCounters(166, 1, 2, 19, 55, 36, 11, 5, 10, 1, 26)},
		{fault: "not-accepted", detail: "19b.20 not returned HTTP 204", want: strictIfListCounters(180, 1, 2, 21, 60, 40, 12, 5, 10, 1, 28)},
		{fault: "not-or-rejected", detail: "19b.20 not-or returned HTTP 412", want: strictIfListCounters(194, 1, 2, 23, 65, 44, 13, 5, 10, 1, 30)},
		{fault: "tagged-or-rejected", detail: "19b.20 tagged-or returned HTTP 412", want: strictIfListCounters(215, 1, 2, 26, 73, 48, 15, 5, 10, 1, 34)},
		{fault: "tagged-association-accepted", detail: "19b.20 tagged-association returned HTTP 204", want: strictIfListCounters(236, 1, 2, 29, 81, 52, 17, 5, 10, 1, 38)},
		{fault: "sticky-rejected", detail: "19b.20 sticky returned HTTP 412", want: strictIfListCounters(257, 1, 2, 32, 89, 56, 19, 5, 10, 1, 42)},
		{fault: "strong-rejected", detail: "19b.20 strong returned HTTP 412", want: strictIfListCounters(271, 1, 2, 34, 94, 60, 20, 5, 10, 1, 44)},
		{fault: "weak-inconsistent", detail: "19b.20 weak-not returned HTTP 204", want: strictIfListCounters(299, 1, 2, 38, 104, 68, 22, 5, 10, 1, 48)},
		{fault: "unmapped-etag-accepted", detail: "19b.20 unmapped-etag returned HTTP 204", want: strictIfListCounters(313, 1, 2, 40, 109, 72, 23, 5, 10, 1, 50)},
		{fault: "unmapped-not-etag-rejected", detail: "19b.20 unmapped-not-etag returned HTTP 412", want: strictIfListCounters(327, 1, 2, 42, 114, 76, 24, 5, 10, 1, 52)},
		{fault: "unmapped-token-accepted", detail: "19b.20 unmapped-token returned HTTP 204", want: strictIfListCounters(341, 1, 2, 44, 119, 80, 25, 5, 10, 1, 54)},
		{fault: "unmapped-not-token-rejected", detail: "19b.20 unmapped-not-token returned HTTP 412", want: strictIfListCounters(355, 1, 2, 46, 124, 84, 26, 5, 10, 1, 56)},
		{fault: "mixed-accepted", detail: "19b.20 mixed returned HTTP 204", want: strictIfListCounters(369, 1, 2, 48, 129, 88, 27, 5, 10, 1, 58)},
		{fault: "repeated-accepted", detail: "19b.20 repeated returned HTTP 204", want: strictIfListCounters(383, 1, 2, 50, 134, 92, 28, 5, 10, 1, 60)},
		{fault: "rejected-mutates", detail: "19b.20 and changed rejected state", want: strictIfListCounters(155, 1, 2, 17, 51, 34, 10, 5, 10, 1, 24)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictIfListFake(test.fault)
			result := runStrictIfListCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictIfListCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictIfListCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictIfListFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictIfListCounters(385, 1, 2, 50, 105, 123, 28, 5, 10, 1, 60)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictIfListCounters(444, 1, 2, 50, 135, 152, 28, 5, 10, 1, 60)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictIfListFake(test.fault)
			result := runStrictIfListCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictIfListCheckSnapshot(t, fake, test.want, 29)
		})
	}
}

func TestStrictIfListRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictIfListCaseID {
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
