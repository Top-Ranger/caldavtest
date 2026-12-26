package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingIsolationClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingPerUserClean(t, fake, preexisting)
	if snapshot.objects != 0 || snapshot.perUserObjects != 0 || snapshot.componentObjects != 0 {
		t.Errorf("residual calendar objects = %d overlays = %d component overlays = %d", snapshot.objects, snapshot.perUserObjects, snapshot.componentObjects)
	}
	return snapshot
}

func TestStrictSharingIsolationCompliant(t *testing.T) {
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
			result := runStrictSharingCase(t, fake, "19h.8a-cross-user-isolation-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingIsolationClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.patchRequests != 16 || snapshot.objectPuts != 6 || snapshot.reportRequests != 4 || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingIsolationFaults(t *testing.T) {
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
		{name: "property-shared-value", fault: "per-user-shared-value", status: harness.StatusFail, detail: "leaked owner DAV:displayname"},
		{name: "property-overwrites-owner", fault: "per-user-sharee-overwrites-owner", status: harness.StatusFail, detail: "owner preserved DAV:displayname"},
		{name: "get-leak", fault: "isolation-get-leak", status: harness.StatusFail, detail: "attacker initial mount GET contained forbidden per-user data TRANSP:TRANSPARENT"},
		{name: "report-leak", fault: "isolation-report-leak", status: harness.StatusFail, detail: "attacker initial REPORT contained forbidden per-user data TRANSP:TRANSPARENT"},
		{name: "report-drop-override", fault: "isolation-report-drop-override", status: harness.StatusFail, detail: "missing SUMMARY:Shared override"},
		{name: "readonly-peruser-refused", fault: "isolation-readonly-peruser-refused", status: harness.StatusFail, detail: "attacker per-user PUT returned HTTP 403"},
		{name: "put-overwrites-creator", fault: "isolation-put-overwrites-creator", status: harness.StatusFail, detail: "owner preserved GET missing TRANSP:TRANSPARENT"},
		{name: "readonly-shared-accepted", fault: "isolation-readonly-shared-accepted", status: harness.StatusFail, detail: "shared-data PUT returned HTTP 204, want a 4xx refusal"},
		{name: "shared-mutation-refused", fault: "isolation-shared-mutation-refused", status: harness.StatusFail, detail: "missing SUMMARY:Shared master"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.8a-cross-user-isolation-matrix")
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
			strictSharingIsolationClean(t, fake, false)
		})
	}
}
