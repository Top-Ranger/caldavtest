package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictRedirectFailureCleanupOffset(snapshot strictRedirectFakeSnapshot) int {
	for index, request := range snapshot.requests {
		if strings.HasPrefix(request, "DELETE ") || strings.HasPrefix(request, "UNLOCK ") {
			return index
		}
	}
	return -1
}

func TestStrictRedirectCreateFailures(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.8-mkredirectref-failures", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	offset := strictRedirectFailureCleanupOffset(snapshot)
	if offset != 112 {
		t.Fatalf("cleanup offset = %d, want 112", offset)
	}
	strictRedirectExpectNextRequest(t, snapshot, offset, "UNLOCK")
}

func TestStrictRedirectUpdateFailures(t *testing.T) {
	fake := newStrictRedirectFake("")
	result := runStrictRedirectCase(t, fake, "19g.8-updateredirectref-failures", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	offset := strictRedirectFailureCleanupOffset(snapshot)
	if offset != 99 {
		t.Fatalf("cleanup offset = %d, want 99", offset)
	}
	strictRedirectExpectNextRequest(t, snapshot, offset, "UNLOCK")
}

func TestStrictRedirectFailureOptionalProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		id     string
		fault  string
		detail string
	}{
		{name: "create permanent refused", id: "19g.8-mkredirectref-failures", fault: "permanent-refused", detail: "optional permanent lifetime refused with DAV:redirect-lifetime-supported"},
		{name: "update permanent unsupported", id: "19g.8-updateredirectref-failures", fault: "permanent-refused", detail: "optional permanent lifetime update refused with DAV:redirect-lifetime-supported"},
		{name: "update lifetime refused", id: "19g.8-updateredirectref-failures", fault: "lifetime-update-refused", detail: "optional permanent lifetime update refused with DAV:redirect-lifetime-update-supported"},
		{name: "name accepted", id: "19g.8-mkredirectref-failures", fault: "name-allowed-accepted", detail: "name-allowed profile skipped"},
		{name: "create lock refused", id: "19g.8-mkredirectref-failures", fault: "failure-lock-refused", detail: "LOCK profile skipped"},
		{name: "update lock refused", id: "19g.8-updateredirectref-failures", fault: "failure-lock-refused", detail: "LOCK profile skipped"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, test.id, nil)
			if result.Status != harness.StatusPass || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
			}
			strictRedirectExpectClean(t, fake)
		})
	}
}

func TestStrictRedirectUpdateMethodUnadvertised(t *testing.T) {
	fake := newStrictRedirectFake("failure-method-unadvertised")
	result := runStrictRedirectCase(t, fake, "19g.8-updateredirectref-failures", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "not advertised on the fixture reference") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	if len(snapshot.requests) == 0 {
		t.Fatal("method-gated case made no requests")
	}
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, "UPDATEREDIRECTREF ") {
			t.Errorf("unadvertised method was called: %s", request)
		}
	}
}

func TestStrictRedirectUpdateMethodPropertyAdvertised(t *testing.T) {
	fake := newStrictRedirectFake("failure-method-property-advertised")
	result := runStrictRedirectCase(t, fake, "19g.8-updateredirectref-failures", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictRedirectExpectClean(t, fake)
	found := false
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, "UPDATE"+"REDIRECTREF"+" ") {
			found = true
		}
	}
	if !found {
		t.Error("property-advertised method was not exercised")
	}
}

func TestStrictRedirectFailureFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		id     string
		fault  string
		detail string
	}{
		{name: "create wrong precondition", id: "19g.8-mkredirectref-failures", fault: "failure-create-wrong-precondition", detail: "DAV:error/DAV:legal-reftarget"},
		{name: "create accepted illegal target", id: "19g.8-mkredirectref-failures", fault: "failure-create-accept-illegal", detail: "want appropriate 4xx"},
		{name: "create mutated existing reference", id: "19g.8-mkredirectref-failures", fault: "failure-create-mutate-existing", detail: "rollback differs"},
		{name: "create missing error cache header", id: "19g.8-mkredirectref-failures", fault: "failure-no-cache", detail: "Cache-Control"},
		{name: "create ignored parent lock", id: "19g.8-mkredirectref-failures", fault: "failure-lock-ignored", detail: "want appropriate 4xx"},
		{name: "create valid control refused", id: "19g.8-mkredirectref-failures", fault: "failure-control-create-refused", detail: "want 201"},
		{name: "update wrong precondition", id: "19g.8-updateredirectref-failures", fault: "failure-update-wrong-precondition", detail: "DAV:error/DAV:must-be-redirectref"},
		{name: "update partial mutation", id: "19g.8-updateredirectref-failures", fault: "failure-update-partial", detail: "rollback differs"},
		{name: "update mutated creation header", id: "19g.8-updateredirectref-failures", fault: "failure-update-header", detail: "Redirect-Ref"},
		{name: "update accepted illegal target", id: "19g.8-updateredirectref-failures", fault: "failure-update-accept-illegal", detail: "want appropriate 4xx"},
		{name: "update missing error cache header", id: "19g.8-updateredirectref-failures", fault: "failure-no-cache", detail: "Cache-Control"},
		{name: "update ignored reference lock", id: "19g.8-updateredirectref-failures", fault: "failure-lock-ignored", detail: "want appropriate 4xx"},
		{name: "update valid control refused", id: "19g.8-updateredirectref-failures", fault: "failure-control-update-refused", detail: "want 2xx"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictRedirectFake(test.fault)
			result := runStrictRedirectCase(t, fake, test.id, nil)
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
