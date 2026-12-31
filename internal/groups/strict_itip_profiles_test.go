package groups

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictITIPMatrixRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{})
	registerStrictITIPMatrix(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-itip-method-component-matrix" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	registered := groups[0].Cases[0]
	if registered.ID != strictITIPMatrixCaseID || registered.Group != groups[0].Name || registered.Kind != harness.Negative || !reflect.DeepEqual(registered.Requires, []string{"calendar-access"}) || registered.RequiresFunc == nil || registered.Run == nil {
		t.Fatalf("registered case = %+v", registered)
	}
	if registered.RequiresFunc(&discovery.Features{}) {
		t.Fatal("empty features satisfied the registration gate")
	}
	features := &discovery.Features{
		DAVTokens:             map[string]bool{"calendar-access": true},
		HasCalendar:           true,
		CalendarHome:          "/calendars/",
		ScheduleInboxURL:      "/inbox/",
		ScheduleOutboxURL:     "/outbox/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"},
		HasSecondUser:         true,
	}
	if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
		t.Fatal("complete scheduling features did not satisfy the registration gate")
	}
}

func TestStrictITIPMatrixProfiles(t *testing.T) {
	t.Parallel()
	profiles := []struct {
		name    string
		setup   func(*strictITIPFake)
		want    harness.Status
		details []string
		clean   bool
	}{
		{name: "unsupported", want: harness.StatusSkip, details: []string{"no applicable negative profile"}, clean: true},
		{name: "registration-gate", setup: func(matrix *strictITIPFake) { matrix.fault = "registration-gate" }, want: harness.StatusSkip, details: []string{"not advertised"}, clean: true},
		{name: "setup-mutation", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "setup-mutation" }, want: harness.StatusFail, details: []string{"setup refusal changed state"}},
		{name: "setup-put-refused", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "setup-put-refused" }, want: harness.StatusPass, details: []string{"profile skipped after unchanged HTTP 403 setup refusal", "implicit rejections 7"}, clean: true},
		{name: "general-control-mutation", setup: func(matrix *strictITIPFake) {
			matrix.general["VEVENT/REQUEST"] = true
			matrix.fault = "general-control-mutation"
		}, want: harness.StatusFail, details: []string{"changed collection or default-calendar state"}},
		{name: "general-refusal-mutation", setup: func(matrix *strictITIPFake) {
			matrix.general["VEVENT/REQUEST"] = true
			matrix.fault = "general-refusal-mutation"
		}, want: harness.StatusFail, details: []string{"refused control", "state changed"}},
		{name: "general-accept-invalid", setup: func(matrix *strictITIPFake) {
			matrix.general["VEVENT/REQUEST"] = true
			matrix.fault = "general-accept-invalid"
		}, want: harness.StatusFail, details: []string{"want a 4xx/5xx rejection"}},
		{name: "general-state-leak", setup: func(matrix *strictITIPFake) {
			matrix.general["VEVENT/REQUEST"] = true
			matrix.fault = "general-state-leak"
		}, want: harness.StatusFail, details: []string{"state changed"}},
		{name: "freebusy-control-mutation", setup: func(matrix *strictITIPFake) { matrix.freeBusy = true; matrix.fault = "freebusy-control-mutation" }, want: harness.StatusFail, details: []string{"changed collection or default-calendar state"}},
		{name: "freebusy-accept-invalid", setup: func(matrix *strictITIPFake) { matrix.freeBusy = true; matrix.fault = "freebusy-accept-invalid" }, want: harness.StatusFail, details: []string{"free-busy common", "status"}},
		{name: "freebusy-state-leak", setup: func(matrix *strictITIPFake) { matrix.freeBusy = true; matrix.fault = "freebusy-state-leak" }, want: harness.StatusFail, details: []string{"state changed"}},
		{name: "freebusy-wrong-status", setup: func(matrix *strictITIPFake) { matrix.freeBusy = true; matrix.fault = "freebusy-wrong-status" }, want: harness.StatusFail, details: []string{"status"}},
		{name: "freebusy-wrong-precondition", setup: func(matrix *strictITIPFake) { matrix.freeBusy = true; matrix.fault = "freebusy-wrong-precondition" }, want: harness.StatusFail, details: []string{"DAV:error missing direct child"}},
		{name: "implicit-accept", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "accept-implicit" }, want: harness.StatusFail, details: []string{"implicit PUT", "rejection"}},
		{name: "implicit-wrong-status", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "implicit-wrong-status" }, want: harness.StatusFail, details: []string{"implicit PUT", "status"}},
		{name: "implicit-wrong-precondition", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "implicit-wrong-precondition" }, want: harness.StatusFail, details: []string{"DAV:error missing direct child"}},
		{name: "implicit-state-leak", setup: func(matrix *strictITIPFake) { matrix.implicit = true; matrix.fault = "implicit-state-leak" }, want: harness.StatusFail, details: []string{"state changed"}},
		{name: "implicit-accept-copy", setup: func(matrix *strictITIPFake) {
			matrix.implicit = true
			matrix.source = true
			matrix.fault = "accept-copy"
		}, want: harness.StatusFail, details: []string{"implicit COPY", "rejection"}},
		{name: "implicit-source-mutation", setup: func(matrix *strictITIPFake) {
			matrix.implicit = true
			matrix.source = true
			matrix.fault = "implicit-source-mutation"
		}, want: harness.StatusFail, details: []string{"implicit MOVE", "source"}},
		{name: "cleanup-refused", setup: func(matrix *strictITIPFake) {
			matrix.general["VFREEBUSY/PUBLISH"] = true
			matrix.fault = "cleanup-refused"
		}, want: harness.StatusFail, details: []string{"cleanup"}},
		{name: "cleanup-intermediate-refused", setup: func(matrix *strictITIPFake) {
			matrix.general["VEVENT/REQUEST"] = true
			matrix.extended = true
			matrix.fault = "cleanup-teardown"
		}, want: harness.StatusFail, details: []string{"intermediate cleanup"}, clean: true},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			strictITIPParallelHTTP(t)
			matrix := newStrictITIPFake()
			if profile.setup != nil {
				profile.setup(matrix)
			}
			fake, items := runStrictSchedulingFakeCase(t, strictITIPMatrixCaseID, func(fake *strictSchedulingFake) {
				fake.itipMatrix = matrix
			})
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("result = %+v, want %s", items, profile.want)
			}
			for _, detail := range profile.details {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail does not contain %q: %s", detail, items[0].Detail)
				}
			}
			strictITIPCheckProfileCounters(t, fake, profile.name)
			if profile.clean {
				strictITIPCheckCleanFake(t, fake)
			}
			if profile.name == "cleanup-intermediate-refused" {
				fake.mu.Lock()
				deletes := matrix.cleanupDeletes
				fake.mu.Unlock()
				if deletes != 3 {
					t.Errorf("cleanup DELETE attempts = %d, want 3", deletes)
				}
			}
		})
	}
}

func TestStrictITIPMatrixCrossOrigin(t *testing.T) {
	t.Parallel()
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(500)
	}))
	t.Cleanup(external.Close)
	matrix := newStrictITIPFake()
	matrix.crossOrigin = external.URL
	fake, items := runStrictSchedulingFakeCase(t, strictITIPMatrixCaseID, func(fake *strictSchedulingFake) {
		fake.itipMatrix = matrix
	})
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "cross-origin") {
		t.Fatalf("cross-origin result = %+v", items)
	}
	if externalRequests.Load() != 0 {
		t.Errorf("cross-origin href was dereferenced %d times", externalRequests.Load())
	}
	strictITIPCheckProfileCounters(t, fake, "cross-origin")
	strictITIPCheckCleanFake(t, fake)
}
