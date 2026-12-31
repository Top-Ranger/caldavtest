package groups

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictSchedulingItem struct {
	lines []string
	event bool
}

func strictSchedulingDeliveryPath(target string, payload []byte) string {
	name := "delivered.ics"
	for _, property := range strictICalProperties(payload, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			sum := sha256.Sum256([]byte(property.Value))
			name = fmt.Sprintf("delivered-%x.ics", sum[:8])
			break
		}
	}
	return strings.TrimSuffix(target, "/") + "/" + name
}

func strictSchedulingItems(body []byte) []strictSchedulingItem {
	var items []strictSchedulingItem
	var other, event []string
	inEvent := false
	flushOther := func() {
		if len(other) > 0 {
			items = append(items, strictSchedulingItem{lines: other})
			other = nil
		}
	}
	for _, line := range ical.Unfold(string(body)) {
		line = strings.TrimSpace(line)
		if !inEvent && strings.EqualFold(line, "BEGIN:VEVENT") {
			flushOther()
			inEvent = true
			event = []string{line}
			continue
		}
		if inEvent {
			event = append(event, line)
			if strings.EqualFold(line, "END:VEVENT") {
				items = append(items, strictSchedulingItem{lines: event, event: true})
				event = nil
				inEvent = false
			}
			continue
		}
		other = append(other, line)
	}
	flushOther()
	return items
}

func strictSchedulingEventServerAttendee(lines []string, attendee string) bool {
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if property.Value == attendee && strictICalScheduleAgent(property) == "SERVER" {
			return true
		}
	}
	return false
}

func strictSchedulingEventRecurrenceID(lines []string) string {
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	for _, property := range strictICalProperties(body, "RECURRENCE-ID") {
		return property.Value
	}
	return ""
}

func strictSchedulingAddEXDATE(lines []string, values []string) []string {
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	existing := map[string]bool{}
	for _, property := range strictICalProperties(body, "EXDATE") {
		for _, value := range strings.Split(property.Value, ",") {
			existing[strings.TrimSpace(value)] = true
		}
	}
	var added []string
	for _, value := range values {
		if !existing[value] {
			added = append(added, value)
			existing[value] = true
		}
	}
	if len(added) == 0 {
		return lines
	}
	result := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		if strings.EqualFold(line, "END:VEVENT") {
			result = append(result, "EXDATE:"+strings.Join(added, ","))
		}
		result = append(result, line)
	}
	return result
}

func strictSchedulingDeliveryBody(payload []byte, attendee string, includeEXDATE bool) []byte {
	items := strictSchedulingItems(payload)
	var excluded []string
	for i, item := range items {
		if !item.event {
			continue
		}
		if !strictSchedulingEventServerAttendee(item.lines, attendee) {
			if recurrenceID := strictSchedulingEventRecurrenceID(item.lines); recurrenceID != "" {
				excluded = append(excluded, recurrenceID)
			}
			items[i].lines = nil
		}
	}
	if includeEXDATE {
		for i, item := range items {
			if item.event && item.lines != nil && strictSchedulingEventRecurrenceID(item.lines) == "" && len(excluded) > 0 {
				items[i].lines = strictSchedulingAddEXDATE(item.lines, excluded)
			}
		}
	}
	var lines []string
	for _, item := range items {
		lines = append(lines, item.lines...)
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func TestStrictExcludedInstancePrivacyEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name     string
		disable  bool
		suppress bool
		want     harness.Status
	}{
		{name: "compliant EXDATE privacy", want: harness.StatusPass},
		{name: "excluded override leaked", disable: true, want: harness.StatusFail},
		{name: "override omitted without EXDATE", suppress: true, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.34c-excluded-instance-privacy", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.inboxDelivery = true
				fake.disablePrivacy = probe.disable
				fake.suppressEXDATE = probe.suppress
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("excluded-instance privacy result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.deliveries != 2 {
				t.Fatalf("deliveries = %d, want 2", fake.deliveries)
			}
			if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
				t.Fatalf("recurrence fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictOverrideOnlyAttendeeEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name    string
		disable bool
		want    harness.Status
	}{
		{name: "compliant instance filtering", want: harness.StatusPass},
		{name: "full recurring object leaked", disable: true, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.34b-override-only-attendee", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.inboxDelivery = true
				fake.disablePrivacy = probe.disable
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("override-only attendee result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.deliveries != 2 {
				t.Fatalf("deliveries = %d, want 2", fake.deliveries)
			}
			if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
				t.Fatalf("recurrence fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
