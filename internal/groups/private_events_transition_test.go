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

type strictPrivateEventsTransitionRunConfig struct {
	token      bool
	acl        bool
	secondUser bool
	client2    bool
	scheduling bool
}

func strictPrivateEventsTransitionDefaultConfig() strictPrivateEventsTransitionRunConfig {
	return strictPrivateEventsTransitionRunConfig{token: true, acl: true, secondUser: true, client2: true, scheduling: true}
}

func runStrictPrivateEventsTransitionCase(t *testing.T, fake *strictPrivateEventsTransitionFake, cfg strictPrivateEventsTransitionRunConfig) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var cl2 *client.Client
	if cfg.client2 {
		cl2, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]bool{"calendar-access": true}
	if cfg.token {
		tokens["calendarserver-private-events"] = true
	}
	if cfg.acl {
		tokens["acl"] = true
	}
	features := &discovery.Features{
		DAVTokens: tokens, HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: "/principals/alice/",
		HasACL: cfg.acl, HasSecondUser: cfg.secondUser,
	}
	if cfg.scheduling {
		features.ScheduleOutboxURL = strictPrivateEventsTransitionOutbox
		features.ScheduleInboxURL = strictPrivateEventsTransitionInbox
		features.CalendarUserAddresses = []string{"mailto:alice@example.test"}
	}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 102, FixturePrefixes: []string{"/calendars/alice/"}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.7-access-transfer-owner-scheduling"}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPrivateEventsTransitionCheckResult(t *testing.T, result harness.Result, fake *strictPrivateEventsTransitionFake, status harness.Status, detail string, want strictPrivateEventsTransitionCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	got, calendars, objects, messages, baseline := fake.snapshot()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if !baseline {
		t.Errorf("unrelated calendar, object, or scheduling baselines changed")
	}
	if status != harness.StatusError && (calendars != 0 || objects != 0 || messages != 0) {
		t.Errorf("residual fixtures = %d calendars, %d objects, %d messages", calendars, objects, messages)
	}
}

func strictPrivateEventsTransitionWant(total, mkcalendars, acl, puts, gets, propfinds, deletes, copies, moves, posts, proppatches int) strictPrivateEventsTransitionCounters {
	return strictPrivateEventsTransitionCounters{total: total, mkcalendars: mkcalendars, acl: acl, puts: puts, gets: gets, propfinds: propfinds, deletes: deletes, copies: copies, moves: moves, posts: posts, proppatches: proppatches}
}

func TestStrictPrivateEventsTransitionCompliant(t *testing.T) {
	want := strictPrivateEventsTransitionWant(215, 2, 2, 13, 82, 98, 11, 2, 2, 1, 2)
	for _, test := range []struct {
		name  string
		fault string
	}{
		{name: "default", fault: "transition-default"},
		{name: "alternate statuses and existence hiding", fault: "transition-alternate"},
		{name: "hidden PRIVATE privileges", fault: "transition-hidden-private"},
		{name: "reordered hierarchical data", fault: "transition-reordered"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsTransitionFake(test.fault)
			result := runStrictPrivateEventsTransitionCase(t, fake, strictPrivateEventsTransitionDefaultConfig())
			strictPrivateEventsTransitionCheckResult(t, result, fake, harness.StatusPass, "completed access transitions", want)
		})
	}
}

func TestStrictPrivateEventsTransitionSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		mutate func(*strictPrivateEventsTransitionRunConfig)
		detail string
		want   strictPrivateEventsTransitionCounters
	}{
		{name: "token not advertised", mutate: func(cfg *strictPrivateEventsTransitionRunConfig) { cfg.token = false }, detail: "not advertised", want: strictPrivateEventsTransitionCounters{}},
		{name: "ACL not advertised", mutate: func(cfg *strictPrivateEventsTransitionRunConfig) { cfg.acl = false }, detail: "not advertised", want: strictPrivateEventsTransitionCounters{}},
		{name: "second user not advertised", mutate: func(cfg *strictPrivateEventsTransitionRunConfig) { cfg.secondUser = false }, detail: "not advertised", want: strictPrivateEventsTransitionCounters{}},
		{name: "second client unavailable", mutate: func(cfg *strictPrivateEventsTransitionRunConfig) { cfg.client2 = false }, detail: "second user is unavailable", want: strictPrivateEventsTransitionCounters{}},
		{name: "scheduling not advertised", mutate: func(cfg *strictPrivateEventsTransitionRunConfig) { cfg.scheduling = false }, detail: "not advertised", want: strictPrivateEventsTransitionCounters{}},
		{name: "calendar refused", fault: "transition-calendar-refused", detail: "status 403", want: strictPrivateEventsTransitionWant(1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0)},
		{name: "ACL refused", fault: "transition-acl-refused", detail: "ACL fixture returned HTTP 403", want: strictPrivateEventsTransitionWant(6, 1, 1, 0, 1, 2, 1, 0, 0, 0, 0)},
		{name: "owner hidden", fault: "transition-owner-hidden", detail: "DAV:owner unavailable with HTTP 404", want: strictPrivateEventsTransitionWant(5, 1, 0, 0, 1, 2, 1, 0, 0, 0, 0)},
		{name: "privileges hidden", fault: "transition-privileges-hidden", detail: "second-user baseline privileges unavailable", want: strictPrivateEventsTransitionWant(8, 1, 1, 0, 1, 4, 1, 0, 0, 0, 0)},
		{name: "address missing", fault: "transition-address-missing", detail: "second-user calendar address or scheduling Inbox is unavailable", want: strictPrivateEventsTransitionWant(22, 2, 2, 0, 2, 14, 2, 0, 0, 0, 0)},
		{name: "inbox missing", fault: "transition-inbox-missing", detail: "second-user calendar address or scheduling Inbox is unavailable", want: strictPrivateEventsTransitionWant(22, 2, 2, 0, 2, 14, 2, 0, 0, 0, 0)},
		{name: "owner store refused", fault: "transition-store-refused", detail: "transition PUBLIC owner PUT returned HTTP 403", want: strictPrivateEventsTransitionWant(44, 2, 2, 1, 13, 23, 3, 0, 0, 0, 0)},
		{name: "scheduling collection refused", fault: "transition-schedule-refused", detail: "scheduling collection /calendars/alice/outbox/ unavailable with HTTP 403", want: strictPrivateEventsTransitionWant(23, 2, 2, 0, 2, 15, 2, 0, 0, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsTransitionDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsTransitionFake(test.fault)
			result := runStrictPrivateEventsTransitionCase(t, fake, cfg)
			strictPrivateEventsTransitionCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsTransitionFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsTransitionCounters
	}{
		{name: "PRIVATE write granted", fault: "transition-private-write-granted", detail: "effective read = false and write = true", want: strictPrivateEventsTransitionWant(54, 2, 2, 2, 16, 29, 3, 0, 0, 0, 0)},
		{name: "PRIVATE GET allowed", fault: "transition-private-get-allowed", detail: "leaked PRIVATE marker", want: strictPrivateEventsTransitionWant(55, 2, 2, 2, 17, 29, 3, 0, 0, 0, 0)},
		{name: "partial write granted", fault: "transition-partial-write-granted", detail: "transition to CONFIDENTIAL effective read = true and write = true", want: strictPrivateEventsTransitionWant(60, 2, 2, 3, 18, 32, 3, 0, 0, 0, 0)},
		{name: "CONFIDENTIAL GET unfiltered", fault: "transition-confidential-unfiltered", detail: "outside the CONFIDENTIAL allowlist", want: strictPrivateEventsTransitionWant(61, 2, 2, 3, 19, 32, 3, 0, 0, 0, 0)},
		{name: "RESTRICTED GET unfiltered", fault: "transition-restricted-unfiltered", detail: "outside the RESTRICTED allowlist", want: strictPrivateEventsTransitionWant(67, 2, 2, 4, 21, 35, 3, 0, 0, 0, 0)},
		{name: "PUBLIC restoration stale", fault: "transition-public-stale-private", detail: "transition to PUBLIC effective read = false and write = false", want: strictPrivateEventsTransitionWant(72, 2, 2, 5, 22, 38, 3, 0, 0, 0, 0)},
		{name: "owner read filtered", fault: "transition-owner-filtered", detail: "owner GET changed hierarchical data", want: strictPrivateEventsTransitionWant(59, 2, 2, 3, 18, 31, 3, 0, 0, 0, 0)},
		{name: "destination ACL stale", fault: "transition-stale-destination-acl", detail: "overwritten destination effective read = true and write = true", want: strictPrivateEventsTransitionWant(95, 2, 2, 7, 32, 46, 5, 1, 0, 0, 0)},
		{name: "transfer wrong success status", fault: "transition-transfer-201", detail: "existing-destination overwrite returned HTTP 201, want 204", want: strictPrivateEventsTransitionWant(92, 2, 2, 7, 30, 45, 5, 1, 0, 0, 0)},
		{name: "COPY source removed", fault: "transition-copy-source-removed", detail: "source preservation owner GET returned HTTP 404", want: strictPrivateEventsTransitionWant(94, 2, 2, 7, 32, 45, 5, 1, 0, 0, 0)},
		{name: "MOVE source remains", fault: "transition-move-source-remains", detail: "MOVE source remains accessible", want: strictPrivateEventsTransitionWant(144, 2, 2, 11, 52, 65, 9, 2, 1, 0, 0)},
		{name: "transfer refused", fault: "transition-transfer-refused", detail: "existing-destination overwrite returned HTTP 403, want 204", want: strictPrivateEventsTransitionWant(92, 2, 2, 7, 30, 45, 5, 1, 0, 0, 0)},
		{name: "malformed scheduling baseline", fault: "transition-schedule-malformed", detail: "returned malformed XML", want: strictPrivateEventsTransitionWant(23, 2, 2, 0, 2, 15, 2, 0, 0, 0, 0)},
		{name: "owner set allowed", fault: "transition-owner-set-allowed", detail: "unauthorized DAV:owner set read-back changed DAV:owner", want: strictPrivateEventsTransitionWant(178, 2, 2, 13, 63, 82, 11, 2, 2, 0, 1)},
		{name: "owner refused but mutated", fault: "transition-owner-refused-mutation", detail: "unauthorized DAV:owner set read-back changed DAV:owner", want: strictPrivateEventsTransitionWant(178, 2, 2, 13, 63, 82, 11, 2, 2, 0, 1)},
		{name: "owner remove allowed", fault: "transition-owner-remove-allowed", detail: "unauthorized DAV:owner remove read-back changed DAV:owner", want: strictPrivateEventsTransitionWant(181, 2, 2, 13, 63, 84, 11, 2, 2, 0, 2)},
		{name: "scheduling POST accepted", fault: "transition-post-accepted", detail: "status 201, want non-2xx", want: strictPrivateEventsTransitionWant(188, 2, 2, 13, 66, 87, 11, 2, 2, 1, 2)},
		{name: "accepted POST sends message", fault: "transition-post-accepted-message", detail: "changed scheduling membership or message bodies", want: strictPrivateEventsTransitionWant(192, 2, 2, 13, 69, 87, 12, 2, 2, 1, 2)},
		{name: "wrong scheduling error root", fault: "transition-post-wrong-root", detail: "error response root is not DAV:error", want: strictPrivateEventsTransitionWant(188, 2, 2, 13, 66, 87, 11, 2, 2, 1, 2)},
		{name: "wrong scheduling precondition", fault: "transition-post-wrong-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsTransitionWant(188, 2, 2, 13, 66, 87, 11, 2, 2, 1, 2)},
		{name: "nested scheduling precondition", fault: "transition-post-nested-precondition", detail: "DAV:error missing direct child", want: strictPrivateEventsTransitionWant(188, 2, 2, 13, 66, 87, 11, 2, 2, 1, 2)},
		{name: "rejected POST sends message", fault: "transition-post-message-only", detail: "after scheduling POST changed scheduling membership or message bodies", want: strictPrivateEventsTransitionWant(192, 2, 2, 13, 69, 87, 12, 2, 2, 1, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsTransitionFake(test.fault)
			result := runStrictPrivateEventsTransitionCase(t, fake, strictPrivateEventsTransitionDefaultConfig())
			strictPrivateEventsTransitionCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsTransitionCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateEventsTransitionCounters
		wantCalendars int
		wantObjects   int
	}{
		{name: "calendar cleanup refused", fault: "transition-cleanup-refused", detail: "status 403", want: strictPrivateEventsTransitionWant(214, 2, 2, 13, 81, 98, 11, 2, 2, 1, 2), wantCalendars: 1},
		{name: "DELETE hides residual object", fault: "transition-cleanup-hidden-residual", detail: "GET status 200, PROPFIND status 207", want: strictPrivateEventsTransitionWant(216, 2, 2, 13, 82, 99, 11, 2, 2, 1, 2), wantObjects: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsTransitionFake(test.fault)
			result := runStrictPrivateEventsTransitionCase(t, fake, strictPrivateEventsTransitionDefaultConfig())
			strictPrivateEventsTransitionCheckResult(t, result, fake, harness.StatusError, test.detail, test.want)
			if !strings.Contains(result.Detail, "teardown") {
				t.Errorf("detail omitted teardown: %s", result.Detail)
			}
			_, calendars, objects, messages, _ := fake.snapshot()
			if calendars != test.wantCalendars || objects != test.wantObjects || messages != 0 {
				t.Errorf("residual = %d calendars, %d objects, %d messages; want %d, %d, 0", calendars, objects, messages, test.wantCalendars, test.wantObjects)
			}
		})
	}
}

func TestStrictPrivateEventsTransitionSchedulingBody(t *testing.T) {
	schedule := &strictPrivateEventsTransitionSchedule{uid: "transition-scheduling@caldavtest.invalid"}
	body, err := strictPrivateEventsTransitionSchedulingBody(schedule, "mailto:alice@caldavtest.invalid", "mailto:bob@caldavtest.invalid")
	if err != nil {
		t.Fatal(err)
	}
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(occurrences) != 1 || occurrences[0].path != "VCALENDAR" || occurrences[0].value != "PRIVATE" {
		t.Fatalf("access occurrences = %+v", occurrences)
	}
	text := string(body)
	for _, want := range []string{"METHOD:REQUEST\r\n", "UID:" + schedule.uid + "\r\n", "ORGANIZER:mailto:alice@caldavtest.invalid\r\n", "ATTENDEE:mailto:bob@caldavtest.invalid\r\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("scheduling body omitted %q", want)
		}
	}
	if strings.Contains(text, "{SELF}") || strings.Contains(text, "{OTHER}") {
		t.Errorf("scheduling body retained address placeholders")
	}
}

func TestStrictPrivateEventsTransitionUIDConstraints(t *testing.T) {
	for _, test := range []struct {
		name    string
		path    string
		uid     string
		objects map[string][]byte
		want    bool
	}{
		{name: "same UID overwrite", path: "/calendars/alice/source/a.ics", uid: "same@caldavtest.invalid", objects: map[string][]byte{"/calendars/alice/source/a.ics": strictPrivateEventsDocument("same@caldavtest.invalid", "PUBLIC")}},
		{name: "different UID overwrite", path: "/calendars/alice/source/a.ics", uid: "new@caldavtest.invalid", objects: map[string][]byte{"/calendars/alice/source/a.ics": strictPrivateEventsDocument("old@caldavtest.invalid", "PUBLIC")}, want: true},
		{name: "same collection conflict", path: "/calendars/alice/source/a.ics", uid: "same@caldavtest.invalid", objects: map[string][]byte{"/calendars/alice/source/b.ics": strictPrivateEventsDocument("same@caldavtest.invalid", "PUBLIC")}, want: true},
		{name: "different collection allowed", path: "/calendars/alice/source/a.ics", uid: "same@caldavtest.invalid", objects: map[string][]byte{"/calendars/alice/destination/b.ics": strictPrivateEventsDocument("same@caldavtest.invalid", "PUBLIC")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsTransitionFake("transition-default")
			fake.objects = test.objects
			got := fake.uidConflict(test.path, strictPrivateEventsDocument(test.uid, "PRIVATE"))
			if got != test.want {
				t.Errorf("uidConflict = %t, want %t", got, test.want)
			}
		})
	}
}

func TestStrictPrivateEventsTransitionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.7-access-transfer-owner-scheduling"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
