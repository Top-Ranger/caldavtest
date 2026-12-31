package groups

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/harness"
)

func strictEntryPointCounters(fake *strictSchedulingFake) map[string]int {
	counters := map[string]int{"total": 0}
	for method, count := range fake.entryPointRequests {
		counters[method] = count
		counters["total"] += count
	}
	return counters
}

func strictEntryPointWantCounters(total, mkcalendar, put, get, propfind, post, delete int) map[string]int {
	counters := map[string]int{"total": total}
	for method, count := range map[string]int{"MKCALENDAR": mkcalendar, "PUT": put, "GET": get, "PROPFIND": propfind, "POST": post, "DELETE": delete} {
		if count != 0 {
			counters[method] = count
		}
	}
	return counters
}

func strictEntryPointCounterText(counters map[string]int) string {
	order := []string{"total", "MKCALENDAR", "PUT", "GET", "PROPFIND", "POST", "DELETE"}
	values := make([]string, 0, len(order))
	for _, method := range order {
		values = append(values, fmt.Sprintf("%s=%d", method, counters[method]))
	}
	return strings.Join(values, "/")
}

func strictEntryPointCheckCleanFake(t *testing.T, fake *strictSchedulingFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path := range fake.calendars {
		if path != "/calendars/original" {
			t.Errorf("calendar fixture leaked: %s", path)
		}
	}
	for path := range fake.objects {
		t.Errorf("object fixture leaked: %s", path)
	}
}

func TestStrictSchedulingEntryPointsCompliant(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, strictEntryPointCaseID, func(fake *strictSchedulingFake) {
		fake.entryPointModel = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("entry-point result = %+v", items)
	}
	fake.mu.Lock()
	counters := strictEntryPointCounters(fake)
	wantCounters := map[string]int{"total": 1572, "MKCALENDAR": 1, "PUT": 20, "GET": 722, "PROPFIND": 749, "POST": 16, "DELETE": 64}
	if !reflect.DeepEqual(counters, wantCounters) {
		t.Errorf("counters = %s, want %s", strictEntryPointCounterText(counters), strictEntryPointCounterText(wantCounters))
	}
	if fake.entryPointRejected != 31 {
		t.Errorf("rejections = %d, want 31", fake.entryPointRejected)
	}
	putMethods := map[string]int{}
	validPuts := 0
	posts := 0
	plainPosts := 0
	classifications := map[string]int{}
	for _, request := range fake.entryPointWire {
		switch request.method {
		case "PUT":
			methods := strictSchedulingMatrixTopLevelProperties(request.body, "METHOD")
			if len(methods) == 0 {
				validPuts++
				continue
			}
			components := strictSchedulingMatrixComponents(request.body)
			if len(methods) != 1 || len(components) != 1 {
				t.Errorf("invalid PUT wire shape = methods %d components %d", len(methods), len(components))
				continue
			}
			mode := "overwrite"
			if strings.Contains(request.path, "/invalid-") {
				mode = "create"
			}
			putMethods[components[0]+"/"+methods[0].Value+"/"+mode]++
		case "POST":
			posts++
			if request.path != "/outbox" {
				t.Errorf("POST path = %q, want /outbox", request.path)
			}
			if strings.HasPrefix(request.contentType, "text/plain") {
				plainPosts++
			}
			classification := strictFreeBusyClassify(request.body, "mailto:alice@example.test")
			classifications[fmt.Sprintf("%d/%s", classification.status, classification.precondition)]++
		}
	}
	fake.mu.Unlock()
	if validPuts != 4 || len(putMethods) != 16 {
		t.Errorf("valid PUTs = %d, invalid method/component/mode keys = %d, want 4 and 16", validPuts, len(putMethods))
	}
	for _, component := range []string{"VEVENT", "VTODO"} {
		for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
			for _, mode := range []string{"create", "overwrite"} {
				key := component + "/" + method + "/" + mode
				if putMethods[key] != 1 {
					t.Errorf("wire key %s count = %d, want one", key, putMethods[key])
				}
			}
		}
	}
	if posts != 16 || plainPosts != 1 {
		t.Errorf("POSTs/plain = %d/%d, want 16/1", posts, plainPosts)
	}
	wantClassifications := map[string]int{"200/": 2, "400/valid-scheduling-message": 13, "403/valid-organizer": 1}
	if !reflect.DeepEqual(classifications, wantClassifications) {
		t.Errorf("POST classifications = %+v, want %+v", classifications, wantClassifications)
	}
	strictEntryPointCheckCleanFake(t, fake)
}

func TestStrictSchedulingEntryPointsProfiles(t *testing.T) {
	defaultCounters := strictEntryPointWantCounters(1572, 1, 20, 722, 749, 16, 64)
	profiles := []struct {
		name      string
		fault     string
		advertise map[string]bool
		want      harness.Status
		detail    string
		rejected  int
		counters  map[string]int
	}{
		{name: "reduced component", advertise: map[string]bool{"VEVENT": true}, want: harness.StatusPass, detail: "VTODO variants skipped", rejected: 23, counters: strictEntryPointWantCounters(882, 1, 10, 289, 533, 16, 33)},
		{name: "free-busy refused", fault: "freebusy-refused", want: harness.StatusPass, detail: "free-busy POST variants skipped", rejected: 16, counters: strictEntryPointWantCounters(927, 1, 20, 362, 479, 1, 64)},
		{name: "setup refused", fault: "setup-refused", want: harness.StatusSkip, detail: "server refuses fixture", rejected: 0, counters: strictEntryPointWantCounters(39, 1, 0, 0, 36, 0, 2)},
		{name: "setup mutation", fault: "setup-mutation", want: harness.StatusFail, detail: "changed state", rejected: 0, counters: strictEntryPointWantCounters(40, 1, 0, 0, 37, 0, 2)},
		{name: "registration gate", fault: "registration-gate", want: harness.StatusSkip, detail: "not advertised", rejected: 0, counters: map[string]int{"total": 0}},
		{name: "accept implicit", fault: "accept-implicit", want: harness.StatusFail, detail: "status", rejected: 31},
		{name: "wrong implicit status", fault: "wrong-status-implicit", want: harness.StatusFail, detail: "status", rejected: 31},
		{name: "wrong implicit precondition", fault: "wrong-precondition-implicit", want: harness.StatusFail, detail: "DAV:error missing direct child", rejected: 31},
		{name: "implicit state leak", fault: "implicit-state-leak", want: harness.StatusFail, detail: "state changed", rejected: 31, counters: strictEntryPointWantCounters(1653, 1, 20, 800, 749, 16, 67)},
		{name: "implicit delivery leak", fault: "implicit-delivery-leak", want: harness.StatusFail, detail: "state changed", rejected: 31, counters: strictEntryPointWantCounters(1653, 1, 20, 800, 749, 16, 67)},
		{name: "accept free-busy", fault: "accept-freebusy", want: harness.StatusFail, detail: "status", rejected: 31},
		{name: "wrong free-busy status", fault: "wrong-status-freebusy", want: harness.StatusFail, detail: "status", rejected: 31},
		{name: "wrong free-busy precondition", fault: "wrong-precondition-freebusy", want: harness.StatusFail, detail: "DAV:error missing direct child", rejected: 31},
		{name: "free-busy state leak", fault: "freebusy-state-leak", want: harness.StatusFail, detail: "state changed", rejected: 31, counters: strictEntryPointWantCounters(1605, 1, 20, 752, 749, 16, 67)},
		{name: "free-busy delivery leak", fault: "freebusy-delivery-leak", want: harness.StatusFail, detail: "state changed", rejected: 31, counters: strictEntryPointWantCounters(1605, 1, 20, 752, 749, 16, 67)},
		{name: "cleanup refused", fault: "cleanup-refused", want: harness.StatusFail, detail: "cleanup", rejected: 31, counters: strictEntryPointWantCounters(1578, 1, 20, 726, 751, 16, 64)},
	}
	for _, profile := range profiles {
		if profile.counters == nil {
			profile.counters = defaultCounters
		}
		t.Run(profile.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingFakeCase(t, strictEntryPointCaseID, func(fake *strictSchedulingFake) {
				fake.entryPointModel = true
				fake.entryPointFault = profile.fault
				fake.matrixAdvertised = profile.advertise
			})
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.detail) {
				t.Errorf("result = %+v, want %s containing %q", items, profile.want, profile.detail)
			}
			if profile.want == harness.StatusFail && profile.fault != "cleanup-refused" && (len(items) != 1 || !strings.HasPrefix(items[0].Detail, "1 assertion(s) failed")) {
				t.Errorf("targeted fault was not isolated: %+v", items)
			}
			fake.mu.Lock()
			counters := strictEntryPointCounters(fake)
			rejected := fake.entryPointRejected
			fake.mu.Unlock()
			if !reflect.DeepEqual(counters, profile.counters) {
				t.Errorf("counters = %s, want %s", strictEntryPointCounterText(counters), strictEntryPointCounterText(profile.counters))
			}
			if rejected != profile.rejected {
				t.Errorf("rejections = %d, want %d", rejected, profile.rejected)
			}
			if profile.want == harness.StatusPass || profile.fault == "setup-refused" || profile.fault == "registration-gate" {
				strictEntryPointCheckCleanFake(t, fake)
			}
		})
	}
}

func TestStrictSchedulingEntryPointsCrossOrigin(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(500)
	}))
	t.Cleanup(external.Close)
	fake, items := runStrictSchedulingFakeCase(t, strictEntryPointCaseID, func(fake *strictSchedulingFake) {
		fake.entryPointModel = true
		fake.entryPointFault = "cross-origin"
		fake.entryPointCrossOrigin = external.URL
	})
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "cross-origin") {
		t.Fatalf("cross-origin result = %+v", items)
	}
	if externalRequests.Load() != 0 {
		t.Errorf("cross-origin href was dereferenced %d times", externalRequests.Load())
	}
	fake.mu.Lock()
	counters := strictEntryPointCounters(fake)
	fake.mu.Unlock()
	wantCounters := strictEntryPointWantCounters(6, 0, 0, 0, 6, 0, 0)
	if !reflect.DeepEqual(counters, wantCounters) {
		t.Errorf("counters = %s, want %s", strictEntryPointCounterText(counters), strictEntryPointCounterText(wantCounters))
	}
	strictEntryPointCheckCleanFake(t, fake)
}
