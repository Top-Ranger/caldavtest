package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictInvalidCase(t *testing.T, fake *strictInvalidFake, id string, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = &discovery.Features{DAVTokens: map[string]bool{"ordered-collections": true}, HasOrdered: true, PlainHome: "/dav/"}
	}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 29, FixturePrefixes: []string{"/dav/"}})
	registerStrictOrderingInvalid(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictInvalidExpectClean(t *testing.T, fake *strictInvalidFake) strictInvalidFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 || snapshot.locks != 0 || snapshot.dead != 0 {
		t.Errorf("residual state: collections=%d objects=%d rootMembers=%d locks=%d dead=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers, snapshot.locks, snapshot.dead)
	}
	return snapshot
}

func strictInvalidExpectNextRequest(t *testing.T, snapshot strictInvalidFakeSnapshot, offset int, method string) {
	t.Helper()
	if len(snapshot.requests) <= offset {
		t.Fatalf("got %d requests, want request at offset %d", len(snapshot.requests), offset)
	}
	if !strings.HasPrefix(snapshot.requests[offset], method+" ") {
		t.Errorf("request at offset %d = %q, want %s", offset, snapshot.requests[offset], method)
	}
}

func TestStrictOrderingInvalidPosition(t *testing.T) {
	fake := newStrictInvalidFake("")
	result := runStrictInvalidCase(t, fake, "19g.6-invalid-position-headers", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 168, "DELETE")
}

func TestStrictOrderingInvalidPositionFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "accepted invalid position", fault: "position-accept", status: harness.StatusFail, detail: "invalid Position"},
		{name: "missing precondition", fault: "position-missing-precondition", status: harness.StatusFail, detail: "omitted DAV:collection-must-be-ordered"},
		{name: "partial change", fault: "position-partial-change", status: harness.StatusFail, detail: "resource changed"},
		{name: "method inapplicable", fault: "position-method-refused", status: harness.StatusSkip, detail: "no applicable compliant rejection"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictInvalidFake(test.fault)
			result := runStrictInvalidCase(t, fake, "19g.6-invalid-position-headers", nil)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictInvalidExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingInvalidOrderpatch(t *testing.T) {
	fake := newStrictInvalidFake("")
	result := runStrictInvalidCase(t, fake, "19g.6-invalid-orderpatch-positions", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 44, "DELETE")
}

func TestStrictOrderingInvalidOrderpatchFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "accepted invalid patch", fault: "orderpatch-accept", status: harness.StatusFail, detail: "want 207"},
		{name: "partial patch", fault: "orderpatch-partial", status: harness.StatusFail, detail: "member rollback"},
		{name: "missing precondition", fault: "orderpatch-missing-precondition", status: harness.StatusFail, detail: "omitted DAV:segment-must-identify-member"},
		{name: "wrong status", fault: "orderpatch-wrong-status", status: harness.StatusFail, detail: "want 207"},
		{name: "method inapplicable", fault: "orderpatch-method-refused", status: harness.StatusSkip, detail: "no applicable compliant rejection"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictInvalidFake(test.fault)
			result := runStrictInvalidCase(t, fake, "19g.6-invalid-orderpatch-positions", nil)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictInvalidExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingInvalidOrderpatchControlRefused(t *testing.T) {
	fake := newStrictInvalidFake("orderpatch-control-refused")
	result := runStrictInvalidCase(t, fake, "19g.6-invalid-orderpatch-positions", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "valid ORDERPATCH control returned HTTP 403") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictInvalidExpectClean(t, fake)
}

func TestStrictOrderingInvalidMKCOL(t *testing.T) {
	fake := newStrictInvalidFake("")
	result := runStrictInvalidCase(t, fake, "19g.6-mkcol-invalid-ordering-type", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 9, "DELETE")
}

func TestStrictOrderingInvalidMKCOLFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "accepted invalid type", fault: "mkcol-accept", status: harness.StatusFail, detail: "non-absolute Ordering-Type"},
		{name: "control refused", fault: "mkcol-control-refused", status: harness.StatusSkip, detail: "no applicable compliant rejection"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictInvalidFake(test.fault)
			result := runStrictInvalidCase(t, fake, "19g.6-mkcol-invalid-ordering-type", nil)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictInvalidExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingInvalidNamespace(t *testing.T) {
	fake := newStrictInvalidFake("")
	fake.refuseRootOrdered = true
	result := runStrictInvalidCase(t, fake, "19g.6-mkcol-ordered-collections-supported", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 7, "DELETE")
}

func TestStrictOrderingInvalidNamespaceAllAccepted(t *testing.T) {
	fake := newStrictInvalidFake("")
	result := runStrictInvalidCase(t, fake, "19g.6-mkcol-ordered-collections-supported", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "no applicable compliant rejection") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 7, "DELETE")
}

func TestStrictOrderingInvalidNamespaceMissingPrecondition(t *testing.T) {
	fake := newStrictInvalidFake("namespace-missing-precondition")
	fake.refuseRootOrdered = true
	result := runStrictInvalidCase(t, fake, "19g.6-mkcol-ordered-collections-supported", nil)
	if result.Status != harness.StatusFail || !strings.Contains(result.Detail, "omitted DAV:ordered-collections-supported") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictInvalidExpectClean(t, fake)
}

func TestStrictOrderingInvalidProtected(t *testing.T) {
	fake := newStrictInvalidFake("")
	result := runStrictInvalidCase(t, fake, "19g.6-protected-ordering-type", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictInvalidExpectClean(t, fake)
	strictInvalidExpectNextRequest(t, snapshot, 44, "DELETE")
}

func TestStrictOrderingInvalidProtectedFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "high level rejection", fault: "proppatch-high-level", detail: "want 207 with failing propstats"},
		{name: "accepted protected change", fault: "proppatch-accept", detail: "200 propstat"},
		{name: "partial atomic change", fault: "proppatch-partial", detail: "200 propstat"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictInvalidFake(test.fault)
			result := runStrictInvalidCase(t, fake, "19g.6-protected-ordering-type", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictInvalidExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingInvalidFeatureGates(t *testing.T) {
	for _, id := range []string{
		"19g.6-invalid-position-headers",
		"19g.6-invalid-orderpatch-positions",
		"19g.6-mkcol-invalid-ordering-type",
		"19g.6-mkcol-ordered-collections-supported",
		"19g.6-protected-ordering-type",
	} {
		t.Run(id, func(t *testing.T) {
			fake := newStrictInvalidFake("")
			features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
			result := runStrictInvalidCase(t, fake, id, features)
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "ordered-collections is not advertised") {
				t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
			}
			snapshot := strictInvalidExpectClean(t, fake)
			if len(snapshot.requests) != 0 {
				t.Errorf("feature-gated case made requests: %v", snapshot.requests)
			}
		})
	}
}
