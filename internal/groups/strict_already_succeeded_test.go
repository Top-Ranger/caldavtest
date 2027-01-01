package groups

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictAlreadySucceededCase(t *testing.T, fake *strictAlreadySucceededFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true, "2": true}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 19,
		FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second,
	})
	registerStrictConditionals(runner)
	results := runner.RunSelected(context.Background(), []string{strictAlreadySucceededCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictAlreadyWant(total, mkcol, put, get, propfind, proppatch, delete int) strictAlreadyFakeCounters {
	return strictAlreadyFakeCounters{
		total: total, mkcol: mkcol, put: put, get: get,
		propfind: propfind, proppatch: proppatch, delete: delete,
	}
}

func strictAlreadyFullCounters() strictAlreadyFakeCounters {
	return strictAlreadyWant(119, 1, 17, 38, 36, 7, 20)
}

func strictAlreadyCheckSnapshot(t *testing.T, fake *strictAlreadySucceededFake, want strictAlreadyFakeCounters, nodes int) strictAlreadyFakeSnapshot {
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
	return snapshot
}

func TestStrictAlreadySucceededCompliant(t *testing.T) {
	fake := newStrictAlreadySucceededFake("default")
	result := runStrictAlreadySucceededCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "verified 8/8 already-succeeded and true-control probes; 0 reduced-coverage profiles") {
		t.Errorf("detail omitted full probe summary: %s", result.Detail)
	}
	snapshot := strictAlreadyCheckSnapshot(t, fake, strictAlreadyFullCounters(), 0)
	if snapshot.duplicateValidatorResponses != 0 || snapshot.nonduplicateValidatorResponses != 0 {
		t.Errorf("default validator emissions = %d/%d, want 0/0", snapshot.duplicateValidatorResponses, snapshot.nonduplicateValidatorResponses)
	}
	conditional := 0
	familyCounts := map[string]int{}
	fake.mu.Lock()
	for _, request := range fake.requests {
		if request.family == "" {
			continue
		}
		conditional++
		familyCounts[request.family]++
	}
	fake.mu.Unlock()
	if conditional != 8 || familyCounts["If-Match"] != 4 || familyCounts["If-Unmodified-Since"] != 4 {
		t.Errorf("conditional requests = %d, families = %v; want 8 with four per family", conditional, familyCounts)
	}
}

func TestStrictAlreadySucceededAlternatePass(t *testing.T) {
	for _, fault := range []string{"precondition-412", "duplicate-validators"} {
		t.Run(fault, func(t *testing.T) {
			fake := newStrictAlreadySucceededFake(fault)
			result := runStrictAlreadySucceededCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			snapshot := strictAlreadyCheckSnapshot(t, fake, strictAlreadyFullCounters(), 0)
			if fault == "precondition-412" && strings.Count(result.Detail, "returned HTTP 412") != 6 {
				t.Errorf("412 profile did not exercise all six false preconditions: %s", result.Detail)
			}
			if fault == "duplicate-validators" && snapshot.duplicateValidatorResponses != 2 {
				t.Errorf("duplicate validator responses = %d, want two", snapshot.duplicateValidatorResponses)
			}
		})
	}
}

func TestStrictAlreadySucceededReducedCoverage(t *testing.T) {
	for _, test := range []struct {
		fault    string
		executed int
		want     strictAlreadyFakeCounters
	}{
		{fault: "no-etag", executed: 5, want: strictAlreadyWant(107, 1, 14, 35, 30, 7, 20)},
		{fault: "no-lastmodified", executed: 4, want: strictAlreadyWant(103, 1, 13, 34, 28, 7, 20)},
		{fault: "no-validators", executed: 1, want: strictAlreadyWant(91, 1, 10, 31, 22, 7, 20)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictAlreadySucceededFake(test.fault)
			result := runStrictAlreadySucceededCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			summary := fmt.Sprintf("verified %d/8 already-succeeded and true-control probes; %d reduced-coverage profiles", test.executed, 8-test.executed)
			if !strings.Contains(result.Detail, summary) {
				t.Errorf("detail omitted %q: %s", summary, result.Detail)
			}
			strictAlreadyCheckSnapshot(t, fake, test.want, 0)
			conditional := 0
			fake.mu.Lock()
			for _, request := range fake.requests {
				if request.family != "" {
					conditional++
				}
			}
			fake.mu.Unlock()
			if conditional != test.executed {
				t.Errorf("conditional requests = %d, want %d", conditional, test.executed)
			}
		})
	}
}

func TestStrictAlreadySucceededSkip(t *testing.T) {
	for _, test := range []struct {
		fault string
		want  strictAlreadyFakeCounters
	}{
		{fault: "mkcol-refused", want: strictAlreadyWant(1, 1, 0, 0, 0, 0, 0)},
		{fault: "put-refused", want: strictAlreadyWant(6, 1, 1, 2, 0, 0, 2)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictAlreadySucceededFake(test.fault)
			result := runStrictAlreadySucceededCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			strictAlreadyCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictAlreadySucceededRefusedMarkerSkipsBaselineComparison(t *testing.T) {
	fake := newStrictAlreadySucceededFake("marker-refused")
	result := runStrictAlreadySucceededCase(t, fake)
	if result.Status != harness.StatusSkip {
		t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
	}
	if strings.Contains(result.Detail, "original baseline changed") {
		t.Fatalf("detail contains a baseline comparison without a captured baseline: %s", result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.nodes != 0 {
		t.Errorf("residual nodes = %d, want 0", snapshot.nodes)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
	deleted := false
	fake.mu.Lock()
	for _, request := range fake.requests {
		if request.method == "DELETE" && strings.HasSuffix(request.path, "/sentinel.txt") {
			deleted = true
		}
	}
	fake.mu.Unlock()
	if !deleted {
		t.Errorf("sentinel DELETE was not attempted")
	}
}

func TestStrictAlreadySucceededFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "generic2xx-if-match", detail: "absent requested final state returned HTTP 204"},
		{fault: "generic2xx-ius", detail: "absent requested final state returned HTTP 204"},
		{fault: "nonduplicate-etag-if-match", detail: "non-duplicate already-succeeded response emitted validator ETag"},
		{fault: "nonduplicate-etag-ius", detail: "non-duplicate already-succeeded response emitted validator ETag"},
		{fault: "nonduplicate-lastmodified-if-match", detail: "non-duplicate already-succeeded response emitted validator Last-Modified"},
		{fault: "nonduplicate-lastmodified-ius", detail: "non-duplicate already-succeeded response emitted validator Last-Modified"},
		{fault: "duplicate-stale-etag-if-match", detail: "immediate duplicate emitted ETag"},
		{fault: "duplicate-stale-etag-ius", detail: "immediate duplicate emitted ETag"},
		{fault: "duplicate-stale-lastmodified-if-match", detail: "immediate duplicate emitted Last-Modified"},
		{fault: "duplicate-stale-lastmodified-ius", detail: "immediate duplicate emitted Last-Modified"},
		{fault: "exception-mutates-if-match", detail: "changed state after false precondition: properties"},
		{fault: "exception-mutates-ius", detail: "changed state after false precondition: properties"},
		{fault: "true-control-refused-if-match", detail: "true control: status 412"},
		{fault: "true-control-refused-ius", detail: "true control: status 412"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictAlreadySucceededFake(test.fault)
			result := runStrictAlreadySucceededCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			snapshot := strictAlreadyCheckSnapshot(t, fake, strictAlreadyFullCounters(), 0)
			wantDuplicate, wantNonduplicate := 0, 0
			if strings.HasPrefix(test.fault, "duplicate-stale-") {
				wantDuplicate = 1
			}
			if strings.HasPrefix(test.fault, "nonduplicate-") {
				wantNonduplicate = 1
			}
			if snapshot.duplicateValidatorResponses != wantDuplicate || snapshot.nonduplicateValidatorResponses != wantNonduplicate {
				t.Errorf("duplicate/non-duplicate emissions = %d/%d, want %d/%d", snapshot.duplicateValidatorResponses, snapshot.nonduplicateValidatorResponses, wantDuplicate, wantNonduplicate)
			}
		})
	}
}

func TestStrictAlreadySucceededCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictAlreadyFakeCounters
		nodes  int
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictAlreadyWant(119, 1, 17, 28, 46, 7, 20), nodes: 10},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictAlreadyWant(139, 1, 17, 38, 56, 7, 20), nodes: 10},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictAlreadySucceededFake(test.fault)
			result := runStrictAlreadySucceededCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictAlreadyCheckSnapshot(t, fake, test.want, test.nodes)
		})
	}
}

func TestStrictAlreadySucceededProbeProfile(t *testing.T) {
	probes := strictAlreadyProbeList()
	if len(probes) != 8 {
		t.Fatalf("got %d probes, want 8", len(probes))
	}
	seen := map[string]bool{}
	families := map[string]int{}
	for _, probe := range probes {
		if seen[probe.name] {
			t.Errorf("duplicate probe %q", probe.name)
		}
		seen[probe.name] = true
		families[probe.family]++
	}
	if families["If-Match"] != 4 || families["If-Unmodified-Since"] != 4 {
		t.Errorf("family counts = %v", families)
	}
	for _, family := range []string{"If-Match", "If-Unmodified-Since"} {
		for _, scenario := range []string{"different", "nonduplicate", "duplicate", "true-control"} {
			found := false
			for _, probe := range probes {
				if probe.family == family && probe.scenario == scenario {
					found = true
				}
			}
			if !found {
				t.Errorf("missing %s %s", family, scenario)
			}
		}
	}
}

func TestStrictAlreadySucceededStrongComparison(t *testing.T) {
	for _, test := range []struct {
		left  string
		right string
		want  bool
	}{
		{left: `W/"1"`, right: `W/"1"`, want: false},
		{left: `W/"1"`, right: `"1"`, want: false},
		{left: `"1"`, right: `"1"`, want: true},
		{left: `"1"`, right: `"2"`, want: false},
	} {
		if got := strictAlreadyStrongETagEqual(test.left, test.right); got != test.want {
			t.Errorf("strong comparison %q/%q = %v, want %v", test.left, test.right, got, test.want)
		}
	}
	current := `"caldavtest-stale-a-19b-7"`
	for _, candidate := range strings.Split(strictAlreadyStaleList(current), ",") {
		if strictAlreadyStrongETagEqual(candidate, current) {
			t.Errorf("stale candidate %q matches current %q", candidate, current)
		}
	}
}

func TestStrictAlreadySucceededRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerStrictConditionals(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictAlreadySucceededCaseID {
				continue
			}
			found++
			if testCase.Group != "strict-conditionals" || testCase.Kind != harness.Negative || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}
