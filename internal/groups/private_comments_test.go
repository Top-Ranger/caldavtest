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
	"caldavtest/internal/ical"
)

func runStrictPrivateCommentsCase(t *testing.T, fake *strictSchedulingFake) harness.Result {
	t.Helper()
	return runStrictPrivateCommentsCaseID(t, fake, "19k.1-attendee-private-comment-reply")
}

func runStrictPrivateCommentsCaseID(t *testing.T, fake *strictSchedulingFake, id string) harness.Result {
	t.Helper()
	private := fake.privateComments
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var cl2 *client.Client
	if private.secondUser && private.client2 {
		cl2, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	var cl3 *client.Client
	if private.thirdUser && private.client3 {
		cl3, err = client.New(config.ClientConfig{Server: server.URL, User: "charlie", Password: "secret3", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]bool{"calendar-access": true}
	if private.token {
		tokens["calendarserver-private-comments"] = true
	}
	home := ""
	homeSet := []string{}
	if private.calendarHome {
		home = "/calendars/"
		homeSet = []string{"/calendars/"}
	}
	addresses := []string{}
	if private.primaryAddress {
		addresses = []string{"mailto:alice@example.test"}
	}
	scheduleInbox := "/inbox/"
	if private.clearingMode && !private.attendeeInbox {
		scheduleInbox = ""
	}
	features := &discovery.Features{
		DAVTokens: tokens, HasCalendar: true, CalendarHome: home, CalendarHomeSet: homeSet,
		HasSecondUser: private.secondUser, HasThirdUser: private.thirdUser, CalendarUserAddresses: addresses,
		ScheduleInboxURL: scheduleInbox, ScheduleOutboxURL: "/outbox/",
	}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Client3: cl3, Features: features, Seed: 34, FixturePrefixes: []string{"/calendars/", "/inbox/", "/outbox/"}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPrivateCommentsCheckResult(t *testing.T, result harness.Result, fake *strictSchedulingFake, status harness.Status, detail string, want strictPrivateCommentsCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	fake.mu.Lock()
	got, calendars, objects, messages, baseline := fake.privateComments.snapshot(fake)
	fake.mu.Unlock()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if !baseline {
		t.Errorf("unrelated calendar, object, or Inbox baselines changed")
	}
	if status != harness.StatusError && (calendars != 0 || objects != 0 || messages != 0) {
		t.Errorf("residual fixtures = %d calendars, %d objects, %d messages", calendars, objects, messages)
	}
}

func strictPrivateCommentsWant(total, options, mkcalendars, puts, gets, propfinds, deletes, messages int) strictPrivateCommentsCounters {
	return strictPrivateCommentsCounters{total: total, options: options, mkcalendars: mkcalendars, puts: puts, gets: gets, propfinds: propfinds, deletes: deletes, messages: messages}
}

func TestStrictPrivateCommentsCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "2 component profiles", want: strictPrivateCommentsWant(105, 5, 2, 6, 59, 21, 12, 4)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "2 component profiles", want: strictPrivateCommentsWant(127, 5, 2, 6, 79, 21, 14, 6)},
		{name: "repeated token and folded data", fault: "reordered-folded", detail: "2 component profiles", want: strictPrivateCommentsWant(105, 5, 2, 6, 59, 21, 12, 4)},
		{name: "alternate update status", fault: "alternate-status", detail: "2 component profiles", want: strictPrivateCommentsWant(105, 5, 2, 6, 59, 21, 12, 4)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "2 component profiles", want: strictPrivateCommentsWant(105, 5, 2, 6, 59, 21, 12, 4)},
		{name: "additional VTODO attendee", fault: "vtodo-multiple-attendees", detail: "2 component profiles", want: strictPrivateCommentsWant(105, 5, 2, 6, 59, 21, 12, 4)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "1 component profiles", note: "VEVENT variants skipped: component is not advertised", want: strictPrivateCommentsWant(59, 4, 2, 3, 27, 15, 8, 2)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "1 component profiles", note: "VTODO calendar unavailable", want: strictPrivateCommentsWant(53, 3, 2, 3, 25, 14, 6, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentsEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCase(t, fake)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted reduced-coverage note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentsSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "token not advertised", setup: func(private *strictPrivateCommentsFake) { private.token = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "calendar home unavailable", setup: func(private *strictPrivateCommentsFake) { private.calendarHome = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "primary address unavailable", setup: func(private *strictPrivateCommentsFake) { private.primaryAddress = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "second user not advertised", setup: func(private *strictPrivateCommentsFake) { private.secondUser = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "second client unavailable", setup: func(private *strictPrivateCommentsFake) { private.client2 = false }, detail: "second user is unavailable", want: strictPrivateCommentsCounters{}},
		{name: "organizer address missing", setup: func(private *strictPrivateCommentsFake) { private.organizerAddress = false }, detail: "organizer address or Inbox is unavailable", want: strictPrivateCommentsWant(4, 0, 0, 0, 0, 4, 0, 0)},
		{name: "organizer Inbox missing", setup: func(private *strictPrivateCommentsFake) { private.organizerInbox = false }, detail: "organizer address or Inbox is unavailable", want: strictPrivateCommentsWant(4, 0, 0, 0, 0, 4, 0, 0)},
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO private-comment profile is supported", want: strictPrivateCommentsWant(13, 1, 2, 0, 3, 7, 0, 0)},
		{name: "all baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO private-comment profile is supported", want: strictPrivateCommentsWant(41, 3, 2, 2, 15, 11, 8, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(5, 0, 0, 0, 0, 5, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentsEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCase(t, fake)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentsFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "malformed Inbox baseline", fault: "inbox-malformed", detail: "returned malformed XML", want: strictPrivateCommentsWant(5, 0, 0, 0, 0, 5, 0, 0)},
		{name: "home token missing", fault: "options-missing", detail: "calendar home OPTIONS omitted DAV token", want: strictPrivateCommentsWant(11, 1, 0, 0, 3, 7, 0, 0)},
		{name: "object token missing", fault: "options-object-missing", detail: "VEVENT object OPTIONS omitted DAV token", want: strictPrivateCommentsWant(30, 3, 1, 1, 11, 10, 4, 0)},
		{name: "extra initial reply", fault: "initial-reply-extra", detail: "baseline produced 2 normal messages", want: strictPrivateCommentsWant(37, 2, 1, 1, 17, 10, 6, 2)},
		{name: "comment in initial reply", fault: "initial-comment", detail: "initial normal reply", want: strictPrivateCommentsWant(33, 2, 1, 1, 14, 10, 5, 1)},
		{name: "stored comment missing", fault: "stored-comment-missing", detail: "stored private comment count = 0", want: strictPrivateCommentsWant(37, 3, 1, 2, 15, 11, 5, 1)},
		{name: "reply missing", fault: "missing-reply", detail: "produced 0 new organizer messages", want: strictPrivateCommentsWant(36, 3, 1, 2, 14, 12, 4, 0)},
		{name: "extra reply", fault: "extra-reply", detail: "produced 2 new organizer messages", want: strictPrivateCommentsWant(44, 3, 1, 2, 20, 12, 6, 2)},
		{name: "wrong method", fault: "wrong-method", detail: "want one REPLY", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "wrong UID", fault: "wrong-uid", detail: "UID values", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "comment missing from reply", fault: "missing-comment", detail: "private comment count = 0", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "wrong comment value", fault: "wrong-comment", detail: "private comment value", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "comment parameters dropped", fault: "drop-params", detail: "private comment LANGUAGE", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "wrong organizer", fault: "wrong-organizer", detail: "ORGANIZER values", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "wrong attendee", fault: "wrong-attendee", detail: "ATTENDEE values", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "wrong partstat", fault: "wrong-partstat", detail: "ATTENDEE PARTSTAT", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "duplicate comment", fault: "duplicate-comment", detail: "private comment count = 2", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "DTSTAMP missing", fault: "missing-dtstamp", detail: "DTSTAMP count = 0", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "DTSTAMP not UTC", fault: "invalid-dtstamp", detail: "is not a UTC DATE-TIME", want: strictPrivateCommentsWant(40, 3, 1, 2, 17, 12, 5, 1)},
		{name: "VTODO REQUEST-STATUS missing", fault: "missing-request-status", detail: "omitted required REQUEST-STATUS", want: strictPrivateCommentsWant(89, 5, 2, 5, 47, 19, 11, 3)},
		{name: "VTODO REQUEST-STATUS invalid", fault: "invalid-request-status", detail: "want successful status with text", want: strictPrivateCommentsWant(89, 5, 2, 5, 47, 19, 11, 3)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentsEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCase(t, fake)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentsCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(111, 5, 2, 6, 59, 23, 16, 4), wantCalendars: 2},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(119, 5, 2, 6, 65, 25, 16, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentsEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCase(t, fake)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusError, test.detail, test.want)
			fake.mu.Lock()
			_, calendars, objects, messages, _ := fake.privateComments.snapshot(fake)
			fake.mu.Unlock()
			if calendars != test.wantCalendars || objects != test.wantObjects || messages != test.wantMessages {
				t.Errorf("residual = %d calendars, %d objects, %d messages; want %d, %d, %d", calendars, objects, messages, test.wantCalendars, test.wantObjects, test.wantMessages)
			}
		})
	}
}

func TestStrictPrivateCommentsProfileMatrix(t *testing.T) {
	for component, want := range map[string]bool{"VEVENT": true, "VTODO": true, "VJOURNAL": false, "VFREEBUSY": false} {
		if got := strictPrivateCommentsReplyComponent(component); got != want {
			t.Errorf("strictPrivateCommentsReplyComponent(%s) = %t, want %t", component, got, want)
		}
	}
}

func TestStrictPrivateCommentsDocumentMutations(t *testing.T) {
	body := strictPrivateCommentsBody("VEVENT", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
	comment := strictPrivateCommentValue{value: "Initial private comment", fixture: "comment-vevent"}
	updated, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VEVENT"}, strictPrivateCommentLine(comment))
	if err != nil {
		t.Fatal(err)
	}
	properties := strictSchedulingMatrixProperties(updated, "VEVENT", strictPrivateCommentProperty)
	if len(properties) != 1 || properties[0].Value != comment.value || properties[0].Parameters["X-FIXTURE"] != "COMMENT-VEVENT" {
		t.Fatalf("added comment properties = %+v", properties)
	}
	comment.value = "Updated private comment"
	updated, err = strictAllowedChangeEditProperty(updated, strictAllowedChangeTarget{component: "VEVENT"}, strictPrivateCommentProperty, "modify", comment.value)
	if err != nil {
		t.Fatal(err)
	}
	folded := strictPrivateCommentsFakeFold(updated)
	if !strings.Contains(string(folded), "\r\n ") {
		t.Errorf("folded fixture contains no continuation")
	}
	properties = strictSchedulingMatrixProperties(folded, "VEVENT", strictPrivateCommentProperty)
	if len(properties) != 1 || properties[0].Value != comment.value || properties[0].Parameters["X-FIXTURE"] != "COMMENT-VEVENT" || properties[0].Parameters["LANGUAGE"] != "EN" {
		t.Errorf("updated folded comment properties = %+v", properties)
	}
	if unfolded := strings.Join(ical.Unfold(string(folded)), "\r\n"); !strings.Contains(unfolded, strictPrivateCommentLine(comment)) {
		t.Errorf("unfolded fixture does not preserve the complete property")
	}
}

func TestStrictPrivateCommentsRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.1-attendee-private-comment-reply"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
