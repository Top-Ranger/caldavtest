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

func runStrictDescendantCopyMoveCase(t *testing.T, fake *strictDescendantFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictDescendantCopyMoveCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictDescendantCounters(total, options, mkcol, put, get, propfind, proppatch, lock, unlock, copy, move, delete int) strictDescendantFakeCounters {
	return strictDescendantFakeCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, lock: lock, unlock: unlock, copy: copy, move: move, delete: delete}
}

func strictDescendantFullCounters() strictDescendantFakeCounters {
	return strictDescendantCounters(640, 1, 22, 27, 222, 205, 9, 3, 6, 1, 2, 142)
}

func strictDescendantCheckSnapshot(t *testing.T, fake *strictDescendantFake, want strictDescendantFakeCounters, nodes, locks int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes || snapshot.locks != locks {
		t.Errorf("residual nodes/locks = %d/%d, want %d/%d", snapshot.nodes, snapshot.locks, nodes, locks)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func strictDescendantCheckWire(t *testing.T, fake *strictDescendantFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var operations []string
	locks, unlocks := 0, 0
	for _, request := range fake.requests {
		switch request.method {
		case "LOCK":
			locks++
			if request.header.Get("Depth") != "infinity" {
				t.Errorf("LOCK %s Depth = %q", request.path, request.header.Get("Depth"))
			}
		case "UNLOCK":
			unlocks++
			if strictClass2HeaderToken(request.header.Get("Lock-Token")) == "" {
				t.Errorf("UNLOCK %s omitted Lock-Token", request.path)
			}
		case "COPY", "MOVE":
			label := strictDescendantFakeScenario(request.path)
			operations = append(operations, request.method+":"+label)
			if request.header.Get("Depth") != "infinity" || !strings.HasPrefix(request.header.Get("Destination"), "http") {
				t.Errorf("%s %s Depth/Destination = %q/%q", request.method, request.path, request.header.Get("Depth"), request.header.Get("Destination"))
			}
			wantOverwrite := "T"
			if label == "move-source-lock" {
				wantOverwrite = "F"
			}
			if request.header.Get("Overwrite") != wantOverwrite {
				t.Errorf("%s %s Overwrite = %q, want %q", request.method, request.path, request.header.Get("Overwrite"), wantOverwrite)
			}
			if request.header.Get("If") != "" {
				t.Errorf("%s %s unexpectedly submitted the lock token", request.method, request.path)
			}
		}
	}
	want := []string{"COPY:copy-destination-lock", "MOVE:move-source-lock", "MOVE:move-destination-lock"}
	if strings.Join(operations, ",") != strings.Join(want, ",") {
		t.Errorf("operations = %v, want %v", operations, want)
	}
	if locks != 3 || unlocks != 6 {
		t.Errorf("LOCK/UNLOCK = %d/%d, want 3/6", locks, unlocks)
	}
}

func TestStrictDescendantCopyMoveCompliantDefault(t *testing.T) {
	fake := newStrictDescendantFake("default")
	result := runStrictDescendantCopyMoveCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "completed locked-descendant COPY/MOVE matrix with 3 scenarios and 3 locks") {
		t.Errorf("detail omitted completion summary: %s", result.Detail)
	}
	strictDescendantCheckSnapshot(t, fake, strictDescendantFullCounters(), 0, 0)
	strictDescendantCheckWire(t, fake)
}

func TestStrictDescendantCopyMoveCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault   string
		summary string
	}{
		{fault: "independent-rollback", summary: "completed locked-descendant COPY/MOVE matrix"},
		{fault: "response-source-href", summary: "completed locked-descendant COPY/MOVE matrix"},
		{fault: "response-no-precondition", summary: "omitted lock-token-submitted"},
		{fault: "response-success-entries", summary: "SHOULD NOT:"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDescendantFake(test.fault)
			result := runStrictDescendantCopyMoveCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.summary) {
				t.Errorf("detail omitted %q: %s", test.summary, result.Detail)
			}
			if test.fault == "response-no-precondition" && strings.Count(result.Detail, "omitted lock-token-submitted") != 3 {
				t.Errorf("precondition omission was not recorded for all scenarios: %s", result.Detail)
			}
			if test.fault == "response-success-entries" && !strings.Contains(result.Detail, "included success status 201") || test.fault == "response-success-entries" && !strings.Contains(result.Detail, "included 424") {
				t.Errorf("success/424 deviations were not recorded: %s", result.Detail)
			}
			strictDescendantCheckSnapshot(t, fake, strictDescendantFullCounters(), 0, 0)
		})
	}
}

func TestStrictDescendantCopyMoveSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictDescendantFakeCounters
	}{
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictDescendantCounters(1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictDescendantCounters(6, 0, 1, 1, 2, 0, 0, 0, 0, 0, 0, 2)},
		{fault: "options-no-class2", detail: "want Class 1 and Class 2", want: strictDescendantCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 0, 4)},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictDescendantCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 0, 4)},
		{fault: "lock-refused", detail: "no locked-descendant scenario could be exercised", want: strictDescendantCounters(158, 1, 9, 11, 55, 37, 4, 1, 0, 0, 0, 40)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDescendantFake(test.fault)
			result := runStrictDescendantCopyMoveCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictDescendantCheckSnapshot(t, fake, test.want, 0, 0)
		})
	}
}

func TestStrictDescendantCopyMoveTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictDescendantFakeCounters
	}{
		{fault: "status-423", detail: "copy-destination-lock returned HTTP 423", want: strictDescendantCounters(181, 1, 9, 11, 65, 37, 4, 1, 2, 1, 0, 50)},
		{fault: "malformed-response", detail: "malformed multistatus XML", want: strictDescendantCounters(181, 1, 9, 11, 65, 37, 4, 1, 2, 1, 0, 50)},
		{fault: "missing-error", detail: "returned 0 error responses", want: strictDescendantCounters(181, 1, 9, 11, 65, 37, 4, 1, 2, 1, 0, 50)},
		{fault: "wrong-href", detail: "want failed subtree href with 423", want: strictDescendantCounters(181, 1, 9, 11, 65, 37, 4, 1, 2, 1, 0, 50)},
		{fault: "descendant-error", detail: "want failed subtree href with 423", want: strictDescendantCounters(181, 1, 9, 11, 65, 37, 4, 1, 2, 1, 0, 50)},
		{fault: "failed-subtree-copied", detail: "failed subtree changed", want: strictDescendantCounters(227, 1, 9, 11, 78, 70, 4, 1, 2, 1, 0, 50)},
		{fault: "failed-subtree-moved", detail: "failed subtree changed", want: strictDescendantCounters(429, 1, 14, 17, 150, 137, 6, 2, 4, 1, 1, 96)},
		{fault: "independent-partial", detail: "independent namespace", want: strictDescendantCounters(227, 1, 9, 11, 78, 70, 4, 1, 2, 1, 0, 50)},
		{fault: "move-duplicates-independent", detail: "independent collection was duplicated or lost", want: strictDescendantCounters(429, 1, 14, 17, 150, 137, 6, 2, 4, 1, 1, 96)},
		{fault: "lock-dropped", detail: "original lock token was dropped", want: strictDescendantCounters(228, 1, 9, 11, 78, 71, 4, 1, 2, 1, 0, 50)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDescendantFake(test.fault)
			result := runStrictDescendantCopyMoveCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictDescendantCheckSnapshot(t, fake, test.want, 0, 0)
		})
	}
}

func TestStrictDescendantCopyMoveCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictDescendantFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictDescendantCounters(624, 1, 22, 27, 151, 260, 9, 3, 6, 1, 2, 142)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictDescendantCounters(750, 1, 22, 27, 222, 315, 9, 3, 6, 1, 2, 142)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictDescendantFake(test.fault)
			result := runStrictDescendantCopyMoveCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictDescendantCheckSnapshot(t, fake, test.want, 55, 0)
		})
	}
}

func TestStrictDescendantCopyMoveRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictDescendantCopyMoveCaseID {
				continue
			}
			found++
			if testCase.Group != "webdav-core" || testCase.Kind != harness.Negative || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}
