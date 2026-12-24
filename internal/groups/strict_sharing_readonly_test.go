package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingReadonlyClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingIsolationClean(t, fake, preexisting)
	if snapshot.calendarOwners != 0 || snapshot.defaultPresent || snapshot.defaultHref != "" {
		t.Errorf("residual read-only state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingReadonlyCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 5, documentReads: 55},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 40},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 5, documentReads: 55, preexisting: true},
		{name: "high-level-405", fault: "readonly-high-level", detail: "405", replyPosts: 5, documentReads: 55},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9d-readonly-shared-data")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingReadonlyClean(t, fake, test.preexisting)
			if snapshot.created != 10 || snapshot.sharePosts != 5 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 13 || snapshot.reportRequests != 0 || snapshot.documentReads != test.documentReads || snapshot.patchRequests != 1 || snapshot.moveRequests != 2 || snapshot.copyRequests != 2 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingReadonlySkipProfiles(t *testing.T) {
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
			result := runStrictSharingCase(t, fake, "19h.9d-readonly-shared-data")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingReadonlyClean(t, fake, false)
		})
	}
}

func TestStrictSharingReadonlyFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "create-accepted", fault: "readonly-create-accepted", detail: "want a 4xx rejection"},
		{name: "create-ignored", fault: "readonly-create-ignored", detail: "want a 4xx rejection"},
		{name: "create-mutation", fault: "readonly-create-mutation", detail: "changed"},
		{name: "overwrite-accepted", fault: "readonly-overwrite-accepted", detail: "want a 4xx rejection"},
		{name: "overwrite-ignored", fault: "readonly-update-ignored", detail: "want a 4xx rejection"},
		{name: "overwrite-mutation", fault: "readonly-overwrite-mutation", detail: "SUMMARY"},
		{name: "delete-accepted", fault: "readonly-delete-accepted", detail: "want a 4xx rejection"},
		{name: "delete-mutation", fault: "readonly-delete-mutation", detail: "snapshot owner"},
		{name: "move-accepted", fault: "readonly-move-accepted", detail: "want a 4xx rejection"},
		{name: "move-mutation", fault: "readonly-move-mutation", detail: "snapshot owner"},
		{name: "copy-accepted", fault: "readonly-copy-accepted", detail: "want a 4xx rejection"},
		{name: "copy-mutation", fault: "readonly-copy-mutation", detail: "changed"},
		{name: "per-user-calendar-refused", fault: "isolation-readonly-peruser-refused", detail: "per-user calendar control returned HTTP 403"},
		{name: "per-user-webdav-refused", fault: "per-user-readonly-refused", detail: "property write was refused"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9d-readonly-shared-data")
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
			strictSharingReadonlyClean(t, fake, false)
		})
	}
}
