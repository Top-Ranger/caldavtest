package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPrivateEventsRestrictedCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.6-restricted-filtering")
}

func strictPrivateEventsRestrictedWant(total, puts, gets, propfinds, deletes, reports int) strictPrivateEventsPublicCounters {
	return strictPrivateEventsPublicCounters{total: total, mkcalendars: 1, acl: 1, puts: puts, gets: gets, propfinds: propfinds, deletes: deletes, reports: reports}
}

func TestStrictPrivateEventsRestrictedCompliant(t *testing.T) {
	want := strictPrivateEventsRestrictedWant(107, 5, 38, 10, 7, 45)
	for _, test := range []struct {
		name  string
		fault string
	}{
		{name: "default", fault: "restricted-default"},
		{name: "reordered filtered components and properties", fault: "restricted-reordered"},
		{name: "component advertisement unavailable", fault: "restricted-components-hidden"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsRestrictedCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, "completed RESTRICTED filtering for 4 component fixtures", want)
		})
	}
}

func TestStrictPrivateEventsRestrictedReducedCoverage(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		want     strictPrivateEventsPublicCounters
		detail   string
		skipNote string
	}{
		{name: "only VEVENT advertised", fault: "restricted-components-restricted", want: strictPrivateEventsRestrictedWant(52, 2, 14, 10, 4, 20), detail: "completed RESTRICTED filtering for 1 component fixtures", skipNote: "VTODO variants skipped: component is not advertised"},
		{name: "VTODO fixture refused", fault: "restricted-vtodo-refused", want: strictPrivateEventsRestrictedWant(92, 5, 32, 10, 7, 36), detail: "completed RESTRICTED filtering for 3 component fixtures", skipNote: "VTODO variants skipped: 19j.6 owner RESTRICTED vtodo create returned HTTP 403"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsRestrictedCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if !strings.Contains(result.Detail, test.skipNote) {
				t.Errorf("detail omitted reduced-coverage note %q: %s", test.skipNote, result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsRestrictedSkip(t *testing.T) {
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
		{name: "calendar refused", fault: "restricted-calendar-refused", detail: "status 403", want: strictPrivateEventsPublicCounters{total: 1, mkcalendars: 1}},
		{name: "ACL refused", fault: "restricted-acl-refused", detail: "read-only ACL fixture returned HTTP 403", want: strictPrivateEventsRestrictedWant(6, 0, 1, 2, 1, 0)},
		{name: "privileges hidden", fault: "restricted-privileges-hidden", detail: "second-user read-only baseline unavailable", want: strictPrivateEventsRestrictedWant(8, 0, 1, 4, 1, 0)},
		{name: "write baseline inconclusive", fault: "restricted-write-granted", detail: "read-only baseline is inconclusive because effective write access is present", want: strictPrivateEventsRestrictedWant(8, 0, 1, 4, 1, 0)},
		{name: "PUBLIC control refused", fault: "restricted-control-refused", detail: "owner PUBLIC public-control create returned HTTP 403", want: strictPrivateEventsRestrictedWant(13, 1, 3, 5, 2, 0)},
		{name: "all RESTRICTED fixtures refused", fault: "restricted-all-refused", detail: "no RESTRICTED component fixtures supported", want: strictPrivateEventsRestrictedWant(37, 5, 14, 5, 7, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsRestrictedCase(t, fake, cfg)
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsRestrictedFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "PUBLIC control GET filtered", fault: "restricted-control-get-filtered", detail: "PUBLIC control GET returned hierarchical data differing", want: strictPrivateEventsRestrictedWant(15, 1, 5, 5, 2, 0)},
		{name: "PUBLIC control query omitted", fault: "restricted-control-query-omitted", detail: "PUBLIC control SUMMARY query response count = 0", want: strictPrivateEventsRestrictedWant(16, 1, 5, 5, 2, 1)},
		{name: "owner baseline filtered", fault: "restricted-owner-baseline-filtered", detail: "owner RESTRICTED vevent create read-back owner GET changed hierarchical data", want: strictPrivateEventsRestrictedWant(26, 2, 9, 5, 4, 4)},
		{name: "component advertisement malformed", fault: "restricted-components-malformed", detail: "supported-component discovery failed: supported-calendar-component-set is empty", want: strictPrivateEventsRestrictedWant(9, 0, 1, 5, 1, 0)},
		{name: "GET unfiltered", fault: "restricted-unfiltered-GET", detail: "VEVENT GET returned data outside the RESTRICTED allowlist", want: strictPrivateEventsRestrictedWant(44, 5, 19, 7, 7, 4)},
		{name: "GET overfiltered", fault: "restricted-overfiltered-GET", detail: "VEVENT GET returned hierarchical data differing", want: strictPrivateEventsRestrictedWant(44, 5, 19, 7, 7, 4)},
		{name: "GET allowed fields overfiltered", fault: "restricted-overfiltered-allowed-GET", detail: "VEVENT GET returned hierarchical data differing", want: strictPrivateEventsRestrictedWant(44, 5, 19, 7, 7, 4)},
		{name: "multiget unfiltered", fault: "restricted-unfiltered-MULTIGET", detail: "calendar-multiget vevent returned data outside the RESTRICTED allowlist", want: strictPrivateEventsRestrictedWant(52, 5, 26, 7, 7, 5)},
		{name: "multiget overfiltered", fault: "restricted-overfiltered-MULTIGET", detail: "calendar-multiget vevent returned hierarchical data differing", want: strictPrivateEventsRestrictedWant(52, 5, 26, 7, 7, 5)},
		{name: "multiget object omitted", fault: "restricted-multiget-missing-object", detail: "calendar-multiget response count = 3, want 4", want: strictPrivateEventsRestrictedWant(52, 5, 26, 7, 7, 5)},
		{name: "multiget data omitted", fault: "restricted-missing-data-MULTIGET", detail: "calendar-multiget returned 0 successful calendar-data values", want: strictPrivateEventsRestrictedWant(52, 5, 26, 7, 7, 5)},
		{name: "query unfiltered", fault: "restricted-unfiltered-QUERY", detail: "all-components query vevent returned data outside the RESTRICTED allowlist", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "query overfiltered", fault: "restricted-overfiltered-QUERY", detail: "all-components query vevent returned hierarchical data differing", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "query objects omitted", fault: "restricted-query-missing-object", detail: "all-components query response count = 0, want 4", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "query data omitted", fault: "restricted-missing-data-QUERY", detail: "all-components query returned 0 successful calendar-data values", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "query malformed", fault: "restricted-malformed-QUERY", detail: "all-components query returned malformed XML", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "query duplicate response", fault: "restricted-duplicate-QUERY", detail: "all-components query returned duplicate response href", want: strictPrivateEventsRestrictedWant(57, 5, 30, 7, 7, 6)},
		{name: "allowed component omitted", fault: "restricted-query-allowed-component-omitted", detail: "allowed VEVENT component query response count = 0", want: strictPrivateEventsRestrictedWant(60, 5, 30, 7, 7, 9)},
		{name: "allowed property omitted", fault: "restricted-query-allowed-property-omitted", detail: "allowed VEVENT UID query response count = 0", want: strictPrivateEventsRestrictedWant(61, 5, 30, 7, 7, 10)},
		{name: "allowed parameter omitted", fault: "restricted-query-allowed-parameter-omitted", detail: "allowed VEVENT parameter query response count = 0", want: strictPrivateEventsRestrictedWant(62, 5, 30, 7, 7, 11)},
		{name: "allowed SUMMARY omitted", fault: "restricted-query-allowed-summary-omitted", detail: "allowed VEVENT SUMMARY query response count = 0", want: strictPrivateEventsRestrictedWant(63, 5, 30, 7, 7, 12)},
		{name: "allowed LOCATION omitted", fault: "restricted-query-allowed-location-omitted", detail: "allowed VEVENT LOCATION query response count = 0", want: strictPrivateEventsRestrictedWant(65, 5, 30, 7, 7, 14)},
		{name: "forbidden component matched", fault: "restricted-query-forbidden-component-match", detail: "forbidden VALARM component query response count = 2, want 0", want: strictPrivateEventsRestrictedWant(94, 5, 30, 7, 7, 43)},
		{name: "forbidden property matched", fault: "restricted-query-forbidden-property-match", detail: "forbidden VCALENDAR METHOD query response count = 4, want 0", want: strictPrivateEventsRestrictedWant(59, 5, 30, 7, 7, 8)},
		{name: "forbidden parameter matched", fault: "restricted-query-forbidden-parameter-match", detail: "forbidden VEVENT parameter query response count = 1, want 0", want: strictPrivateEventsRestrictedWant(68, 5, 30, 7, 7, 17)},
		{name: "VFREEBUSY SUMMARY matched", fault: "restricted-query-forbidden-vfreebusy-summary-match", detail: "forbidden VFREEBUSY SUMMARY query response count = 1, want 0", want: strictPrivateEventsRestrictedWant(89, 5, 30, 7, 7, 38)},
		{name: "VFREEBUSY LOCATION parameter matched", fault: "restricted-query-forbidden-vfreebusy-location-parameter-match", detail: "forbidden VFREEBUSY LOCATION parameter query response count = 1, want 0", want: strictPrivateEventsRestrictedWant(91, 5, 30, 7, 7, 40)},
		{name: "VJOURNAL LOCATION matched", fault: "restricted-query-forbidden-vjournal-location-match", detail: "forbidden VJOURNAL LOCATION query response count = 1, want 0", want: strictPrivateEventsRestrictedWant(83, 5, 30, 7, 7, 32)},
		{name: "free-busy unfiltered", fault: "restricted-unfiltered-FREEBUSY", detail: "free-busy-query returned data outside the RESTRICTED allowlist", want: strictPrivateEventsRestrictedWant(99, 5, 34, 7, 7, 44)},
		{name: "free-busy empty", fault: "restricted-freebusy-empty", detail: "free-busy-query returned no VFREEBUSY FREEBUSY property", want: strictPrivateEventsRestrictedWant(99, 5, 34, 7, 7, 44)},
		{name: "owner REPORT filtered", fault: "restricted-owner-report-filtered", detail: "owner RESTRICTED full-data multiget response validation failed", want: strictPrivateEventsRestrictedWant(104, 5, 38, 7, 7, 45)},
		{name: "ACL changed", fault: "restricted-acl-change", detail: "after RESTRICTED fixture creation ACL changed the ACL baseline", want: strictPrivateEventsRestrictedWant(42, 5, 18, 6, 7, 4)},
		{name: "read privilege lost", fault: "restricted-privileges-lost", detail: "after RESTRICTED fixture creation effective read = false and write = false", want: strictPrivateEventsRestrictedWant(43, 5, 18, 7, 7, 4)},
		{name: "membership omitted", fault: "restricted-membership-omitted", detail: "final membership count = 0, want 4", want: strictPrivateEventsRestrictedWant(107, 5, 38, 10, 7, 45)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsRestrictedCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsRestrictedCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "restricted-cleanup-refused", want: strictPrivateEventsRestrictedWant(106, 5, 37, 10, 7, 45), wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual object", fault: "restricted-cleanup-hidden-residual", want: strictPrivateEventsRestrictedWant(108, 5, 38, 11, 7, 45), wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsRestrictedCase(t, fake, strictPrivateEventsPublicDefaultConfig())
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

func TestStrictPrivateEventsRestrictedRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.6-restricted-filtering"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
