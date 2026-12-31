package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictSharingDataClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingIsolationClean(t, fake, preexisting)
	if snapshot.calendarOwners != 0 || snapshot.defaultPresent || snapshot.defaultHref != "" {
		t.Errorf("residual scheduling state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingDataProjectionAndEdit(t *testing.T) {
	baseline := strictSharingDataBaseline("projection@caldavtest.local")
	baseline.transp = "OPAQUE"
	baseline.alarm = strictSharingDataOwnerAlarm
	updated, err := strictSharingDataUpdatedBody(strictSharingDataBody(baseline))
	if err != nil {
		t.Fatal(err)
	}
	expected := strictSharingDataUpdated(baseline.uid)
	if !strictSharingDataSameProjection(updated, strictSharingDataBody(expected)) {
		t.Fatalf("shared projection differs\nupdated: %s\nexpected: %s", strictSharingDataProjection(updated), strictSharingDataProjection(strictSharingDataBody(expected)))
	}
	projection := string(strictSharingDataProjection(updated))
	for _, forbidden := range []string{"TRANSP:", "BEGIN:VALARM", "ORGANIZER", "ATTENDEE", "METHOD"} {
		if strings.Contains(projection, forbidden) {
			t.Errorf("projection contains %q: %s", forbidden, projection)
		}
	}
	lines := ical.Unfold(string(updated))
	comment := -1
	firstAlarm := -1
	for index, line := range lines {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if upper == "COMMENT:NEW COMMENT" {
			comment = index
		}
		if upper == "BEGIN:VALARM" && firstAlarm < 0 {
			firstAlarm = index
		}
	}
	if comment < 0 || firstAlarm < 0 || comment > firstAlarm {
		t.Fatalf("COMMENT was inserted after VALARM: comment=%d firstAlarm=%d lines=%q", comment, firstAlarm, lines)
	}
	components := strictSharingCalendarComponents(updated)
	data := components[""]
	if data.transp != "OPAQUE" || !strictSharingCalendarContainsAlarms(data.alarms, []string{strictSharingCalendarAlarmSignature(strictSharingAttendeeAlarm(strictSharingDataOwnerAlarm))}) {
		t.Fatalf("per-user data was not preserved: %+v", data)
	}
}

func TestStrictSharingDataCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 3, documentReads: 9},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 6},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 3, documentReads: 9, preexisting: true},
		{name: "owner-alarm-propagation", fault: "data-owner-alarm-propagation", detail: "SHOULD NOT", replyPosts: 3, documentReads: 9},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9c-shared-data-changes")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingDataClean(t, fake, test.preexisting)
			if snapshot.created != 3 || snapshot.sharePosts != 3 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 6 || snapshot.reportRequests != 6 || snapshot.documentReads != test.documentReads || snapshot.patchRequests != 0 || snapshot.moveRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingDataSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", detail: "can-be-shared"},
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9c-shared-data-changes")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingDataClean(t, fake, false)
		})
	}
}

func TestStrictSharingDataFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "create-refused", fault: "data-create-refused", detail: "create PUT returned HTTP 403"},
		{name: "update-refused", fault: "data-update-refused", detail: "overwrite shared update PUT returned HTTP 403"},
		{name: "delete-refused", fault: "data-delete-refused", detail: "delete shared object DELETE returned HTTP 403"},
		{name: "create-ignored", fault: "data-create-ignored", detail: "returned HTTP 404"},
		{name: "update-ignored", fault: "data-update-ignored", detail: "shared property DTSTAMP differs"},
		{name: "owner-shared-mutation", fault: "data-owner-shared-mutation", detail: "shared property SUMMARY differs"},
		{name: "owner-transp-leak", fault: "data-owner-transp-leak", detail: "TRANSP"},
		{name: "sharee-transp-leak", fault: "data-sharee-transp-leak", detail: "TRANSP"},
		{name: "sharee-alarm-leak", fault: "data-sharee-alarm-leak", detail: "VALARM"},
		{name: "own-alarm-loss", fault: "data-own-alarm-loss", detail: "own VALARM"},
		{name: "delete-source-remains", fault: "data-delete-source-remains", detail: "owner source absence"},
		{name: "delete-unrelated", fault: "data-delete-unrelated", detail: "unrelated object preserved"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9c-shared-data-changes")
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
			strictSharingDataClean(t, fake, false)
		})
	}
}
