package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPrivateEventsConfidentialCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.5-confidential-filtering")
}

func TestStrictPrivateEventsConfidentialCompliant(t *testing.T) {
	want := strictPrivateEventsPublicCounters{total: 93, mkcalendars: 1, acl: 1, puts: 5, gets: 38, propfinds: 10, deletes: 7, reports: 31}
	for _, test := range []struct {
		name  string
		fault string
	}{
		{name: "default"},
		{name: "reordered filtered components and properties", fault: "confidential-reordered"},
		{name: "component advertisement unavailable", fault: "confidential-components-hidden"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsConfidentialCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, "completed CONFIDENTIAL filtering for 4 component fixtures", want)
		})
	}
}

func TestStrictPrivateEventsConfidentialReducedCoverage(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		want     strictPrivateEventsPublicCounters
		detail   string
		skipNote string
	}{
		{name: "only VEVENT advertised", fault: "confidential-components-restricted", want: strictPrivateEventsPublicCounters{total: 48, mkcalendars: 1, acl: 1, puts: 2, gets: 14, propfinds: 10, deletes: 4, reports: 16}, detail: "completed CONFIDENTIAL filtering for 1 component fixtures", skipNote: "VTODO variants skipped: component is not advertised"},
		{name: "VTODO fixture refused", fault: "confidential-vtodo-refused", want: strictPrivateEventsPublicCounters{total: 82, mkcalendars: 1, acl: 1, puts: 5, gets: 32, propfinds: 10, deletes: 7, reports: 26}, detail: "completed CONFIDENTIAL filtering for 3 component fixtures", skipNote: "VTODO variants skipped: 19j.5 owner CONFIDENTIAL vtodo create returned HTTP 403"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsConfidentialCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if !strings.Contains(result.Detail, test.skipNote) {
				t.Errorf("detail omitted reduced-coverage note %q: %s", test.skipNote, result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsConfidentialSkip(t *testing.T) {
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
		{name: "calendar refused", fault: "confidential-calendar-refused", detail: "status 403", want: strictPrivateEventsPublicCounters{total: 1, mkcalendars: 1}},
		{name: "ACL refused", fault: "confidential-acl-refused", detail: "read-only ACL fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 6, mkcalendars: 1, acl: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "privileges hidden", fault: "confidential-privileges-hidden", detail: "second-user read-only baseline unavailable", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
		{name: "write baseline inconclusive", fault: "confidential-write-granted", detail: "read-only baseline is inconclusive because effective write access is present", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
		{name: "PUBLIC control refused", fault: "confidential-control-refused", detail: "owner PUBLIC public-control create returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 13, mkcalendars: 1, acl: 1, puts: 1, gets: 3, propfinds: 5, deletes: 2}},
		{name: "all CONFIDENTIAL fixtures refused", fault: "confidential-all-refused", detail: "no CONFIDENTIAL component fixtures supported", want: strictPrivateEventsPublicCounters{total: 37, mkcalendars: 1, acl: 1, puts: 5, gets: 14, propfinds: 5, deletes: 7, reports: 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsConfidentialCase(t, fake, cfg)
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsConfidentialFailures(t *testing.T) {
	full := func(total, gets, propfinds, reports int) strictPrivateEventsPublicCounters {
		return strictPrivateEventsPublicCounters{total: total, mkcalendars: 1, acl: 1, puts: 5, gets: gets, propfinds: propfinds, deletes: 7, reports: reports}
	}
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "PUBLIC control GET filtered", fault: "confidential-control-get-filtered", detail: "PUBLIC control GET returned hierarchical data differing", want: strictPrivateEventsPublicCounters{total: 15, mkcalendars: 1, acl: 1, puts: 1, gets: 5, propfinds: 5, deletes: 2}},
		{name: "PUBLIC control query omitted", fault: "confidential-control-query-omitted", detail: "PUBLIC control SUMMARY query response count = 0", want: strictPrivateEventsPublicCounters{total: 16, mkcalendars: 1, acl: 1, puts: 1, gets: 5, propfinds: 5, deletes: 2, reports: 1}},
		{name: "owner baseline filtered", fault: "confidential-owner-baseline-filtered", detail: "owner CONFIDENTIAL vevent create read-back owner GET changed hierarchical data", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 2, gets: 9, propfinds: 5, deletes: 4, reports: 4}},
		{name: "component advertisement malformed", fault: "confidential-components-malformed", detail: "supported-component discovery failed: supported-calendar-component-set is empty", want: strictPrivateEventsPublicCounters{total: 9, mkcalendars: 1, acl: 1, gets: 1, propfinds: 5, deletes: 1}},
		{name: "GET unfiltered", fault: "confidential-unfiltered-GET", detail: "VEVENT GET returned data outside the CONFIDENTIAL allowlist", want: full(44, 19, 7, 4)},
		{name: "GET overfiltered", fault: "confidential-overfiltered-GET", detail: "VEVENT GET returned hierarchical data differing", want: full(44, 19, 7, 4)},
		{name: "multiget unfiltered", fault: "confidential-unfiltered-MULTIGET", detail: "calendar-multiget vevent returned data outside the CONFIDENTIAL allowlist", want: full(52, 26, 7, 5)},
		{name: "multiget overfiltered", fault: "confidential-overfiltered-MULTIGET", detail: "calendar-multiget vevent returned hierarchical data differing", want: full(52, 26, 7, 5)},
		{name: "multiget object omitted", fault: "confidential-multiget-missing-object", detail: "calendar-multiget response count = 3, want 4", want: full(52, 26, 7, 5)},
		{name: "multiget data omitted", fault: "confidential-missing-data-MULTIGET", detail: "calendar-multiget returned 0 successful calendar-data values", want: full(52, 26, 7, 5)},
		{name: "query unfiltered", fault: "confidential-unfiltered-QUERY", detail: "all-components query vevent returned data outside the CONFIDENTIAL allowlist", want: full(57, 30, 7, 6)},
		{name: "query overfiltered", fault: "confidential-overfiltered-QUERY", detail: "all-components query vevent returned hierarchical data differing", want: full(57, 30, 7, 6)},
		{name: "query objects omitted", fault: "confidential-query-missing-object", detail: "all-components query response count = 0, want 4", want: full(57, 30, 7, 6)},
		{name: "query data omitted", fault: "confidential-missing-data-QUERY", detail: "all-components query returned 0 successful calendar-data values", want: full(57, 30, 7, 6)},
		{name: "query malformed", fault: "confidential-malformed-QUERY", detail: "all-components query returned malformed XML", want: full(57, 30, 7, 6)},
		{name: "query duplicate response", fault: "confidential-duplicate-QUERY", detail: "all-components query returned duplicate response href", want: full(57, 30, 7, 6)},
		{name: "allowed component omitted", fault: "confidential-query-allowed-component-omitted", detail: "allowed VEVENT component query response count = 0, want 1", want: full(60, 30, 7, 9)},
		{name: "allowed property omitted", fault: "confidential-query-allowed-property-omitted", detail: "allowed VEVENT UID query response count = 0, want 1", want: full(61, 30, 7, 10)},
		{name: "allowed parameter omitted", fault: "confidential-query-allowed-parameter-omitted", detail: "allowed VEVENT parameter query response count = 0, want 1", want: full(62, 30, 7, 11)},
		{name: "forbidden component matched", fault: "confidential-query-forbidden-component-match", detail: "forbidden VALARM component query response count = 1, want 0", want: full(80, 30, 7, 29)},
		{name: "forbidden property matched", fault: "confidential-query-forbidden-property-match", detail: "forbidden VCALENDAR METHOD query response count = 4, want 0", want: full(59, 30, 7, 8)},
		{name: "forbidden parameter matched", fault: "confidential-query-forbidden-parameter-match", detail: "forbidden VEVENT parameter query response count = 1, want 0", want: full(64, 30, 7, 13)},
		{name: "free-busy unfiltered", fault: "confidential-unfiltered-FREEBUSY", detail: "free-busy-query returned data outside the CONFIDENTIAL allowlist", want: full(85, 34, 7, 30)},
		{name: "free-busy empty", fault: "confidential-freebusy-empty", detail: "free-busy-query returned no VFREEBUSY FREEBUSY property", want: full(85, 34, 7, 30)},
		{name: "owner REPORT filtered", fault: "confidential-owner-report-filtered", detail: "owner CONFIDENTIAL full-data multiget response validation failed", want: full(90, 38, 7, 31)},
		{name: "ACL changed", fault: "confidential-acl-change", detail: "after CONFIDENTIAL fixture creation ACL changed the ACL baseline", want: full(42, 18, 6, 4)},
		{name: "read privilege lost", fault: "confidential-privileges-lost", detail: "after CONFIDENTIAL fixture creation effective read = false and write = false", want: full(43, 18, 7, 4)},
		{name: "membership omitted", fault: "confidential-membership-omitted", detail: "final membership count = 0, want 4", want: full(93, 38, 10, 31)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsConfidentialCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsConfidentialCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "confidential-cleanup-refused", want: strictPrivateEventsPublicCounters{total: 92, mkcalendars: 1, acl: 1, puts: 5, gets: 37, propfinds: 10, deletes: 7, reports: 31}, wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual object", fault: "confidential-cleanup-hidden-residual", want: strictPrivateEventsPublicCounters{total: 94, mkcalendars: 1, acl: 1, puts: 5, gets: 38, propfinds: 11, deletes: 7, reports: 31}, wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsConfidentialCase(t, fake, strictPrivateEventsPublicDefaultConfig())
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

func TestStrictPrivateEventsConfidentialRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.5-confidential-filtering"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
