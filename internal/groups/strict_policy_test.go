package groups

import (
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictPolicyParent(path string) string {
	path = strings.TrimSuffix(path, "/")
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		return path[:slash]
	}
	return ""
}

func strictPolicyUID(body []byte) string {
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			return property.Value
		}
	}
	return ""
}

func strictPolicyOwnedPath(username, path string) bool {
	if username == "bob" {
		return strings.HasPrefix(path, "/calendars/bob/")
	}
	return !strings.HasPrefix(path, "/calendars/bob/")
}

func (f *strictSchedulingFake) strictPolicyDuplicate(username, path string, payload []byte) bool {
	parent := strictPolicyParent(path)
	if !f.calendars[parent] || !strictPolicyOwnedPath(username, path) {
		return false
	}
	uid := strictPolicyUID(payload)
	if uid == "" {
		return false
	}
	for candidate, body := range f.objects {
		if candidate == path {
			continue
		}
		candidateParent := strictPolicyParent(candidate)
		if candidateParent == parent || !f.calendars[candidateParent] || !strictPolicyOwnedPath(username, candidate) {
			continue
		}
		if strictPolicyUID(body) == uid {
			return true
		}
	}
	return false
}

func strictPolicyPartstat(property strictICalProperty) string {
	if value := property.Parameters["PARTSTAT"]; value != "" {
		return value
	}
	return "NEEDS-ACTION"
}

func strictPolicyOrganizerRestriction(previous, updated []byte) bool {
	organizerMatch := false
	for _, organizer := range strictICalProperties(updated, "ORGANIZER") {
		organizerMatch = organizerMatch || organizer.Value == "mailto:bob@example.test"
	}
	if !organizerMatch {
		return false
	}
	original := map[string]strictICalProperty{}
	for _, attendee := range strictICalProperties(previous, "ATTENDEE") {
		original[attendee.Value] = attendee
	}
	for _, attendee := range strictICalProperties(updated, "ATTENDEE") {
		before, exists := original[attendee.Value]
		if exists && strictPolicyPartstat(before) != strictPolicyPartstat(attendee) && strictPolicyPartstat(attendee) != "NEEDS-ACTION" && strictICalScheduleAgent(attendee) == "SERVER" {
			return true
		}
	}
	return false
}

func strictPolicyFirstProperty(body []byte, name string) string {
	properties := strictICalProperties(body, name)
	if len(properties) == 0 {
		return ""
	}
	return properties[0].Value
}

func strictPolicyAttendeeRestriction(previous, updated []byte) bool {
	organizerMatch := false
	for _, organizer := range strictICalProperties(updated, "ORGANIZER") {
		organizerMatch = organizerMatch || organizer.Value == "mailto:bob@example.test" && strictICalScheduleAgent(organizer) == "SERVER"
	}
	return organizerMatch && strictPolicyFirstProperty(previous, "SUMMARY") != strictPolicyFirstProperty(updated, "SUMMARY")
}

func (f *strictSchedulingFake) strictPolicyWriteRejection(w http.ResponseWriter, group, expected, path string, payload []byte) {
	if f.policyFault == group+"-partial" {
		f.objects[path] = payload
	}
	if f.policyFault == group+"-precondition" {
		expected = "valid-calendar-data"
	}
	f.rejected++
	strictSchedulingWritePutError(w, strictDefaultCalendarPrecondition{space: caldavNamespace, local: expected})
}

func strictPolicyRejectAll(fake *strictSchedulingFake) {
	fake.rejectDuplicate = true
	fake.rejectOrganizerChange = true
	fake.rejectAttendeeChange = true
}

func TestStrictPolicyEndToEnd(t *testing.T) {
	probes := []struct {
		name         string
		setup        func(*strictSchedulingFake)
		want         harness.Status
		wantRejected int
		wantNote     string
	}{
		{name: "accepted policies", want: harness.StatusPass, wantRejected: 0, wantNote: "accepted by server policy"},
		{name: "rejected policies", setup: strictPolicyRejectAll, want: harness.StatusPass, wantRejected: 9},
	}
	for _, fault := range []string{"duplicate-precondition", "duplicate-partial", "organizer-precondition", "organizer-partial", "attendee-precondition", "attendee-partial"} {
		fault := fault
		probes = append(probes, struct {
			name         string
			setup        func(*strictSchedulingFake)
			want         harness.Status
			wantRejected int
			wantNote     string
		}{
			name: fault,
			setup: func(fake *strictSchedulingFake) {
				strictPolicyRejectAll(fake)
				fake.policyFault = fault
			},
			want: harness.StatusFail, wantRejected: -1,
		})
	}
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.13b-policy-gated-restrictions", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.policyModel = true
				if probe.setup != nil {
					probe.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("policy result = %+v, want %s", items, probe.want)
			}
			if probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Errorf("policy result does not record accepted policy: %+v", items[0])
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if probe.wantRejected >= 0 && fake.rejected != probe.wantRejected {
				t.Errorf("rejections = %d, want %d", fake.rejected, probe.wantRejected)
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
