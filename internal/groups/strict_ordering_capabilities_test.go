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

func runStrictCapabilityCase(t *testing.T, fake *strictCapabilityFake, id string, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = &discovery.Features{
			DAVTokens:  map[string]bool{"ordered-collections": true},
			Allow:      map[string]bool{"LOCK": true},
			HasOrdered: true,
			PlainHome:  "/dav/",
		}
	}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 23, FixturePrefixes: []string{"/dav/"}})
	registerStrictOrderingCapabilities(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictCapabilityExpectClean(t *testing.T, fake *strictCapabilityFake) strictCapabilityFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 || snapshot.locks != 0 {
		t.Errorf("residual state: collections=%d objects=%d rootMembers=%d locks=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers, snapshot.locks)
	}
	return snapshot
}

func strictCapabilityExpectNextRequest(t *testing.T, snapshot strictCapabilityFakeSnapshot, offset int, method string) {
	t.Helper()
	if len(snapshot.requests) <= offset {
		t.Fatalf("got %d requests, want request at offset %d", len(snapshot.requests), offset)
	}
	if !strings.HasPrefix(snapshot.requests[offset], method+" ") {
		t.Errorf("request at offset %d = %q, want %s", offset, snapshot.requests[offset], method)
	}
}

func TestStrictOrderingCapabilitiesMKCOL(t *testing.T) {
	fake := newStrictCapabilityFake("")
	result := runStrictCapabilityCase(t, fake, "19g.5b-mkcol-ordering-types", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "assuming DAV:unordered") {
		t.Errorf("default absent-property policy was not recorded: %q", result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 32, "DELETE")
}

func TestStrictOrderingCapabilitiesMKCOLAllpropNote(t *testing.T) {
	fake := newStrictCapabilityFake("allprop-includes-ordering")
	result := runStrictCapabilityCase(t, fake, "19g.5b-mkcol-ordering-types", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "SHOULD NOT") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 32, "DELETE")
}

func TestStrictOrderingCapabilitiesMKCOLAbsoluteRefused(t *testing.T) {
	fake := newStrictCapabilityFake("absolute-refused")
	result := runStrictCapabilityCase(t, fake, "19g.5b-mkcol-ordering-types", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "optional Ordering-Type profile skipped") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 25, "DELETE")
}

func TestStrictOrderingCapabilitiesMKCOLFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "collection refusal", fault: "mkcol-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "member refusal", fault: "put-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "default becomes custom", fault: "default-wrong-ordering", status: harness.StatusFail, detail: "MKCOL default ordering-type"},
		{name: "explicit unordered property missing", fault: "unordered-missing-property", status: harness.StatusFail, detail: "MKCOL unordered ordering-type"},
		{name: "custom becomes unordered", fault: "custom-wrong-ordering", status: harness.StatusFail, detail: "MKCOL custom ordering-type"},
		{name: "absolute URI not preserved", fault: "absolute-wrong-ordering", status: harness.StatusFail, detail: "MKCOL absolute ordering-type"},
		{name: "ordered members reordered", fault: "ordered-member-reorder", status: harness.StatusFail, detail: "MKCOL custom first member set"},
		{name: "duplicate member response", fault: "duplicate-member", status: harness.StatusFail, detail: "MKCOL default first member set"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictCapabilityFake(test.fault)
			result := runStrictCapabilityCase(t, fake, "19g.5b-mkcol-ordering-types", nil)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictCapabilityExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingCapabilitiesSemantics(t *testing.T) {
	fake := newStrictCapabilityFake("")
	result := runStrictCapabilityCase(t, fake, "19g.5b-orderpatch-semantics", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 27, "DELETE")
}

func TestStrictOrderingCapabilitiesSemanticsAlternativeSuffix(t *testing.T) {
	fake := newStrictCapabilityFake("")
	fake.reverseUnspecified = true
	result := runStrictCapabilityCase(t, fake, "19g.5b-orderpatch-semantics", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 27, "DELETE")
}

func TestStrictOrderingCapabilitiesSemanticsAbsoluteRefused(t *testing.T) {
	fake := newStrictCapabilityFake("absolute-orderpatch-refused")
	result := runStrictCapabilityCase(t, fake, "19g.5b-orderpatch-semantics", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "optional absolute ordering semantics profile skipped") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 23, "DELETE")
}

func TestStrictOrderingCapabilitiesSemanticsFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "semantics ignored", fault: "orderpatch-ignore-semantics", detail: "ORDERPATCH partial final snapshot 1 ordering-type"},
		{name: "unspecified member interleaved", fault: "orderpatch-interleave-unspecified", detail: "ORDERPATCH partial client-specified prefix"},
		{name: "complete order wrong", fault: "orderpatch-wrong-complete-order", detail: "ORDERPATCH complete first final order"},
		{name: "unordered transition wrong", fault: "unordered-wrong-ordering", detail: "ORDERPATCH unordered final snapshot 1 ordering-type"},
		{name: "unordered transition refused", fault: "unordered-orderpatch-refused", detail: "ORDERPATCH unordered ORDERPATCH returned HTTP 403"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictCapabilityFake(test.fault)
			result := runStrictCapabilityCase(t, fake, "19g.5b-orderpatch-semantics", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictCapabilityExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingCapabilitiesDiscoveryNull(t *testing.T) {
	fake := newStrictCapabilityFake("")
	fake.nullResource = true
	result := runStrictCapabilityCase(t, fake, "19g.5b-capability-discovery", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "lock-null resource") {
		t.Errorf("null-resource profile was not recorded: %q", result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 9, "UNLOCK")
}

func TestStrictOrderingCapabilitiesDiscoveryLockedEmpty(t *testing.T) {
	fake := newStrictCapabilityFake("")
	result := runStrictCapabilityCase(t, fake, "19g.5b-capability-discovery", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 9, "UNLOCK")
}

func TestStrictOrderingCapabilitiesDiscoveryLockRefused(t *testing.T) {
	fake := newStrictCapabilityFake("lock-refused")
	result := runStrictCapabilityCase(t, fake, "19g.5b-capability-discovery", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "LOCK returned HTTP 403") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictCapabilityExpectClean(t, fake)
	strictCapabilityExpectNextRequest(t, snapshot, 7, "DELETE")
}

func TestStrictOrderingCapabilitiesDiscoveryNotApplicable(t *testing.T) {
	fake := newStrictCapabilityFake("collection-token-absent")
	result := runStrictCapabilityCase(t, fake, "19g.5b-capability-discovery", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "does not advertise optional DAV: ordered-collections") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictCapabilityExpectClean(t, fake)
}

func TestStrictOrderingCapabilitiesDiscoveryFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "ordinary resource advertises token", fault: "ordinary-token", detail: "ordinary non-collection resource"},
		{name: "locked empty resource advertises token", fault: "null-token", detail: "locked empty non-collection resource"},
		{name: "Allow omits ORDERPATCH", fault: "allow-missing-orderpatch", detail: "Allow omitted ORDERPATCH"},
		{name: "method set omits ORDERPATCH", fault: "method-set-missing-orderpatch", detail: "supported-method-set ORDERPATCH count"},
		{name: "live property set omits ordering type", fault: "live-set-missing-ordering", detail: "supported-live-property-set ordering-type count"},
		{name: "wrong resource type", fault: "capability-wrong-resource-type", detail: "resourcetype is not a collection"},
		{name: "wrong capability ordering type", fault: "capability-wrong-ordering", detail: "capability ordering-type differs"},
		{name: "capability properties missing", fault: "capability-missing-sets", detail: "supported-method-set is missing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictCapabilityFake(test.fault)
			result := runStrictCapabilityCase(t, fake, "19g.5b-capability-discovery", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictCapabilityExpectClean(t, fake)
		})
	}
}

func TestStrictOrderingCapabilitiesFeatureGates(t *testing.T) {
	for _, id := range []string{"19g.5b-mkcol-ordering-types", "19g.5b-orderpatch-semantics", "19g.5b-capability-discovery"} {
		t.Run(id, func(t *testing.T) {
			fake := newStrictCapabilityFake("")
			features := &discovery.Features{DAVTokens: map[string]bool{}, Allow: map[string]bool{"LOCK": true}, PlainHome: "/dav/"}
			result := runStrictCapabilityCase(t, fake, id, features)
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "ordered-collections is not advertised") {
				t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
			}
			snapshot := strictCapabilityExpectClean(t, fake)
			if len(snapshot.requests) != 0 {
				t.Errorf("feature-gated case made requests: %v", snapshot.requests)
			}
		})
	}
}
