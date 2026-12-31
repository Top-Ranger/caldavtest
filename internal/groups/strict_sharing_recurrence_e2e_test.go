package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingRecurrenceRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"19h.12b orphan-remove updated PUT returned HTTP 204",
		"prose uses recurrence-id while the DTD and examples use recurrenceid",
		"cancellation prose requires master alongside a recurrence identifier",
		"calendar-changes remains optional under section 5.3.1",
		"nine-profile recurrence matrix and baseline-preserving verified cleanup completed",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictSharingRecurrenceCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "minimal", fault: "recurrence-minimal", replyPosts: 1, documentReads: 485},
		{name: "full", fault: "recurrence-full", replyPosts: 1, documentReads: 485},
		{name: "prose", fault: "recurrence-prose", replyPosts: 1, documentReads: 485},
		{name: "instant", fault: "recurrence-instant", replyPosts: 0, documentReads: 484},
		{name: "mount", fault: "recurrence-mount", replyPosts: 1, documentReads: 485},
		{name: "preexisting", fault: "recurrence-preexisting", replyPosts: 1, documentReads: 485, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.12b-recurrence-change-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictSharingRecurrenceRequireCompletion(t, result.Detail)
			snapshot := strictSharingNotifyClean(t, fake, test.preexisting)
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 20 || snapshot.patchRequests != 0 || snapshot.documentReads != test.documentReads || snapshot.reportRequests != 0 || snapshot.moveRequests != 0 || snapshot.copyRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingRecurrenceSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", detail: "can-be-shared"},
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
		{name: "orphan-refused", fault: "recurrence-orphan-refused", detail: "orphan recurrence fixture returned HTTP 403 without changing the stored object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.12b-recurrence-change-matrix")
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

func TestStrictSharingRecurrenceFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "created-missing", fault: "notify-created-missing", detail: "matching resource-change notification missing"},
		{name: "operation-refused", fault: "notify-operation-refused", detail: "PUT returned HTTP 403"},
		{name: "orphan-mutation", fault: "recurrence-orphan-mutation", detail: "refused orphan recurrence fixture mutated the stored object"},
		{name: "id-wrong", fault: "recurrence-id-wrong", detail: "did not change in the actual fixture"},
		{name: "id-local", fault: "recurrence-id-local", detail: "must be normalized to UTC"},
		{name: "added-flag", fault: "recurrence-flag-added", detail: "added/removed flags differ"},
		{name: "changes-missing", fault: "recurrence-changes-missing", detail: "changes presence differs"},
		{name: "changes-extra", fault: "recurrence-changes-extra", detail: "changes presence differs"},
		{name: "property-wrong", fault: "recurrence-property-wrong", detail: "changed-property DTSTART did not change"},
		{name: "remove-changes-missing", fault: "recurrence-remove-changes-missing", detail: "changes presence differs"},
		{name: "remove-changes-extra", fault: "recurrence-remove-changes-extra", detail: "changes presence differs"},
		{name: "orphan-add-changes", fault: "recurrence-orphan-add-changes", detail: "changes presence differs"},
		{name: "orphan-remove-changes", fault: "recurrence-orphan-remove-changes", detail: "changes presence differs"},
		{name: "cancellation-master", fault: "recurrence-cancellation-master", detail: "changed-property RRULE did not change"},
		{name: "cancellation-flag", fault: "recurrence-cancellation-flag", detail: "added/removed flags differ"},
		{name: "duplicate-identifier", fault: "recurrence-duplicate-identifier", detail: "duplicate master or recurrence identifiers"},
		{name: "master-and-id", fault: "recurrence-master-and-id", detail: "combined master/recurrence identifier"},
		{name: "empty", fault: "recurrence-empty", detail: "calendar-changes contains no recurrence"},
		{name: "unknown-child", fault: "recurrence-unknown-child", detail: "unexpected or out-of-order"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.12b-recurrence-change-matrix")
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
