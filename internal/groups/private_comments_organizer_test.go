package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictPrivateCommentOrganizerCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "all optional parameters copied", fault: "copy-optional", detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "language only copied", fault: "copy-language", detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "2 component profiles", want: strictPrivateCommentsWant(158, 0, 4, 8, 99, 29, 18, 6)},
		{name: "alternate update status", fault: "alternate-status", detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "2 component profiles", want: strictPrivateCommentsWant(136, 0, 4, 8, 79, 29, 16, 4)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "1 component profiles", note: "VEVENT variants skipped: component is not advertised on both calendars", want: strictPrivateCommentsWant(82, 0, 4, 4, 40, 23, 11, 2)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "1 component profiles", note: "VTODO organizer calendar unavailable", want: strictPrivateCommentsWant(74, 0, 3, 4, 37, 21, 9, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOrganizerEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.2-organizer-attendee-comment")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted reduced-coverage note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentOrganizerSkip(t *testing.T) {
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
		{name: "organizer address missing", setup: func(private *strictPrivateCommentsFake) { private.organizerAddress = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer Inbox missing", setup: func(private *strictPrivateCommentsFake) { private.organizerInbox = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer home missing", setup: func(private *strictPrivateCommentsFake) { private.organizerHome = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO organizer comment profile is supported", want: strictPrivateCommentsWant(24, 0, 2, 0, 7, 13, 2, 0)},
		{name: "all attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO organizer comment profile is supported", want: strictPrivateCommentsWant(66, 0, 4, 4, 27, 19, 12, 0)},
		{name: "all organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT or VTODO organizer comment profile is supported", want: strictPrivateCommentsWant(48, 0, 4, 2, 17, 17, 8, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(10, 0, 0, 0, 1, 9, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOrganizerEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.2-organizer-attendee-comment")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentOrganizerFailures(t *testing.T) {
	creation := strictPrivateCommentsWant(56, 0, 2, 3, 25, 19, 7, 1)
	update := strictPrivateCommentsWant(70, 0, 2, 4, 35, 21, 8, 2)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "malformed Inbox baseline", fault: "inbox-malformed", detail: "returned malformed XML", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "malformed home baseline", fault: "home-malformed", detail: "returned malformed XML", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
		{name: "comment missing", fault: "organizer-comment-missing", detail: "attendee comment count = 0", want: creation},
		{name: "comment duplicated", fault: "organizer-comment-duplicate", detail: "attendee comment count = 2", want: creation},
		{name: "comment value wrong", fault: "organizer-comment-wrong-value", detail: "attendee comment value", want: creation},
		{name: "DTSTAMP missing", fault: "organizer-comment-missing-dtstamp", detail: "DTSTAMP parameter count = 0", want: creation},
		{name: "DTSTAMP duplicated", fault: "organizer-comment-duplicate-dtstamp", detail: "DTSTAMP parameter count = 2", want: creation},
		{name: "DTSTAMP stale", fault: "organizer-comment-stale-dtstamp", detail: "outside processing window", want: creation},
		{name: "DTSTAMP invalid", fault: "organizer-comment-invalid-dtstamp", detail: "is not a UTC DATE-TIME", want: creation},
		{name: "DTSTAMP quoted", fault: "organizer-comment-quoted-dtstamp", detail: "DTSTAMP parameter is quoted", want: creation},
		{name: "attendee reference missing", fault: "organizer-comment-missing-ref", detail: "ATTENDEE-REF parameter count = 0", want: creation},
		{name: "attendee reference wrong", fault: "organizer-comment-wrong-ref", detail: "ATTENDEE-REF =", want: creation},
		{name: "attendee reference unquoted", fault: "organizer-comment-unquoted-ref", detail: "ATTENDEE-REF parameter is not DQUOTE enclosed", want: creation},
		{name: "attendee reference duplicated", fault: "organizer-comment-duplicate-ref", detail: "ATTENDEE-REF parameter count = 2", want: creation},
		{name: "optional parameter invented", fault: "organizer-comment-unexpected-param", detail: "X-FIXTURE-INVENTED", want: creation},
		{name: "optional parameter duplicated", fault: "organizer-comment-duplicate-optional", detail: "singleton parameter LANGUAGE occurs 2 times", want: creation},
		{name: "optional parameter changed", fault: "organizer-comment-wrong-optional", detail: "optional parameter LANGUAGE", want: creation},
		{name: "optional parameter stale after update", fault: "organizer-comment-stale-optional", detail: "optional parameter ALTREP", want: update},
		{name: "update leaves previous comment", fault: "organizer-update-missing", detail: "comment update organizer stored attendee comment value", want: update},
		{name: "update duplicates comment", fault: "organizer-update-duplicate", detail: "comment update organizer stored attendee comment count = 2", want: update},
		{name: "organizer object missing", fault: "organizer-object-missing", detail: "organizer after GET returned HTTP 404", want: creation},
		{name: "organizer object UID wrong", fault: "organizer-object-wrong-uid", detail: "UID values", want: creation},
		{name: "reply missing", fault: "missing-reply", detail: "produced 0 new organizer messages", want: strictPrivateCommentsWant(51, 0, 2, 3, 21, 19, 6, 0)},
		{name: "reply duplicated", fault: "extra-reply", detail: "produced 2 new organizer messages", want: strictPrivateCommentsWant(59, 0, 2, 3, 27, 19, 8, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentOrganizerEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.2-organizer-attendee-comment")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentOrganizerCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(148, 0, 4, 8, 79, 33, 24, 4), wantCalendars: 4},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(162, 0, 4, 8, 89, 37, 24, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOrganizerEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.2-organizer-attendee-comment")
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

func TestStrictPrivateCommentOrganizerParameterMatrix(t *testing.T) {
	body := strictPrivateCommentsBody("VEVENT", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
	line := strictPrivateAttendeeCommentProperty + `;X-CALENDARSERVER-DTSTAMP=20260102T030405Z;X-CALENDARSERVER-ATTENDEE-REF="mailto:alice@example.test";LANGUAGE=en;LANGUAGE=fr:Private comment`
	body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VEVENT"}, line)
	if err != nil {
		t.Fatal(err)
	}
	properties := strictPrivateCommentOrganizerProperties(body, "VEVENT", strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		t.Fatalf("attendee comment count = %d, want one", len(properties))
	}
	property := properties[0]
	stamps := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP)
	refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
	languages := strictPrivateCommentOrganizerParameters(property, "LANGUAGE")
	if len(stamps) != 1 || stamps[0].quoted || stamps[0].value != "20260102T030405Z" {
		t.Errorf("DTSTAMP parameters = %+v", stamps)
	}
	if len(refs) != 1 || !refs[0].quoted || refs[0].value != "mailto:alice@example.test" {
		t.Errorf("ATTENDEE-REF parameters = %+v", refs)
	}
	if len(languages) != 2 || languages[0].value != "en" || languages[1].value != "fr" {
		t.Errorf("LANGUAGE parameters = %+v", languages)
	}
}

func TestStrictPrivateCommentOrganizerDocumentMutations(t *testing.T) {
	object := &strictPrivateCommentsObject{component: "VEVENT", body: strictPrivateCommentsBody("VEVENT", "comment@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")}
	add := strictPrivateCommentValue{value: "Initial private comment", fixture: "comment-vevent"}
	updated, err := strictPrivateCommentOrganizerUpdatedBody(object, add, false)
	if err != nil {
		t.Fatal(err)
	}
	initial := strictPrivateCommentOrganizerProperties(updated, "VEVENT", strictPrivateCommentProperty)
	if len(initial) != 1 || len(strictPrivateCommentOrganizerParameters(initial[0], "ALTREP")) != 1 {
		t.Fatalf("initial private comment = %+v", initial)
	}
	object.body = updated
	change := strictPrivateCommentValue{value: "Updated private comment", fixture: "comment-vevent"}
	updated, err = strictPrivateCommentOrganizerUpdatedBody(object, change, true)
	if err != nil {
		t.Fatal(err)
	}
	folded := strictPrivateCommentsFakeFold(updated)
	current := strictPrivateCommentOrganizerProperties(folded, "VEVENT", strictPrivateCommentProperty)
	if len(current) != 1 || current[0].value != change.value || len(strictPrivateCommentOrganizerParameters(current[0], "ALTREP")) != 0 {
		t.Fatalf("updated private comment = %+v", current)
	}
	modes := strictPrivateCommentOrganizerParameters(current[0], "X-FIXTURE-MODE")
	if len(modes) != 1 || modes[0].value != "updated" {
		t.Errorf("updated mode parameters = %+v", modes)
	}
}

func TestStrictPrivateCommentOrganizerRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.2-organizer-attendee-comment"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
