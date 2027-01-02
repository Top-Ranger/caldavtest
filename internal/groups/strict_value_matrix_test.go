package groups

import (
	"fmt"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

var strictValueHTTPParallel = make(chan struct{}, 4)

func strictValueParallelHTTP(t *testing.T) {
	t.Helper()
	t.Parallel()
	strictValueHTTPParallel <- struct{}{}
	t.Cleanup(func() { <-strictValueHTTPParallel })
}

func TestStrictValueMatrixCompliant(t *testing.T) {
	t.Parallel()
	profiles := []struct {
		name   string
		setup  func(*strictValueFake)
		probes int
		detail string
	}{
		{name: "request-context", probes: 3, detail: "top-level/recipient failures 1/0, stale 2", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.profiles = map[string]bool{"vevent-request-context": true}
		}},
		{name: "rsvp-context", probes: 1, detail: "top-level/recipient failures 1/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["RSVP"] = true
			model.profiles = map[string]bool{"vevent-request-rsvp": true}
		}},
		{name: "delegation-context", probes: 3, detail: "top-level/recipient failures 3/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["DELEGATION"] = true
			model.profiles = map[string]bool{"vevent-request-delegation": true}
		}},
		{name: "optional-refusals", probes: 1, detail: "unchanged refusals 2, skipped 2", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["RSVP"] = true
			model.general["VEVENT/COUNTER"] = true
			model.profiles = map[string]bool{"vevent-request-delegation": true, "vevent-request-rsvp": true, "vevent-declinecounter-context": true}
		}},
		{name: "add-context", probes: 10, detail: "top-level/recipient failures 10/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/PUBLISH"] = true
			model.general["VEVENT/ADD"] = true
			model.profiles = map[string]bool{"vevent-add-context": true}
		}},
		{name: "cancel-context", probes: 17, detail: "top-level/recipient failures 17/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/CANCEL"] = true
			model.profiles = map[string]bool{"vevent-cancel-context": true}
		}},
		{name: "reply-context", probes: 20, detail: "top-level/recipient failures 20/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/REPLY"] = true
			model.profiles = map[string]bool{"vevent-reply-context": true}
		}},
		{name: "refresh-context", probes: 14, detail: "top-level/recipient failures 14/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/REFRESH"] = true
			model.profiles = map[string]bool{"vevent-refresh-context": true}
		}},
		{name: "counter-context", probes: 16, detail: "top-level/recipient failures 16/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/COUNTER"] = true
			model.profiles = map[string]bool{"vevent-counter-context": true}
		}},
		{name: "declinecounter-context", probes: 20, detail: "top-level/recipient failures 20/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/COUNTER"] = true
			model.general["VEVENT/DECLINECOUNTER"] = true
			model.profiles = map[string]bool{"vevent-declinecounter-context": true}
		}},
		{name: "vtodo-request-independent", probes: 17, detail: "top-level/recipient failures 16/0", setup: func(model *strictValueFake) {
			model.general["VTODO/REQUEST"] = true
			model.profiles = map[string]bool{"vtodo-request-independent": true}
		}},
		{name: "vjournal-publish-independent", probes: 15, detail: "top-level/recipient failures 14/0", setup: func(model *strictValueFake) {
			model.general["VJOURNAL/PUBLISH"] = true
			model.profiles = map[string]bool{"vjournal-publish-independent": true}
		}},
		{name: "vfreebusy-publish-independent", probes: 6, detail: "top-level/recipient failures 5/0", setup: func(model *strictValueFake) {
			model.general["VFREEBUSY/PUBLISH"] = true
			model.profiles = map[string]bool{"vfreebusy-publish-independent": true}
		}},
		{name: "freebusy-rejected", probes: 14, detail: "adaptive accepted/rejected 0/3", setup: func(model *strictValueFake) {
			model.general["VFREEBUSY/REQUEST"] = true
			model.freeBusy = true
			model.profiles = map[string]bool{"vfreebusy-request-attendee-parameters": true}
		}},
		{name: "freebusy-adaptive", probes: 14, detail: "adaptive accepted/rejected 3/0", setup: func(model *strictValueFake) {
			model.general["VFREEBUSY/REQUEST"] = true
			model.freeBusy = true
			model.adaptiveAccept = true
			model.profiles = map[string]bool{"vfreebusy-request-attendee-parameters": true}
		}},
		{name: "nondefault-general-error", probes: 17, detail: "top-level/recipient failures 16/0", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.profiles = map[string]bool{"vevent-request-independent": true}
			model.fault = "wrong-status"
		}},
		{name: "recipient-failure", probes: 17, detail: "top-level/recipient failures 0/16", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.profiles = map[string]bool{"vevent-request-independent": true}
			model.fault = "recipient-failure"
		}},
		{name: "cross-origin", probes: 17, detail: "second outbox unavailable", setup: func(model *strictValueFake) {
			model.general["VEVENT/REQUEST"] = true
			model.general["VEVENT/REPLY"] = true
			model.profiles = map[string]bool{"vevent-request-independent": true, "vevent-reply-context": true}
			model.crossOrigin = true
		}},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			strictValueParallelHTTP(t)
			model := newStrictValueFake()
			profile.setup(model)
			fake, items := runStrictSchedulingFakeCase(t, strictValueCaseID, func(fake *strictSchedulingFake) {
				fake.valueMatrix = model
			})
			if len(items) != 1 || items[0].Status != harness.StatusPass {
				t.Fatalf("result = %+v", items)
			}
			if !strings.Contains(items[0].Detail, fmt.Sprintf("probes %d,", profile.probes)) || !strings.Contains(items[0].Detail, profile.detail) {
				t.Errorf("detail does not contain probes %d and %q: %s", profile.probes, profile.detail, items[0].Detail)
			}
			t.Logf("%s counters: %v", profile.name, strictValueCounters(model))
			strictValueCheckCounters(t, model, profile.name)
			strictValueCheckWire(t, model)
			strictValueCheckCleanFake(t, fake)
			if profile.name == "cross-origin" {
				model.mu.Lock()
				wire := append([]strictValueWireRequest(nil), model.wire...)
				model.mu.Unlock()
				for _, request := range wire {
					if strings.HasPrefix(request.host, "127.0.0.1:1") {
						t.Errorf("cross-origin request was attempted: %+v", request)
					}
				}
			}
		})
	}
}

func TestStrictValuePublishContextWithoutRecipients(t *testing.T) {
	strictValueParallelHTTP(t)
	model := newStrictValueFake()
	model.general["VEVENT/PUBLISH"] = true
	model.profiles = map[string]bool{"vevent-publish-independent": true, "vevent-publish-context": true}
	fake, items := runStrictSchedulingFakeCase(t, strictValueCaseID, func(fake *strictSchedulingFake) {
		fake.valueMatrix = model
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v", items)
	}
	if !strings.Contains(items[0].Detail, "probes 15,") || !strings.Contains(items[0].Detail, "skipped 1,") {
		t.Errorf("PUBLISH profile detail = %s", items[0].Detail)
	}
	strictValueCheckWire(t, model)
	strictValueCheckCleanFake(t, fake)
}

func TestStrictValueDiffControlChanges(t *testing.T) {
	body := func(uid string) []byte {
		return []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}
	before := strictEntryPointState{second: strictEntryPointEndpointSnapshot{calendars: map[string][]byte{"/owned": body("fixture"), "/other": body("other")}}}
	after := strictEntryPointState{second: strictEntryPointEndpointSnapshot{
		calendars: map[string][]byte{"/owned": body("fixture"), "/other": body("other"), "/new": body("fixture")},
		inbox:     map[string][]byte{"/message": body("fixture")},
	}}
	diff := strictEntryPointStateDiff{second: strictEntryPointEndpointDiff{
		calendar: strictForceSendChanges{added: []string{"/new"}, changed: []string{"/owned"}},
		inbox:    strictForceSendChanges{added: []string{"/message"}},
	}}
	if !strictValueDiffControlChanges(&harness.T{}, "owned", before, after, diff, "fixture") {
		t.Error("fixture-owned calendar and inbox changes were rejected")
	}
	after.second.calendars["/other"] = body("fixture")
	diff.second.calendar.changed = append(diff.second.calendar.changed, "/other")
	if strictValueDiffControlChanges(&harness.T{}, "unrelated", before, after, diff, "fixture") {
		t.Error("an unrelated object became allowed by changing its UID")
	}
	if strictValueDiffInboxAdditions(&harness.T{}, "stale", after, diff, "fixture") {
		t.Error("stale path accepted calendar changes")
	}
}
