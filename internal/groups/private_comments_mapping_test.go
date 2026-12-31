package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictPrivateCommentMappingCaseID = "19k.6-recurring-multi-component-mapping"

func TestStrictPrivateCommentMappingCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictPrivateCommentsFake)
		detail string
		note   string
		want   strictPrivateCommentsCounters
	}{
		{name: "default", fault: "default", detail: "completed recurring and multi-component mapping for 2 component types", want: strictPrivateCommentsWant(173, 0, 6, 10, 93, 44, 20, 4)},
		{name: "alternate update status", fault: "alternate-status", detail: "completed recurring and multi-component mapping for 2 component types", want: strictPrivateCommentsWant(173, 0, 6, 10, 93, 44, 20, 4)},
		{name: "reordered and folded", fault: "reordered-folded", detail: "completed recurring and multi-component mapping for 2 component types", want: strictPrivateCommentsWant(173, 0, 6, 10, 93, 44, 20, 4)},
		{name: "initial normal replies", fault: "initial-normal-replies", detail: "completed recurring and multi-component mapping for 2 component types", want: strictPrivateCommentsWant(237, 0, 6, 10, 153, 44, 24, 8)},
		{name: "component advertisement hidden", fault: "default", setup: func(private *strictPrivateCommentsFake) { private.componentsPresent = false }, detail: "completed recurring and multi-component mapping for 2 component types", want: strictPrivateCommentsWant(173, 0, 6, 10, 93, 44, 20, 4)},
		{name: "VEVENT not advertised", fault: "vevent-not-advertised", detail: "completed recurring and multi-component mapping for 1 component types", note: "VEVENT mapping profile unavailable", want: strictPrivateCommentsWant(108, 0, 6, 5, 51, 32, 14, 2)},
		{name: "VTODO calendar refused", fault: "vtodo-refused", detail: "completed recurring and multi-component mapping for 1 component types", note: "VTODO mapping profile unavailable", want: strictPrivateCommentsWant(95, 0, 4, 5, 45, 31, 10, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentMappingEnableFake(fake, test.fault)
			if test.setup != nil {
				test.setup(private)
			}
			result := runStrictPrivateCommentsCaseID(t, fake, strictPrivateCommentMappingCaseID)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted reduced-coverage note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictPrivateCommentMappingSkipDiscovery(t *testing.T) {
	for _, test := range []struct {
		name   string
		setup  func(*strictPrivateCommentsFake)
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "token not advertised", setup: func(private *strictPrivateCommentsFake) { private.token = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "calendar home unavailable", setup: func(private *strictPrivateCommentsFake) { private.calendarHome = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "primary address unavailable", setup: func(private *strictPrivateCommentsFake) { private.primaryAddress = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "second user not advertised", setup: func(private *strictPrivateCommentsFake) { private.secondUser = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "second client unavailable", setup: func(private *strictPrivateCommentsFake) { private.client2 = false }, detail: "second or third user is unavailable", want: strictPrivateCommentsCounters{}},
		{name: "third user not advertised", setup: func(private *strictPrivateCommentsFake) { private.thirdUser = false }, detail: "not advertised", want: strictPrivateCommentsCounters{}},
		{name: "third client unavailable", setup: func(private *strictPrivateCommentsFake) { private.client3 = false }, detail: "second or third user is unavailable", want: strictPrivateCommentsCounters{}},
		{name: "organizer address missing", setup: func(private *strictPrivateCommentsFake) { private.organizerAddress = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer Inbox missing", setup: func(private *strictPrivateCommentsFake) { private.organizerInbox = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "organizer home missing", setup: func(private *strictPrivateCommentsFake) { private.organizerHome = false }, detail: "organizer address, Inbox, or calendar home is unavailable", want: strictPrivateCommentsWant(6, 0, 0, 0, 0, 6, 0, 0)},
		{name: "third address missing", setup: func(private *strictPrivateCommentsFake) { private.thirdAddress = false }, detail: "third-user address or calendar home is unavailable", want: strictPrivateCommentsWant(9, 0, 0, 0, 0, 9, 0, 0)},
		{name: "third home missing", setup: func(private *strictPrivateCommentsFake) { private.thirdHome = false }, detail: "third-user address or calendar home is unavailable", want: strictPrivateCommentsWant(9, 0, 0, 0, 0, 9, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentMappingEnableFake(fake, "default")
			test.setup(private)
			result := runStrictPrivateCommentsCaseID(t, fake, strictPrivateCommentMappingCaseID)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentMappingSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "all calendars refused", fault: "calendar-refused", detail: "no VEVENT or VTODO recurrence mapping profile is supported", want: strictPrivateCommentsWant(25, 0, 2, 0, 5, 18, 0, 0)},
		{name: "attendee baselines refused", fault: "baseline-refused", detail: "no VEVENT or VTODO recurrence mapping profile is supported", want: strictPrivateCommentsWant(89, 0, 6, 4, 35, 30, 14, 0)},
		{name: "organizer baselines refused", fault: "organizer-baseline-refused", detail: "no VEVENT or VTODO recurrence mapping profile is supported", want: strictPrivateCommentsWant(67, 0, 6, 2, 23, 26, 10, 0)},
		{name: "third baselines refused", fault: "third-baseline-refused", detail: "no VEVENT or VTODO recurrence mapping profile is supported", want: strictPrivateCommentsWant(107, 0, 6, 6, 45, 34, 16, 0)},
		{name: "organizer Inbox refused", fault: "inbox-refused", detail: "organizer Inbox /inbox-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(10, 0, 0, 0, 0, 10, 0, 0)},
		{name: "organizer home refused", fault: "home-refused", detail: "calendar home /calendars-bob/ unavailable with HTTP 403", want: strictPrivateCommentsWant(13, 0, 0, 0, 1, 12, 0, 0)},
		{name: "third home refused", fault: "third-home-refused", detail: "calendar home /calendars-charlie/ unavailable with HTTP 403", want: strictPrivateCommentsWant(14, 0, 0, 0, 1, 13, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentMappingEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, strictPrivateCommentMappingCaseID)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentMappingFailures(t *testing.T) {
	first := strictPrivateCommentsWant(126, 0, 6, 7, 58, 38, 17, 1)
	reply := strictPrivateCommentsWant(125, 0, 6, 7, 57, 38, 17, 1)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateCommentsCounters
	}{
		{name: "malformed organizer Inbox", fault: "inbox-malformed", detail: "returned malformed XML", want: strictPrivateCommentsWant(10, 0, 0, 0, 0, 10, 0, 0)},
		{name: "malformed home baseline", fault: "home-malformed", detail: "returned malformed XML", want: strictPrivateCommentsWant(12, 0, 0, 0, 1, 11, 0, 0)},
		{name: "stored comments missing", fault: "mapping-stored-missing", detail: "ATTENDEE-COMMENT count = 0", want: first},
		{name: "override comment crossed to master", fault: "mapping-master-cross", detail: "duplicate ATTENDEE-COMMENT", want: first},
		{name: "master comment crossed to override", fault: "mapping-override-cross", detail: "duplicate ATTENDEE-COMMENT", want: first},
		{name: "missing override not created", fault: "mapping-override-missing", detail: "override-two component count = 0", want: first},
		{name: "new override loses other attendee", fault: "mapping-override-attendee", detail: "matching ATTENDEE count for mailto:charlie@example.test = 0", want: first},
		{name: "attendee reference crossed", fault: "mapping-attendee-cross", detail: "missing ATTENDEE-COMMENT for mailto:charlie@example.test", want: strictPrivateCommentsWant(139, 0, 6, 8, 67, 40, 18, 2)},
		{name: "component type crossed", fault: "mapping-component-cross", detail: "ATTENDEE-COMMENT count = 3, want 1", want: strictPrivateCommentsWant(154, 0, 6, 9, 78, 42, 19, 3)},
		{name: "stored comment duplicated", fault: "mapping-stored-duplicate", detail: "duplicate ATTENDEE-COMMENT", want: first},
		{name: "stored comment value wrong", fault: "mapping-stored-wrong-value", detail: "wrong mapped comment", want: first},
		{name: "REPLY comment crossed recurrence", fault: "mapping-reply-cross", detail: "override-two private comment count = 0", want: reply},
		{name: "REPLY comment missing", fault: "mapping-reply-missing-comment", detail: "private comment count = 2, want 3", want: reply},
		{name: "REPLY attendee wrong", fault: "mapping-reply-wrong-attendee", detail: "matching ATTENDEE count for mailto:alice@example.test = 0", want: reply},
		{name: "REPLY missing", fault: "missing-reply", detail: "produced 0 new organizer messages", want: strictPrivateCommentsWant(121, 0, 6, 7, 54, 38, 16, 0)},
		{name: "REPLY duplicated", fault: "extra-reply", detail: "produced 2 new organizer messages", want: strictPrivateCommentsWant(129, 0, 6, 7, 60, 38, 18, 2)},
		{name: "organizer object missing", fault: "mapping-organizer-missing", detail: "organizer VEVENT baseline GET returned HTTP 404", want: strictPrivateCommentsWant(45, 0, 3, 1, 14, 22, 5, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			strictPrivateCommentMappingEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, strictPrivateCommentMappingCaseID)
			strictPrivateCommentsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
		})
	}
}

func TestStrictPrivateCommentMappingCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictPrivateCommentsCounters
		wantCalendars int
		wantObjects   int
		wantMessages  int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictPrivateCommentsWant(190, 0, 6, 10, 93, 49, 32, 4), wantCalendars: 6},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPrivateCommentsWant(210, 0, 6, 10, 107, 55, 32, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentMappingEnableFake(fake, test.fault)
			result := runStrictPrivateCommentsCaseID(t, fake, strictPrivateCommentMappingCaseID)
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

func TestStrictPrivateCommentMappingStoredMatrix(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		uid := "mapping-" + strings.ToLower(component) + "@caldavtest.invalid"
		organizer := "mailto:bob@example.test"
		alice := "mailto:alice@example.test"
		charlie := "mailto:charlie@example.test"
		object := &strictPrivateCommentsObject{component: component, uid: uid}
		body := strictPrivateCommentMappingBody(component, uid, organizer, "test-run", "organizer", []string{alice, charlie}, true)
		aliceComments := strictPrivateCommentMappingComments(component, alice, "alice")
		charlieComments := strictPrivateCommentMappingComments(component, charlie, "charlie")
		expected := append(append([]strictPrivateCommentMappingComment{}, aliceComments...), charlieComments...)
		for _, comment := range expected {
			line := strictPrivateAttendeeCommentProperty + ";" + strictPrivateAttendeeCommentDTSTAMP + "=20260102T030405Z;" + strictPrivateAttendeeCommentRef + `="` + comment.respondent + `":` + comment.value
			var err error
			body, err = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component, recurrenceID: comment.target.recurrenceID}, line)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !strictPrivateCommentMappingVerifyStored(&harness.T{}, component+" valid", body, object, organizer, []string{alice, charlie}, strictPrivateCommentMappingTargets(component, true), expected) {
			t.Errorf("%s valid recurring two-attendee storage was rejected", component)
		}
		missing := strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideTwo)
		removed, err := strictAllowedChangeRemoveComponent(body, strictAllowedChangeTarget{component: component, recurrenceID: missing.recurrenceID})
		if err != nil {
			t.Fatal(err)
		}
		if strictPrivateCommentMappingVerifyStored(&harness.T{}, component+" missing override", removed, object, organizer, []string{alice, charlie}, strictPrivateCommentMappingTargets(component, true), expected) {
			t.Errorf("%s missing override was accepted", component)
		}
		other := "VTODO"
		if component == "VTODO" {
			other = "VEVENT"
		}
		otherBody := strictPrivateCommentMappingBody(other, uid, organizer, "test-run", "organizer", []string{alice, charlie}, false)
		otherComponent, err := strictAllowedChangeComponentBody(otherBody, strictAllowedChangeTarget{component: other})
		if err != nil {
			t.Fatal(err)
		}
		mixed, err := strictAllowedChangeInsertComponent(body, strictAllowedChangeTarget{component: "VCALENDAR"}, strictAllowedChangeTarget{component: other}, ical.Unfold(string(otherComponent)))
		if err != nil {
			t.Fatal(err)
		}
		if strictPrivateCommentMappingVerifyStored(&harness.T{}, component+" synthetic mixed-type reference", mixed, object, organizer, []string{alice, charlie}, strictPrivateCommentMappingTargets(component, true), expected) {
			t.Errorf("%s synthetic mixed-type reference was accepted", component)
		}
		before := strictPrivateCommentMappingCommentSnapshot(body, component)
		target := strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideOne)
		properties := strictPrivateCommentMappingProperties(body, target, strictPrivateAttendeeCommentProperty)
		if len(properties) != 2 {
			t.Fatalf("%s comment properties = %d, want two", component, len(properties))
		}
		changed := properties[0]
		changed.value += " changed"
		key := target.name + "\x00" + alice
		if before[key] == strictPrivateCommentMappingPropertyCanonical(changed) {
			t.Errorf("%s comment snapshot did not detect a value change", component)
		}
	}
}

func TestStrictPrivateCommentMappingReplyMatrix(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		for _, fault := range []string{"default", "mapping-reply-cross", "mapping-reply-missing-comment", "mapping-reply-wrong-attendee"} {
			fake := newStrictSchedulingFake()
			private := strictPrivateCommentMappingEnableFake(fake, fault)
			uid := "mapping-reply-" + strings.ToLower(component) + "@caldavtest.invalid"
			organizer := "mailto:bob@example.test"
			attendee := "mailto:alice@example.test"
			object := &strictPrivateCommentsObject{component: component, uid: uid}
			body := strictPrivateCommentMappingBody(component, uid, organizer, "test-run", "alice", []string{attendee}, true)
			expected := strictPrivateCommentMappingComments(component, attendee, "alice")
			body, err := strictPrivateCommentMappingAddComments(body, expected)
			if err != nil {
				t.Fatal(err)
			}
			reply := private.mappingReply(body, component)
			valid := strictPrivateCommentMappingVerifyReply(&harness.T{}, component+" "+fault, reply, object, organizer, expected)
			if fault == "default" && !valid {
				t.Errorf("%s valid multi-component REPLY was rejected", component)
			}
			if fault != "default" && valid {
				t.Errorf("%s fault %s was accepted", component, fault)
			}
		}
	}
}

func TestStrictPrivateCommentMappingRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateComments(runner)
	results := runner.RunSelected(context.Background(), []string{strictPrivateCommentMappingCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
