package groups

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
)

func strictSchedulingPrivilegeRequireResult(t *testing.T, items []harness.Result, want harness.Status, detail string) harness.Result {
	t.Helper()
	if len(items) != 1 {
		t.Fatalf("results = %+v, want one", items)
	}
	if items[0].Status != want || detail != "" && !strings.Contains(items[0].Detail, detail) {
		t.Fatalf("result = %+v, want %s containing %q", items[0], want, detail)
	}
	return items[0]
}

func strictSchedulingPrivilegeCompliantCounters() map[string]int {
	return map[string]int{"total": 3384, "ACL": 180, "DELETE": 249, "GET": 891, "MKCALENDAR": 2, "POST": 4, "PROPFIND": 2004, "PROPPATCH": 4, "PUT": 50}
}

func strictSchedulingPrivilegeFindProfile(collection, component, method, privilege string) strictSchedulingPrivilegeProfile {
	for _, profile := range strictSchedulingPrivilegeProfiles() {
		if profile.cell.collection == collection && profile.cell.component == component && profile.cell.method == method && profile.privilege.local == privilege {
			return profile
		}
	}
	panic("missing scheduling privilege profile")
}

func strictSchedulingPrivilegeSelectedCleanup(state *strictSchedulingPrivilegeMatrixState, t *harness.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	state.cleanup(ctx, t)
}

func strictSchedulingPrivilegeSelectedRun(profiles ...strictSchedulingPrivilegeProfile) func(context.Context, *harness.T) error {
	return func(ctx context.Context, t *harness.T) error {
		state, err := strictSchedulingPrivilegeInitializeMatrix(ctx, t)
		if err != nil {
			return err
		}
		defer strictSchedulingPrivilegeSelectedCleanup(state, t)
		ran := 0
		reduced := 0
		for _, profile := range profiles {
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

func TestStrictSchedulingPrivilegeDiscoveryCompliant(t *testing.T) {
	t.Parallel()
	fake, items := runStrictSchedulingPrivilegeFakeCase(t, strictSchedulingPrivilegeDiscoveryCaseID, "")
	strictSchedulingPrivilegeRequireResult(t, items, harness.StatusPass, "")
	strictSchedulingPrivilegeFakeClean(t, fake)
	want := map[string]int{"total": 2, "PROPFIND": 2}
	if got := strictSchedulingPrivilegeFakeCounters(fake); !reflect.DeepEqual(got, want) {
		t.Errorf("discovery counters = %v, want %v", got, want)
	}
}

func TestStrictSchedulingPrivilegeMatrixCompliant(t *testing.T) {
	t.Parallel()
	fake, items := runStrictSchedulingPrivilegeFakeCase(t, strictSchedulingPrivilegeMatrixCaseID, "")
	result := strictSchedulingPrivilegeRequireResult(t, items, harness.StatusPass, "ran 36 profiles and reduced 0 profiles")
	strictSchedulingPrivilegeFakeClean(t, fake)
	if got, want := strictSchedulingPrivilegeFakeCounters(fake), strictSchedulingPrivilegeCompliantCounters(); !reflect.DeepEqual(got, want) {
		t.Errorf("matrix counters = %v, want %v", got, want)
	}
	fake.mu.Lock()
	requests := append([]strictSchedulingPrivilegeFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	calendars := map[string]bool{}
	for _, request := range requests {
		if !strings.HasPrefix(request.path, "/") || strings.Contains(request.path, "://") {
			t.Errorf("unsafe request path %q", request.path)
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
		}
	}
	if len(calendars) != 2 || len(requests) != 3384 {
		t.Errorf("wire calendars/requests = %d/%d, want 2/3384", len(calendars), len(requests))
	}
	if result.Duration <= 0 {
		t.Errorf("matrix duration = %v", result.Duration)
	}
}

func TestStrictSchedulingPrivilegeReducedProfiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		want   harness.Status
		detail string
	}{
		{fault: "refuse-acl", want: harness.StatusSkip, detail: "no privilege operation profile"},
		{fault: "refuse-default", want: harness.StatusSkip, detail: "matrix setup"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingPrivilegeFakeCase(t, strictSchedulingPrivilegeMatrixCaseID, test.fault)
			strictSchedulingPrivilegeRequireResult(t, items, test.want, test.detail)
			strictSchedulingPrivilegeFakeClean(t, fake)
		})
	}
}

func TestStrictSchedulingPrivilegeSelectedReduced(t *testing.T) {
	t.Parallel()
	override := func(ctx context.Context, t *harness.T) error {
		state, err := strictSchedulingPrivilegeInitializeMatrix(ctx, t)
		if err != nil {
			return err
		}
		defer strictSchedulingPrivilegeSelectedCleanup(state, t)
		reduced := 0
		if !state.componentEnabled(true, "VTODO") || !state.componentEnabled(false, "VTODO") {
			reduced++
			t.Notef("selected VTODO component reduction")
		}
		if err := state.ensureBusy(ctx, t, true); strictACEvaluationIsSkip(err) {
			reduced++
			t.Notef("selected transparency reduction: %v", err)
		} else if err != nil {
			return err
		}
		profiles := []strictSchedulingPrivilegeProfile{
			strictSchedulingPrivilegeFindProfile("inbox", "VEVENT", "ADD", "schedule-deliver"),
			strictSchedulingPrivilegeFindProfile("inbox", "VEVENT", "REQUEST", "schedule-deliver"),
		}
		ran := 0
		for _, profile := range profiles {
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
	fake, items := runStrictSchedulingPrivilegeFakeCase(t, strictSchedulingPrivilegeMatrixCaseID, "reduced-combined", override)
	strictSchedulingPrivilegeRequireResult(t, items, harness.StatusPass, "selected profiles ran 1 and reduced 3")
	strictSchedulingPrivilegeFakeClean(t, fake)
}

func TestStrictSchedulingPrivilegeTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		id     string
		detail string
	}{
		{fault: "abstract-deliver-invite", id: strictSchedulingPrivilegeDiscoveryCaseID, detail: "abstract"},
		{fault: "missing-send-reply", id: strictSchedulingPrivilegeMatrixCaseID, detail: "schedule-send"},
		{fault: "unrelated-leak", id: strictSchedulingPrivilegeMatrixCaseID, detail: "direct ACE sequence differs"},
		{fault: "drop-deliver-invite", id: strictSchedulingPrivilegeMatrixCaseID, detail: "inbox VEVENT REQUEST schedule-deliver-invite"},
		{fault: "refused-mutation", id: strictSchedulingPrivilegeMatrixCaseID, detail: "refused ACL request"},
		{fault: "refused-default-mutation", id: strictSchedulingPrivilegeMatrixCaseID, detail: "refusal changed state"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingPrivilegeFakeCase(t, test.id, test.fault)
			strictSchedulingPrivilegeRequireResult(t, items, harness.StatusFail, test.detail)
			strictSchedulingPrivilegeFakeClean(t, fake)
		})
	}
}

func TestStrictSchedulingPrivilegeCleanupError(t *testing.T) {
	t.Parallel()
	override := strictSchedulingPrivilegeSelectedRun(strictSchedulingPrivilegeFindProfile("inbox", "VEVENT", "REQUEST", "schedule-deliver"))
	fake, items := runStrictSchedulingPrivilegeFakeCase(t, strictSchedulingPrivilegeMatrixCaseID, "cleanup-teardown", override)
	strictSchedulingPrivilegeRequireResult(t, items, harness.StatusError, "teardown")
	if len(items) == 1 && !strings.Contains(items[0].Detail, "selected profiles ran 1 and reduced 0") {
		t.Fatalf("cleanup result lost selected-profile evidence: %+v", items[0])
	}
	strictSchedulingPrivilegeFakeClean(t, fake)
}
