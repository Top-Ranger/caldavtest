package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictValueIndependentFaultModel(fault string) *strictValueFake {
	model := newStrictValueFake()
	model.general["VEVENT/REQUEST"] = true
	model.profiles = map[string]bool{"vevent-request-independent": true}
	model.fault = fault
	return model
}

func strictValueFreeBusyFaultModel(fault string) *strictValueFake {
	model := newStrictValueFake()
	model.general["VFREEBUSY/REQUEST"] = true
	model.freeBusy = true
	model.profiles = map[string]bool{"vfreebusy-request-attendee-parameters": true}
	model.fault = fault
	return model
}

func TestStrictValueProfiles(t *testing.T) {
	t.Parallel()
	profiles := []struct {
		name    string
		model   *strictValueFake
		want    harness.Status
		details []string
		clean   bool
	}{
		{name: "unsupported", model: func() *strictValueFake {
			model := newStrictValueFake()
			model.profiles = map[string]bool{"vevent-request-independent": false}
			return model
		}(), want: harness.StatusSkip, details: []string{"no applicable negative profile"}, clean: true},
		{name: "registration-gate", model: &strictValueFake{fault: "registration-gate"}, want: harness.StatusSkip, details: []string{"not advertised"}, clean: true},
		{name: "accept-invalid", model: strictValueIndependentFaultModel("accept-invalid"), want: harness.StatusFail, details: []string{"neither a top-level failure", "state changed"}, clean: true},
		{name: "control-mutation", model: strictValueIndependentFaultModel("control-mutation"), want: harness.StatusFail, details: []string{"calendar", "changed protected state"}},
		{name: "unrelated-addition", model: strictValueIndependentFaultModel("unrelated-addition"), want: harness.StatusFail, details: []string{"outbox", "changed protected state"}, clean: true},
		{name: "refusal-mutation", model: func() *strictValueFake {
			model := strictValueIndependentFaultModel("refusal-mutation")
			model.profiles["vevent-request-independent"] = false
			return model
		}(), want: harness.StatusFail, details: []string{"refusal changed state"}, clean: true},
		{name: "organizer-wrong-status", model: strictValueIndependentFaultModel("organizer-wrong-status"), want: harness.StatusFail, details: []string{"wrong-outbox-organizer", "status 409"}, clean: true},
		{name: "organizer-wrong-precondition", model: strictValueIndependentFaultModel("organizer-wrong-precondition"), want: harness.StatusFail, details: []string{"wrong-outbox-organizer", "valid-organizer"}, clean: true},
		{name: "freebusy-wrong-status", model: strictValueFreeBusyFaultModel("wrong-status"), want: harness.StatusFail, details: []string{"status 422"}, clean: true},
		{name: "freebusy-wrong-precondition", model: strictValueFreeBusyFaultModel("wrong-precondition"), want: harness.StatusFail, details: []string{"valid-scheduling-message"}, clean: true},
		{name: "stale-mutation", model: func() *strictValueFake {
			model := newStrictValueFake()
			model.general["VEVENT/REQUEST"] = true
			model.profiles = map[string]bool{"vevent-request-context": true}
			model.fault = "stale-mutation"
			return model
		}(), want: harness.StatusFail, details: []string{"lower-sequence-revision", "calendar"}},
		{name: "cleanup-refused", model: strictValueIndependentFaultModel("cleanup-refused"), want: harness.StatusFail, details: []string{"cleanup"}},
		{name: "cleanup-teardown", model: func() *strictValueFake {
			model := newStrictValueFake()
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/REPLY"] = true
			model.profiles = map[string]bool{"vevent-reply-context": true}
			model.fault = "cleanup-teardown"
			return model
		}(), want: harness.StatusError, details: []string{"teardown"}, clean: true},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			strictValueParallelHTTP(t)
			fake, items := runStrictSchedulingFakeCase(t, strictValueCaseID, func(fake *strictSchedulingFake) {
				fake.valueMatrix = profile.model
			})
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("result = %+v, want %s", items, profile.want)
			}
			for _, detail := range profile.details {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail does not contain %q: %s", detail, items[0].Detail)
				}
			}
			t.Logf("%s counters: %v", profile.name, strictValueCounters(profile.model))
			strictValueCheckCounters(t, profile.model, profile.name)
			strictValueCheckWire(t, profile.model)
			if profile.clean {
				strictValueCheckCleanFake(t, fake)
			}
		})
	}
}
