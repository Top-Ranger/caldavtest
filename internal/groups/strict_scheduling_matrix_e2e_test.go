package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictSchedulingMatrixEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		setup        func(*strictSchedulingFake)
		want         harness.Status
		wantMessages int
		wantPosts    int
		wantDetail   string
		skipCounts   bool
	}{
		{name: "compliant REQUEST", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 1},
		{name: "compliant ADD", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixAddAsAdd = true
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 1, wantDetail: "generated ADD"},
		{name: "folded and reordered", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixNormalize = true
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 1},
		{name: "additional free-busy period", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixExtraFreeBusy = true
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 1},
		{name: "transparent calendar", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixTransparent = true
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 0, wantDetail: "calendar is transparent"},
		{name: "VEVENT only", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixAdvertised = map[string]bool{"VEVENT": true}
		}, want: harness.StatusPass, wantMessages: 7, wantPosts: 1, wantDetail: "VTODO variants skipped"},
		{name: "VTODO only", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixAdvertised = map[string]bool{"VTODO": true}
		}, want: harness.StatusPass, wantMessages: 7, wantPosts: 0, wantDetail: "VEVENT variants skipped"},
		{name: "component property absent", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixComponentsPresent = false
		}, want: harness.StatusPass, wantMessages: 14, wantPosts: 1},
		{name: "missing second-user inbox", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "no-inbox"
		}, want: harness.StatusSkip, wantDetail: "second-user scheduling inbox"},
		{name: "missing delivery", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "missing"
		}, want: harness.StatusFail, wantDetail: "new inbox messages", skipCounts: true},
		{name: "extra delivery", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "extra"
		}, want: harness.StatusFail, wantDetail: "organizer cleanup cancel", skipCounts: true},
		{name: "wrong method", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "wrong-method"
		}, want: harness.StatusFail, wantDetail: "METHOD", skipCounts: true},
		{name: "wrong UID", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "wrong-uid"
		}, want: harness.StatusFail, wantDetail: "UID", skipCounts: true},
		{name: "preserved scheduling agent", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.agentFault = "preserve-agent"
		}, want: harness.StatusFail, wantDetail: "SCHEDULE-AGENT", skipCounts: true},
		{name: "missing calendar effect", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixCalendarFault = "missing"
		}, want: harness.StatusFail, wantDetail: "calendar changes", skipCounts: true},
		{name: "wrong delivered summary", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixCalendarFault = "wrong-summary"
		}, want: harness.StatusFail, wantDetail: "SUMMARY", skipCounts: true},
		{name: "missing reply update", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixCalendarFault = "missing-reply-update"
		}, want: harness.StatusFail, wantDetail: "calendar changes", skipCounts: true},
		{name: "missing schedule status", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixCalendarFault = "missing-status"
		}, want: harness.StatusFail, wantDetail: "SCHEDULE-STATUS", skipCounts: true},
		{name: "stored METHOD leak", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixCalendarFault = "preserve-method"
		}, want: harness.StatusFail, wantDetail: "METHOD", skipCounts: true},
		{name: "free-busy wrong method", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "wrong-method"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "METHOD"},
		{name: "free-busy wrong UID", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "wrong-uid"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "UID"},
		{name: "free-busy wrong recipient", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "wrong-recipient"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "recipient"},
		{name: "free-busy failed status", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "bad-status"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "request-status"},
		{name: "free-busy missing data", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "missing-data"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "calendar-data"},
		{name: "free-busy missing period", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "missing-period"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "do not cover"},
		{name: "free-busy malformed XML", setup: func(fake *strictSchedulingFake) {
			fake.matrixModel = true
			fake.matrixFreeBusyFault = "malformed"
		}, want: harness.StatusFail, wantMessages: 14, wantPosts: 1, wantDetail: "malformed schedule-response"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19e.16-scheduling-method-matrix", profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("scheduling matrix result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if !profile.skipCounts && (fake.agentMessages != profile.wantMessages || fake.matrixPosts != profile.wantPosts) {
				t.Errorf("messages/POSTs = %d/%d, want %d/%d", fake.agentMessages, fake.matrixPosts, profile.wantMessages, profile.wantPosts)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
