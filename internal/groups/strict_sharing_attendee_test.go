package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictSharingAttendeeClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingIsolationClean(t, fake, preexisting)
	if snapshot.calendarOwners != 0 || snapshot.defaultPresent || snapshot.defaultHref != "" {
		t.Errorf("residual scheduling state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingAttendeeInsertionOrder(t *testing.T) {
	body := strictSharingAttendeeBody("attendee-order@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test", strictSharingAttendeeOther, "", strictSharingAttendeeOwnerAlarm, false, false)
	updated, err := strictSharingAttendeeSetTransp(body, "TRANSPARENT")
	if err != nil {
		t.Fatal(err)
	}
	updated, err = strictSharingAttendeeInsertProperty(updated, []string{strictSharingAttendeeLine("mailto:bob@example.test", "Sharee", "ACCEPTED")})
	if err != nil {
		t.Fatal(err)
	}
	updated, err = strictSharingAttendeeInsert(updated, strictSharingAttendeeAlarm(strictSharingAttendeeShareeAlarm))
	if err != nil {
		t.Fatal(err)
	}
	lines := ical.Unfold(string(updated))
	firstAlarm := -1
	transp := -1
	sharee := -1
	alarms := 0
	for index, line := range lines {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if upper == "BEGIN:VALARM" {
			alarms++
			if firstAlarm < 0 {
				firstAlarm = index
			}
		}
		if upper == "TRANSP:TRANSPARENT" {
			transp = index
		}
		if strings.HasPrefix(upper, "ATTENDEE;") && strings.HasSuffix(upper, ":MAILTO:BOB@EXAMPLE.TEST") {
			sharee = index
		}
	}
	if firstAlarm < 0 || transp < 0 || sharee < 0 || transp > firstAlarm || sharee > firstAlarm || alarms != 2 {
		t.Fatalf("invalid property/component order: firstAlarm=%d transp=%d sharee=%d alarms=%d lines=%q", firstAlarm, transp, sharee, alarms, lines)
	}
	properties := strictSharingAttendeeAddressProperties(updated, "ATTENDEE", "mailto:bob@example.test")
	if len(properties) != 1 || properties[0].Parameters["PARTSTAT"] != "ACCEPTED" || properties[0].Parameters["SCHEDULE-AGENT"] != "CLIENT" {
		t.Fatalf("inserted attendee has wrong parameters: %+v", properties)
	}
}

func TestStrictSharingAttendeeCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 2, documentReads: 6},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 4},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 2, documentReads: 6, preexisting: true},
		{name: "owner-alarm-propagation", fault: "attendee-owner-alarm-propagation", detail: "SHOULD NOT", replyPosts: 2, documentReads: 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9b-attendee-changes")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingAttendeeClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 6 || snapshot.reportRequests != 8 || snapshot.documentReads != test.documentReads || snapshot.patchRequests != 0 || snapshot.moveRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingAttendeeSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", detail: "can-be-shared"},
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
		{name: "owner-address-missing", fault: "attendee-owner-address-missing", detail: "owner calendar-user-address-set is empty"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9b-attendee-changes")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingAttendeeClean(t, fake, false)
		})
	}
}

func TestStrictSharingAttendeeFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "partstat-refused", fault: "attendee-partstat-refused", detail: "listed-partstat attendee update PUT returned HTTP 403"},
		{name: "add-refused", fault: "attendee-add-refused", detail: "unlisted-add attendee update PUT returned HTTP 403"},
		{name: "update-ignored", fault: "attendee-update-ignored", detail: "PARTSTAT"},
		{name: "organizer-mutation", fault: "attendee-organizer-mutation", detail: "owner ORGANIZER changed"},
		{name: "other-attendee-mutation", fault: "attendee-other-mutation", detail: "other attendee changed"},
		{name: "time-mutation", fault: "attendee-time-mutation", detail: "shared marker DTSTART"},
		{name: "extra-attendee-mutation", fault: "attendee-extra-mutation", detail: "ATTENDEE count"},
		{name: "agent-mutation", fault: "attendee-agent-mutation", detail: "SCHEDULE-AGENT"},
		{name: "owner-transp-leak", fault: "attendee-owner-transp-leak", detail: "TRANSP"},
		{name: "sharee-transp-leak", fault: "attendee-sharee-transp-leak", detail: "TRANSP"},
		{name: "sharee-alarm-leak", fault: "attendee-sharee-alarm-leak", detail: "VALARM"},
		{name: "own-alarm-loss", fault: "attendee-own-alarm-loss", detail: "own VALARM"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9b-attendee-changes")
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictSharingAttendeeClean(t, fake, false)
		})
	}
}
