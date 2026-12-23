package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictSharingCalendarDataCompliant(t *testing.T) {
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
		{name: "owner-alarm-propagation", fault: "calendar9-owner-alarm-propagation", detail: "owner alarms propagated by default", replyPosts: 2, documentReads: 6},
		{name: "eliminate-redundant", fault: "calendar9-eliminate-redundant", detail: "eliminated the redundant override", replyPosts: 2, documentReads: 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9-per-user-calendar-data")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingIsolationClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.patchRequests != 0 || snapshot.objectPuts != 4 || snapshot.reportRequests != 6 || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingCalendarDataFaults(t *testing.T) {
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
		{name: "owner-transp-leak", fault: "calendar9-owner-transp-leak", status: harness.StatusFail, detail: "sharee initial contained forbidden per-user data TRANSP:OPAQUE"},
		{name: "sharee-transp-leak", fault: "calendar9-sharee-transp-leak", status: harness.StatusFail, detail: "owner preserved component"},
		{name: "sharee-alarm-leak", fault: "calendar9-sharee-alarm-leak", status: harness.StatusFail, detail: "owner preserved component"},
		{name: "roundtrip-loss", fault: "calendar9-roundtrip-loss", status: harness.StatusFail, detail: "sharee own missing component recurrence"},
		{name: "shared-override-loss", fault: "calendar9-shared-override-loss", status: harness.StatusFail, detail: "missing shared marker SUMMARY:Shared override"},
		{name: "readonly-peruser-refused", fault: "isolation-readonly-peruser-refused", status: harness.StatusFail, detail: "sharee per-user PUT returned HTTP 403"},
		{name: "put-overwrites-creator", fault: "isolation-put-overwrites-creator", status: harness.StatusFail, detail: "owner preserved component"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.9-per-user-calendar-data")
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
