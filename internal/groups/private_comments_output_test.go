package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictPrivateCommentOutputCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "completed server-output validation for 2 component profiles", want: strictPrivateCommentsWant(227, 0, 4, 10, 141, 52, 20, 6)},
		{name: "alternate update status", fault: "alternate-status", detail: "completed server-output validation for 2 component profiles", want: strictPrivateCommentsWant(227, 0, 4, 10, 141, 52, 20, 6)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "completed server-output validation for 2 component profiles", want: strictPrivateCommentsWant(227, 0, 4, 10, 141, 52, 20, 6)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "completed server-output validation for 2 component profiles", want: strictPrivateCommentsWant(258, 0, 4, 10, 170, 52, 22, 8)},
		{name: "valid comment in organizer reply", fault: "output-valid-comment-in-reply", detail: "completed server-output validation for 2 component profiles", note: "organizer-bound REPLY contains 1 ATTENDEE-COMMENT properties", want: strictPrivateCommentsWant(227, 0, 4, 10, 141, 52, 20, 6)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "completed server-output validation for 2 component profiles", want: strictPrivateCommentsWant(227, 0, 4, 10, 141, 52, 20, 6)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "completed server-output validation for 1 component profiles", note: "VEVENT variants skipped", want: strictPrivateCommentsWant(124, 0, 4, 5, 66, 36, 13, 3)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "completed server-output validation for 1 component profiles", note: "VTODO organizer calendar unavailable", want: strictPrivateCommentsWant(116, 0, 3, 5, 63, 34, 11, 3)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOutputEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.5-server-output-validation")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentOutputSkip(t *testing.T) {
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
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO server-output profile is supported", want: strictPrivateCommentsWant(30, 0, 2, 0, 10, 16, 2, 0)},
		{name: "all attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO server-output profile is supported", want: strictPrivateCommentsWant(72, 0, 4, 4, 30, 22, 12, 0)},
		{name: "all organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT or VTODO server-output profile is supported", want: strictPrivateCommentsWant(54, 0, 4, 2, 20, 20, 8, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(12, 0, 0, 0, 2, 10, 0, 0)},
		{name: "attendee Inbox refused", fault: "attendee-inbox-refused", detail: "attendee Inbox /inbox/ unavailable with HTTP 403", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOutputEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.5-server-output-validation")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentOutputFailures(t *testing.T) {
	addSuccess := "19k.5 VEVENT comment add attendee PUT returned HTTP 204"
	updateSuccess := "19k.5 VEVENT organizer output update organizer PUT returned HTTP 204"
	first := strictPrivateCommentsWant(66, 0, 2, 3, 30, 24, 7, 1)
	for _, test := range []struct {
		name        string
		fault       string
		detail      string
		successNote string
		want        strictPrivateCommentsCounters
	}{
		{name: "malformed organizer Inbox", fault: "inbox-malformed", detail: "organizer Inbox PROPFIND", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "malformed home baseline", fault: "home-malformed", detail: "calendar home PROPFIND", want: strictPrivateCommentsWant(11, 0, 0, 0, 2, 9, 0, 0)},
		{name: "malformed attendee Inbox", fault: "attendee-inbox-malformed", detail: "attendee Inbox PROPFIND", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
		{name: "stored component DTSTAMP not UTC", fault: "output-stored-component-non-utc", detail: "organizer stored output VEVENT DTSTAMP: timestamp", successNote: addSuccess, want: first},
		{name: "stored parameter DTSTAMP not UTC", fault: "output-stored-non-utc", detail: "DTSTAMP parameter: timestamp", successNote: addSuccess, want: first},
		{name: "stored parameter DTSTAMP missing", fault: "output-stored-missing-dtstamp", detail: "DTSTAMP parameter count = 0", successNote: addSuccess, want: first},
		{name: "stored parameter DTSTAMP duplicated", fault: "output-stored-duplicate-dtstamp", detail: "DTSTAMP parameter count = 2", successNote: addSuccess, want: first},
		{name: "stored attendee reference missing", fault: "output-stored-missing-ref", detail: "ATTENDEE-REF parameter count = 0", successNote: addSuccess, want: first},
		{name: "stored attendee reference mismatched", fault: "output-stored-wrong-ref", detail: "ATTENDEE-REF = \"mailto:mallory@example.test\"", successNote: addSuccess, want: first},
		{name: "stored attendee reference unquoted", fault: "output-stored-unquoted-ref", detail: "ATTENDEE-REF parameter is not DQUOTE enclosed", successNote: addSuccess, want: first},
		{name: "stored attendee reference parameter duplicated", fault: "output-stored-duplicate-ref", detail: "ATTENDEE-REF parameter count = 2", successNote: addSuccess, want: first},
		{name: "stored comment duplicated for reference", fault: "output-stored-duplicate-comment", detail: "duplicate ATTENDEE-COMMENT for reference", successNote: addSuccess, want: first},
		{name: "REPLY parameter DTSTAMP not UTC", fault: "output-reply-non-utc", detail: "REPLY output VEVENT ATTENDEE-COMMENT 1 DTSTAMP parameter: timestamp", successNote: addSuccess, want: first},
		{name: "REPLY attendee reference missing", fault: "output-reply-missing-ref", detail: "REPLY output VEVENT ATTENDEE-COMMENT 1 ATTENDEE-REF parameter count = 0", successNote: addSuccess, want: first},
		{name: "REPLY attendee reference mismatched", fault: "output-reply-wrong-ref", detail: "REPLY output VEVENT ATTENDEE-COMMENT 1 ATTENDEE-REF =", successNote: addSuccess, want: first},
		{name: "REPLY comment duplicated for reference", fault: "output-reply-duplicate-comment", detail: "REPLY output VEVENT ATTENDEE-COMMENT 2 duplicate ATTENDEE-COMMENT", successNote: addSuccess, want: first},
		{name: "attendee REQUEST leaks comment", fault: "output-attendee-request-leak", detail: "attendee-bound REQUEST contains 1 ATTENDEE-COMMENT properties, want none", successNote: updateSuccess, want: strictPrivateCommentsWant(104, 0, 2, 5, 55, 32, 10, 3)},
		{name: "organizer update changes comment", fault: "output-organizer-update-changes-comment", detail: "organizer-triggered update changed server-owned ATTENDEE-COMMENT data", successNote: updateSuccess, want: strictPrivateCommentsWant(104, 0, 2, 5, 55, 32, 10, 3)},
		{name: "final retrieval DTSTAMP not UTC", fault: "output-final-non-utc", detail: "final output retrieved organizer data VEVENT ATTENDEE-COMMENT 1 DTSTAMP parameter", successNote: updateSuccess, want: strictPrivateCommentsWant(105, 0, 2, 5, 56, 32, 10, 3)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentOutputEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.5-server-output-validation")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("fault was not isolated to one assertion: %s", result.Detail)
			}
			if test.successNote != "" && !strings.Contains(result.Detail, test.successNote) {
				t.Errorf("output fault did not preserve successful client PUT status %q: %s", test.successNote, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentOutputCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(243, 0, 4, 10, 143, 58, 28, 6), wantCalendars: 4},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(257, 0, 4, 10, 153, 62, 28, 6)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentOutputEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.5-server-output-validation")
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

func TestStrictPrivateCommentOutputValidatorMatrix(t *testing.T) {
	faults := []string{
		"output-stored-component-non-utc",
		"output-stored-non-utc",
		"output-stored-missing-dtstamp",
		"output-stored-duplicate-dtstamp",
		"output-stored-missing-ref",
		"output-stored-wrong-ref",
		"output-stored-unquoted-ref",
		"output-stored-duplicate-ref",
		"output-stored-duplicate-comment",
	}
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL"} {
		attendee := "mailto:alice@example.test"
		body := strictPrivateCommentsBody(component, "output-"+strings.ToLower(component)+"@caldavtest.invalid", "mailto:bob@example.test", attendee, "test-run")
		line := strictPrivateCommentOutputFakeReplyComment("default", 1)
		body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
		if err != nil {
			t.Fatal(err)
		}
		if !strictPrivateCommentOutputValidate(&harness.T{}, component+" valid", body) {
			t.Errorf("%s valid output was rejected", component)
		}
		for _, fault := range faults {
			mutated := strictPrivateCommentOutputFakeStoredMutation(body, component, fault)
			if strictPrivateCommentOutputValidate(&harness.T{}, component+" "+fault, mutated) {
				t.Errorf("%s fault %s was accepted", component, fault)
			}
		}
		distinct := body
		distinct, err = strictAgentInsertPropertyLine(distinct, strictAllowedChangeTarget{component: component}, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:other@example.test")
		if err != nil {
			t.Fatal(err)
		}
		distinct, err = strictAgentInsertPropertyLine(distinct, strictAllowedChangeTarget{component: component}, strings.Replace(line, attendee, "mailto:other@example.test", 1))
		if err != nil {
			t.Fatal(err)
		}
		if !strictPrivateCommentOutputValidate(&harness.T{}, component+" distinct references", distinct) {
			t.Errorf("%s distinct attendee references were rejected as duplicates", component)
		}
	}
}

func TestStrictPrivateCommentOutputMessageProfiles(t *testing.T) {
	object := &strictPrivateCommentsObject{component: "VEVENT", uid: "output-message@caldavtest.invalid"}
	organizer := "mailto:bob@example.test"
	attendee := "mailto:alice@example.test"
	body := strictPrivateCommentsBody(object.component, object.uid, organizer, attendee, "test-run")
	body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: object.component}, strictPrivateCommentOutputFakeReplyComment("default", 1))
	if err != nil {
		t.Fatal(err)
	}
	body, err = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REPLY")
	if err != nil {
		t.Fatal(err)
	}
	if !strictPrivateCommentOutputMessage(&harness.T{}, "organizer-bound REPLY", body, object, organizer, attendee, "REPLY", false) {
		t.Errorf("valid organizer-bound REPLY comment was rejected")
	}
	request, err := strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "modify", "REQUEST")
	if err != nil {
		t.Fatal(err)
	}
	if strictPrivateCommentOutputMessage(&harness.T{}, "attendee-bound REQUEST leak", request, object, organizer, attendee, "REQUEST", true) {
		t.Errorf("attendee-bound REQUEST comment leak was accepted")
	}
	sanitized, err := strictAllowedChangeEditProperty(request, strictAllowedChangeTarget{component: object.component}, strictPrivateAttendeeCommentProperty, "remove", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strictPrivateCommentOutputMessage(&harness.T{}, "attendee-bound REQUEST sanitized", sanitized, object, organizer, attendee, "REQUEST", true) {
		t.Errorf("sanitized attendee-bound REQUEST was rejected")
	}
}

func TestStrictPrivateCommentOutputReplyIsolation(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		fake := newStrictSchedulingFake()
		private := strictPrivateCommentOutputEnableFake(fake, "missing-comment")
		body := strictPrivateCommentsBody(component, "output-reply@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
		body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentLine(strictPrivateCommentValue{value: "preserve payload", fixture: "output-reply"}))
		if err != nil {
			t.Fatal(err)
		}
		private.deliverOutputReply(fake, body, component)
		reply := fake.objects["/inbox-bob/private-comment-0001.ics"]
		if len(reply) == 0 {
			t.Fatalf("%s output REPLY was truncated by a legacy fault", component)
		}
		if methods := strictSchedulingMatrixTopLevelProperties(reply, "METHOD"); len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
			t.Errorf("%s output REPLY METHOD = %+v", component, methods)
		}
		if properties := strictPrivateCommentOrganizerProperties(reply, component, strictPrivateCommentProperty); len(properties) != 1 || properties[0].value != "preserve payload" {
			t.Errorf("%s output REPLY private comments = %+v", component, properties)
		}
		if component == "VTODO" {
			statuses := strictPrivateCommentsComponentProperties(reply, "VTODO", "REQUEST-STATUS")
			if len(statuses) != 1 || statuses[0].Value != "2.0;Success" {
				t.Errorf("VTODO output REPLY REQUEST-STATUS = %+v", statuses)
			}
		}
	}
}

func TestStrictPrivateCommentOutputRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.5-server-output-validation"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
