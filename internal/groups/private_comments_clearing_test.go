package groups

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictPrivateCommentClearingCompliant(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "2 component profiles", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "no optional copy", fault: "no-optional-copy", detail: "2 component profiles", note: "copied no optional private-comment parameters", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "CANCEL with attendee", fault: "cancel-with-attendee", detail: "2 component profiles", note: "CANCEL contains 1 ATTENDEE properties", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "2 component profiles", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "2 component profiles", want: strictPrivateCommentsWant(236, 0, 4, 10, 152, 48, 22, 8)},
		{name: "alternate update status", fault: "alternate-status", detail: "2 component profiles", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "2 component profiles", want: strictPrivateCommentsWant(208, 0, 4, 10, 126, 48, 20, 6)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "1 component profiles", note: "VEVENT variants skipped: component is not advertised on both calendars", want: strictPrivateCommentsWant(116, 0, 4, 5, 60, 34, 13, 3)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "1 component profiles", note: "VTODO organizer calendar unavailable", want: strictPrivateCommentsWant(108, 0, 3, 5, 57, 32, 11, 3)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentClearingEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3-comment-clearing-attendee-removal")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentClearingSkip(t *testing.T) {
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
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO clearing profile is supported", want: strictPrivateCommentsWant(30, 0, 2, 0, 10, 16, 2, 0)},
		{name: "all attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO clearing profile is supported", want: strictPrivateCommentsWant(72, 0, 4, 4, 30, 22, 12, 0)},
		{name: "all organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT or VTODO clearing profile is supported", want: strictPrivateCommentsWant(54, 0, 4, 2, 20, 20, 8, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(12, 0, 0, 0, 2, 10, 0, 0)},
		{name: "attendee Inbox refused", fault: "attendee-inbox-refused", detail: "attendee Inbox /inbox/ unavailable with HTTP 403", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentClearingEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3-comment-clearing-attendee-removal")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentClearingFailures(t *testing.T) {
	t.Parallel()
	clearing := strictPrivateCommentsWant(84, 0, 2, 4, 42, 28, 8, 2)
	removal := strictPrivateCommentsWant(104, 0, 2, 5, 55, 32, 10, 3)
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
		{name: "clearing removes property", fault: "clear-missing", detail: "cleared attendee comment count = 0", want: clearing},
		{name: "clearing duplicates property", fault: "clear-duplicate", detail: "cleared attendee comment count = 2", want: clearing},
		{name: "clearing leaves value", fault: "clear-not-empty", detail: "cleared attendee comment value", want: clearing},
		{name: "clearing leaves previous property", fault: "clear-not-updated", detail: "cleared attendee comment value", want: clearing},
		{name: "clearing retains stale DTSTAMP", fault: "clear-stale-dtstamp", detail: "want later than previous", want: clearing},
		{name: "clearing invalid DTSTAMP", fault: "clear-invalid-dtstamp", detail: "is not a UTC DATE-TIME", want: clearing},
		{name: "clearing quoted DTSTAMP", fault: "clear-quoted-dtstamp", detail: "cleared attendee comment DTSTAMP is quoted", want: clearing},
		{name: "clearing missing DTSTAMP", fault: "clear-missing-dtstamp", detail: "cleared attendee comment DTSTAMP count = 0", want: clearing},
		{name: "clearing duplicate DTSTAMP", fault: "clear-duplicate-dtstamp", detail: "cleared attendee comment DTSTAMP count = 2", want: clearing},
		{name: "clearing missing reference", fault: "clear-missing-ref", detail: "cleared attendee comment ATTENDEE-REF count = 0", want: clearing},
		{name: "clearing wrong reference", fault: "clear-wrong-ref", detail: "cleared attendee comment ATTENDEE-REF =", want: clearing},
		{name: "clearing unquoted reference", fault: "clear-unquoted-ref", detail: "cleared attendee comment ATTENDEE-REF is not DQUOTE enclosed", want: clearing},
		{name: "clearing duplicate reference", fault: "clear-duplicate-ref", detail: "cleared attendee comment ATTENDEE-REF count = 2", want: clearing},
		{name: "clearing retains optional parameters", fault: "clear-keep-optional", detail: "retained optional parameter", want: clearing},
		{name: "removal retains comment", fault: "removal-keeps-comment", detail: "comments for removed reference", want: removal},
		{name: "removal retains attendee", fault: "removal-keeps-attendee", detail: "removed ATTENDEE", want: removal},
		{name: "removal missing CANCEL", fault: "removal-no-message", detail: "produced 0 new attendee messages", want: strictPrivateCommentsWant(98, 0, 2, 5, 51, 32, 8, 2)},
		{name: "removal extra CANCEL", fault: "removal-extra-message", detail: "produced 2 new attendee messages", want: strictPrivateCommentsWant(110, 0, 2, 5, 59, 32, 12, 4)},
		{name: "removal leaks comment", fault: "removal-leaks-comment", detail: "attendee-bound CANCEL contains 1 ATTENDEE-COMMENT", want: removal, wantSingleAssertion: true},
		{name: "removal wrong method", fault: "removal-wrong-method", detail: "want one CANCEL", want: removal},
		{name: "removal wrong UID", fault: "removal-wrong-uid", detail: "UID values", want: removal},
		{name: "removal object missing", fault: "removal-object-missing", detail: "organizer after GET returned HTTP 404", want: strictPrivateCommentsWant(95, 0, 2, 5, 49, 30, 9, 3)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentClearingEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3-comment-clearing-attendee-removal")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			if test.wantSingleAssertion && !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("fault was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentClearingCleanup(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(224, 0, 4, 10, 128, 54, 28, 6), wantCalendars: 4},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(238, 0, 4, 10, 138, 58, 28, 6)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentClearingEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.3-comment-clearing-attendee-removal")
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

func TestStrictPrivateCommentClearingReferenceMatrix(t *testing.T) {
	body := strictPrivateCommentsBody("VEVENT", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
	var err error
	body, err = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VEVENT"}, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:other@example.test")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		strictPrivateAttendeeCommentProperty + `;X-CALENDARSERVER-DTSTAMP=20260102T030405Z;X-CALENDARSERVER-ATTENDEE-REF="mailto:alice@example.test":`,
		strictPrivateAttendeeCommentProperty + `;X-CALENDARSERVER-DTSTAMP=20260102T030406Z;X-CALENDARSERVER-ATTENDEE-REF="mailto:other@example.test":Other comment`,
		strictPrivateAttendeeCommentProperty + `;X-CALENDARSERVER-DTSTAMP=20260102T030407Z;X-CALENDARSERVER-ATTENDEE-REF="mailto:other@example.test";X-CALENDARSERVER-ATTENDEE-REF="mailto:alice@example.test":Duplicate matching reference`,
	} {
		body, err = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VEVENT"}, line)
		if err != nil {
			t.Fatal(err)
		}
	}
	before := strictPrivateCommentOrganizerProperties(body, "VEVENT", strictPrivateAttendeeCommentProperty)
	client := strictPrivateCommentClearingRemoveReferences(body, "VEVENT", "mailto:alice@example.test", false)
	if !reflect.DeepEqual(before, strictPrivateCommentOrganizerProperties(client, "VEVENT", strictPrivateAttendeeCommentProperty)) {
		t.Errorf("client attendee removal changed comment properties")
	}
	clientMatching, _ := strictPrivateCommentClearingCommentState(client, "VEVENT", "mailto:alice@example.test")
	if len(clientMatching) != 2 {
		t.Errorf("retained matching partition = %q, want two matching comments", clientMatching)
	}
	server := strictPrivateCommentClearingRemoveReferences(body, "VEVENT", "mailto:alice@example.test", true)
	remaining := strictPrivateCommentOrganizerProperties(server, "VEVENT", strictPrivateAttendeeCommentProperty)
	if len(remaining) != 1 || remaining[0].value != "Other comment" {
		t.Fatalf("remaining comments = %+v, want only other reference", remaining)
	}
	refs := strictPrivateCommentOrganizerParameters(remaining[0], strictPrivateAttendeeCommentRef)
	if len(refs) != 1 || refs[0].value != "mailto:other@example.test" {
		t.Errorf("remaining references = %+v", refs)
	}
	_, beforeOther := strictPrivateCommentClearingCommentState(body, "VEVENT", "mailto:alice@example.test")
	afterMatching, afterOther := strictPrivateCommentClearingCommentState(server, "VEVENT", "mailto:alice@example.test")
	if len(afterMatching) != 0 {
		t.Errorf("matching comments remain after server removal: %q", afterMatching)
	}
	if !reflect.DeepEqual(beforeOther, afterOther) {
		t.Errorf("unrelated reference changed during server removal")
	}
	for _, candidate := range strictPrivateCommentsComponentProperties(server, "VEVENT", "ATTENDEE") {
		if strings.EqualFold(candidate.Value, "mailto:alice@example.test") {
			t.Errorf("matching ATTENDEE remains after removal")
		}
	}
}

func TestStrictPrivateCommentClearingDocumentMutations(t *testing.T) {
	body := strictPrivateCommentsBody("VTODO", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
	body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VTODO"}, strictPrivateCommentOrganizerLine("VTODO", strictPrivateCommentValue{value: "Initial", fixture: "comment-vtodo"}, false))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := strictPrivateCommentClearingAttendeeBody(body, "VTODO", "mailto:alice@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if properties := strictPrivateCommentOrganizerProperties(updated, "VTODO", strictPrivateCommentProperty); len(properties) != 0 {
		t.Errorf("private comments after clearing = %+v", properties)
	}
	attendees := strictPrivateCommentsComponentProperties(updated, "VTODO", "ATTENDEE")
	if len(attendees) != 1 || !strings.EqualFold(attendees[0].Parameters["PARTSTAT"], "ACCEPTED") {
		t.Errorf("attendees after clearing = %+v", attendees)
	}
}

func TestStrictPrivateCommentClearingRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.3-comment-clearing-attendee-removal"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
