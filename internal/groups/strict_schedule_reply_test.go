package groups

import (
	"net/url"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictScheduleReplyDestination(raw string) (string, bool) {
	destination, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || destination.Path == "" {
		return "", false
	}
	path := strings.TrimSuffix(destination.Path, "/")
	return "/" + strings.TrimLeft(path, "/"), true
}

func strictScheduleReplyParent(path string) string {
	path = strings.TrimSuffix(path, "/")
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		return path[:slash]
	}
	return ""
}

func (f *strictSchedulingFake) strictScheduleReplyRemoval(username, header string, payload []byte) {
	if !f.scheduleReplyModel || username != "alice" || f.suppressScheduleReply {
		return
	}
	organizerMatch := false
	for _, organizer := range strictICalProperties(payload, "ORGANIZER") {
		if organizer.Value == "mailto:bob@example.test" && (f.ignoreAgentOnRemoval || strictICalScheduleAgent(organizer) == "SERVER") {
			organizerMatch = true
		}
	}
	attendeeMatch := false
	for _, attendee := range strictICalProperties(payload, "ATTENDEE") {
		attendeeMatch = attendeeMatch || attendee.Value == "mailto:alice@example.test"
	}
	if !organizerMatch || !attendeeMatch {
		return
	}
	normalizedHeader := strings.ToUpper(strings.TrimSpace(header))
	if normalizedHeader == "F" && !f.ignoreScheduleReplyF {
		return
	}
	if normalizedHeader != "" && normalizedHeader != "T" && normalizedHeader != "F" {
		return
	}
	f.deliveries++
	target := "/calendars/bob/replies"
	f.calendars[target] = true
	if f.suppressDelivery {
		return
	}
	deliveryBody := payload
	if f.preserveSchedulingParams {
		deliveryBody = payload
	} else {
		deliveryBody, _ = strictForceSendRewrite(deliveryBody, true)
	}
	if !f.disablePrivacy {
		deliveryBody = strictSchedulingDeliveryBody(deliveryBody, "mailto:alice@example.test", !f.suppressEXDATE)
	}
	if !f.keepPartstatOnReply {
		if updated, err := strictForceSendSetParameter(deliveryBody, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", "DECLINED"); err == nil {
			deliveryBody = updated
		}
	}
	deliveryPath := strictSchedulingDeliveryPath(target, payload)
	inboxBody := deliveryBody
	if f.objects[deliveryPath] != nil {
		deliveryBody = strictForceSendNextDTSTAMP(deliveryBody)
	}
	f.objects[deliveryPath] = deliveryBody
	if f.inboxDelivery {
		inboxBody = []byte(strings.Replace(string(inboxBody), "BEGIN:VCALENDAR\r\n", "BEGIN:VCALENDAR\r\nMETHOD:REPLY\r\n", 1))
		inboxPath := strictSchedulingDeliveryPath("/inbox-bob", payload)
		if f.objects[inboxPath] != nil {
			inboxBody = strictForceSendNextDTSTAMP(inboxBody)
		}
		f.objects[inboxPath] = inboxBody
	}
}

func TestStrictScheduleReplyEndToEnd(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name           string
		setup          func(*strictSchedulingFake)
		want           harness.Status
		wantDeliveries int
	}{
		{name: "compliant", want: harness.StatusPass, wantDeliveries: 5},
		{
			name: "compliant with initial replies",
			setup: func(fake *strictSchedulingFake) {
				fake.deliverInitialReply = true
			},
			want: harness.StatusPass, wantDeliveries: 15,
		},
		{
			name: "required removal reply suppressed",
			setup: func(fake *strictSchedulingFake) {
				fake.suppressScheduleReply = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "false header ignored",
			setup: func(fake *strictSchedulingFake) {
				fake.ignoreScheduleReplyF = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "copy sends removal reply",
			setup: func(fake *strictSchedulingFake) {
				fake.copySendsScheduleReply = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "reply remains accepted",
			setup: func(fake *strictSchedulingFake) {
				fake.keepPartstatOnReply = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "organizer agent ignored",
			setup: func(fake *strictSchedulingFake) {
				fake.ignoreAgentOnRemoval = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "move preserves source",
			setup: func(fake *strictSchedulingFake) {
				fake.movePreservesSource = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
		{
			name: "delete preserves source",
			setup: func(fake *strictSchedulingFake) {
				fake.deletePreservesSource = true
			},
			want: harness.StatusFail, wantDeliveries: -1,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingFakeCase(t, "19d.16-schedule-reply-attendee-removal", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.forceSendModel = true
				fake.inboxDelivery = true
				fake.scheduleReplyModel = true
				if probe.setup != nil {
					probe.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("schedule-reply result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if probe.wantDeliveries >= 0 && fake.deliveries != probe.wantDeliveries {
				t.Errorf("deliveries = %d, want %d", fake.deliveries, probe.wantDeliveries)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.plainCollections {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("plain collection fixture leaked: %s", path)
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
