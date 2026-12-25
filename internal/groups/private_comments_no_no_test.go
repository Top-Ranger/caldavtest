package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictPrivateCommentNoNoCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "2 component profiles", note: "independent control and probe both measured 1 normal REPLY", want: strictPrivateCommentsWant(158, 0, 4, 8, 90, 40, 16, 4)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "2 component profiles", want: strictPrivateCommentsWant(158, 0, 4, 8, 90, 40, 16, 4)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "2 component profiles", want: strictPrivateCommentsWant(180, 0, 4, 8, 110, 40, 18, 6)},
		{name: "alternate update status", fault: "alternate-status", detail: "2 component profiles", want: strictPrivateCommentsWant(158, 0, 4, 8, 90, 40, 16, 4)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "2 component profiles", want: strictPrivateCommentsWant(158, 0, 4, 8, 90, 40, 16, 4)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "1 component profiles", note: "VEVENT variants skipped: component is not advertised on both calendars", want: strictPrivateCommentsWant(96, 0, 4, 4, 47, 30, 11, 2)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "1 component profiles", note: "VTODO organizer calendar unavailable", want: strictPrivateCommentsWant(88, 0, 3, 4, 44, 28, 9, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentNoNoEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3a-no-no-state")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentNoNoSkip(t *testing.T) {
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
		{name: "organizer address missing", setup: func(private *strictPrivateCommentsFake) { private.organizerAddress = false }, detail: "organizer discovery or attendee Inbox is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer Inbox missing", setup: func(private *strictPrivateCommentsFake) { private.organizerInbox = false }, detail: "organizer discovery or attendee Inbox is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer home missing", setup: func(private *strictPrivateCommentsFake) { private.organizerHome = false }, detail: "organizer discovery or attendee Inbox is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "attendee Inbox missing", setup: func(private *strictPrivateCommentsFake) { private.attendeeInbox = false }, detail: "organizer discovery or attendee Inbox is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO No/No profile is supported", want: strictPrivateCommentsWant(30, 0, 2, 0, 10, 16, 2, 0)},
		{name: "all attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO No/No profile is supported", want: strictPrivateCommentsWant(72, 0, 4, 4, 30, 22, 12, 0)},
		{name: "all organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT or VTODO No/No profile is supported", want: strictPrivateCommentsWant(54, 0, 4, 2, 20, 20, 8, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(12, 0, 0, 0, 2, 10, 0, 0)},
		{name: "attendee Inbox refused", fault: "attendee-inbox-refused", detail: "attendee Inbox /inbox/ unavailable with HTTP 403", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentNoNoEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3a-no-no-state")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentNoNoFailures(t *testing.T) {
	for _, test := range []struct {
		name                string
		fault               string
		detail              string
		want                strictPrivateCommentsCounters
		wantSingleAssertion bool
	}{
		{name: "malformed organizer Inbox", fault: "inbox-malformed", detail: "organizer Inbox PROPFIND", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "malformed home baseline", fault: "home-malformed", detail: "calendar home PROPFIND", want: strictPrivateCommentsWant(11, 0, 0, 0, 2, 9, 0, 0)},
		{name: "malformed attendee Inbox", fault: "attendee-inbox-malformed", detail: "attendee Inbox PROPFIND", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
		{name: "missing required normal reply", fault: "no-normal-reply", detail: "control measured 0 normal REPLYs, want exactly one", want: strictPrivateCommentsWant(62, 0, 2, 3, 27, 24, 6, 0), wantSingleAssertion: true},
		{name: "creates attendee comment", fault: "no-no-creates-comment", detail: "No/No processing created 1 matching attendee comments", want: strictPrivateCommentsWant(66, 0, 2, 3, 30, 24, 7, 1), wantSingleAssertion: true},
		{name: "extra reply", fault: "no-no-extra-reply", detail: "DECLINED normal REPLY count differs from control", want: strictPrivateCommentsWant(88, 0, 2, 4, 45, 28, 9, 3), wantSingleAssertion: true},
		{name: "wrong normal reply method", fault: "no-no-wrong-method", detail: "want one REPLY", want: strictPrivateCommentsWant(66, 0, 2, 3, 30, 24, 7, 1), wantSingleAssertion: true},
		{name: "private comment in normal reply", fault: "no-no-comment-in-reply", detail: "normal REPLY private comment count = 1, want none", want: strictPrivateCommentsWant(66, 0, 2, 3, 30, 24, 7, 1), wantSingleAssertion: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentNoNoEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3a-no-no-state")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			if test.wantSingleAssertion && !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("fault was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentNoNoCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(174, 0, 4, 8, 92, 46, 24, 4), wantCalendars: 4},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(188, 0, 4, 8, 102, 50, 24, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentNoNoEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3a-no-no-state")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusError, test.detail, test.want)
			fake.mu.Lock()
			_, calendars, objects, messages, _ := private.snapshot(fake)
			fake.mu.Unlock()
			if calendars != test.wantCalendars || objects != test.wantObjects || messages != test.wantMessages {
				t.Errorf("residual = %d calendars, %d objects, %d messages; want %d, %d, %d", calendars, objects, messages, test.wantCalendars, test.wantObjects, test.wantMessages)
			}
		})
	}
}

func TestStrictPrivateCommentNoNoReplyIsolation(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		fake := newStrictSchedulingFake()
		private := strictPrivateCommentNoNoEnableFake(fake, "missing-comment")
		body := strictPrivateCommentsBody(component, "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
		reply := private.replyNoNo(body, component)
		if len(reply) == 0 {
			t.Fatalf("%s No/No reply was truncated by a legacy fault", component)
		}
		methods := strictSchedulingMatrixTopLevelProperties(reply, "METHOD")
		if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
			t.Errorf("%s No/No METHOD values = %+v", component, methods)
		}
		if properties := strictPrivateCommentOrganizerProperties(reply, component, strictPrivateCommentProperty); len(properties) != 0 {
			t.Errorf("%s No/No reply private comments = %+v", component, properties)
		}
		if component == "VTODO" {
			statuses := strictPrivateCommentsComponentProperties(reply, "VTODO", "REQUEST-STATUS")
			if len(statuses) != 1 || statuses[0].Value != "2.0;Success" {
				t.Errorf("VTODO REQUEST-STATUS values = %+v", statuses)
			}
		}
	}
}

func TestStrictPrivateCommentNoNoDocumentMutations(t *testing.T) {
	body := strictPrivateCommentsBody("VTODO", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
	updated, err := strictPrivateCommentNoNoAttendeeBody(body, "VTODO", "mailto:alice@example.test")
	if err != nil {
		t.Fatal(err)
	}
	attendees := strictPrivateCommentsComponentProperties(updated, "VTODO", "ATTENDEE")
	if len(attendees) != 1 || !strings.EqualFold(attendees[0].Parameters["PARTSTAT"], "ACCEPTED") {
		t.Errorf("No/No attendees = %+v", attendees)
	}
	updated, err = strictPrivateCommentNoNoAttendeeBody(body, "VTODO", "mailto:alice@example.test", "DECLINED")
	if err != nil {
		t.Fatal(err)
	}
	attendees = strictPrivateCommentsComponentProperties(updated, "VTODO", "ATTENDEE")
	if len(attendees) != 1 || !strings.EqualFold(attendees[0].Parameters["PARTSTAT"], "DECLINED") {
		t.Errorf("No/No probe attendees = %+v", attendees)
	}
	body, err = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VTODO"}, strictPrivateCommentProperty+":unexpected")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictPrivateCommentNoNoAttendeeBody(body, "VTODO", "mailto:alice@example.test"); err == nil {
		t.Errorf("No/No fixture accepted a private comment")
	}
}

func TestStrictPrivateCommentNoNoRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.3a-no-no-state"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
