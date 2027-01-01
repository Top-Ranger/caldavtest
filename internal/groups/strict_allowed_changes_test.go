package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictAllowedChangeProbeName(path string) string {
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		path = path[slash+1:]
	}
	return strings.TrimSuffix(path, ".ics")
}

func TestStrictAllowedChangeMatrix(t *testing.T) {
	probes := strictAllowedChangeProbes()
	if len(probes) != 30 {
		t.Fatalf("allowed-change probe count = %d, want 30", len(probes))
	}
	seen := map[string]bool{}
	for _, probe := range probes {
		if seen[probe.name] {
			t.Errorf("duplicate probe name %q", probe.name)
		}
		seen[probe.name] = true
		if probe.transform == nil || probe.verify == nil {
			t.Errorf("probe %q lacks transform or verification", probe.name)
		}
	}
	if !seen["dtstamp-modify"] || seen["dtstamp-add"] || seen["dtstamp-remove"] {
		t.Errorf("DTSTAMP profiles = %v, want only dtstamp-modify", seen)
	}
}

func TestStrictAllowedChangeSemanticEditing(t *testing.T) {
	body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:folded@example.test\r\nDTSTAMP:20260101T000000Z\r\n" +
		"ATTENDEE;PARTSTAT=NEEDS-ACTION;SCHEDULE-AGENT=SERVER:\r\n mailto:alice@example.test\r\n" +
		"TRANSP;X-TEST=\"a;b\":\r\n OPAQUE\r\nDTSTART:20260202T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	target := strictAllowedChangeTarget{component: "VEVENT"}
	modified, err := strictAllowedChangeEditProperty(body, target, "TRANSP", "modify", "TRANSPARENT")
	if err != nil {
		t.Fatal(err)
	}
	values, err := strictAllowedChangePropertyValues(modified, target, "TRANSP")
	if err != nil || len(values) != 1 || values[0] != "TRANSPARENT" {
		t.Fatalf("folded TRANSP modification = %q, %v", values, err)
	}
	if !strings.Contains(string(modified), "X-TEST=\"a;b\"") {
		t.Fatal("property modification lost a quoted parameter")
	}
	removed, err := strictAllowedChangeEditProperty(modified, target, "TRANSP", "remove", "")
	if err != nil {
		t.Fatal(err)
	}
	values, err = strictAllowedChangePropertyValues(removed, target, "TRANSP")
	if err != nil || len(values) != 0 {
		t.Fatalf("folded TRANSP removal = %q, %v", values, err)
	}
	updated, err := strictAllowedChangeRemoveParameter(body, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT")
	if err != nil {
		t.Fatal(err)
	}
	attendees := strictICalProperties(updated, "ATTENDEE")
	if len(attendees) != 1 || attendees[0].Parameters["SCHEDULE-AGENT"] != "SERVER" {
		t.Fatalf("folded ATTENDEE was not preserved: %+v", attendees)
	}
	if _, present := attendees[0].Parameters["PARTSTAT"]; present {
		t.Fatal("folded PARTSTAT parameter was not removed")
	}
}

func TestStrictAllowedChangesEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		setup func(*strictSchedulingFake)
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{
			name: "allowed change rejected",
			setup: func(fake *strictSchedulingFake) {
				fake.rejectAllowedChange = "partstat-modify"
			},
			want: harness.StatusFail,
		},
		{
			name: "allowed change dropped",
			setup: func(fake *strictSchedulingFake) {
				fake.dropAllowedChange = "valarm-remove"
			},
			want: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.13a-allowed-attendee-changes", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.allowedChangesModel = true
				if probe.setup != nil {
					probe.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("allowed-change result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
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
