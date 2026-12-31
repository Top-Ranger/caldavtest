package groups

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
)

func strictSchedulingDenialRequireResult(t *testing.T, items []harness.Result, want harness.Status, detail string) harness.Result {
	t.Helper()
	if len(items) != 1 {
		t.Fatalf("results = %+v, want one", items)
	}
	if items[0].Status != want || detail != "" && !strings.Contains(items[0].Detail, detail) {
		t.Fatalf("result = %+v, want %s containing %q", items[0], want, detail)
	}
	return items[0]
}

func strictSchedulingDenialFindProfile(collection, component, method string) strictSchedulingDenialProfile {
	for _, profile := range strictSchedulingDenialProfiles() {
		if profile.cell.collection == collection && profile.cell.component == component && profile.cell.method == method {
			return profile
		}
	}
	panic("missing scheduling denial profile")
}

func strictSchedulingDenialSelectedCleanup(state *strictSchedulingDenialMatrixState, t *harness.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	state.cleanup(ctx, t)
}

func strictSchedulingDenialPrepareSelected(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, profile strictSchedulingDenialProfile) error {
	if profile.cell.collection == "outbox" {
		if err := state.ensureDeliveryACL(ctx, t); err != nil {
			return err
		}
		if profile.cell.component != "VFREEBUSY" {
			if err := state.ensureCalendarACL(ctx, t); err != nil {
				return err
			}
		}
	}
	if profile.cell.component == "VFREEBUSY" {
		return state.ensureBusy(ctx, t, profile.cell.collection == "inbox")
	}
	return nil
}

func strictSchedulingDenialSelectedRun(profiles ...strictSchedulingDenialProfile) func(context.Context, *harness.T) error {
	return func(ctx context.Context, t *harness.T) error {
		state, err := strictSchedulingDenialInitializeMatrix(ctx, t)
		if err != nil {
			return err
		}
		defer strictSchedulingDenialSelectedCleanup(state, t)
		ran := 0
		reduced := 0
		for _, profile := range profiles {
			if err := strictSchedulingDenialPrepareSelected(ctx, state, t, profile); err != nil {
				if strictACEvaluationIsSkip(err) {
					reduced++
					t.Notef("selected setup reduction: %v", err)
					continue
				}
				return err
			}
			err := state.runProfile(ctx, t, profile)
			if strictACEvaluationIsSkip(err) {
				reduced++
				t.Notef("selected reduction: %v", err)
				continue
			}
			if err != nil {
				return err
			}
			ran++
		}
		t.Notef("selected profiles ran %d and reduced %d", ran, reduced)
		return nil
	}
}

func strictSchedulingDenialCompliantCounters() map[string]int {
	return map[string]int{"total": 1991, "ACL": 64, "DELETE": 105, "GET": 550, "MKCALENDAR": 2, "POST": 2, "PROPFIND": 1230, "PROPPATCH": 4, "PUT": 34}
}

func TestStrictSchedulingDenialCompliant(t *testing.T) {
	t.Parallel()
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "")
	result := strictSchedulingDenialRequireResult(t, items, harness.StatusPass, "ran 18 profiles and reduced 0 profiles")
	strictSchedulingDenialFakeClean(t, fake)
	if got, want := strictSchedulingDenialFakeCounters(fake), strictSchedulingDenialCompliantCounters(); !reflect.DeepEqual(got, want) {
		t.Errorf("matrix counters = %v, want %v", got, want)
	}
	fake.mu.Lock()
	requests := append([]strictSchedulingDenialFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	calendars := map[string]bool{}
	for _, request := range requests {
		if !strings.HasPrefix(request.path, "/") || strings.Contains(request.path, "://") || strings.Contains(request.path, "strict-scheduling-privileges") {
			t.Errorf("unsafe or mislabeled request path %q", request.path)
		}
		switch request.method {
		case "ACL":
			root, err := strictParseXML([]byte(request.body))
			if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "acl" {
				t.Errorf("invalid ACL wire body on %s: %v", request.path, err)
			}
		case "MKCALENDAR":
			if calendars[request.path] {
				t.Errorf("duplicate MKCALENDAR path %s", request.path)
			}
			calendars[request.path] = true
			if !strings.Contains(request.body, "strict-scheduling-denial") {
				t.Errorf("MKCALENDAR body lacks denial fixture label: %s", request.body)
			}
		}
	}
	if len(calendars) != 2 || len(requests) != 1991 {
		t.Errorf("wire calendars/requests = %d/%d, want 2/1991", len(calendars), len(requests))
	}
	if result.Duration <= 0 {
		t.Errorf("matrix duration = %v", result.Duration)
	}
}

func TestStrictSchedulingDenialReducedProfiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "refuse-acl", detail: "no privilege operation profile"},
		{fault: "refuse-default", detail: "matrix setup"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, test.fault)
			strictSchedulingDenialRequireResult(t, items, harness.StatusSkip, test.detail)
			strictSchedulingDenialFakeClean(t, fake)
		})
	}
}

func TestStrictSchedulingDenialSelectedReduced(t *testing.T) {
	t.Parallel()
	override := strictSchedulingDenialSelectedRun(
		strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"),
		strictSchedulingDenialFindProfile("inbox", "VTODO", "REQUEST"),
	)
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "refuse-acl-once", override)
	strictSchedulingDenialRequireResult(t, items, harness.StatusPass, "selected profiles ran 1 and reduced 1")
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDenialADDAlternativeReduced(t *testing.T) {
	t.Parallel()
	override := strictSchedulingDenialSelectedRun(strictSchedulingDenialFindProfile("inbox", "VEVENT", "ADD"))
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "add-as-request", override)
	strictSchedulingDenialRequireResult(t, items, harness.StatusPass, "selected profiles ran 0 and reduced 1")
	if len(items) == 1 && !strings.Contains(items[0].Detail, "generated REQUEST instead of ADD") {
		t.Fatalf("ADD alternative reduction is not explicit: %+v", items[0])
	}
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDenialCrossOriginReduced(t *testing.T) {
	t.Parallel()
	override := strictSchedulingDenialSelectedRun(strictSchedulingDenialFindProfile("inbox", "VFREEBUSY", "REQUEST"))
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "freebusy-cross-origin", override)
	strictSchedulingDenialRequireResult(t, items, harness.StatusPass, "selected profiles ran 0 and reduced 1")
	strictSchedulingDenialFakeClean(t, fake)
	fake.mu.Lock()
	requests := append([]strictSchedulingDenialFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	for _, request := range requests {
		if strings.Contains(request.path, "://") {
			t.Errorf("cross-origin href was dereferenced: %s", request.path)
		}
	}
}

func TestStrictSchedulingDenialTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault   string
		profile strictSchedulingDenialProfile
		detail  string
	}{
		{fault: "accept-send", profile: strictSchedulingDenialFindProfile("outbox", "VEVENT", "REQUEST"), detail: "want 403"},
		{fault: "wrong-error-resource", profile: strictSchedulingDenialFindProfile("outbox", "VEVENT", "REQUEST"), detail: "unrelated pair"},
		{fault: "accept-send", profile: strictSchedulingDenialFindProfile("outbox", "VFREEBUSY", "REQUEST"), detail: "want 403"},
		{fault: "missing-delivery-status", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"), detail: "has no SCHEDULE-STATUS"},
		{fault: "wrong-delivery-status", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "REPLY"), detail: "3.8"},
		{fault: "accept-delivery", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"), detail: "19d.34e inbox VEVENT REQUEST"},
		{fault: "accept-delivery", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "CANCEL"), detail: "recipient"},
		{fault: "freebusy-top-level", profile: strictSchedulingDenialFindProfile("inbox", "VFREEBUSY", "REQUEST"), detail: "want 200 schedule-response"},
		{fault: "freebusy-data-leak", profile: strictSchedulingDenialFindProfile("inbox", "VFREEBUSY", "REQUEST"), detail: "calendar-data"},
		{fault: "refused-mutation", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"), detail: "refused ACL request"},
		{fault: "unrelated-leak", profile: strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"), detail: "direct ACE sequence differs"},
	} {
		t.Run(test.fault+" "+strictSchedulingDenialLabel(test.profile), func(t *testing.T) {
			t.Parallel()
			override := strictSchedulingDenialSelectedRun(test.profile)
			fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, test.fault, override)
			strictSchedulingDenialRequireResult(t, items, harness.StatusFail, test.detail)
			strictSchedulingDenialFakeClean(t, fake)
		})
	}
}

func TestStrictSchedulingDenialRefusedDefaultMutation(t *testing.T) {
	t.Parallel()
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "refused-default-mutation")
	strictSchedulingDenialRequireResult(t, items, harness.StatusFail, "refusal changed state")
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDenialCleanupError(t *testing.T) {
	t.Parallel()
	override := strictSchedulingDenialSelectedRun(strictSchedulingDenialFindProfile("inbox", "VEVENT", "REQUEST"))
	fake, items := runStrictSchedulingDenialFakeCase(t, strictSchedulingDenialCaseID, "cleanup-teardown", override)
	strictSchedulingDenialRequireResult(t, items, harness.StatusError, "teardown")
	if len(items) == 1 && !strings.Contains(items[0].Detail, "selected profiles ran 1 and reduced 0") {
		t.Fatalf("cleanup result lost selected-profile evidence: %+v", items[0])
	}
	strictSchedulingDenialFakeClean(t, fake)
}
