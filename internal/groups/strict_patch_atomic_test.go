package groups

import (
	"context"
	"encoding/json"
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

func runStrictPatchAtomicCase(t *testing.T, fake *strictPatchAtomicFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true, "2": true}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 31,
		FixturePrefixes: []string{"/dav/"}, Timeout: 20 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictPatchAtomicCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPatchAtomicFullCounters() strictPatchAtomicCounters {
	return strictPatchAtomicCounters{total: 95, options: 2, mkcol: 1, put: 11, get: 60, propfind: 4, patch: 8, proppatch: 1, delete: 8}
}

func strictPatchAtomicReducedCounters() strictPatchAtomicCounters {
	return strictPatchAtomicCounters{total: 63, options: 2, mkcol: 1, put: 7, get: 36, propfind: 4, patch: 4, proppatch: 1, delete: 8}
}

func strictPatchAtomicNoFormatsCounters() strictPatchAtomicCounters {
	return strictPatchAtomicCounters{total: 31, options: 2, mkcol: 1, put: 3, get: 12, propfind: 4, proppatch: 1, delete: 8}
}

func strictPatchAtomicCleanupRefusedCounters() strictPatchAtomicCounters {
	counters := strictPatchAtomicFullCounters()
	counters.get = 56
	counters.propfind = 8
	return counters
}

func strictPatchAtomicHiddenResidualCounters() strictPatchAtomicCounters {
	counters := strictPatchAtomicFullCounters()
	counters.total = 103
	counters.propfind = 12
	return counters
}

func strictPatchAtomicCheckSnapshot(t *testing.T, fake *strictPatchAtomicFake, want strictPatchAtomicCounters, nodes int) {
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

func strictPatchAtomicCheckWire(t *testing.T, fake *strictPatchAtomicFake, reduced bool) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{}
	patches, observers, primaryObservers, secondaryObservers := 0, 0, 0, 0
	for _, request := range fake.requests {
		if request.observer {
			observers++
			if strings.HasSuffix(request.path, "/primary.json") {
				primaryObservers++
			}
			if strings.HasSuffix(request.path, "/secondary.json") {
				secondaryObservers++
			}
		}
		if request.method != "PATCH" {
			continue
		}
		patches++
		counts[request.contentType]++
		if request.ifMatch == "" {
			t.Errorf("atomic PATCH omitted strong If-Match")
		}
	}
	if reduced {
		if patches != 4 || observers != 16 || primaryObservers != 0 || secondaryObservers != 16 || counts["application/json-patch+json"] != 2 || counts["application/merge-patch+json; charset=utf-8"] != 2 {
			t.Errorf("reduced wire counts patches/observers/primary/secondary = %d/%d/%d/%d, types %v", patches, observers, primaryObservers, secondaryObservers, counts)
		}
		return
	}
	if patches != 8 || observers != 32 || primaryObservers != 16 || secondaryObservers != 16 || counts["application/merge-patch+json"] != 2 || counts["application/json-patch+json"] != 4 || counts["application/merge-patch+json; charset=utf-8"] != 2 {
		t.Errorf("default wire counts patches/observers/primary/secondary = %d/%d/%d/%d, types %v", patches, observers, primaryObservers, secondaryObservers, counts)
	}
}

func TestStrictPatchAtomicCompliant(t *testing.T) {
	for _, test := range []struct {
		fault     string
		want      strictPatchAtomicCounters
		summaries []string
		reduced   bool
	}{
		{fault: "default", want: strictPatchAtomicFullCounters(), summaries: []string{"validated 8/8 atomic multi-change PATCH probes", "observer states baseline=0 expected=4", "observer states baseline=4 expected=0", "no atomic propstat shape or multi-resource semantics are inferred", "no multi-resource atomicity claim is made", "endpoint states alone do not confirm in-flight coverage"}},
		{fault: "observe-before", want: strictPatchAtomicFullCounters(), summaries: []string{"validated 8/8", "observer states baseline=4 expected=0", "in-flight timing is unconfirmed"}},
		{fault: "alternate-status", want: strictPatchAtomicFullCounters(), summaries: []string{"returned HTTP 422", "returned HTTP 409", "SHOULD: malformed merge PATCH", "validated 8/8"}},
		{fault: "control-200", want: strictPatchAtomicFullCounters(), summaries: []string{"returned HTTP 200", "validated 8/8"}},
		{fault: "missing-accept-primary", want: strictPatchAtomicReducedCounters(), summaries: []string{"SHOULD: PATCH-capable resource", "omitted Accept-Patch", "validated 4/4"}, reduced: true},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchAtomicFake(test.fault)
			result := runStrictPatchAtomicCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictPatchAtomicCheckSnapshot(t, fake, test.want, 0)
			if test.fault == "default" || test.reduced {
				strictPatchAtomicCheckWire(t, fake, test.reduced)
			}
		})
	}
}

func TestStrictPatchAtomicSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPatchAtomicCounters
	}{
		{fault: "unknown-only", detail: "no pinned patch document specification", want: strictPatchAtomicNoFormatsCounters()},
		{fault: "patch-unadvertised", detail: "did not advertise PATCH or a patch document format", want: strictPatchAtomicNoFormatsCounters()},
		{fault: "baseline-invalid", detail: "baseline GET returned HTTP 200 with body \"not-json\"", want: strictPatchAtomicNoFormatsCounters()},
		{fault: "mkcol-refused", detail: "fixture unsupported by server", want: strictPatchAtomicCounters{total: 1, mkcol: 1}},
		{fault: "put-refused", detail: "fixture unsupported by server", want: strictPatchAtomicCounters{total: 6, mkcol: 1, put: 1, get: 2, delete: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchAtomicFake(test.fault)
			result := runStrictPatchAtomicCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPatchAtomicCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictPatchAtomicFailures(t *testing.T) {
	for _, test := range []struct {
		fault      string
		detail     string
		assertions int
	}{
		{fault: "json-control-unchanged", detail: "application/json-patch+json did not produce the complete expected representation", assertions: 2},
		{fault: "merge-control-unchanged", detail: "application/merge-patch+json did not produce the complete expected representation", assertions: 2},
		{fault: "json-rollback", detail: "application/json-patch+json left a partial representation", assertions: 2},
		{fault: "merge-rollback", detail: "application/merge-patch+json left a partial representation", assertions: 2},
		{fault: "json-accepted", detail: "application/json-patch+json returned successful HTTP 204", assertions: 2},
		{fault: "merge-accepted", detail: "application/merge-patch+json returned successful HTTP 204", assertions: 2},
		{fault: "json-partial-visible", detail: "application/json-patch+json exposed a partial or unexpected representation", assertions: 8},
		{fault: "merge-partial-visible", detail: "application/merge-patch+json exposed a partial or unexpected representation", assertions: 8},
		{fault: "partial-visible-success", detail: "exposed a partial or unexpected representation", assertions: 16},
		{fault: "control-refused", detail: "valid multi-change control", assertions: 4},
		{fault: "control-partial-final", detail: "did not produce the complete expected representation", assertions: 4},
		{fault: "malformed-accept-patch", detail: "unterminated quoted Accept-Patch parameter", assertions: 2},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchAtomicFake(test.fault)
			result := runStrictPatchAtomicCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			prefix := fmt.Sprintf("%d assertion(s) failed:", test.assertions)
			if !strings.HasPrefix(result.Detail, prefix) {
				t.Errorf("detail does not start with %q: %s", prefix, result.Detail)
			}
			strictPatchAtomicCheckSnapshot(t, fake, strictPatchAtomicFullCounters(), 0)
		})
	}
}

func TestStrictPatchAtomicCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPatchAtomicCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictPatchAtomicCleanupRefusedCounters()},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPatchAtomicHiddenResidualCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchAtomicFake(test.fault)
			result := runStrictPatchAtomicCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPatchAtomicCheckSnapshot(t, fake, test.want, 4)
		})
	}
}

func TestStrictPatchAtomicDocumentReferences(t *testing.T) {
	control, failure, pinned := strictPatchAtomicDocuments(patchMediaType{kind: "application/json-patch+json"})
	if !pinned {
		t.Fatal("JSON Patch was not recognized")
	}
	var controlOperations, failureOperations []map[string]any
	if json.Unmarshal(control, &controlOperations) != nil || len(controlOperations) != 3 {
		t.Errorf("invalid JSON control document: %s", control)
	}
	if json.Unmarshal(failure, &failureOperations) != nil || len(failureOperations) != 3 || failureOperations[2]["op"] != "test" {
		t.Errorf("invalid JSON failure document: %s", failure)
	}
	control, failure, pinned = strictPatchAtomicDocuments(patchMediaType{kind: "application/merge-patch+json"})
	if !pinned || !json.Valid(control) || json.Valid(failure) {
		t.Errorf("merge documents pinned/valid/failure = %t/%t/%t", pinned, json.Valid(control), json.Valid(failure))
	}
	if _, _, pinned := strictPatchAtomicDocuments(patchMediaType{kind: "application/x-unknown"}); pinned {
		t.Errorf("unknown format was treated as pinned")
	}
}

func TestStrictPatchAtomicRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictPatchAtomicCaseID {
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
