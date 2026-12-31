package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingTransferClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	mountOwners := 0
	if preexisting {
		mounts = 1
		mountOwners = 1
	}
	if snapshot.calendars != 0 || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != mounts || snapshot.mountOwners != mountOwners || snapshot.invites != 0 || snapshot.notifications != 2 || snapshot.propertyOverrides != 0 || snapshot.principalCopies != 0 || snapshot.deadProperties != 0 || snapshot.deadControls != 0 {
		t.Errorf("residual state = %+v", snapshot)
	}
	if snapshot.notificationURLAlice != "/notifications/alice/" || snapshot.notificationURLBob != "/notifications/bob/" {
		t.Errorf("notification URLs were not restored = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingTransferCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		copies        int
		moves         int
		patches       int
		documentReads int
		replyPosts    int
		preexisting   bool
	}{
		{name: "default", detail: "verified 6", copies: 4, moves: 4, patches: 22, documentReads: 10, replyPosts: 1},
		{name: "copy-drop-owner-invite", fault: "copy-drop-owner-invite", detail: "SHOULD: 19h.4b owner calendar COPY destination did not preserve CS:invite", copies: 4, moves: 4, patches: 20, documentReads: 10, replyPosts: 1},
		{name: "high-level-liveness", fault: "proppatch-high-level", copies: 4, moves: 4, patches: 22, documentReads: 10, replyPosts: 1},
		{name: "mount-modes-absent", fault: "mount-modes-absent", detail: "absent", copies: 4, moves: 4, patches: 20, documentReads: 10, replyPosts: 1},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", copies: 4, moves: 4, patches: 22, documentReads: 9},
		{name: "preexisting-mount", fault: "preexisting-mount", copies: 4, moves: 4, patches: 22, documentReads: 10, replyPosts: 1, preexisting: true},
		{name: "move-refused", fault: "move-refused", detail: "MOVE refusal recorded", copies: 4, moves: 4, patches: 11, documentReads: 8, replyPosts: 1},
		{name: "principal-copy-refused", fault: "principal-copy-refused", detail: "SHOULD", copies: 4, moves: 3, patches: 18, documentReads: 10, replyPosts: 1},
		{name: "principal-preflight-refused", fault: "principal-preflight-refused", detail: "destination namespace refused", copies: 3, moves: 3, patches: 18, documentReads: 10, replyPosts: 1},
		{name: "principal-control-refused", fault: "principal-dead-control-refused", detail: "protected-property write behavior was not assessed", copies: 4, moves: 4, patches: 20, documentReads: 10, replyPosts: 1},
		{name: "principal-dead-copy-should", fault: "dead-principal-notification-URL", detail: "SHOULD", copies: 4, moves: 4, patches: 24, documentReads: 10, replyPosts: 1},
		{name: "principal-copy-drop-should", fault: "copy-drop-principal-notification-URL", detail: "did not preserve CS:notification-URL", copies: 4, moves: 4, patches: 20, documentReads: 10, replyPosts: 1},
		{name: "principal-move-drop-should", fault: "move-drop-principal-notification-URL", detail: "did not preserve CS:notification-URL", copies: 4, moves: 4, patches: 21, documentReads: 10, replyPosts: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4b-copy-move-property-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingTransferClean(t, fake, test.preexisting)
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != test.replyPosts || snapshot.copyRequests != test.copies || snapshot.moveRequests != test.moves || snapshot.patchRequests != test.patches || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingTransferDeadControlRefused(t *testing.T) {
	fake := newStrictSharingNotificationFake("dead-control-refused")
	result := runStrictSharingCase(t, fake, "19h.4b-copy-move-property-matrix")
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "protected-property write behavior was not assessed") || !strings.Contains(result.Detail, "verified 6") {
		t.Fatalf("detail = %q", result.Detail)
	}
	strictSharingTransferClean(t, fake, false)
}

func TestStrictSharingTransferFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "all-transfers-refused", fault: "transfer-refused", status: harness.StatusSkip, detail: "all required"},
		{name: "required-copies-refused", fault: "copy-refused-required", status: harness.StatusSkip, detail: "all required"},
		{name: "copy-refused-mutation", fault: "copy-refused-mutation-owner", status: harness.StatusFail, detail: "refused COPY destination absence"},
		{name: "move-drop-owner-modes", fault: "move-drop-owner-allowed-sharing-modes", status: harness.StatusFail, detail: "did not preserve CS:allowed-sharing-modes"},
		{name: "copy-drop-mount-invite", fault: "copy-drop-mount-invite", status: harness.StatusFail, detail: "did not preserve CS:invite"},
		{name: "move-drop-mount-modes", fault: "move-drop-mount-allowed-sharing-modes", status: harness.StatusFail, detail: "did not preserve CS:allowed-sharing-modes"},
		{name: "copy-drop-shared-url", fault: "copy-drop-mount-shared-url", status: harness.StatusFail, detail: "did not preserve CS:shared-url"},
		{name: "move-drop-notificationtype", fault: "move-drop-notificationtype", status: harness.StatusFail, detail: "did not preserve CS:notificationtype"},
		{name: "copy-dead-owner-invite", fault: "copy-dead-owner-invite", status: harness.StatusFail, detail: "changed protected state"},
		{name: "move-dead-owner-modes", fault: "move-dead-owner-allowed-sharing-modes", status: harness.StatusFail, detail: "changed protected state"},
		{name: "copy-dead-mount-invite", fault: "copy-dead-mount-invite", status: harness.StatusFail, detail: "changed protected state"},
		{name: "move-dead-mount-modes", fault: "move-dead-mount-allowed-sharing-modes", status: harness.StatusFail, detail: "changed protected state"},
		{name: "copy-dead-shared-url", fault: "copy-dead-mount-shared-url", status: harness.StatusFail, detail: "changed protected state"},
		{name: "move-dead-notificationtype", fault: "move-dead-notificationtype", status: harness.StatusFail, detail: "changed protected state"},
		{name: "move-source-remains", fault: "move-source-remains-owner", status: harness.StatusFail, detail: "MOVE source remains"},
		{name: "copy-source-mutation", fault: "copy-source-mutates-owner-invite", status: harness.StatusFail, detail: "changed source CS:invite"},
		{name: "principal-source-mutation", fault: "copy-source-mutates-principal-notification-URL", status: harness.StatusFail, detail: "changed source CS:notification-URL"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4b-copy-move-property-matrix")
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
			strictSharingTransferClean(t, fake, false)
		})
	}
}
