package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPrivateEventsPrivateCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.4-private-non-owner-denial")
}

func TestStrictPrivateEventsPrivateReportBodies(t *testing.T) {
	for _, kind := range []string{"multiget", "query", "freebusy"} {
		body := string(strictPrivateEventsPrivateReportBody(kind, "/calendars/alice/private.ics"))
		switch kind {
		case "multiget":
			if !strings.Contains(body, "calendar-multiget") || !strings.Contains(body, "/calendars/alice/private.ics") || !strings.Contains(body, "calendar-data") {
				t.Errorf("invalid multiget body: %s", body)
			}
		case "query":
			if !strings.Contains(body, "calendar-query") || !strings.Contains(body, "comp-filter") || !strings.Contains(body, "calendar-data") {
				t.Errorf("invalid query body: %s", body)
			}
		case "freebusy":
			if !strings.Contains(body, "free-busy-query") || !strings.Contains(body, "20260101T000000Z") || !strings.Contains(body, "20270101T000000Z") {
				t.Errorf("invalid free-busy body: %s", body)
			}
		}
	}
}

func TestStrictPrivateEventsPrivateCompliant(t *testing.T) {
	want := strictPrivateEventsPublicCounters{total: 88, mkcalendars: 1, acl: 2, puts: 4, gets: 22, propfinds: 47, deletes: 5, options: 1, reports: 4, proppatches: 2}
	for _, test := range []struct {
		name  string
		fault string
	}{
		{name: "default need-privileges"},
		{name: "existence hiding and PROPPATCH multistatus", fault: "private-alternate"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPrivateCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, "completed nine PRIVATE denial methods plus repeated GET", want)
			if !strings.Contains(result.Detail, "owner PRIVATE update returned HTTP 201") {
				t.Errorf("detail omitted owner update: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsPrivateSkip(t *testing.T) {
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
		{name: "calendar refused", fault: "private-calendar-refused", detail: "status 403", want: strictPrivateEventsPublicCounters{total: 1, mkcalendars: 1}},
		{name: "PUBLIC control refused", fault: "private-control-refused", detail: "PUBLIC control create returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 16, mkcalendars: 1, acl: 2, puts: 1, gets: 3, propfinds: 7, deletes: 2}},
		{name: "initial ACL refused", fault: "public-acl-refused", detail: "ACL fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 6, mkcalendars: 1, acl: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "free-busy ACL refused", fault: "private-freebusy-acl-refused", detail: "free-busy ACL fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 10, mkcalendars: 1, acl: 2, gets: 1, propfinds: 5, deletes: 1}},
		{name: "PRIVATE baseline refused", fault: "private-baseline-refused", detail: "owner PRIVATE create returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 29, mkcalendars: 1, acl: 2, puts: 2, gets: 8, propfinds: 11, deletes: 4, reports: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPrivateCase(t, fake, cfg)
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsPrivateFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "PUBLIC control GET filtered", fault: "private-control-get-filtered", detail: "PUBLIC control GET changed or filtered", want: strictPrivateEventsPublicCounters{total: 20, mkcalendars: 1, acl: 2, puts: 1, gets: 5, propfinds: 9, deletes: 2}},
		{name: "PUBLIC free-busy control denied", fault: "private-control-freebusy-denied", detail: "PUBLIC free-busy control returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 21, mkcalendars: 1, acl: 2, puts: 1, gets: 5, propfinds: 9, deletes: 2, reports: 1}},
		{name: "PRIVATE baseline filtered", fault: "private-baseline-filtered", detail: "owner PRIVATE create owner read-back owner GET changed hierarchical", want: strictPrivateEventsPublicCounters{total: 32, mkcalendars: 1, acl: 2, puts: 2, gets: 9, propfinds: 13, deletes: 4, reports: 1}},
		{name: "GET accepted", fault: "private-accept-GET", detail: "non-owner PRIVATE GET returned HTTP 200", want: strictPrivateEventsPublicCounters{total: 38, mkcalendars: 1, acl: 2, puts: 2, gets: 11, propfinds: 16, deletes: 4, reports: 1, proppatches: 1}},
		{name: "OPTIONS accepted", fault: "private-accept-OPTIONS", detail: "non-owner PRIVATE OPTIONS returned HTTP 200", want: strictPrivateEventsPublicCounters{total: 43, mkcalendars: 1, acl: 2, puts: 2, gets: 12, propfinds: 19, deletes: 4, options: 1, reports: 1, proppatches: 1}},
		{name: "PROPFIND accepted", fault: "private-accept-PROPFIND", detail: "non-owner PRIVATE PROPFIND returned HTTP 207", want: strictPrivateEventsPublicCounters{total: 48, mkcalendars: 1, acl: 2, puts: 2, gets: 13, propfinds: 23, deletes: 4, options: 1, reports: 1, proppatches: 1}},
		{name: "multiget accepted", fault: "private-accept-multiget", detail: "non-owner PRIVATE REPORT-multiget returned HTTP 207", want: strictPrivateEventsPublicCounters{total: 53, mkcalendars: 1, acl: 2, puts: 2, gets: 14, propfinds: 26, deletes: 4, options: 1, reports: 2, proppatches: 1}},
		{name: "query accepted", fault: "private-accept-query", detail: "non-owner PRIVATE REPORT-query returned HTTP 207", want: strictPrivateEventsPublicCounters{total: 58, mkcalendars: 1, acl: 2, puts: 2, gets: 15, propfinds: 29, deletes: 4, options: 1, reports: 3, proppatches: 1}},
		{name: "free-busy accepted", fault: "private-accept-freebusy", detail: "non-owner PRIVATE REPORT-freebusy returned HTTP 207", want: strictPrivateEventsPublicCounters{total: 63, mkcalendars: 1, acl: 2, puts: 2, gets: 16, propfinds: 32, deletes: 4, options: 1, reports: 4, proppatches: 1}},
		{name: "PUT accepted", fault: "private-accept-PUT", detail: "non-owner PRIVATE PUT returned HTTP 200", want: strictPrivateEventsPublicCounters{total: 68, mkcalendars: 1, acl: 2, puts: 3, gets: 17, propfinds: 35, deletes: 4, options: 1, reports: 4, proppatches: 1}},
		{name: "PROPPATCH accepted", fault: "private-accept-PROPPATCH", detail: "returned partial PROPPATCH success status 200", want: strictPrivateEventsPublicCounters{total: 73, mkcalendars: 1, acl: 2, puts: 3, gets: 18, propfinds: 38, deletes: 4, options: 1, reports: 4, proppatches: 2}},
		{name: "DELETE accepted", fault: "private-accept-DELETE", detail: "non-owner PRIVATE DELETE returned HTTP 204", want: strictPrivateEventsPublicCounters{total: 78, mkcalendars: 1, acl: 2, puts: 3, gets: 19, propfinds: 41, deletes: 5, options: 1, reports: 4, proppatches: 2}},
		{name: "wrong need-privileges target", fault: "private-wrong-need", detail: "does not identify an accepted target", want: strictPrivateEventsPublicCounters{total: 38, mkcalendars: 1, acl: 2, puts: 2, gets: 11, propfinds: 16, deletes: 4, reports: 1, proppatches: 1}},
		{name: "malformed error", fault: "private-malformed-error", detail: "malformed error XML", want: strictPrivateEventsPublicCounters{total: 38, mkcalendars: 1, acl: 2, puts: 2, gets: 11, propfinds: 16, deletes: 4, reports: 1, proppatches: 1}},
		{name: "404 leaks data", fault: "private-leak-404", detail: "leaked PRIVATE marker", want: strictPrivateEventsPublicCounters{total: 38, mkcalendars: 1, acl: 2, puts: 2, gets: 11, propfinds: 16, deletes: 4, reports: 1, proppatches: 1}},
		{name: "partial PROPPATCH", fault: "private-partial-proppatch", detail: "returned partial PROPPATCH success status 200", want: strictPrivateEventsPublicCounters{total: 73, mkcalendars: 1, acl: 2, puts: 3, gets: 18, propfinds: 38, deletes: 4, options: 1, reports: 4, proppatches: 2}},
		{name: "unrequested PROPPATCH property", fault: "private-unrequested-proppatch", detail: "unrequested property DAV: resourcetype", want: strictPrivateEventsPublicCounters{total: 73, mkcalendars: 1, acl: 2, puts: 3, gets: 18, propfinds: 38, deletes: 4, options: 1, reports: 4, proppatches: 2}},
		{name: "owner update refused", fault: "private-owner-update-refused", detail: "owner PRIVATE update returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 82, mkcalendars: 1, acl: 2, puts: 4, gets: 20, propfinds: 43, deletes: 5, options: 1, reports: 4, proppatches: 2}},
		{name: "repeated GET accepted", fault: "private-accept-repeat-GET", detail: "repeated non-owner PRIVATE GET returned HTTP 200", want: strictPrivateEventsPublicCounters{total: 87, mkcalendars: 1, acl: 2, puts: 4, gets: 22, propfinds: 46, deletes: 5, options: 1, reports: 4, proppatches: 2}},
		{name: "membership omitted", fault: "private-membership-omitted", detail: "final membership differs", want: strictPrivateEventsPublicCounters{total: 88, mkcalendars: 1, acl: 2, puts: 4, gets: 22, propfinds: 47, deletes: 5, options: 1, reports: 4, proppatches: 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPrivateCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsPrivateCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "private-cleanup-refused", want: strictPrivateEventsPublicCounters{total: 87, mkcalendars: 1, acl: 2, puts: 4, gets: 21, propfinds: 47, deletes: 5, options: 1, reports: 4, proppatches: 2}, wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual baseline", fault: "private-cleanup-hidden-residual", want: strictPrivateEventsPublicCounters{total: 89, mkcalendars: 1, acl: 2, puts: 4, gets: 22, propfinds: 48, deletes: 5, options: 1, reports: 4, proppatches: 2}, wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPrivateCase(t, fake, strictPrivateEventsPublicDefaultConfig())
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

func TestStrictPrivateEventsPrivateRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.4-private-non-owner-denial"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
