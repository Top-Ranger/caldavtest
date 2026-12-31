package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingNotifyClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingIsolationClean(t, fake, preexisting)
	if snapshot.calendarOwners != 0 || snapshot.defaultPresent || snapshot.defaultHref != "" || snapshot.notifyChanges != 0 || snapshot.notifyChangeCounts != 0 {
		t.Errorf("residual notify state = %+v", snapshot)
	}
	return snapshot
}

func strictSharingNotifyRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"19h.11 read-only recipient remove PROPPATCH returned HTTP 207",
		"19h.11 read-only reenabled updated PUT returned HTTP 204",
		"19h.11 read-write recipient remove PROPPATCH returned HTTP 207",
		"19h.11 read-write reenabled updated PUT returned HTTP 204",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictSharingNotifyCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 2, documentReads: 161},
		{name: "collection-coalesced", fault: "notify-collection", replyPosts: 2, documentReads: 104},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 143},
		{name: "mount-href", fault: "notify-mount-href", replyPosts: 2, documentReads: 161},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 2, documentReads: 161, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.11-per-user-notify-changes")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingNotifyRequireCompletion(t, result.Detail)
			snapshot := strictSharingNotifyClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 12 || snapshot.patchRequests != 16 || snapshot.documentReads != test.documentReads || snapshot.reportRequests != 0 || snapshot.moveRequests != 0 || snapshot.copyRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingNotifySkipProfiles(t *testing.T) {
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
			result := runStrictSharingCase(t, fake, "19h.11-per-user-notify-changes")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingNotifyClean(t, fake, false)
		})
	}
}

func TestStrictSharingNotifyFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "property-refused", fault: "notify-property-refused", detail: "required unprotected notify-changes write was refused"},
		{name: "readonly-property-refused", fault: "notify-readonly-refused", detail: "required unprotected notify-changes write was refused"},
		{name: "property-cross-user", fault: "notify-property-cross-user", detail: "read-back differs"},
		{name: "property-wrong-value", fault: "notify-property-wrong-value", detail: "read-back"},
		{name: "created-missing", fault: "notify-created-missing", detail: "enabled resource-change notification missing"},
		{name: "updated-missing", fault: "notify-updated-missing", detail: "enabled resource-change notification missing"},
		{name: "deleted-missing", fault: "notify-deleted-missing", detail: "enabled resource-change notification missing"},
		{name: "disabled-ignored", fault: "notify-disabled-ignored", detail: "generated a resource-change notification while disabled"},
		{name: "wrong-href", fault: "notify-wrong-href", detail: "enabled resource-change notification missing"},
		{name: "collection-wrong-count", fault: "notify-collection-wrong-count", detail: "enabled resource-change notification missing"},
		{name: "remove-refused", fault: "notify-remove-refused", detail: "required unprotected notify-changes write was refused"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.11-per-user-notify-changes")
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
			strictSharingNotifyClean(t, fake, false)
		})
	}
}
