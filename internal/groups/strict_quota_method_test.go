package groups

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/harness"
)

func strictQuotaMethodSelection(names ...string) map[string]bool {
	selected := map[string]bool{}
	for _, name := range names {
		selected[name] = true
	}
	return selected
}

func TestStrictQuotaMethodCompliant(t *testing.T) {
	fake := newStrictQuotaMethodFake("default")
	result := runStrictQuotaMethodFakeCase(t, fake, nil, true)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "verified 8 conclusive method profiles and reduced 0 inconclusive profiles") {
		t.Errorf("detail omitted matrix summary: %s", result.Detail)
	}
	counters, nodes, baseline := strictQuotaMethodFakeSnapshot(fake)
	wantCounters := map[string]int{"total": 1390, "DELETE": 155, "GET": 371, "MKCOL": 23, "COPY": 4, "MOVE": 4, "PROPFIND": 777, "PROPPATCH": 30, "PUT": 26}
	if !reflect.DeepEqual(counters, wantCounters) {
		t.Errorf("counters = %v, want %v", counters, wantCounters)
	}
	if nodes != 0 || !baseline {
		t.Errorf("residual nodes/baseline = %d/%t", nodes, baseline)
	}
}

func TestStrictQuotaMethodAdaptiveProfiles(t *testing.T) {
	for _, profile := range []struct {
		name      string
		fault     string
		selected  map[string]bool
		configure func(*strictQuotaMethodFake)
		want      harness.Status
		detail    string
	}{
		{name: "non-507 actual statuses", fault: "non507", want: harness.StatusPass, detail: "instead of 507"},
		{name: "missing SHOULD precondition", fault: "no-precondition", want: harness.StatusPass, detail: "without an XML error body"},
		{name: "all accepted within allocation", fault: "accept-all", want: harness.StatusSkip, detail: "no conclusive bounded quota method candidate"},
		{name: "accepted create is inconclusive", fault: "accept", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusSkip, detail: "succeeded within the previous allocation"},
		{name: "collection root refusals reduce", fault: "root-refusal", selected: strictQuotaMethodSelection("copy-collection", "move-collection"), want: harness.StatusSkip, detail: "refused at the request root"},
		{name: "available quota omitted", fault: "default", selected: strictQuotaMethodSelection("put-create"), configure: func(fake *strictQuotaMethodFake) { fake.reportAvailable = false }, want: harness.StatusSkip, detail: "quota-available-bytes is omitted"},
		{name: "valid control refused", fault: "control-refusal", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusSkip, detail: "control refusal returned HTTP 403"},
		{name: "root MKCOL refused", fault: "root-mkcol-refused", want: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "sentinel PUT refused", fault: "sentinel-refused", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "PROPPATCH high-level refusal", fault: "proppatch-high-level", selected: strictQuotaMethodSelection("proppatch"), want: harness.StatusPass, detail: "verified 1 conclusive method profiles"},
		{name: "PUT partial outcomes recorded", fault: "put-partial", selected: strictQuotaMethodSelection("put-create", "put-overwrite"), want: harness.StatusPass, detail: "recorded partial outcome"},
		{name: "MKCOL partial outcome recorded", fault: "mkcol-partial", selected: strictQuotaMethodSelection("mkcol"), want: harness.StatusPass, detail: "recorded partial outcome"},
		{name: "COPY complete destination recorded", fault: "copy-partial", selected: strictQuotaMethodSelection("copy-resource"), want: harness.StatusPass, detail: "recorded partial outcome"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictQuotaMethodFake(profile.fault)
			if profile.configure != nil {
				profile.configure(fake)
			}
			result := runStrictQuotaMethodFakeCase(t, fake, profile.selected, true)
			if result.Status != profile.want || !strings.Contains(result.Detail, profile.detail) {
				t.Fatalf("result = %s %q, want %s containing %q", result.Status, result.Detail, profile.want, profile.detail)
			}
			_, nodes, baseline := strictQuotaMethodFakeSnapshot(fake)
			if nodes != 0 || !baseline {
				t.Errorf("residual nodes/baseline = %d/%t", nodes, baseline)
			}
		})
	}
}

func TestStrictQuotaMethodBaselineFailureDoesNotInventCleanupMutation(t *testing.T) {
	fake := newStrictQuotaMethodFake("default")
	fake.reportUsed = false
	result := runStrictQuotaMethodFakeCase(t, fake, nil, true)
	if result.Status != harness.StatusFail || !strings.Contains(result.Detail, "required DAV:quota-used-bytes") {
		t.Fatalf("result = %s %q, want missing quota failure", result.Status, result.Detail)
	}
	if strings.Contains(result.Detail, "original baseline changed") {
		t.Fatalf("early baseline failure produced a false cleanup mutation: %s", result.Detail)
	}
	_, nodes, baseline := strictQuotaMethodFakeSnapshot(fake)
	if nodes != 0 || !baseline {
		t.Errorf("residual nodes/baseline = %d/%t", nodes, baseline)
	}
}

func TestStrictQuotaMethodTargetedFaults(t *testing.T) {
	for _, profile := range []struct {
		name     string
		fault    string
		selected map[string]bool
		want     harness.Status
		detail   string
	}{
		{name: "above allocation", fault: "over-allocation", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusFail, detail: "exceeds previous allocation"},
		{name: "root refusal mutation", fault: "root-mkcol-mutation", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusFail, detail: "root MKCOL refusal created or mutated"},
		{name: "sentinel refusal mutation", fault: "sentinel-refusal-mutation", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusFail, detail: "sentinel PUT refusal created or mutated"},
		{name: "control refusal mutation", fault: "control-refusal-mutation", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusFail, detail: "refusal changed fixture state"},
		{name: "PROPPATCH partial mutation", fault: "proppatch-partial", selected: strictQuotaMethodSelection("proppatch"), want: harness.StatusFail, detail: "atomic failure changed properties"},
		{name: "PROPPATCH missing property status", fault: "proppatch-missing-status", selected: strictQuotaMethodSelection("proppatch"), want: harness.StatusFail, detail: "omitted the propstat for added"},
		{name: "COPY partial file", fault: "copy-partial-body", selected: strictQuotaMethodSelection("copy-resource"), want: harness.StatusFail, detail: "partial destination file"},
		{name: "resource MOVE duplication", fault: "move-duplicate", selected: strictQuotaMethodSelection("move-resource"), want: harness.StatusFail, detail: "duplication or loss"},
		{name: "collection MOVE duplication", fault: "move-duplicate", selected: strictQuotaMethodSelection("move-collection"), want: harness.StatusFail, detail: "duplicated or lost"},
		{name: "failed subtree leak", fault: "failed-subtree-leak", selected: strictQuotaMethodSelection("copy-collection"), want: harness.StatusFail, detail: "copied failed subtree member"},
		{name: "internal error without 207", fault: "missing-207", selected: strictQuotaMethodSelection("copy-collection"), want: harness.StatusFail, detail: "instead of 207"},
		{name: "sentinel mutation", fault: "sentinel-mutation", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusFail, detail: "changed baseline"},
		{name: "cleanup refused", fault: "cleanup-refused", selected: strictQuotaMethodSelection("put-create"), want: harness.StatusError, detail: "cleanup DELETE"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictQuotaMethodFake(profile.fault)
			result := runStrictQuotaMethodFakeCase(t, fake, profile.selected, true)
			if result.Status != profile.want || !strings.Contains(result.Detail, profile.detail) {
				t.Fatalf("result = %s %q, want %s containing %q", result.Status, result.Detail, profile.want, profile.detail)
			}
		})
	}
}

func TestStrictQuotaMethodCrossOriginHrefNotDereferenced(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer external.Close()
	fake := newStrictQuotaMethodFake("cross-origin")
	fake.crossOrigin = external.URL
	result := runStrictQuotaMethodFakeCase(t, fake, strictQuotaMethodSelection("copy-collection"), true)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "cross-origin error href") {
		t.Fatalf("result = %s %q", result.Status, result.Detail)
	}
	if externalRequests.Load() != 0 {
		t.Errorf("cross-origin href caused %d requests", externalRequests.Load())
	}
}

func TestStrictQuotaMethodRegistrationGate(t *testing.T) {
	fake := newStrictQuotaMethodFake("default")
	result := runStrictQuotaMethodFakeCase(t, fake, nil, false)
	if result.Status != harness.StatusSkip {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	counters, nodes, _ := strictQuotaMethodFakeSnapshot(fake)
	if counters["total"] != 0 || nodes != 0 {
		t.Errorf("registration gate requests/nodes = %d/%d", counters["total"], nodes)
	}
}

func TestStrictQuotaMethodCandidateWire(t *testing.T) {
	fake := newStrictQuotaMethodFake("default")
	result := runStrictQuotaMethodFakeCase(t, fake, nil, true)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	fake.base.mu.Lock()
	defer fake.base.mu.Unlock()
	counts := map[string]int{}
	for _, logged := range fake.requests {
		request := &http.Request{Method: logged.method, Header: logged.header, URL: &url.URL{Path: logged.path}}
		if !strictQuotaMethodFakeCandidate(fake, request, logged.path, logged.body) {
			continue
		}
		counts[logged.method]++
		if logged.method == "COPY" || logged.method == "MOVE" {
			destination, err := url.Parse(logged.header.Get("Destination"))
			if err != nil || destination.Host == "" || logged.header.Get("Overwrite") != "F" {
				t.Errorf("%s %s Destination/Overwrite = %q/%q", logged.method, logged.path, logged.header.Get("Destination"), logged.header.Get("Overwrite"))
			}
			if strings.HasSuffix(logged.path, "/source") && logged.header.Get("Depth") != "infinity" {
				t.Errorf("collection %s Depth = %q", logged.method, logged.header.Get("Depth"))
			}
		}
	}
	for method, want := range map[string]int{"PUT": 2, "PROPPATCH": 1, "MKCOL": 1, "COPY": 2, "MOVE": 2} {
		if counts[method] != want {
			t.Errorf("candidate %s count = %d, want %d", method, counts[method], want)
		}
	}
}
