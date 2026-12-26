package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictShareeInvalidClean(t *testing.T, fake *strictShareeFake, preexisting bool) strictShareeFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	if preexisting {
		mounts = 1
	}
	if snapshot.calendars != 0 || snapshot.invites != 0 || snapshot.mounts != mounts || snapshot.notifications != 3 {
		t.Errorf("residual state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictShareeInvalidCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		documentReads int
		preexisting   bool
	}{
		{name: "default", documentReads: 169},
		{name: "invalid-status-200", fault: "invalid-status-200", detail: "returned HTTP 200", documentReads: 169},
		{name: "mixed-partial", fault: "mixed-partial", detail: "secondFound=true newUsers=1", documentReads: 171},
		{name: "empty-share-accepted", fault: "empty-share-accepted", detail: "prose requires", documentReads: 169},
		{name: "preexisting-mount", fault: "preexisting-mount", documentReads: 169, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.6-malformed-share-reply-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictShareeInvalidClean(t, fake, test.preexisting)
			if snapshot.created != 3 || snapshot.sharePosts != 15 || test.documentReads >= 0 && snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictShareeInvalidFaults(t *testing.T) {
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
		{name: "share-invalid-mutation", fault: "share-invalid-mutation", status: harness.StatusFail, detail: "changed owner invite state"},
		{name: "reply-invalid-mutation", fault: "reply-invalid-mutation", status: harness.StatusFail, detail: "changed second home mounts"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.6-malformed-share-reply-matrix")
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
			strictShareeInvalidClean(t, fake, false)
		})
	}
}
