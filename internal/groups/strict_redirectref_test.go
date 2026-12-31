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

func runStrictRedirectCase(t *testing.T, fake *strictRedirectFake, id string, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = &discovery.Features{DAVTokens: map[string]bool{"redirectrefs": true}, HasRedirectRefs: true, PlainHome: "/dav/"}
	}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 31, FixturePrefixes: []string{"/dav/"}})
	registerStrictRedirectRefs(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictRedirectExpectClean(t *testing.T, fake *strictRedirectFake) strictRedirectFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.refs != 0 || snapshot.rootMembers != 0 || snapshot.locks != 0 {
		t.Errorf("residual state: collections=%d objects=%d refs=%d rootMembers=%d locks=%d", snapshot.collections, snapshot.objects, snapshot.refs, snapshot.rootMembers, snapshot.locks)
	}
	return snapshot
}

func strictRedirectExpectNextRequest(t *testing.T, snapshot strictRedirectFakeSnapshot, offset int, method string) {
	t.Helper()
	if len(snapshot.requests) <= offset {
		t.Fatalf("got %d requests, want request at offset %d", len(snapshot.requests), offset)
	}
	if !strings.HasPrefix(snapshot.requests[offset], method+" ") {
		t.Errorf("request at offset %d = %q, want %s", offset, snapshot.requests[offset], method)
	}
}

func TestStrictRedirectLifetimes(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.7-redirectref-lifetimes", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 35, "DELETE")
}

func TestStrictRedirectLifetimesPermanentRefused(t *testing.T) {
	fake := newStrictRedirectFake("permanent-refused")
	result := runStrictRedirectCase(t, fake, "19g.7-redirectref-lifetimes", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "optional lifetime profile skipped") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 29, "DELETE")
}

func TestStrictRedirectLifetimesAllpropNote(t *testing.T) {
	fake := newStrictRedirectFake("allprop-include")
	result := runStrictRedirectCase(t, fake, "19g.7-redirectref-lifetimes", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "SHOULD NOT") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectLifetimeFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "missing cache header", fault: "missing-cache", detail: "Cache-Control"},
		{name: "wrong location", fault: "wrong-location", detail: "Location resolves"},
		{name: "missing redirect ref", fault: "missing-redirect-ref", detail: "Redirect-Ref"},
		{name: "wrong target", fault: "wrong-target", detail: "created state ="},
		{name: "wrong lifetime", fault: "wrong-lifetime", detail: "created state ="},
		{name: "wrong creation body", fault: "create-body-wrong", detail: "response root is not DAV:mkredirectref-response"},
		{name: "target write mutated reference", fault: "target-write-mutates-ref", detail: "target update state ="},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, "19g.7-redirectref-lifetimes", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictRedirectExpectClean(t, fake)
		})
	}
}

func TestStrictRedirectUpdates(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.7-updateredirectref", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 29, "DELETE")
}

func TestStrictRedirectUpdatesLifetimeRefused(t *testing.T) {
	fake := newStrictRedirectFake("lifetime-update-refused")
	result := runStrictRedirectCase(t, fake, "19g.7-updateredirectref", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "optional lifetime update skipped") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 28, "DELETE")
}

func TestStrictRedirectUpdatesMethodRefused(t *testing.T) {
	fake := newStrictRedirectFake("update-method-refused")
	result := runStrictRedirectCase(t, fake, "19g.7-updateredirectref", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "no applicable compliant rejection") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectUpdateFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "missing update cache header", fault: "update-no-cache", detail: "Cache-Control"},
		{name: "ignored target update", fault: "update-ignored", detail: "reference state differs"},
		{name: "redirected apply T update", fault: "update-redirect", detail: "target update returned HTTP"},
		{name: "updated creation header", fault: "update-redirect-ref-tracks-target", detail: "Redirect-Ref"},
		{name: "wrong update body", fault: "update-body-wrong", detail: "response root is not DAV:updateredirectref-response"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, "19g.7-updateredirectref", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictRedirectExpectClean(t, fake)
		})
	}
}

func TestStrictRedirectCollections(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.7-collection-redirections", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 37, "DELETE")
}

func TestStrictRedirectCollectionsNotApplicable(t *testing.T) {
	fake := newStrictRedirectFake("collection-404")
	result := runStrictRedirectCase(t, fake, "19g.7-collection-redirections", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "no applicable compliant rejection") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectDepthDefaults(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.7-collection-depth-defaults", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 88, "UNLOCK")
}

func TestStrictRedirectDepthReportUnavailable(t *testing.T) {
	fake := newStrictRedirectFake("report-unsupported")
	result := runStrictRedirectCase(t, fake, "19g.7-collection-depth-defaults", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "REPORT profile skipped") || !strings.Contains(result.Detail, "DAV:expand-property is not advertised") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectDepthMethodsRefused(t *testing.T) {
	fake := newStrictRedirectFake("methods-refused")
	result := runStrictRedirectCase(t, fake, "19g.7-collection-depth-defaults", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "profile skipped") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectDepthFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "Apply T ignored", fault: "propfind-apply-ignored", detail: "Apply-T"},
		{name: "REPORT Apply T ignored", fault: "report-apply-ignored", detail: "Apply-T"},
		{name: "method redirected", fault: "method-redirect", detail: "instead of applying"},
		{name: "COPY dropped reference", fault: "copy-drop-ref", detail: "reference PROPFIND"},
		{name: "Depth-0 COPY dropped reference", fault: "copy-zero-drop-ref", detail: "reference PROPFIND"},
		{name: "Depth-0 Apply F mutated lock", fault: "lock-zero-apply-f", detail: "Apply-F LOCK changed reference lock state"},
		{name: "LOCK skipped reference", fault: "lock-skip-ref", detail: "reference lock"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, "19g.7-collection-depth-defaults", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictRedirectExpectClean(t, fake)
		})
	}
}

func TestStrictRedirectApply(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.7a-direct-apply-get-put", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	strictRedirectExpectNextRequest(t, snapshot, 21, "DELETE")
}

func TestStrictRedirectApplySetupRefused(t *testing.T) {
	fake := newStrictRedirectFake("apply-setup-refused")
	result := runStrictRedirectCase(t, fake, "19g.7a-direct-apply-get-put", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "MKREDIRECTREF returned HTTP 405") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	strictRedirectExpectClean(t, fake)
}

func TestStrictRedirectApplyFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "GET redirected", fault: "apply-get-redirect", detail: "GET returned HTTP 302"},
		{name: "GET returned content", fault: "apply-get-status", detail: "GET returned HTTP 200"},
		{name: "GET mutated target", fault: "apply-get-mutates-target", detail: "after GET target content differs"},
		{name: "PUT redirected", fault: "apply-put-redirect", detail: "PUT returned HTTP 302"},
		{name: "PUT succeeded", fault: "apply-put-status", detail: "PUT returned HTTP 204"},
		{name: "PUT mutated target", fault: "apply-put-mutates-target", detail: "after PUT target content differs"},
		{name: "PUT mutated reference", fault: "apply-put-mutates-reference", detail: "after PUT reference state ="},
		{name: "ordinary control refused", fault: "apply-control-refused", detail: "ordinary PUT control returned HTTP 403"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, "19g.7a-direct-apply-get-put", nil)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictRedirectExpectClean(t, fake)
		})
	}
}

func TestStrictRedirectFeatureGates(t *testing.T) {
	for _, id := range []string{"19g.7-redirectref-lifetimes", "19g.7-updateredirectref", "19g.7-collection-redirections", "19g.7-collection-depth-defaults", "19g.7a-direct-apply-get-put", "19g.8-mkredirectref-failures", "19g.8-updateredirectref-failures"} {
		t.Run(id, func(t *testing.T) {
			fake := newStrictRedirectFake("")
			features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
			result := runStrictRedirectCase(t, fake, id, features)
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "redirectrefs is not advertised") {
				t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
			}
			snapshot := strictRedirectExpectClean(t, fake)
			if len(snapshot.requests) != 0 {
				t.Errorf("feature-gated case made requests: %v", snapshot.requests)
			}
		})
	}
}
