package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictAgentFakeAttendeeExpectedDeliveries(initialReplies bool) int {
	count := 0
	for _, category := range strictAgentCategories() {
		if strictAgentFakeClass(category) != "SERVER" {
			continue
		}
		count += 3
		if initialReplies {
			count += 4
		}
	}
	return count
}

func TestStrictAttendeeAgentEndToEnd(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name           string
		fault          string
		initialReplies bool
		want           harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "compliant initial replies", initialReplies: true, want: harness.StatusPass},
		{name: "missing", fault: "missing", want: harness.StatusFail},
		{name: "extra", fault: "extra", want: harness.StatusFail},
		{name: "wrong method", fault: "wrong-method", want: harness.StatusFail},
		{name: "wrong UID", fault: "wrong-uid", want: harness.StatusFail},
		{name: "preserve agent", fault: "preserve-agent", want: harness.StatusFail},
		{name: "missing second-user inbox", fault: "no-inbox", want: harness.StatusSkip},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingFakeCase(t, "19d.14c-attendee-schedule-agent", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.scheduleAgentModel = true
				fake.deliverInitialReply = probe.initialReplies
				fake.agentFault = probe.fault
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("attendee-agent result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if probe.want == harness.StatusPass {
				expected := strictAgentFakeAttendeeExpectedDeliveries(probe.initialReplies)
				if fake.deliveries != expected || fake.agentMessages != expected {
					t.Errorf("deliveries/messages = %d/%d, want %d", fake.deliveries, fake.agentMessages, expected)
				}
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			if len(fake.objects) != 0 {
				for path := range fake.objects {
					t.Logf("leaked object: %s", path)
				}
				t.Errorf("%d calendar objects leaked", len(fake.objects))
			}
		})
	}
}
