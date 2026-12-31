package groups

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictForceSendSemanticEqual(a, b []byte) bool {
	return ical.EqualUnordered(a, b)
}

func strictForceSendReplyRequested(body []byte) bool {
	for _, organizer := range strictICalProperties(body, "ORGANIZER") {
		if organizer.Parameters["SCHEDULE-FORCE-SEND"] == "REPLY" && strictICalScheduleAgent(organizer) == "SERVER" {
			return true
		}
	}
	return false
}

func strictForceSendReplySignature(body []byte) string {
	var signature []string
	for _, attendee := range strictICalProperties(body, "ATTENDEE") {
		partstat := attendee.Parameters["PARTSTAT"]
		if partstat == "" {
			partstat = "NEEDS-ACTION"
		}
		signature = append(signature, "ATTENDEE:"+strings.ToUpper(attendee.Value)+":"+partstat)
	}
	for _, exdate := range strictICalProperties(body, "EXDATE") {
		signature = append(signature, fmt.Sprintf("EXDATE:%d:%s:%s", exdate.Instance, exdate.Component, exdate.Value))
	}
	sort.Strings(signature)
	return strings.Join(signature, "\n")
}

func strictForceSendPropertyName(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	return strings.ToUpper(strings.TrimSpace(name))
}

func strictForceSendRewrite(body []byte, message bool) ([]byte, bool) {
	lines := ical.Unfold(string(body))
	forceRequest := false
	for i, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		propertyName := strictForceSendPropertyName(nameAndParameters[0])
		kept := []string{nameAndParameters[0]}
		force := ""
		agent := "SERVER"
		for _, parameter := range nameAndParameters[1:] {
			name, value, ok := strings.Cut(parameter, "=")
			if !ok {
				kept = append(kept, parameter)
				continue
			}
			upperName := strings.ToUpper(strings.TrimSpace(name))
			upperValue := strings.ToUpper(strings.Trim(strings.TrimSpace(value), `"`))
			switch upperName {
			case "SCHEDULE-FORCE-SEND":
				force = upperValue
			case "SCHEDULE-STATUS":
				if !message {
					kept = append(kept, parameter)
				}
			case "SCHEDULE-AGENT":
				if upperValue != "" {
					agent = upperValue
				}
				if !message {
					kept = append(kept, parameter)
				}
			default:
				kept = append(kept, parameter)
			}
		}
		if !message && force != "" && force != "REQUEST" && force != "REPLY" {
			filtered := kept[:0]
			for _, parameter := range kept {
				name, _, ok := strings.Cut(parameter, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(name), "SCHEDULE-STATUS") {
					filtered = append(filtered, parameter)
				}
			}
			kept = append(filtered, "SCHEDULE-STATUS=2.3")
		}
		if propertyName == "ATTENDEE" && force == "REQUEST" && agent == "SERVER" {
			forceRequest = true
		}
		lines[i] = strings.Join(kept, ";") + ":" + strings.Join(parts[1:], ":")
	}
	return []byte(strings.Join(lines, "\r\n")), forceRequest
}

func strictForceSendNextDTSTAMP(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 || strictForceSendPropertyName(strictICalSplitUnquoted(parts[0], ';')[0]) != "DTSTAMP" {
			continue
		}
		value := strings.TrimSpace(strings.Join(parts[1:], ":"))
		stamp, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			stamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		lines[i] = parts[0] + ":" + stamp.Add(time.Second).Format("20060102T150405Z")
		return []byte(strings.Join(lines, "\r\n"))
	}
	result := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "END:VEVENT") {
			result = append(result, "DTSTAMP:20260101T000001Z")
		}
		result = append(result, line)
	}
	return []byte(strings.Join(result, "\r\n"))
}

func TestStrictForceSendParameterTransformation(t *testing.T) {
	body := []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:force@example.test\r\n" +
		"ORGANIZER;SCHEDULE-STATUS=2.0;SCHEDULE-FORCE-SEND=X-UNKNOWN:mailto:bob@example.test\r\n" +
		"ATTENDEE;SCHEDULE-AGENT=SERVER;SCHEDULE-FORCE-SEND=\"REQUEST\":mailto:alice@example.test\r\n" +
		"END:VEVENT\r\nEND:VCALENDAR\r\n")
	stored, forceRequest := strictForceSendRewrite(body, false)
	if !forceRequest {
		t.Fatal("valid attendee REQUEST was not recognized")
	}
	for _, property := range append(strictICalProperties(stored, "ORGANIZER"), strictICalProperties(stored, "ATTENDEE")...) {
		if _, exists := property.Parameters["SCHEDULE-FORCE-SEND"]; exists {
			t.Errorf("stored property retained SCHEDULE-FORCE-SEND: %+v", property)
		}
	}
	organizers := strictICalProperties(stored, "ORGANIZER")
	if len(organizers) != 1 || organizers[0].Parameters["SCHEDULE-STATUS"] != "2.3" {
		t.Fatalf("unknown token stored status = %+v, want 2.3", organizers)
	}
	message, _ := strictForceSendRewrite(stored, true)
	for _, name := range []string{"ORGANIZER", "ATTENDEE"} {
		for _, property := range strictICalProperties(message, name) {
			if _, exists := property.Parameters["SCHEDULE-FORCE-SEND"]; exists {
				t.Errorf("message %s retained force-send", name)
			}
			if _, exists := property.Parameters["SCHEDULE-STATUS"]; exists {
				t.Errorf("message %s retained status", name)
			}
		}
	}
	folded := []byte(strings.Replace(string(body), "ATTENDEE;SCHEDULE-AGENT=SERVER;", "ATTENDEE;SCHEDULE-AGENT=SERVER;\r\n ", 1))
	if _, forceRequest := strictForceSendRewrite(folded, false); !forceRequest {
		t.Error("folded force-send parameter was not recognized")
	}
}

func TestStrictForceSendSetParameterPreservesStoredProperties(t *testing.T) {
	body := []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:stored@example.test\r\n" +
		"ATTENDEE;SCHEDULE-AGENT=SERVER;\r\n SCHEDULE-STATUS=\"2.0,2.1\":mailto:alice@example.test\r\n" +
		"SUMMARY:Server normalized\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	updated, err := strictForceSendSetParameter(body, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-FORCE-SEND", "REQUEST")
	if err != nil {
		t.Fatal(err)
	}
	attendees := strictICalProperties(updated, "ATTENDEE")
	if len(attendees) != 1 || attendees[0].Parameters["SCHEDULE-AGENT"] != "SERVER" || attendees[0].Parameters["SCHEDULE-STATUS"] != "2.0,2.1" || attendees[0].Parameters["SCHEDULE-FORCE-SEND"] != "REQUEST" {
		t.Fatalf("stored attendee parameters were not preserved: %+v", attendees)
	}
	updated, err = strictForceSendSetParameter(updated, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-AGENT", "CLIENT")
	if err != nil {
		t.Fatal(err)
	}
	attendees = strictICalProperties(updated, "ATTENDEE")
	if len(attendees) != 1 || attendees[0].Parameters["SCHEDULE-AGENT"] != "CLIENT" || attendees[0].Parameters["SCHEDULE-STATUS"] != "2.0,2.1" || attendees[0].Parameters["SCHEDULE-FORCE-SEND"] != "REQUEST" {
		t.Fatalf("parameter replacement lost stored state: %+v", attendees)
	}
	if len(strictICalProperties(updated, "SUMMARY")) != 1 {
		t.Fatal("unrelated stored property was lost")
	}
	if !strings.HasSuffix(string(updated), "\r\n") {
		t.Fatal("parameter update dropped the final CRLF")
	}
	if _, err := strictForceSendSetParameter(updated, "ATTENDEE", "mailto:missing@example.test", "SCHEDULE-FORCE-SEND", "REQUEST"); err == nil {
		t.Fatal("missing stored attendee did not return an error")
	}
}

func TestStrictForceSendEndToEnd(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name           string
		setup          func(*strictSchedulingFake)
		want           harness.Status
		wantDeliveries int
	}{
		{name: "compliant", want: harness.StatusPass, wantDeliveries: 4},
		{
			name: "compliant with unchanged forced calendar",
			setup: func(fake *strictSchedulingFake) {
				fake.preserveForceCalendar = true
			},
			want: harness.StatusPass, wantDeliveries: 4,
		},
		{
			name: "compliant with initial reply and unchanged forced calendar",
			setup: func(fake *strictSchedulingFake) {
				fake.deliverInitialReply = true
				fake.preserveForceCalendar = true
			},
			want: harness.StatusPass, wantDeliveries: 5,
		},
		{
			name: "compliant with initial reply",
			setup: func(fake *strictSchedulingFake) {
				fake.deliverInitialReply = true
			},
			want: harness.StatusPass, wantDeliveries: 5,
		},
		{
			name: "unchanged overwrite delivers",
			setup: func(fake *strictSchedulingFake) {
				fake.deliverUnchanged = true
			},
			want: harness.StatusFail, wantDeliveries: 8,
		},
		{
			name: "forced delivery suppressed",
			setup: func(fake *strictSchedulingFake) {
				fake.suppressForceDelivery = true
			},
			want: harness.StatusFail, wantDeliveries: 2,
		},
		{
			name: "scheduling parameters preserved",
			setup: func(fake *strictSchedulingFake) {
				fake.preserveSchedulingParams = true
			},
			want: harness.StatusFail, wantDeliveries: 4,
		},
		{
			name: "unknown status omitted",
			setup: func(fake *strictSchedulingFake) {
				fake.omitUnknownStatus = true
			},
			want: harness.StatusFail, wantDeliveries: 4,
		},
		{
			name: "all deliveries missing",
			setup: func(fake *strictSchedulingFake) {
				fake.suppressDelivery = true
			},
			want: harness.StatusFail, wantDeliveries: 4,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingFakeCase(t, "19d.15-force-send-status", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.forceSendModel = true
				fake.inboxDelivery = true
				if probe.setup != nil {
					probe.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("force-send result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.deliveries != probe.wantDeliveries {
				t.Errorf("deliveries = %d, want %d", fake.deliveries, probe.wantDeliveries)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("object fixture leaked: %s", path)
				}
			}
			if len(fake.objects) != 0 {
				t.Errorf("%d calendar objects leaked", len(fake.objects))
			}
		})
	}
}
