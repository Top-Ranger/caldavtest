package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictPrivateEventsInvalidRunConfig struct {
	token    bool
	calendar bool
}

func runStrictPrivateEventsInvalidCase(t *testing.T, fake *strictPrivateEventsInvalidFake, cfg strictPrivateEventsInvalidRunConfig) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]bool{"calendar-access": true}
	if cfg.token {
		tokens["calendarserver-private-events"] = true
	}
	home := ""
	if cfg.calendar {
		home = "/calendars/alice/"
	}
	features := &discovery.Features{DAVTokens: tokens, HasCalendar: cfg.calendar, CalendarHome: home, CurrentPrincipal: "/principals/alice/"}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 103, FixturePrefixes: []string{"/calendars/alice/"}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.2-invalid-access-properties"}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPrivateEventsInvalidCheckResult(t *testing.T, result harness.Result, fake *strictPrivateEventsInvalidFake, status harness.Status, detail string, want strictPrivateEventsInvalidCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	got, calendars, objects, baseline := fake.snapshot()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if !baseline {
		t.Errorf("unrelated baseline fixtures changed")
	}
	if status != harness.StatusError && (calendars != 0 || objects != 0) {
		t.Errorf("residual dynamic fixtures = %d calendars and %d objects", calendars, objects)
	}
}

func TestStrictPrivateEventsInvalidProbeDocuments(t *testing.T) {
	baselineUID := "baseline@example.invalid"
	baseline := strictPrivateEventsDocument(baselineUID, "PUBLIC")
	for _, probe := range strictPrivateEventsInvalidProbes() {
		for _, mode := range []string{"overwrite", "create"} {
			uid := baselineUID
			if mode == "create" {
				uid = probe.name + "@example.invalid"
			}
			body, err := strictPrivateEventsProbeDocument(probe, baseline, uid)
			if err != nil {
				t.Errorf("%s %s: %v", probe.name, mode, err)
				continue
			}
			name, err := strictPrivateEventsProbeName(body)
			if err != nil || name != probe.name {
				t.Errorf("%s %s classified as %q, %v", probe.name, mode, name, err)
			}
			occurrences, err := strictPrivateEventsAccessOccurrences(body)
			if err != nil || !strictPrivateEventsProbeMatches(probe, occurrences) {
				t.Errorf("%s %s has wrong access occurrences: %+v, %v", probe.name, mode, occurrences, err)
			}
		}
	}
}

func TestStrictPrivateEventsInvalidCompliant(t *testing.T) {
	want := strictPrivateEventsInvalidCounters{total: 82, mkcalendars: 1, puts: 19, gets: 50, propfinds: 1, deletes: 11}
	for _, test := range []struct {
		name       string
		fault      string
		wantStatus string
	}{
		{name: "default", wantStatus: "19j.2 unrecognized-token overwrite returned HTTP 409"},
		{name: "alternate status and namespaces", fault: "invalid-alternate", wantStatus: "19j.2 unrecognized-token overwrite returned HTTP 400"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsInvalidFake(test.fault)
			result := runStrictPrivateEventsInvalidCase(t, fake, strictPrivateEventsInvalidRunConfig{token: true, calendar: true})
			strictPrivateEventsInvalidCheckResult(t, result, fake, harness.StatusPass, "completed nine invalid profiles", want)
			if !strings.Contains(result.Detail, test.wantStatus) {
				t.Errorf("detail omitted actual status %q: %s", test.wantStatus, result.Detail)
			}
			if test.fault == "" && !strings.Contains(result.Detail, "19j.2 duplicate-same overwrite returned HTTP 403") {
				t.Errorf("detail omitted CalDAV validation status: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsInvalidSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		cfg    strictPrivateEventsInvalidRunConfig
		detail string
		want   strictPrivateEventsInvalidCounters
	}{
		{name: "token not advertised", cfg: strictPrivateEventsInvalidRunConfig{calendar: true}, detail: "not advertised"},
		{name: "calendar unavailable", cfg: strictPrivateEventsInvalidRunConfig{token: true}, detail: "not advertised"},
		{name: "calendar refused", fault: "invalid-calendar-refused", cfg: strictPrivateEventsInvalidRunConfig{token: true, calendar: true}, detail: "server refuses fixture", want: strictPrivateEventsInvalidCounters{total: 1, mkcalendars: 1}},
		{name: "baseline refused", fault: "invalid-baseline-refused", cfg: strictPrivateEventsInvalidRunConfig{token: true, calendar: true}, detail: "baseline fixture returned HTTP 403", want: strictPrivateEventsInvalidCounters{total: 7, mkcalendars: 1, puts: 1, gets: 3, deletes: 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsInvalidFake(test.fault)
			result := runStrictPrivateEventsInvalidCase(t, fake, test.cfg)
			strictPrivateEventsInvalidCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsInvalidFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsInvalidCounters
	}{
		{name: "valid baseline filtered", fault: "invalid-baseline-filtered", detail: "valid baseline owner GET changed hierarchical iCalendar data", want: strictPrivateEventsInvalidCounters{total: 8, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "overwrite accepted", fault: "invalid-accept-overwrite", detail: "duplicate-same overwrite: status 200, want non-2xx", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "create accepted", fault: "invalid-accept-create", detail: "attempted creation remains accessible", want: strictPrivateEventsInvalidCounters{total: 16, mkcalendars: 1, puts: 3, gets: 9, deletes: 3}},
		{name: "wrong duplicate precondition", fault: "invalid-wrong-duplicate-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "malformed error", fault: "invalid-malformed-error", detail: "malformed error XML", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "wrong error root", fault: "invalid-wrong-root", detail: "error response root is not DAV:error", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "nested precondition", fault: "invalid-nested-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "refused overwrite mutates", fault: "invalid-mutate-overwrite", detail: "baseline read-back owner GET changed hierarchical iCalendar data", want: strictPrivateEventsInvalidCounters{total: 10, mkcalendars: 1, puts: 2, gets: 5, deletes: 2}},
		{name: "refused create mutates", fault: "invalid-mutate-create", detail: "attempted creation remains accessible", want: strictPrivateEventsInvalidCounters{total: 16, mkcalendars: 1, puts: 3, gets: 9, deletes: 3}},
		{name: "wrong unrecognized precondition", fault: "invalid-wrong-unrecognized-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsInvalidCounters{total: 58, mkcalendars: 1, puts: 14, gets: 35, deletes: 8}},
		{name: "final membership omitted", fault: "invalid-membership-omitted", detail: "final membership", want: strictPrivateEventsInvalidCounters{total: 82, mkcalendars: 1, puts: 19, gets: 50, propfinds: 1, deletes: 11}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsInvalidFake(test.fault)
			result := runStrictPrivateEventsInvalidCase(t, fake, strictPrivateEventsInvalidRunConfig{token: true, calendar: true})
			strictPrivateEventsInvalidCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsInvalidCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsInvalidCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "invalid-cleanup-refused", want: strictPrivateEventsInvalidCounters{total: 81, mkcalendars: 1, puts: 19, gets: 49, propfinds: 1, deletes: 11}, wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual baseline", fault: "invalid-cleanup-hidden-residual", want: strictPrivateEventsInvalidCounters{total: 83, mkcalendars: 1, puts: 19, gets: 50, propfinds: 2, deletes: 11}, wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsInvalidFake(test.fault)
			result := runStrictPrivateEventsInvalidCase(t, fake, strictPrivateEventsInvalidRunConfig{token: true, calendar: true})
			if result.Status != harness.StatusError {
				t.Errorf("status = %s, want ERROR; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "teardown") || !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want teardown and %q", result.Detail, test.detail)
			}
			got, calendars, objects, baseline := fake.snapshot()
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

func TestStrictPrivateEventsInvalidRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.2-invalid-access-properties"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
