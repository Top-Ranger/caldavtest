package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingPerUserClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingProtectionClean(t, fake, preexisting)
	if snapshot.perUserProperties != 0 {
		t.Errorf("residual per-user properties = %d", snapshot.perUserProperties)
	}
	return snapshot
}

func TestStrictSharingPerUserCompliant(t *testing.T) {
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
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.8-per-user-property-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "specification conflict") {
				t.Errorf("detail = %q, want specification conflict note", result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingPerUserClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.patchRequests != 18 || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingPerUserFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "share-refused", fault: "share-refused", status: harness.StatusFail, detail: "CS:share returned HTTP 403"},
		{name: "readonly-refused", fault: "per-user-readonly-refused", status: harness.StatusFail, detail: "sharee DAV:displayname property write was refused"},
		{name: "shared-value", fault: "per-user-shared-value", status: harness.StatusFail, detail: "sharee can read owner-created DAV:displayname"},
		{name: "sharee-overwrites-owner", fault: "per-user-sharee-overwrites-owner", status: harness.StatusFail, detail: "owner DAV:displayname"},
		{name: "wrong-value", fault: "per-user-wrong-value", status: harness.StatusFail, detail: "read-back = \"wrong\""},
		{name: "wrong-namespace", fault: "per-user-wrong-namespace", status: harness.StatusFail, detail: "ICAL:calendar-color read-back"},
		{name: "refused-mutation", fault: "per-user-refused-mutation", status: harness.StatusFail, detail: "refused PROPPATCH changed the property"},
		{name: "high-level-success", fault: "per-user-high-level-success", status: harness.StatusFail, detail: "returned HTTP 204 without a successful property result"},
		{name: "duplicate-propstat", fault: "per-user-duplicate-propstat", status: harness.StatusFail, detail: "found 2 propstats for DAV:displayname"},
		{name: "live-per-user", fault: "per-user-live-per-user", status: harness.StatusFail, detail: "unexpectedly succeeded with propstat HTTP 200"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.8-per-user-property-matrix")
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
			strictSharingPerUserClean(t, fake, false)
		})
	}
}
