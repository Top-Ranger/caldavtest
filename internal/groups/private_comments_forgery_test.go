package groups

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictPrivateCommentForgeryCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", note: "valid-calendar-data", want: strictPrivateCommentsWant(484, 0, 6, 28, 307, 114, 29, 2)},
		{name: "alternate rejection status", fault: "alternate-status", detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", want: strictPrivateCommentsWant(484, 0, 6, 28, 307, 114, 29, 2)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", want: strictPrivateCommentsWant(484, 0, 6, 28, 307, 114, 29, 2)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", want: strictPrivateCommentsWant(572, 0, 6, 28, 393, 114, 31, 4)},
		{name: "alternate duplicate error", fault: "forgery-alternate-duplicate-error", detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", note: "no-duplicate-private-comments", want: strictPrivateCommentsWant(484, 0, 6, 28, 307, 114, 29, 2)},
		{name: "component advertisement hidden", fault: "components-hidden", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "completed duplicate rejection for 3 component profiles and server-owned change rejection for 2 REPLY profiles", want: strictPrivateCommentsWant(484, 0, 6, 28, 307, 114, 29, 2)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "completed duplicate rejection for 2 component profiles and server-owned change rejection for 1 REPLY profiles", note: "VEVENT variants skipped", want: strictPrivateCommentsWant(302, 0, 6, 17, 179, 78, 22, 1)},
		{name: "VJOURNAL only", fault: "vjournal-only", detail: "completed duplicate rejection for 1 component profiles and server-owned change rejection for 0 REPLY profiles", note: "VJOURNAL covers duplicate PUT rejection only", want: strictPrivateCommentsWant(140, 0, 6, 6, 71, 42, 15, 0)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "completed duplicate rejection for 2 component profiles and server-owned change rejection for 1 REPLY profiles", note: "VTODO organizer calendar unavailable", want: strictPrivateCommentsWant(294, 0, 5, 17, 176, 76, 20, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentForgeryEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.4-forged-duplicate-comments")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentForgerySkip(t *testing.T) {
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
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT, VTODO, or VJOURNAL forgery profile is supported", want: strictPrivateCommentsWant(34, 0, 3, 0, 12, 16, 3, 0)},
		{name: "all attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT, VTODO, or VJOURNAL forgery profile is supported", want: strictPrivateCommentsWant(99, 0, 6, 6, 43, 26, 18, 0)},
		{name: "all organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT, VTODO, or VJOURNAL forgery profile is supported", want: strictPrivateCommentsWant(70, 0, 6, 3, 27, 22, 12, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(12, 0, 0, 0, 2, 10, 0, 0)},
		{name: "attendee Inbox refused", fault: "attendee-inbox-refused", detail: "attendee Inbox /inbox/ unavailable with HTTP 403", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentForgeryEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.4-forged-duplicate-comments")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentForgeryFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "malformed organizer Inbox", fault: "inbox-malformed", detail: "organizer Inbox PROPFIND", want: strictPrivateCommentsWant(7, 0, 0, 0, 0, 7, 0, 0)},
		{name: "malformed home baseline", fault: "home-malformed", detail: "calendar home PROPFIND", want: strictPrivateCommentsWant(11, 0, 0, 0, 2, 9, 0, 0)},
		{name: "malformed attendee Inbox", fault: "attendee-inbox-malformed", detail: "attendee Inbox PROPFIND", want: strictPrivateCommentsWant(9, 0, 0, 0, 1, 8, 0, 0)},
		{name: "accepted duplicate", fault: "forgery-accepted", detail: "duplicate PRIVATE-COMMENT overwrite: status 204, want non-2xx", want: strictPrivateCommentsWant(63, 0, 2, 3, 28, 24, 6, 0)},
		{name: "wrong error root", fault: "forgery-wrong-root", detail: "error response root is not DAV:error", want: strictPrivateCommentsWant(63, 0, 2, 3, 28, 24, 6, 0)},
		{name: "nested duplicate error", fault: "forgery-nested-error", detail: "DAV:error missing a direct CS or CALDAV precondition", want: strictPrivateCommentsWant(63, 0, 2, 3, 28, 24, 6, 0)},
		{name: "malformed duplicate error", fault: "forgery-malformed-error", detail: "malformed error XML", want: strictPrivateCommentsWant(63, 0, 2, 3, 28, 24, 6, 0)},
		{name: "duplicate mutates attendee object", fault: "forgery-duplicate-state", detail: "attendee object stored hierarchical data changed after rejected PUT", want: strictPrivateCommentsWant(63, 0, 2, 3, 28, 24, 6, 0)},
		{name: "private create remains", fault: "forgery-create-residual", detail: "duplicate PRIVATE-COMMENT create attempted creation remains accessible", want: strictPrivateCommentsWant(82, 0, 2, 4, 40, 28, 8, 0)},
		{name: "attendee create remains", fault: "forgery-attendee-create-residual", detail: "duplicate ATTENDEE-COMMENT create attempted creation remains accessible", want: strictPrivateCommentsWant(112, 0, 2, 6, 59, 36, 9, 0)},
		{name: "private duplicate reply", fault: "forgery-duplicate-reply", detail: "duplicate PRIVATE-COMMENT overwrite produced 1 organizer messages after rejected PUT, want none", want: strictPrivateCommentsWant(67, 0, 2, 3, 31, 24, 7, 1)},
		{name: "accepted attendee duplicate", fault: "forgery-duplicate-accepted", detail: "duplicate ATTENDEE-COMMENT overwrite: status 204, want non-2xx", want: strictPrivateCommentsWant(95, 0, 2, 5, 48, 32, 8, 0)},
		{name: "attendee duplicate reply", fault: "forgery-attendee-reply", detail: "duplicate ATTENDEE-COMMENT overwrite produced 1 organizer messages after rejected PUT, want none", want: strictPrivateCommentsWant(99, 0, 2, 5, 51, 32, 9, 1)},
		{name: "accepted server-owned change", fault: "forgery-change-accepted", detail: "client ATTENDEE-COMMENT value change: status 204, want non-2xx", want: strictPrivateCommentsWant(154, 0, 2, 9, 87, 46, 10, 1)},
		{name: "wrong server-owned change precondition", fault: "forgery-change-wrong-precondition", detail: "DAV:error missing direct child {http://calendarserver.org/ns/}valid-attendee-comment-change", want: strictPrivateCommentsWant(154, 0, 2, 9, 87, 46, 10, 1)},
		{name: "server-owned change mutates organizer", fault: "forgery-change-state", detail: "organizer object stored hierarchical data changed after rejected PUT", want: strictPrivateCommentsWant(154, 0, 2, 9, 87, 46, 10, 1)},
		{name: "server-owned change reply", fault: "forgery-change-reply", detail: "client ATTENDEE-COMMENT value change produced 1 organizer messages after rejected PUT, want none", want: strictPrivateCommentsWant(158, 0, 2, 9, 90, 46, 11, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentForgeryEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.4-forged-duplicate-comments")
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("fault was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentForgeryCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(515, 0, 6, 28, 314, 120, 47, 2), wantCalendars: 6},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(536, 0, 6, 28, 329, 126, 47, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentForgeryEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, "19k.4-forged-duplicate-comments")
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

func TestStrictPrivateCommentForgeryDocumentMutations(t *testing.T) {
	for _, component := range strictPrivateCommentForgeryComponents() {
		uid := "forgery-" + strings.ToLower(component) + "@caldavtest.invalid"
		attendee := "mailto:alice@example.test"
		body := strictPrivateCommentsBody(component, uid, "mailto:bob@example.test", attendee, "test-run")
		if component == "VJOURNAL" {
			if properties := strictPrivateCommentsComponentProperties(body, component, "DUE"); len(properties) != 0 {
				t.Errorf("VJOURNAL fixture contains DUE properties: %+v", properties)
			}
			if properties := strictPrivateCommentsComponentProperties(body, component, "PRIORITY"); len(properties) != 0 {
				t.Errorf("VJOURNAL fixture contains PRIORITY properties: %+v", properties)
			}
		}
		privateDuplicate, err := strictPrivateCommentForgeryDuplicateBody(body, component, strictPrivateCommentProperty, "", attendee, false)
		if err != nil {
			t.Fatal(err)
		}
		if properties := strictPrivateCommentOrganizerProperties(privateDuplicate, component, strictPrivateCommentProperty); len(properties) != 2 {
			t.Errorf("%s private duplicate count = %d, want two", component, len(properties))
		}
		privateCreateUID := "create-" + strings.ToLower(component) + "@caldavtest.invalid"
		privateCreate, err := strictPrivateCommentForgeryDuplicateBody(body, component, strictPrivateCommentProperty, privateCreateUID, attendee, false)
		if err != nil {
			t.Fatal(err)
		}
		if properties := strictPrivateCommentsComponentProperties(privateCreate, component, "UID"); len(properties) != 1 || properties[0].Value != privateCreateUID {
			t.Errorf("%s private create UID = %+v, want %s", component, properties, privateCreateUID)
		}
		attendeeOne, err := strictPrivateCommentForgeryDuplicateBody(body, component, strictPrivateAttendeeCommentProperty, "", attendee, true)
		if err != nil {
			t.Fatal(err)
		}
		attendeeDuplicate, err := strictPrivateCommentForgeryDuplicateBody(attendeeOne, component, strictPrivateAttendeeCommentProperty, "", attendee, true)
		if err != nil {
			t.Fatal(err)
		}
		properties := strictPrivateCommentOrganizerProperties(attendeeDuplicate, component, strictPrivateAttendeeCommentProperty)
		if len(properties) != 2 {
			t.Fatalf("%s attendee duplicate count = %d, want two", component, len(properties))
		}
		for _, property := range properties {
			refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
			if len(refs) != 1 || refs[0].value != attendee || !refs[0].quoted {
				t.Errorf("%s duplicate attendee references = %+v", component, refs)
			}
			if stamps := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP); len(stamps) != 1 {
				t.Errorf("%s duplicate attendee DTSTAMP parameters = %+v", component, stamps)
			}
		}
		original := strictPrivateCommentOrganizerProperties(attendeeOne, component, strictPrivateAttendeeCommentProperty)[0]
		originalStamp := strictPrivateCommentOrganizerParameters(original, strictPrivateAttendeeCommentDTSTAMP)[0].value
		valueChanged, err := strictPrivateCommentForgeryChangeBody(attendeeOne, component, "value", attendee)
		if err != nil {
			t.Fatal(err)
		}
		valueProperty := strictPrivateCommentOrganizerProperties(valueChanged, component, strictPrivateAttendeeCommentProperty)[0]
		if valueProperty.value != "Client-forged changed value" || strictPrivateCommentOrganizerParameters(valueProperty, strictPrivateAttendeeCommentDTSTAMP)[0].value != originalStamp {
			t.Errorf("%s value change property = %+v", component, valueProperty)
		}
		stampChanged, err := strictPrivateCommentForgeryChangeBody(attendeeOne, component, "dtstamp", attendee)
		if err != nil {
			t.Fatal(err)
		}
		stampProperty := strictPrivateCommentOrganizerProperties(stampChanged, component, strictPrivateAttendeeCommentProperty)[0]
		if stampProperty.value != original.value || strictPrivateCommentOrganizerParameters(stampProperty, strictPrivateAttendeeCommentDTSTAMP)[0].value != "20000101T000000Z" {
			t.Errorf("%s DTSTAMP change property = %+v", component, stampProperty)
		}
		refChanged, err := strictPrivateCommentForgeryChangeBody(attendeeOne, component, "ref", attendee)
		if err != nil {
			t.Fatal(err)
		}
		refProperty := strictPrivateCommentOrganizerProperties(refChanged, component, strictPrivateAttendeeCommentProperty)[0]
		refs := strictPrivateCommentOrganizerParameters(refProperty, strictPrivateAttendeeCommentRef)
		if len(refs) != 1 || refs[0].value != "mailto:mallory@example.test" || !refs[0].quoted || refProperty.value != original.value {
			t.Errorf("%s reference change property = %+v", component, refProperty)
		}
		if _, err := strictPrivateCommentForgeryChangeBody(attendeeOne, component, "unknown", attendee); err == nil {
			t.Errorf("%s unknown change was accepted", component)
		}
		if _, err := strictPrivateCommentForgeryDuplicateBody(body, component, "X-UNKNOWN", "", attendee, false); err == nil {
			t.Errorf("%s unknown duplicate property was accepted", component)
		}
	}
}

func TestStrictPrivateCommentForgeryProfileMatrix(t *testing.T) {
	if got, want := strictPrivateCommentForgeryComponents(), []string{"VEVENT", "VTODO", "VJOURNAL"}; !reflect.DeepEqual(got, want) {
		t.Errorf("forgery components = %q, want %q", got, want)
	}
	for component, want := range map[string]bool{"VEVENT": true, "VTODO": true, "VJOURNAL": false} {
		if got := strictPrivateCommentForgeryServerComponent(component); got != want {
			t.Errorf("server component %s = %t, want %t", component, got, want)
		}
	}
	root, err := strictParseXML([]byte(`<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="http://calendarserver.org/ns/"><C:valid-calendar-data/><CS:no-duplicate-private-comments/></D:error>`))
	if err != nil {
		t.Fatal(err)
	}
	wantErrors := []string{"{http://calendarserver.org/ns/}no-duplicate-private-comments", "{urn:ietf:params:xml:ns:caldav}valid-calendar-data"}
	if got := strictPrivateCommentForgeryDirectErrors(root); !reflect.DeepEqual(got, wantErrors) {
		t.Errorf("direct errors = %q, want %q", got, wantErrors)
	}
	nested, err := strictParseXML([]byte(`<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:wrapper><C:valid-calendar-data/></D:wrapper></D:error>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strictPrivateCommentForgeryDirectErrors(nested); len(got) != 0 {
		t.Errorf("nested direct errors = %q, want none", got)
	}
}

func TestStrictPrivateCommentForgeryReplyIsolation(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		fake := newStrictSchedulingFake()
		private := strictPrivateCommentForgeryEnableFake(fake, "missing-comment")
		body := strictPrivateCommentsBody(component, "forgery@caldavtest.invalid", "mailto:bob@example.test", "mailto:alice@example.test", "test-run")
		body, err := strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentLine(strictPrivateCommentValue{value: "preserve payload", fixture: "forgery-reply"}))
		if err != nil {
			t.Fatal(err)
		}
		private.deliverForgery(fake, body, component)
		reply := fake.objects["/inbox-bob/private-comment-0001.ics"]
		if len(reply) == 0 {
			t.Fatalf("%s forgery reply was truncated by a legacy fault", component)
		}
		if methods := strictSchedulingMatrixTopLevelProperties(reply, "METHOD"); len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
			t.Errorf("%s forgery reply METHOD = %+v", component, methods)
		}
		if properties := strictPrivateCommentOrganizerProperties(reply, component, strictPrivateCommentProperty); len(properties) != 1 || properties[0].value != "preserve payload" {
			t.Errorf("%s forgery reply private comments = %+v", component, properties)
		}
		if component == "VTODO" {
			statuses := strictPrivateCommentsComponentProperties(reply, "VTODO", "REQUEST-STATUS")
			if len(statuses) != 1 || statuses[0].Value != "2.0;Success" {
				t.Errorf("VTODO forgery reply REQUEST-STATUS = %+v", statuses)
			}
		}
	}
}

func TestStrictPrivateCommentForgeryRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{"19k.4-forged-duplicate-comments"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
