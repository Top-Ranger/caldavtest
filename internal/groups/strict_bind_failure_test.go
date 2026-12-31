package groups

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/harness"
)

func strictBindFailureSelection(names ...string) map[string]bool {
	selected := map[string]bool{}
	for _, name := range names {
		selected[name] = true
	}
	return selected
}

func TestStrictBindFailureSingleProfile(t *testing.T) {
	fake := newStrictBindFailureFake("")
	result := runStrictBindFailureFakeCase(t, fake, strictBindFailureSelection("bind-source-exists"), true)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	counters, bindings, resources, parents := strictBindFailureFakeSnapshot(fake)
	if bindings != 1 || resources != 1 || parents != 1 {
		t.Fatalf("residual state: counters=%v bindings=%d resources=%d parents=%d", counters, bindings, resources, parents)
	}
}

func TestStrictBindFailureCompliantMatrix(t *testing.T) {
	fake := newStrictBindFailureFake("")
	result := runStrictBindFailureFakeCase(t, fake, nil, true)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "verified 38 conclusive probes and reduced 2 optional or inconclusive probes") {
		t.Errorf("detail omitted matrix summary: %s", result.Detail)
	}
	counters, bindings, resources, parents := strictBindFailureFakeSnapshot(fake)
	wantCounters := map[string]int{"total": 4011, "BIND": 42, "DELETE": 528, "GET": 1174, "LOCK": 8, "MKCOL": 113, "PROPFIND": 2002, "PROPPATCH": 1, "PUT": 81, "REBIND": 30, "UNBIND": 16, "UNLOCK": 16}
	if !reflect.DeepEqual(counters, wantCounters) {
		t.Errorf("counters = %v, want %v", counters, wantCounters)
	}
	if bindings != 1 || resources != 1 || parents != 1 {
		t.Fatalf("residual state: counters=%v bindings=%d resources=%d parents=%d", counters, bindings, resources, parents)
	}
}

func TestStrictBindFailureAdaptiveProfiles(t *testing.T) {
	for _, profile := range []struct {
		name     string
		fault    string
		selected map[string]bool
		want     harness.Status
		detail   string
	}{
		{name: "cycles refused", fault: "cycle-refused", selected: strictBindFailureSelection("bind-cycle", "rebind-cycle"), want: harness.StatusPass, detail: "no cycle was accepted"},
		{name: "additional binding accepted", fault: "binding-accept", selected: strictBindFailureSelection("bind-binding-allowed"), want: harness.StatusSkip, detail: "optional behavior is supported"},
		{name: "cross server accepted", fault: "cross-accept", selected: strictBindFailureSelection("bind-cross-server", "rebind-cross-server"), want: harness.StatusSkip, detail: "remote identity"},
		{name: "aware loop rejected", fault: "aware-508", selected: strictBindFailureSelection("bind-cycle"), want: harness.StatusPass, detail: "non-bind-aware loop returned HTTP 508"},
		{name: "non aware 208", fault: "nonaware-208", selected: strictBindFailureSelection("bind-cycle"), want: harness.StatusPass, detail: "SHOULD NOT"},
		{name: "valid control refused", fault: "control-refused", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusSkip, detail: "setup was refused"},
		{name: "lock setup refused", fault: "lock-refused", selected: strictBindFailureSelection("bind-locked-update"), want: harness.StatusSkip, detail: "LOCK returned HTTP 403"},
		{name: "root setup refused", fault: "root-refused", want: harness.StatusSkip, detail: "fixture unsupported by server"},
		{name: "sentinel setup refused", fault: "sentinel-refused", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusSkip, detail: "fixture unsupported by server"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictBindFailureFake(profile.fault)
			result := runStrictBindFailureFakeCase(t, fake, profile.selected, true)
			if result.Status != profile.want || !strings.Contains(result.Detail, profile.detail) {
				t.Fatalf("result = %s %q, want %s containing %q", result.Status, result.Detail, profile.want, profile.detail)
			}
			_, bindings, resources, parents := strictBindFailureFakeSnapshot(fake)
			if bindings != 1 || resources != 1 || parents != 1 {
				t.Errorf("residual state: bindings=%d resources=%d parents=%d", bindings, resources, parents)
			}
		})
	}
}

func TestStrictBindFailureTargetedFaults(t *testing.T) {
	for _, profile := range []struct {
		name     string
		fault    string
		selected map[string]bool
		want     harness.Status
		detail   string
	}{
		{name: "wrong precondition", fault: "wrong-precondition", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "omitted direct DAV:bind-source-exists"},
		{name: "refusal mutation", fault: "mutation", selected: strictBindFailureSelection("bind-can-overwrite"), want: harness.StatusFail, detail: "failure changed prior state"},
		{name: "empty name mutation", fault: "mutation", selected: strictBindFailureSelection("bind-name-empty"), want: harness.StatusFail, detail: "failure changed prior state"},
		{name: "slash name mutation", fault: "mutation", selected: strictBindFailureSelection("bind-name-slash"), want: harness.StatusFail, detail: "failure changed prior state"},
		{name: "file target mutation", fault: "mutation", selected: strictBindFailureSelection("bind-into-collection"), want: harness.StatusFail, detail: "failure changed prior state"},
		{name: "invalid accepted", fault: "accept-invalid", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "accepted negative request"},
		{name: "unconditional 412", fault: "wrong-412", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "412 without a conditional request header"},
		{name: "overwrite wrong status", fault: "overwrite-403", selected: strictBindFailureSelection("bind-can-overwrite"), want: harness.StatusFail, detail: "want 412"},
		{name: "adaptive wrong response", fault: "adaptive-wrong-response", selected: strictBindFailureSelection("bind-binding-allowed"), want: harness.StatusFail, detail: "DAV:bind-response"},
		{name: "loop without reporting", fault: "loop-200", selected: strictBindFailureSelection("bind-cycle"), want: harness.StatusFail, detail: "without 208 or 508"},
		{name: "loop descendant", fault: "loop-descendant", selected: strictBindFailureSelection("bind-cycle"), want: harness.StatusFail, detail: "included descendant"},
		{name: "malformed 208", fault: "loop-malformed-208", selected: strictBindFailureSelection("bind-cycle"), want: harness.StatusFail, detail: "208 without a propstat resource-id"},
		{name: "sentinel mutation", fault: "sentinel-mutation", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "original baseline changed"},
		{name: "missing resource id", fault: "missing-resource-id", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "resource-id"},
		{name: "missing lock readback", fault: "missing-lock-readback", selected: strictBindFailureSelection("bind-locked-update"), want: harness.StatusFail, detail: "LOCK readback missing token"},
		{name: "lock refusal mutation", fault: "lock-mutation", selected: strictBindFailureSelection("bind-locked-update"), want: harness.StatusFail, detail: "LOCK refusal changed state"},
		{name: "control refusal mutation", fault: "control-mutation", selected: strictBindFailureSelection("bind-can-overwrite"), want: harness.StatusFail, detail: "control refusal changed state"},
		{name: "cleanup refused", fault: "cleanup-refused", selected: strictBindFailureSelection("bind-source-exists"), want: harness.StatusFail, detail: "cleanup DELETE"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictBindFailureFake(profile.fault)
			result := runStrictBindFailureFakeCase(t, fake, profile.selected, true)
			if result.Status != profile.want || !strings.Contains(result.Detail, profile.detail) {
				t.Fatalf("result = %s %q, want %s containing %q", result.Status, result.Detail, profile.want, profile.detail)
			}
		})
	}
}

func TestStrictBindFailureCrossOriginLoopNotDereferenced(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(external.Close)
	fake := newStrictBindFailureFake("cross-origin-loop")
	fake.crossOrigin = strings.Replace(external.URL, "http://", "http://loop-user:loop-secret@", 1)
	result := runStrictBindFailureFakeCase(t, fake, strictBindFailureSelection("bind-cycle"), true)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "cross-origin href") || !strings.Contains(result.Detail, "<redacted-href>") {
		t.Fatalf("result = %s %q", result.Status, result.Detail)
	}
	if strings.Contains(result.Detail, "loop-secret") || strings.Contains(result.Detail, "loop-user") {
		t.Fatalf("result leaked cross-origin credentials: %q", result.Detail)
	}
	if externalRequests.Load() != 0 {
		t.Fatalf("cross-origin href caused %d requests", externalRequests.Load())
	}
	_, bindings, resources, parents := strictBindFailureFakeSnapshot(fake)
	if bindings != 1 || resources != 1 || parents != 1 {
		t.Fatalf("residual state: bindings=%d resources=%d parents=%d", bindings, resources, parents)
	}
}

func TestStrictBindFailureRegistrationGate(t *testing.T) {
	fake := newStrictBindFailureFake("")
	result := runStrictBindFailureFakeCase(t, fake, nil, false)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "bind is not advertised") {
		t.Fatalf("result = %s %q", result.Status, result.Detail)
	}
	counters, bindings, resources, parents := strictBindFailureFakeSnapshot(fake)
	if counters["total"] != 0 || bindings != 1 || resources != 1 || parents != 1 {
		t.Fatalf("feature gate made requests or changed state: %v %d %d %d", counters, bindings, resources, parents)
	}
}
