package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictShareeUnsharingClean(t *testing.T, fake *strictShareeFake, preexisting bool) strictShareeFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	if preexisting {
		mounts = 1
	}
	if snapshot.calendars != 0 || snapshot.invites != 0 || snapshot.mounts != mounts || snapshot.notifications != 3 || snapshot.objects != 0 {
		t.Errorf("residual state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictShareeUnsharingCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 3, documentReads: 96},
		{name: "instant-accepted", fault: "instant-accepted", detail: "instant-accepted", replyPosts: 0, documentReads: 90},
		{name: "coalesce-updates", fault: "coalesce-updates", replyPosts: 3, documentReads: 70},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 3, documentReads: 96, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.7-owner-unsharing-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictShareeUnsharingClean(t, fake, test.preexisting)
			if snapshot.created != 4 || snapshot.sharePosts != 10 || snapshot.replyPosts != test.replyPosts || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictShareeUnsharingFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "third-user-disabled", fault: "third-user-disabled", status: harness.StatusSkip},
		{name: "third-user-missing", fault: "third-user-missing", status: harness.StatusSkip, detail: "third-user"},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "share-refused", fault: "share-refused", status: harness.StatusFail, detail: "CS:share returned HTTP 403"},
		{name: "missing-delete-second", fault: "missing-delete-second", status: harness.StatusFail, detail: "MUST notification missing for second status invite-deleted"},
		{name: "missing-delete-third", fault: "missing-delete-third", status: harness.StatusFail, detail: "MUST notification missing for third status invite-deleted"},
		{name: "wrong-delete-status", fault: "wrong-delete-status", status: harness.StatusFail, detail: "MUST notification missing for second status invite-deleted"},
		{name: "wrong-delete-uid", fault: "wrong-delete-uid", status: harness.StatusFail, detail: "MUST notification missing for second status invite-deleted"},
		{name: "invite-retained", fault: "invite-retained", status: harness.StatusFail, detail: "remove transition for second was not observed"},
		{name: "owner-marker-missing", fault: "owner-marker-missing", status: harness.StatusFail, detail: "shared-owner=true"},
		{name: "owner-marker-stale", fault: "owner-marker-stale", status: harness.StatusFail, detail: "shared-owner=false"},
		{name: "owner-marker-partial", fault: "owner-marker-partial", status: harness.StatusFail, detail: "shared-owner=true"},
		{name: "access-retained", fault: "access-retained", status: harness.StatusFail, detail: "retained read access after CS:remove"},
		{name: "access-revoked-early", fault: "access-revoked-early", status: harness.StatusFail, detail: "accepted mount object GET returned HTTP 404"},
		{name: "owner-data-lost", fault: "owner-data-lost", status: harness.StatusFail, detail: "owner object GET returned HTTP 404"},
		{name: "refused-write-mutation", fault: "refused-write-mutation", status: harness.StatusFail, detail: "owner unsharing changed the owner's calendar data"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.7-owner-unsharing-matrix")
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 3 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictShareeUnsharingClean(t, fake, false)
		})
	}
}
