package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingSelfNotifyRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"19h.11a read-only actor-disabled deleted DELETE returned HTTP 204",
		"19h.11a read-only recipient remove PROPPATCH returned HTTP 207",
		"19h.11a read-write actor-disabled deleted DELETE returned HTTP 204",
		"19h.11a read-write recipient remove PROPPATCH returned HTTP 207",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictSharingSelfNotifyCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "default", replyPosts: 2, documentReads: 262},
		{name: "collection-coalesced", fault: "notify-collection", replyPosts: 2, documentReads: 188},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", replyPosts: 0, documentReads: 224},
		{name: "mount-href", fault: "notify-mount-href", replyPosts: 2, documentReads: 262},
		{name: "preexisting-mount", fault: "preexisting-mount", replyPosts: 2, documentReads: 262, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.11a-self-change-suppression")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingSelfNotifyRequireCompletion(t, result.Detail)
			snapshot := strictSharingNotifyClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 12 || snapshot.patchRequests != 10 || snapshot.documentReads != test.documentReads || snapshot.reportRequests != 0 || snapshot.moveRequests != 0 || snapshot.copyRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingSelfNotifySkipProfiles(t *testing.T) {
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
			result := runStrictSharingCase(t, fake, "19h.11a-self-change-suppression")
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

func TestStrictSharingSelfNotifyFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "notification-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "property-refused", fault: "notify-property-refused", detail: "required unprotected notify-changes write was refused"},
		{name: "self-change", fault: "notify-self-change", detail: "generated a resource-change notification to the acting user"},
		{name: "disabled-ignored", fault: "notify-disabled-ignored", detail: "generated a resource-change notification to the disabled user"},
		{name: "actor-disabled-suppresses-other", fault: "notify-actor-disabled-suppresses-other", detail: "other user's enabled resource-change notification missing"},
		{name: "created-missing", fault: "notify-created-missing", detail: "other user's enabled resource-change notification missing"},
		{name: "operation-refused", fault: "notify-operation-refused", detail: "PUT returned HTTP 403"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.11a-self-change-suppression")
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
