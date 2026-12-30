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

func runStrictConditionalPrecedenceCase(t *testing.T, fake *strictConditionalPrecedenceFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true, "2": true}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 29,
		FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second,
	})
	registerStrictConditionals(runner)
	results := runner.RunSelected(context.Background(), []string{strictPrecedenceCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPrecedenceWant(total, mkcol, put, get, head, propfind, proppatch, delete, post, options int) strictPrecedenceFakeCounters {
	return strictPrecedenceFakeCounters{
		total: total, mkcol: mkcol, put: put, get: get, head: head, propfind: propfind,
		proppatch: proppatch, delete: delete, post: post, options: options,
	}
}

func strictPrecedenceFullCounters() strictPrecedenceFakeCounters {
	return strictPrecedenceWant(530, 1, 48, 184, 7, 164, 39, 83, 2, 2)
}

func strictPrecedenceCheckSnapshot(t *testing.T, fake *strictConditionalPrecedenceFake, want strictPrecedenceFakeCounters, nodes int) {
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

func TestStrictConditionalPrecedenceCompliant(t *testing.T) {
	t.Parallel()
	fake := newStrictConditionalPrecedenceFake("default")
	result := runStrictConditionalPrecedenceCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "verified 39/39 conditional precedence/date probes; 0 reduced-coverage profiles") {
		t.Errorf("detail omitted full probe summary: %s", result.Detail)
	}
	strictPrecedenceCheckSnapshot(t, fake, strictPrecedenceFullCounters(), 0)
	conditional := 0
	methods := map[string]int{}
	fake.mu.Lock()
	for _, request := range fake.requests {
		if request.conditional {
			conditional++
			methods[request.method]++
		}
	}
	fake.mu.Unlock()
	if conditional != 39 || methods["GET"] != 19 || methods["HEAD"] != 7 || methods["PUT"] != 9 || methods["DELETE"] != 2 || methods["POST"] != 1 || methods["OPTIONS"] != 1 {
		t.Errorf("conditional requests = %d, methods = %v", conditional, methods)
	}
}

func TestStrictConditionalPrecedenceAlternatePass(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"range-ignored", "ims-200", "exceptions-412"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictConditionalPrecedenceFake(fault)
			result := runStrictConditionalPrecedenceCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			strictPrecedenceCheckSnapshot(t, fake, strictPrecedenceFullCounters(), 0)
			switch fault {
			case "range-ignored":
				if strings.Count(result.Detail, "range ignored:") != 3 {
					t.Errorf("range-ignored notes are incomplete: %s", result.Detail)
				}
			case "ims-200":
				if strings.Count(result.Detail, "SHOULD:") != 5 {
					t.Errorf("IMS SHOULD notes are incomplete: %s", result.Detail)
				}
			case "exceptions-412":
				if strings.Count(result.Detail, "did not verify the already-succeeded exception") != 2 {
					t.Errorf("exception reduction notes are incomplete: %s", result.Detail)
				}
			}
		})
	}
}

func TestStrictConditionalPrecedenceReducedCoverage(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault    string
		executed int
		want     strictPrecedenceFakeCounters
	}{
		{fault: "no-etag", executed: 23, want: strictPrecedenceWant(466, 1, 44, 158, 5, 132, 39, 83, 2, 2)},
		{fault: "no-lastmodified", executed: 14, want: strictPrecedenceWant(428, 1, 41, 145, 3, 114, 39, 81, 2, 2)},
		{fault: "no-validators", executed: 7, want: strictPrecedenceWant(400, 1, 40, 134, 1, 100, 39, 81, 2, 2)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictConditionalPrecedenceFake(test.fault)
			result := runStrictConditionalPrecedenceCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			strictPrecedenceCheckSnapshot(t, fake, test.want, 0)
			conditional := 0
			fake.mu.Lock()
			for _, request := range fake.requests {
				if request.conditional {
					conditional++
				}
			}
			fake.mu.Unlock()
			if conditional != test.executed {
				t.Errorf("conditional requests = %d, want %d", conditional, test.executed)
			}
			summary := fmt.Sprintf("verified %d/39 conditional precedence/date probes; %d reduced-coverage profiles", test.executed, 39-test.executed)
			if !strings.Contains(result.Detail, summary) {
				t.Errorf("detail omitted %q: %s", summary, result.Detail)
			}
		})
	}
}

func TestStrictConditionalPrecedenceSkip(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault string
		want  strictPrecedenceFakeCounters
	}{
		{fault: "mkcol-refused", want: strictPrecedenceWant(1, 1, 0, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "put-refused", want: strictPrecedenceWant(6, 1, 1, 2, 0, 0, 0, 2, 0, 0)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictConditionalPrecedenceFake(test.fault)
			result := runStrictConditionalPrecedenceCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			strictPrecedenceCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictConditionalPrecedenceFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "ims-false-equal-get", detail: "returned HTTP 412, want 304 or SHOULD-level 200"},
		{fault: "ims-false-equal-head", detail: "returned HTTP 412, want 304 or SHOULD-level 200"},
		{fault: "ims-invalid-get", detail: "returned HTTP 304, want [200]"},
		{fault: "ims-invalid-head", detail: "returned HTTP 304, want [200]"},
		{fault: "ims-ignored-put", detail: "returned HTTP 412, want [200 204]"},
		{fault: "ims-ignored-delete", detail: "returned HTTP 412, want [200 204]"},
		{fault: "ius-false-get", detail: "returned HTTP 200, want [412]"},
		{fault: "ius-false-head", detail: "returned HTTP 200, want [412]"},
		{fault: "ius-false-put", detail: "returned HTTP 204, want [412]"},
		{fault: "ius-false-delete", detail: "returned HTTP 204, want [412]"},
		{fault: "ius-true-exact-put", detail: "returned HTTP 412, want [200 204]"},
		{fault: "ius-invalid-put", detail: "returned HTTP 412, want [200 204]"},
		{fault: "if-range-strong", detail: "returned HTTP 304, want 206 or range-ignored 200"},
		{fault: "if-range-weak", detail: "returned HTTP 206, want [200]"},
		{fault: "if-range-stale", detail: "returned HTTP 206, want [200]"},
		{fault: "if-range-without-range", detail: "returned HTTP 206, want [200]"},
		{fault: "if-range-head", detail: "returned HTTP 206, want [200]"},
		{fault: "if-range-date-match", detail: "returned HTTP 304, want 206 or range-ignored 200"},
		{fault: "if-range-date-stale", detail: "returned HTTP 206, want [200]"},
		{fault: "precedence-match-true-skips-ius", detail: "returned HTTP 412, want [200 204]"},
		{fault: "precedence-match-false-stops", detail: "returned HTTP 204, want [412]"},
		{fault: "precedence-ius-false-stops-get", detail: "returned HTTP 200, want [412]"},
		{fault: "precedence-ius-true-inm-false", detail: "returned HTTP 200, want [304]"},
		{fault: "precedence-inm-false-get", detail: "returned HTTP 200, want [304]"},
		{fault: "precedence-inm-false-head", detail: "returned HTTP 200, want [304]"},
		{fault: "precedence-inm-false-put", detail: "returned HTTP 204, want [412]"},
		{fault: "precedence-inm-true-skips-ims-if-range", detail: "returned HTTP 304, want [200]"},
		{fault: "precedence-inm-false-stops-if-range", detail: "returned HTTP 206, want [304]"},
		{fault: "precedence-ims-false-stops-if-range", detail: "returned HTTP 206, want 304 or SHOULD-level 200"},
		{fault: "precedence-ims-true-if-range", detail: "returned HTTP 304, want 206 or range-ignored 200"},
		{fault: "precedence-match-exception", detail: "non-duplicate exception emitted ETag"},
		{fault: "precedence-ius-exception", detail: "non-duplicate exception emitted Last-Modified"},
		{fault: "normal-missing-get", detail: "returned HTTP 412, want [404]"},
		{fault: "normal-unsupported-post", detail: "returned HTTP 412, want [405]"},
		{fault: "normal-options", detail: "returned HTTP 412, want [200]"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictConditionalPrecedenceFake(test.fault)
			result := runStrictConditionalPrecedenceCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPrecedenceCheckSnapshot(t, fake, strictPrecedenceFullCounters(), 0)
		})
	}
}

func TestStrictConditionalPrecedenceCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPrecedenceFakeCounters
		nodes  int
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictPrecedenceWant(529, 1, 48, 144, 7, 203, 39, 83, 2, 2), nodes: 39},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrecedenceWant(608, 1, 48, 184, 7, 242, 39, 83, 2, 2), nodes: 39},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictConditionalPrecedenceFake(test.fault)
			result := runStrictConditionalPrecedenceCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPrecedenceCheckSnapshot(t, fake, test.want, test.nodes)
		})
	}
}

func TestStrictConditionalPrecedenceProbeProfile(t *testing.T) {
	t.Parallel()
	probes := strictPrecedenceProbeList()
	if len(probes) != 39 {
		t.Fatalf("got %d probes, want 39", len(probes))
	}
	seen := map[string]bool{}
	methods := map[string]int{}
	setups := map[string]int{}
	for _, probe := range probes {
		if seen[probe.name] {
			t.Errorf("duplicate probe %q", probe.name)
		}
		seen[probe.name] = true
		methods[probe.method]++
		setups[probe.setup]++
	}
	if methods["GET"] != 19 || methods["HEAD"] != 7 || methods["PUT"] != 9 || methods["DELETE"] != 2 || methods["POST"] != 1 || methods["OPTIONS"] != 1 {
		t.Errorf("method counts = %v", methods)
	}
	if setups["missing"] != 1 || setups["exception"] != 2 {
		t.Errorf("setup counts = %v", setups)
	}
}

func TestStrictConditionalPrecedenceComparisons(t *testing.T) {
	t.Parallel()
	if strictPrecedenceFakeStrongEqual(`W/"1"`, `"1"`) {
		t.Errorf("weak and strong tags matched strong comparison")
	}
	if !strictPrecedenceFakeStrongEqual(`"1"`, `"1"`) {
		t.Errorf("identical strong tags did not match")
	}
	if !strictPrecedenceFakeWeakEqual(`W/"1"`, `"1"`) {
		t.Errorf("weak comparison ignored opaque-tag equality")
	}
	if strictPrecedenceFakeWeakEqual(`"1"`, `"2"`) {
		t.Errorf("different opaque tags matched weak comparison")
	}
}

func TestStrictConditionalPrecedenceRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerStrictConditionals(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictPrecedenceCaseID {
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
