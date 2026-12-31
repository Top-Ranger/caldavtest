package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPrivateEventsNonPublicCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.3-non-owner-non-public")
}

func TestStrictPrivateEventsNonPublicDocuments(t *testing.T) {
	baselineUID := "baseline@example.invalid"
	baseline := strictPrivateEventsDocument(baselineUID, "PUBLIC")
	for _, value := range []string{"PUBLIC", "PRIVATE", "CONFIDENTIAL", "RESTRICTED"} {
		for _, mode := range []string{"overwrite", "create"} {
			uid := baselineUID
			if mode == "create" {
				uid = strings.ToLower(value) + "@example.invalid"
			}
			body, err := strictPrivateEventsAccessValueDocument(baseline, uid, value)
			if err != nil {
				t.Errorf("%s %s: %v", value, mode, err)
				continue
			}
			occurrences, err := strictPrivateEventsAccessOccurrences(body)
			if err != nil || len(occurrences) != 1 || occurrences[0].path != "VCALENDAR" || occurrences[0].value != value {
				t.Errorf("%s %s occurrences = %+v, %v", value, mode, occurrences, err)
			}
		}
	}
}

func TestStrictPrivateEventsNonPublicCompliant(t *testing.T) {
	want := strictPrivateEventsPublicCounters{total: 64, mkcalendars: 1, acl: 1, puts: 9, gets: 24, propfinds: 23, deletes: 6}
	for _, test := range []struct {
		name       string
		fault      string
		wantStatus string
	}{
		{name: "default", wantStatus: "19j.3 non-owner PRIVATE overwrite returned HTTP 403"},
		{name: "alternate status and namespaces", fault: "nonpublic-alternate", wantStatus: "19j.3 non-owner PRIVATE overwrite returned HTTP 400"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsNonPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, "completed PRIVATE, CONFIDENTIAL, and RESTRICTED", want)
			if !strings.Contains(result.Detail, test.wantStatus) {
				t.Errorf("detail omitted actual status %q: %s", test.wantStatus, result.Detail)
			}
			if !strings.Contains(result.Detail, "final non-owner PUBLIC overwrite control returned HTTP 200") {
				t.Errorf("detail omitted successful final PUBLIC control: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsNonPublicSkip(t *testing.T) {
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
		{name: "calendar refused", fault: "nonpublic-calendar-refused", detail: "server refuses fixture", want: strictPrivateEventsPublicCounters{total: 1, mkcalendars: 1}},
		{name: "ACL refused", fault: "public-acl-refused", detail: "ACL fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 6, mkcalendars: 1, acl: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "baseline privileges hidden", fault: "public-privileges-hidden", detail: "second-user baseline privileges unavailable", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
		{name: "baseline refused", fault: "nonpublic-baseline-refused", detail: "baseline fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 12, mkcalendars: 1, acl: 1, puts: 1, gets: 3, propfinds: 4, deletes: 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsNonPublicCase(t, fake, cfg)
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsNonPublicFailures(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		detail    string
		want      strictPrivateEventsPublicCounters
		mutations int
	}{
		{name: "valid baseline filtered", fault: "nonpublic-baseline-filtered", detail: "owner PUBLIC baseline owner GET changed hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 13, mkcalendars: 1, acl: 1, puts: 1, gets: 4, propfinds: 4, deletes: 2}},
		{name: "PUBLIC create control refused", fault: "nonpublic-public-create-refused", detail: "non-owner PUBLIC create control returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 22, mkcalendars: 1, acl: 1, puts: 2, gets: 7, propfinds: 8, deletes: 3}},
		{name: "non-PUBLIC overwrite accepted", fault: "nonpublic-accept-overwrite", detail: "non-owner PRIVATE overwrite: status 200, want non-2xx", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 10, deletes: 3}},
		{name: "non-PUBLIC create accepted", fault: "nonpublic-accept-create", detail: "attempted creation remains accessible", want: strictPrivateEventsPublicCounters{total: 34, mkcalendars: 1, acl: 1, puts: 4, gets: 12, propfinds: 12, deletes: 4}},
		{name: "wrong precondition", fault: "nonpublic-wrong-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 10, deletes: 3}},
		{name: "malformed error", fault: "nonpublic-malformed-error", detail: "malformed error XML", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 10, deletes: 3}},
		{name: "refused overwrite mutates", fault: "nonpublic-mutate-overwrite", detail: "baseline read-back owner GET changed hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 10, deletes: 3}, mutations: 1},
		{name: "refused create mutates", fault: "nonpublic-mutate-create", detail: "attempted creation remains accessible", want: strictPrivateEventsPublicCounters{total: 34, mkcalendars: 1, acl: 1, puts: 4, gets: 12, propfinds: 12, deletes: 4}, mutations: 1},
		{name: "rejected store changes ACL", fault: "nonpublic-acl-change", detail: "state ACL changed the ACL baseline", want: strictPrivateEventsPublicCounters{total: 25, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 9, deletes: 3}},
		{name: "rejected create changes privileges", fault: "nonpublic-privilege-change", detail: "changed the effective privilege baseline", want: strictPrivateEventsPublicCounters{total: 34, mkcalendars: 1, acl: 1, puts: 4, gets: 12, propfinds: 12, deletes: 4}},
		{name: "final PUBLIC overwrite refused", fault: "nonpublic-public-overwrite-refused", detail: "final non-owner PUBLIC overwrite control returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 62, mkcalendars: 1, acl: 1, puts: 9, gets: 23, propfinds: 22, deletes: 6}},
		{name: "final membership omitted", fault: "nonpublic-membership-omitted", detail: "final membership", want: strictPrivateEventsPublicCounters{total: 64, mkcalendars: 1, acl: 1, puts: 9, gets: 24, propfinds: 23, deletes: 6}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsNonPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			_, _, _, _, mutations := fake.snapshot()
			if mutations != test.mutations {
				t.Errorf("refused mutations = %d, want %d", mutations, test.mutations)
			}
		})
	}
}

func TestStrictPrivateEventsNonPublicCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "nonpublic-cleanup-refused", want: strictPrivateEventsPublicCounters{total: 63, mkcalendars: 1, acl: 1, puts: 9, gets: 23, propfinds: 23, deletes: 6}, wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual baseline", fault: "nonpublic-cleanup-hidden-residual", want: strictPrivateEventsPublicCounters{total: 65, mkcalendars: 1, acl: 1, puts: 9, gets: 24, propfinds: 24, deletes: 6}, wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsNonPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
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

func TestStrictPrivateEventsNonPublicRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.3-non-owner-non-public"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
