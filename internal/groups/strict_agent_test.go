package groups

import (
	"fmt"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictAgentFakeClass(category string) string {
	switch category {
	case "SERVER", "DEFAULT":
		return "SERVER"
	case "NONE", "UNKNOWN":
		return "NONE"
	default:
		return category
	}
}

func strictAgentFakeModifyMethod(original, modified string) string {
	original = strictAgentFakeClass(original)
	modified = strictAgentFakeClass(modified)
	if original == "absent" && modified == "SERVER" {
		return "REQUEST"
	}
	if original == "SERVER" {
		switch modified {
		case "removed", "CLIENT", "NONE":
			return "CANCEL"
		case "SERVER":
			return "REQUEST"
		}
	}
	if (original == "CLIENT" || original == "NONE") && modified == "SERVER" {
		return "REQUEST"
	}
	return ""
}

func strictAgentFakePropertyCategory(body []byte, missing string) string {
	for _, attendee := range strictICalProperties(body, "ATTENDEE") {
		if attendee.Value != "mailto:alice@example.test" {
			continue
		}
		switch attendee.Parameters["SCHEDULE-AGENT"] {
		case "":
			return "DEFAULT"
		case "SERVER":
			return "SERVER"
		case "CLIENT":
			return "CLIENT"
		case "NONE":
			return "NONE"
		default:
			return "UNKNOWN"
		}
	}
	return missing
}

func strictAgentFakeOrganizer(body []byte) bool {
	for _, organizer := range strictICalProperties(body, "ORGANIZER") {
		if organizer.Value == "mailto:bob@example.test" {
			return true
		}
	}
	return false
}

func (f *strictSchedulingFake) strictAgentPutMethod(previous []byte, exists bool, payload []byte) string {
	if !strictAgentFakeOrganizer(payload) {
		return ""
	}
	if f.agentFault == "extra" {
		return "REQUEST"
	}
	modified := strictAgentFakePropertyCategory(payload, "removed")
	if !exists {
		if strictAgentFakeClass(modified) == "SERVER" {
			return "REQUEST"
		}
		return ""
	}
	original := strictAgentFakePropertyCategory(previous, "absent")
	return strictAgentFakeModifyMethod(original, modified)
}

func (f *strictSchedulingFake) strictAgentDeleteMethod(payload []byte) string {
	if !strictAgentFakeOrganizer(payload) {
		return ""
	}
	if f.agentFault == "extra" {
		return "REQUEST"
	}
	if strictAgentFakeClass(strictAgentFakePropertyCategory(payload, "removed")) == "SERVER" {
		return "CANCEL"
	}
	return ""
}

func strictAgentFakeMessageBody(payload []byte, method, fault string) []byte {
	body := payload
	if fault != "preserve-agent" {
		body, _ = strictForceSendRewrite(body, true)
	}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	if fault == "wrong-uid" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VEVENT"}, "UID", "modify", "wrong-uid@caldavtest.local")
	}
	return body
}

func (f *strictSchedulingFake) strictAgentDeliver(method string, payload []byte) {
	if method == "" {
		return
	}
	f.deliveries++
	if f.agentFault == "missing" {
		return
	}
	if f.agentFault == "wrong-method" {
		if method == "CANCEL" {
			method = "REQUEST"
		} else {
			method = "CANCEL"
		}
	}
	f.agentMessages++
	inboxPath := fmt.Sprintf("/inbox/agent-%04d.ics", f.agentMessages)
	f.objects[inboxPath] = strictAgentFakeMessageBody(payload, method, f.agentFault)
	target := "/calendars/original"
	if f.state.Present && f.state.Href != "" {
		target = strictDefaultCalendarHref(f.state.Href)
	}
	calendarPath := strictSchedulingDeliveryPath(target, payload)
	if method == "CANCEL" {
		delete(f.objects, calendarPath)
		return
	}
	deliveryBody, _ := strictForceSendRewrite(payload, true)
	deliveryBody = strictSchedulingDeliveryBody(deliveryBody, "mailto:alice@example.test", true)
	f.objects[calendarPath] = deliveryBody
}

func strictAgentFakeExpectedDeliveries() int {
	count := 0
	categories := strictAgentCategories()
	for _, category := range categories {
		if strictAgentFakeClass(category) == "SERVER" {
			count++
		}
	}
	originalCategories := append([]string{"absent"}, categories...)
	modifiedCategories := append([]string{"removed"}, categories...)
	for _, original := range originalCategories {
		for _, modified := range modifiedCategories {
			if original == "absent" && modified == "removed" {
				continue
			}
			if strictAgentFakeClass(original) == "SERVER" {
				count++
			}
			if strictAgentFakeModifyMethod(original, modified) != "" {
				count++
			}
		}
	}
	for _, category := range categories {
		if strictAgentFakeClass(category) == "SERVER" {
			count += 2
		}
	}
	return count
}

func TestStrictAgentMethodTable(t *testing.T) {
	categories := strictAgentCategories()
	probeCount := 0
	for _, category := range categories {
		probeCount += 2
		create := strictAgentCreateMethods(category)
		if strictAgentFakeClass(category) == "SERVER" && (len(create) != 1 || create[0] != "REQUEST") {
			t.Errorf("create %s methods = %q, want REQUEST", category, create)
		}
		if strictAgentFakeClass(category) != "SERVER" && len(create) != 0 {
			t.Errorf("create %s methods = %q, want none", category, create)
		}
		remove := strictAgentRemoveMethods(category)
		if strictAgentFakeClass(category) == "SERVER" && (len(remove) != 1 || remove[0] != "CANCEL") {
			t.Errorf("remove %s methods = %q, want CANCEL", category, remove)
		}
		if strictAgentFakeClass(category) != "SERVER" && len(remove) != 0 {
			t.Errorf("remove %s methods = %q, want none", category, remove)
		}
	}
	originalCategories := append([]string{"absent"}, categories...)
	modifiedCategories := append([]string{"removed"}, categories...)
	for _, original := range originalCategories {
		for _, modified := range modifiedCategories {
			if original == "absent" && modified == "removed" {
				continue
			}
			probeCount++
			want := strictAgentModifyMethods(original, modified)
			fake := strictAgentFakeModifyMethod(original, modified)
			if fake == "" && len(want) != 0 {
				t.Errorf("modify %s to %s methods = %q, want none", original, modified, want)
			}
			if fake != "" {
				found := false
				for _, method := range want {
					found = found || method == fake
				}
				if !found {
					t.Errorf("modify %s to %s methods = %q, want %s", original, modified, want, fake)
				}
			}
		}
	}
	if probeCount != 45 {
		t.Errorf("organizer matrix probe count = %d, want 45", probeCount)
	}
}

func TestStrictAgentEndToEnd(t *testing.T) {
	for _, fault := range []string{"", "missing", "extra", "wrong-method", "wrong-uid", "preserve-agent"} {
		name := fault
		if name == "" {
			name = "compliant"
		}
		t.Run(name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.14b-organizer-schedule-agent", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.scheduleAgentModel = true
				fake.agentFault = fault
			})
			want := harness.StatusPass
			if fault != "" {
				want = harness.StatusFail
			}
			if len(items) != 1 || items[0].Status != want {
				t.Fatalf("schedule-agent result = %+v, want %s", items, want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fault == "" {
				expected := strictAgentFakeExpectedDeliveries()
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
