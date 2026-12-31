package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPrivateEventsMethodCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.5a-non-owner-method-matrix")
}

func strictPrivateEventsMethodWant(total, puts, gets, propfinds, deletes, reports, proppatches int) strictPrivateEventsPublicCounters {
	return strictPrivateEventsPublicCounters{total: total, mkcalendars: 1, acl: 1, puts: puts, gets: gets, propfinds: propfinds, deletes: deletes, reports: reports, proppatches: proppatches}
}

func strictPrivateEventsMethodCheckResult(t *testing.T, result harness.Result, fake *strictPrivateEventsPublicFake, status harness.Status, detail string, want strictPrivateEventsPublicCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	got, calendars, objects, baseline, _ := fake.snapshot()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if calendars != 0 || objects != 0 {
		t.Errorf("residual dynamic fixtures = %d calendars and %d objects", calendars, objects)
	}
	if !baseline {
		t.Errorf("unrelated baseline fixtures changed")
	}
}

func TestStrictPrivateEventsMethodCompliant(t *testing.T) {
	want := strictPrivateEventsMethodWant(91, 6, 27, 43, 7, 2, 4)
	for _, test := range []struct {
		name  string
		fault string
		notes []string
	}{
		{name: "default", notes: []string{"CONFIDENTIAL PUT returned HTTP 403", "CONFIDENTIAL PROPPATCH returned HTTP 403", "CONFIDENTIAL DELETE returned HTTP 204", "RESTRICTED PUT returned HTTP 403", "RESTRICTED PROPPATCH returned HTTP 403", "RESTRICTED DELETE returned HTTP 204"}},
		{name: "alternate denial and success statuses", fault: "method-alternate", notes: []string{"CONFIDENTIAL PUT returned HTTP 404", "CONFIDENTIAL PROPPATCH returned HTTP 207", "CONFIDENTIAL DELETE returned HTTP 200", "RESTRICTED PUT returned HTTP 404", "RESTRICTED PROPPATCH returned HTTP 207", "RESTRICTED DELETE returned HTTP 200"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsMethodCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsMethodCheckResult(t, result, fake, harness.StatusPass, "completed CONFIDENTIAL and RESTRICTED non-owner GET, PROPFIND, PUT, PROPPATCH, free-busy-query, and DELETE method controls", want)
			for _, note := range test.notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted actual status note %q", note)
				}
			}
		})
	}
}

func TestStrictPrivateEventsMethodSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		mutate func(*strictPrivateEventsPublicRunConfig)
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "token not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.token = false }, detail: "not advertised"},
		{name: "ACL not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.acl = false }, detail: "not advertised"},
		{name: "second user not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.secondUser = false }, detail: "not advertised"},
		{name: "second client unavailable", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.client2 = false }, detail: "second user is unavailable"},
		{name: "calendar refused", fault: "method-calendar-refused", detail: "status 403", want: strictPrivateEventsPublicCounters{total: 1, mkcalendars: 1}},
		{name: "ACL refused", fault: "method-acl-refused", detail: "ACL fixture returned HTTP 403", want: strictPrivateEventsMethodWant(6, 0, 1, 2, 1, 0, 0)},
		{name: "collection privileges hidden", fault: "method-collection-privileges-hidden", detail: "second-user baseline privileges unavailable", want: strictPrivateEventsMethodWant(8, 0, 1, 4, 1, 0, 0)},
		{name: "main fixture refused", fault: "method-main-refused", detail: "CONFIDENTIAL main create returned HTTP 403", want: strictPrivateEventsMethodWant(12, 1, 3, 4, 2, 0, 0)},
		{name: "RESTRICTED fixture refused", fault: "method-restricted-main-refused", detail: "RESTRICTED main create returned HTTP 403", want: strictPrivateEventsMethodWant(48, 4, 15, 19, 5, 1, 2)},
		{name: "marker fixture refused", fault: "method-marker-refused", detail: "marker setup returned HTTP 403", want: strictPrivateEventsMethodWant(14, 1, 4, 4, 2, 0, 1)},
		{name: "object ACL hidden", fault: "method-object-acl-hidden", detail: "object baseline ACL unavailable", want: strictPrivateEventsMethodWant(15, 1, 4, 5, 2, 0, 1)},
		{name: "object privileges hidden", fault: "method-object-privileges-hidden", detail: "object baseline privileges unavailable", want: strictPrivateEventsMethodWant(16, 1, 4, 6, 2, 0, 1)},
		{name: "disposable fixture refused", fault: "method-disposable-refused", detail: "disposable create returned HTTP 403", want: strictPrivateEventsMethodWant(36, 3, 10, 15, 3, 1, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsMethodCase(t, fake, cfg)
			strictPrivateEventsMethodCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsMethodFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "owner baseline filtered", fault: "method-owner-baseline-filtered", detail: "owner GET changed hierarchical data", want: strictPrivateEventsMethodWant(13, 1, 4, 4, 2, 0, 0)},
		{name: "write not denied", fault: "method-write-not-denied", detail: "effective read = true and write = true", want: strictPrivateEventsMethodWant(16, 1, 4, 6, 2, 0, 1)},
		{name: "partial write content granted", fault: "method-write-content-granted", detail: "effective read = true and write = true", want: strictPrivateEventsMethodWant(16, 1, 4, 6, 2, 0, 1)},
		{name: "GET denied", fault: "method-read-denied", detail: "GET returned HTTP 403", want: strictPrivateEventsMethodWant(17, 1, 5, 6, 2, 0, 1)},
		{name: "GET unfiltered", fault: "method-get-unfiltered", detail: "GET leaked private marker", want: strictPrivateEventsMethodWant(17, 1, 5, 6, 2, 0, 1)},
		{name: "GET overfiltered", fault: "method-overfiltered-get", detail: "hierarchical data differing", want: strictPrivateEventsMethodWant(17, 1, 5, 6, 2, 0, 1)},
		{name: "RESTRICTED GET unfiltered", fault: "method-restricted-get-unfiltered", detail: "RESTRICTED GET returned data outside", want: strictPrivateEventsMethodWant(53, 4, 17, 21, 5, 1, 3)},
		{name: "RESTRICTED GET overfiltered", fault: "method-restricted-overfiltered-get", detail: "expected RESTRICTED fixture", want: strictPrivateEventsMethodWant(53, 4, 17, 21, 5, 1, 3)},
		{name: "PROPFIND denied", fault: "method-propfind-denied", detail: "PROPFIND returned HTTP 403", want: strictPrivateEventsMethodWant(18, 1, 5, 7, 2, 0, 1)},
		{name: "PROPFIND marker changed", fault: "method-propfind-marker-changed", detail: "unchanged marker", want: strictPrivateEventsMethodWant(18, 1, 5, 7, 2, 0, 1)},
		{name: "PROPFIND calendar data leak", fault: "method-propfind-calendar-data", detail: "not a WebDAV property", want: strictPrivateEventsMethodWant(18, 1, 5, 7, 2, 0, 1)},
		{name: "PUT accepted", fault: "method-put-accepted", detail: "PUT returned HTTP 200", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "RESTRICTED PUT accepted", fault: "method-restricted-put-accepted", detail: "RESTRICTED PUT returned HTTP 200", want: strictPrivateEventsMethodWant(60, 5, 18, 26, 5, 1, 3)},
		{name: "PUT wrong need target", fault: "method-wrong-need", detail: "does not identify an accepted target", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "PUT malformed error", fault: "method-malformed-error", detail: "PUT returned malformed error XML", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "PUT leaking 404", fault: "method-leak-404", detail: "leaked PRIVATE marker", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "object ACL changed", fault: "method-acl-changed", detail: "changed the object ACL baseline", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "collection ACL changed", fault: "method-collection-acl-changed", detail: "collection state ACL changed the ACL baseline", want: strictPrivateEventsMethodWant(23, 2, 6, 10, 2, 0, 1)},
		{name: "object privileges changed", fault: "method-privileges-changed", detail: "changed the object effective privilege baseline", want: strictPrivateEventsMethodWant(24, 2, 6, 11, 2, 0, 1)},
		{name: "PROPPATCH accepted", fault: "method-proppatch-accepted", detail: "partial PROPPATCH success status 200", want: strictPrivateEventsMethodWant(30, 2, 7, 15, 2, 0, 2)},
		{name: "PROPPATCH unrequested property", fault: "method-unrequested-proppatch", detail: "unrequested property DAV: resourcetype", want: strictPrivateEventsMethodWant(30, 2, 7, 15, 2, 0, 2)},
		{name: "PROPPATCH wrong need target", fault: "method-proppatch-wrong-need", detail: "PROPPATCH denial or owner state validation failed", want: strictPrivateEventsMethodWant(30, 2, 7, 15, 2, 0, 2)},
		{name: "PROPPATCH malformed error", fault: "method-proppatch-malformed", detail: "PROPPATCH returned malformed error XML", want: strictPrivateEventsMethodWant(30, 2, 7, 15, 2, 0, 2)},
		{name: "free-busy denied", fault: "method-freebusy-denied", detail: "free-busy-query returned HTTP 403", want: strictPrivateEventsMethodWant(31, 2, 7, 15, 2, 1, 2)},
		{name: "free-busy unfiltered", fault: "method-freebusy-unfiltered", detail: "free-busy-query leaked confidential marker", want: strictPrivateEventsMethodWant(31, 2, 7, 15, 2, 1, 2)},
		{name: "free-busy empty", fault: "method-freebusy-empty", detail: "returned no VFREEBUSY FREEBUSY property", want: strictPrivateEventsMethodWant(31, 2, 7, 15, 2, 1, 2)},
		{name: "free-busy multiple components", fault: "method-freebusy-multiple", detail: "returned 2 VFREEBUSY components", want: strictPrivateEventsMethodWant(31, 2, 7, 15, 2, 1, 2)},
		{name: "DELETE denied", fault: "method-delete-denied", detail: "DELETE returned HTTP 403 despite parent unbind access", want: strictPrivateEventsMethodWant(38, 3, 11, 15, 4, 1, 2)},
		{name: "RESTRICTED DELETE denied", fault: "method-restricted-delete-denied", detail: "RESTRICTED DELETE returned HTTP 403", want: strictPrivateEventsMethodWant(74, 6, 23, 30, 7, 2, 4)},
		{name: "DELETE residual", fault: "method-delete-residual", detail: "left a residual object", want: strictPrivateEventsMethodWant(39, 3, 12, 15, 4, 1, 2)},
		{name: "DELETE data leak", fault: "method-delete-leak", detail: "DELETE leaked private marker", want: strictPrivateEventsMethodWant(38, 3, 11, 15, 4, 1, 2)},
		{name: "final membership omitted", fault: "method-membership-omitted", detail: "final membership count = 0, want 2", want: strictPrivateEventsMethodWant(91, 6, 27, 43, 7, 2, 4)},
		{name: "cross-object mutation", fault: "method-cross-object-mutation", detail: "final CONFIDENTIAL state owner GET changed hierarchical data", want: strictPrivateEventsMethodWant(85, 6, 26, 38, 7, 2, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsMethodCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsMethodCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsMethodCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
	}{
		{name: "calendar DELETE refused", fault: "method-cleanup-refused", detail: "status 403", want: strictPrivateEventsMethodWant(90, 6, 26, 43, 7, 2, 4), wantCalendars: 1},
		{name: "DELETE hides residual object", fault: "method-cleanup-hidden-residual", detail: "cleanup verify", want: strictPrivateEventsMethodWant(92, 6, 27, 44, 7, 2, 4), wantObjects: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsMethodCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			if result.Status != harness.StatusError {
				t.Errorf("status = %s, want ERROR; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "teardown") || !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want teardown and %q", result.Detail, test.detail)
			}
			got, calendars, objects, baseline, _ := fake.snapshot()
			if got != test.want {
				t.Errorf("counters = %+v, want %+v", got, test.want)
			}
			if calendars != test.wantCalendars || objects != test.wantObjects {
				t.Errorf("residual = %d calendars and %d objects, want %d and %d", calendars, objects, test.wantCalendars, test.wantObjects)
			}
			if !baseline {
				t.Errorf("unrelated baseline fixtures changed")
			}
			fake.resetDynamic()
		})
	}
}

func TestStrictPrivateEventsMethodRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.5a-non-owner-method-matrix"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
