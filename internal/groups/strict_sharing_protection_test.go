package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingProtectionClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	mountOwners := 0
	if preexisting {
		mounts = 1
		mountOwners = 1
	}
	if snapshot.calendars != 0 || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != mounts || snapshot.mountOwners != mountOwners || snapshot.invites != 0 || snapshot.notifications != 2 || snapshot.propertyOverrides != 0 {
		t.Errorf("residual state = %+v", snapshot)
	}
	if snapshot.notificationURLAlice != "/notifications/alice/" || snapshot.notificationURLBob != "/notifications/bob/" {
		t.Errorf("notification URLs were not restored = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingProtectionCompliant(t *testing.T) {
	for _, test := range []struct {
		name        string
		fault       string
		detail      string
		patches     int
		replyPosts  int
		preexisting bool
	}{
		{name: "default", patches: 14, replyPosts: 1},
		{name: "high-level", fault: "proppatch-high-level", patches: 14, replyPosts: 1},
		{name: "allprop-inclusion", fault: "allprop-protection-includes", detail: "SHOULD NOT", patches: 14, replyPosts: 1},
		{name: "mount-modes-absent", fault: "mount-modes-absent", detail: "not assumed", patches: 12, replyPosts: 1},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", patches: 14},
		{name: "preexisting-mount", fault: "preexisting-mount", patches: 14, replyPosts: 1, preexisting: true},
		{name: "notification-url-accepted", fault: "patch-accept-notification-URL", detail: "notification-URL set accepted", patches: 14, replyPosts: 1},
		{name: "notification-url-writable", fault: "notification-url-writable", detail: "changed CS:notification-URL", patches: 16, replyPosts: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4a-protected-property-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingProtectionClean(t, fake, test.preexisting)
			documentReads := 6
			if test.replyPosts == 0 {
				documentReads = 5
			}
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != test.replyPosts || snapshot.patchRequests != test.patches || snapshot.documentReads != documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingProtectionFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "owner-invite-accept", fault: "patch-accept-owner-invite", status: harness.StatusFail, detail: "owner invite"},
		{name: "owner-invite-mutation", fault: "patch-mutation-owner-invite", status: harness.StatusFail, detail: "owner invite changed protected state"},
		{name: "owner-modes-accept", fault: "patch-accept-owner-allowed-sharing-modes", status: harness.StatusFail, detail: "owner allowed-sharing-modes"},
		{name: "owner-modes-mutation", fault: "patch-mutation-owner-allowed-sharing-modes", status: harness.StatusFail, detail: "owner allowed-sharing-modes changed protected state"},
		{name: "mount-invite-accept", fault: "patch-accept-mount-invite", status: harness.StatusFail, detail: "sharee invite"},
		{name: "mount-invite-mutation", fault: "patch-mutation-mount-invite", status: harness.StatusFail, detail: "sharee invite changed protected state"},
		{name: "mount-modes-accept", fault: "patch-accept-mount-allowed-sharing-modes", status: harness.StatusFail, detail: "sharee allowed-sharing-modes"},
		{name: "mount-modes-mutation", fault: "patch-mutation-mount-allowed-sharing-modes", status: harness.StatusFail, detail: "sharee allowed-sharing-modes changed protected state"},
		{name: "shared-url-accept", fault: "patch-accept-shared-url", status: harness.StatusFail, detail: "shared-url"},
		{name: "shared-url-mutation", fault: "patch-mutation-shared-url", status: harness.StatusFail, detail: "shared-url changed protected state"},
		{name: "notificationtype-accept", fault: "patch-accept-notificationtype", status: harness.StatusFail, detail: "notificationtype"},
		{name: "notificationtype-mutation", fault: "patch-mutation-notificationtype", status: harness.StatusFail, detail: "notificationtype changed protected state"},
		{name: "high-level-success", fault: "proppatch-ok", status: harness.StatusFail, detail: "status 204"},
		{name: "notification-url-restoration", fault: "patch-mutation-notification-URL", status: harness.StatusFail, detail: "restoration"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4a-protected-property-matrix")
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictSharingProtectionClean(t, fake, false)
		})
	}
}
