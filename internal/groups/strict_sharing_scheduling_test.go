package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingSchedulingClean(t *testing.T, fake *strictSharingNotificationFake, existingDefault bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	calendars := 0
	owners := 0
	defaultPresent := false
	defaultHref := ""
	if existingDefault {
		calendars = 1
		owners = 1
		defaultPresent = true
		defaultHref = "/calendars/bob/existing-default"
	}
	if snapshot.calendars != calendars || snapshot.calendarOwners != owners || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != 0 || snapshot.mountOwners != 0 || snapshot.invites != 0 || snapshot.notifications != 2 || snapshot.objects != 0 || snapshot.perUserObjects != 0 || snapshot.componentObjects != 0 || snapshot.propertyOverrides != 0 || snapshot.principalCopies != 0 || snapshot.deadProperties != 0 || snapshot.deadControls != 0 || snapshot.perUserProperties != 0 {
		t.Errorf("residual state = %+v", snapshot)
	}
	if snapshot.defaultPresent != defaultPresent || snapshot.defaultHref != defaultHref {
		t.Errorf("default calendar was not restored = %+v", snapshot)
	}
	if snapshot.notificationURLAlice != "/notifications/alice/" || snapshot.notificationURLBob != "/notifications/bob/" {
		t.Errorf("notification URLs changed = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingSchedulingCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		existing      bool
	}{
		{name: "default", replyPosts: 3, documentReads: 33},
		{name: "existing-default", fault: "scheduling-existing-default", replyPosts: 3, documentReads: 33, existing: true},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 24},
		{name: "high-level-rejections", fault: "scheduling-high-level", replyPosts: 3, documentReads: 33},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9a-scheduling-restrictions")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.name == "high-level-rejections" {
				for _, detail := range []string{"wrong-organizer PUT returned HTTP 405", "sharee-move MOVE returned HTTP 405", "shared-default PROPPATCH returned HTTP 403"} {
					if !strings.Contains(result.Detail, detail) {
						t.Errorf("detail = %q, want substring %q", result.Detail, detail)
					}
				}
			} else if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingSchedulingClean(t, fake, test.existing)
			if snapshot.created != 6 || snapshot.sharePosts != 3 || snapshot.replyPosts != test.replyPosts || snapshot.patchRequests != 3 || snapshot.objectPuts != 4 || snapshot.moveRequests != 2 {
				t.Errorf("request counts = %+v", snapshot)
			}
			if test.documentReads != 0 && snapshot.documentReads != test.documentReads {
				t.Errorf("document reads = %d, want %d", snapshot.documentReads, test.documentReads)
			}
		})
	}
}

func TestStrictSharingSchedulingSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", detail: "can-be-shared"},
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
		{name: "inbox-missing", fault: "scheduling-inbox-missing", detail: "scheduling inbox"},
		{name: "default-property-unsupported", fault: "scheduling-default-unsupported", detail: "default-calendar-URL"},
		{name: "destination-refused", fault: "scheduling-destination-refused", detail: "MKCALENDAR"},
		{name: "organizer-control-refused", fault: "scheduling-organizer-control-refused", detail: "control was refused"},
		{name: "move-control-refused", fault: "scheduling-move-control-refused", detail: "owned MOVE control was refused"},
		{name: "default-control-refused", fault: "scheduling-default-control-refused", detail: "owned-calendar control was refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9a-scheduling-restrictions")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingSchedulingClean(t, fake, false)
		})
	}
}

func TestStrictSharingSchedulingFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "organizer-accepted", fault: "scheduling-organizer-accepted", detail: "want a 4xx rejection"},
		{name: "organizer-mutation", fault: "scheduling-organizer-mutation", detail: "sharee object absence"},
		{name: "move-accepted", fault: "scheduling-move-accepted", detail: "want a 4xx rejection"},
		{name: "move-mutation", fault: "scheduling-move-mutation", detail: "source preserved"},
		{name: "default-accepted", fault: "scheduling-default-accepted", detail: "shared default calendar was not rejected"},
		{name: "default-mutation", fault: "scheduling-default-mutation", detail: "shared default calendar changed the original value"},
		{name: "notification-mutation", fault: "scheduling-notification-mutation", detail: "changed sharee scheduling notifications"},
		{name: "owner-wrong", fault: "owner-wrong", detail: "shared calendar owner differs"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9a-scheduling-restrictions")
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
			strictSharingSchedulingClean(t, fake, false)
		})
	}
}
