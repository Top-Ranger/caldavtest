package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingResourceChangeRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"19h.12 recurrence deleted DELETE returned HTTP 204",
		"deleted-details is optional in prose and examples but mandatory in the shown DTD",
		"section 5.3.2 describes calendar-changes on deleted resources although the deleted DTD omits it",
		"coalescing is SHOULD rather than MUST",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictSharingResourceChangeCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "minimal", replyPosts: 1, documentReads: 65},
		{name: "rich", fault: "resource-rich", replyPosts: 1, documentReads: 65},
		{name: "first-last-without-time", fault: "resource-first-last", replyPosts: 1, documentReads: 65},
		{name: "collection", fault: "resource-collection", replyPosts: 1, documentReads: 40},
		{name: "instant", fault: "resource-instant", replyPosts: 0, documentReads: 64},
		{name: "mount", fault: "resource-mount", replyPosts: 1, documentReads: 65},
		{name: "preexisting", fault: "resource-preexisting", replyPosts: 1, documentReads: 65, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.12-resource-change-documents")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictSharingResourceChangeRequireCompletion(t, result.Detail)
			snapshot := strictSharingNotifyClean(t, fake, test.preexisting)
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 4 || snapshot.patchRequests != 0 || snapshot.documentReads != test.documentReads || snapshot.reportRequests != 0 || snapshot.moveRequests != 0 || snapshot.copyRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingResourceChangeSkipProfiles(t *testing.T) {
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
			result := runStrictSharingCase(t, fake, "19h.12-resource-change-documents")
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

func TestStrictSharingResourceChangeFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "created-missing", fault: "notify-created-missing", detail: "matching resource-change notification missing"},
		{name: "wrong-href", fault: "notify-wrong-href", detail: "has no matching actual fixture created transition"},
		{name: "operation-refused", fault: "notify-operation-refused", detail: "PUT returned HTTP 403"},
		{name: "root-timestamp", fault: "resource-root-time", detail: "dtstamp \"not-a-timestamp\" is invalid"},
		{name: "type-mismatch", fault: "resource-type-mismatch", detail: "notificationtype"},
		{name: "changed-by-href", fault: "resource-changed-by-href", detail: "does not identify the fixture actor"},
		{name: "changed-by-name", fault: "resource-changed-by-name", detail: "does not match actor displayname"},
		{name: "changed-by-time", fault: "resource-changed-by-time", detail: "outside every actual fixture mutation window"},
		{name: "changed-by-zone", fault: "resource-changed-by-zone", detail: "is not UTC"},
		{name: "count-zero", fault: "resource-count-zero", detail: "positive nonzero integer"},
		{name: "count-delta", fault: "resource-count-delta", detail: "exceeds 1 actual fixture operations"},
		{name: "count-text", fault: "resource-count-text", detail: "positive nonzero integer"},
		{name: "count-unrelated", fault: "resource-count-unrelated", detail: "child-created delta = 1, want 0"},
		{name: "changed-property", fault: "resource-changed-property", detail: "changed-property DTSTART did not change"},
		{name: "changed-parameter", fault: "resource-changed-parameter", detail: "changed-parameter LANGUAGE on SUMMARY did not change"},
		{name: "recurrence-id", fault: "resource-recurrence-id", detail: "recurrence \"20990203T090000Z\" did not change"},
		{name: "recurrence-flag", fault: "resource-recurrence-flag", detail: "added/removed flags differ"},
		{name: "deleted-component", fault: "resource-deleted-component", detail: "deleted-component \"VTODO\" does not match"},
		{name: "deleted-summary", fault: "resource-deleted-summary", detail: "deleted-summary \"Wrong summary\" does not match"},
		{name: "deleted-next", fault: "resource-deleted-next", detail: "deleted-next-instance \"20990203T090000Z\" does not match"},
		{name: "deleted-more", fault: "resource-deleted-more", detail: "deleted-had-more-instances was emitted for only 1 future occurrences"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.12-resource-change-documents")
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
