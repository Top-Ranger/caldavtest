package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictRecurrenceOverrideID = "20260203T090000Z"

type strictRecurrenceFixture struct {
	Calendar      string
	OrganizerLine string
	Attendee      string
	State         map[string][]byte
	CalendarState map[string][]byte
}

type strictRecurrenceProbe struct {
	name             string
	masterAttendee   string
	overrideAttendee string
	wantMaster       bool
	wantOverride     bool
	wantEXDATE       []string
}

type strictRecurrenceEvent struct {
	uid          string
	recurrenceID string
	hasRRule     bool
	exdates      []string
}

func strictRecurrencePrivacyBody(uid, organizerLine, masterAttendee, overrideAttendee string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" + organizerLine + "\r\n" + masterAttendee + "\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nRECURRENCE-ID:" + strictRecurrenceOverrideID + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260203T090000Z\r\nDTEND:20260203T100000Z\r\n" + organizerLine + "\r\n" + overrideAttendee + "\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictCreateRecurrenceFixture(ctx context.Context, t *harness.T, suffix string) (*strictRecurrenceFixture, error) {
	calendar, organizer, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			strictCleanupSecondUserSchedulingCalendar(ctx, t, calendar)
		}
	}()
	state, err := strictSchedulingMessageObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	calendarState, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	complete = true
	return &strictRecurrenceFixture{
		Calendar:      calendar,
		OrganizerLine: strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER"),
		Attendee:      t.Feats.CalendarUserAddresses[0],
		State:         state,
		CalendarState: calendarState,
	}, nil
}

func strictRecurrenceEvents(body []byte) map[int]*strictRecurrenceEvent {
	events := map[int]*strictRecurrenceEvent{}
	info := func(instance int) *strictRecurrenceEvent {
		if events[instance] == nil {
			events[instance] = &strictRecurrenceEvent{}
		}
		return events[instance]
	}
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			info(property.Instance).uid = property.Value
		}
	}
	for _, property := range strictICalProperties(body, "RECURRENCE-ID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			info(property.Instance).recurrenceID = property.Value
		}
	}
	for _, property := range strictICalProperties(body, "RRULE") {
		if strings.EqualFold(property.Component, "VEVENT") {
			info(property.Instance).hasRRule = true
		}
	}
	for _, property := range strictICalProperties(body, "EXDATE") {
		if strings.EqualFold(property.Component, "VEVENT") {
			event := info(property.Instance)
			for _, value := range strings.Split(property.Value, ",") {
				event.exdates = append(event.exdates, strings.TrimSpace(value))
			}
		}
	}
	return events
}

func strictRecurrenceStringSetEqual(a, b []string) bool {
	set := func(values []string) map[string]bool {
		result := map[string]bool{}
		for _, value := range values {
			result[value] = true
		}
		return result
	}
	left, right := set(a), set(b)
	if len(left) != len(right) {
		return false
	}
	for value := range left {
		if !right[value] {
			return false
		}
	}
	return true
}

func strictExpectRecurrenceDelivery(t *harness.T, label string, body []byte, uid string, probe strictRecurrenceProbe) {
	events := strictRecurrenceEvents(body)
	masters, overrides := 0, 0
	var exdates []string
	for instance, event := range events {
		if event.uid != uid {
			t.Errorf("%s: component %d UID = %q, want %q", label, instance, event.uid, uid)
		}
		if event.recurrenceID == "" {
			masters++
			if !event.hasRRule {
				t.Errorf("%s: master component lacks RRULE", label)
			}
			exdates = append(exdates, event.exdates...)
			continue
		}
		overrides++
		if event.recurrenceID != strictRecurrenceOverrideID {
			t.Errorf("%s: override RECURRENCE-ID = %q, want %q", label, event.recurrenceID, strictRecurrenceOverrideID)
		}
		if len(event.exdates) > 0 {
			t.Errorf("%s: override unexpectedly contains EXDATE %q", label, event.exdates)
		}
	}
	wantMasters, wantOverrides := 0, 0
	if probe.wantMaster {
		wantMasters = 1
	}
	if probe.wantOverride {
		wantOverrides = 1
	}
	if masters != wantMasters || overrides != wantOverrides {
		t.Errorf("%s: delivered master/override counts = %d/%d, want %d/%d", label, masters, overrides, wantMasters, wantOverrides)
	}
	sort.Strings(exdates)
	wantEXDATE := append([]string(nil), probe.wantEXDATE...)
	sort.Strings(wantEXDATE)
	if !strictRecurrenceStringSetEqual(exdates, wantEXDATE) {
		t.Errorf("%s: master EXDATE values = %q, want %q", label, exdates, wantEXDATE)
	}
}

func strictExpectOrganizerSource(t *harness.T, label string, body []byte, uid string) {
	events := strictRecurrenceEvents(body)
	masters, overrides := 0, 0
	for instance, event := range events {
		if event.uid != uid {
			t.Errorf("%s: source component %d UID = %q, want %q", label, instance, event.uid, uid)
		}
		if event.recurrenceID == "" {
			masters++
			if !event.hasRRule {
				t.Errorf("%s: organizer master component lacks RRULE", label)
			}
		} else {
			overrides++
			if event.recurrenceID != strictRecurrenceOverrideID {
				t.Errorf("%s: source RECURRENCE-ID = %q, want %q", label, event.recurrenceID, strictRecurrenceOverrideID)
			}
		}
	}
	if masters != 1 || overrides != 1 {
		t.Errorf("%s: organizer source master/override counts = %d/%d, want 1/1", label, masters, overrides)
	}
}

func (f *strictRecurrenceFixture) runProbe(ctx context.Context, t *harness.T, probe strictRecurrenceProbe) error {
	uid := fmt.Sprintf("strict-recurrence-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
	body := strictRecurrencePrivacyBody(uid, f.OrganizerLine, probe.masterAttendee, probe.overrideAttendee)
	path := fixtures.JoinPath(f.Calendar, probe.name+".ics")
	resp, err := strictPutSecondUserSchedulingObject(ctx, t, path, body)
	if err != nil {
		return err
	}
	if resp.Status != 201 {
		return fmt.Errorf("%s: scheduling PUT returned HTTP %d, want 201", probe.name, resp.Status)
	}
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		return fmt.Errorf("%s: organizer source GET returned HTTP %d", probe.name, stored.Status)
	}
	strictExpectOrganizerSource(t, probe.name, stored.Body, uid)
	after, err := strictSchedulingMessageObjectState(ctx, t)
	if err != nil {
		return err
	}
	afterCalendar, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return err
	}
	calendarAdded := strictTrackCalendarChanges(t, f.CalendarState, afterCalendar)
	if len(calendarAdded) != 1 {
		t.Errorf("%s: created %d attendee calendar objects, want exactly 1", probe.name, len(calendarAdded))
	}
	added := strictTrackCalendarChanges(t, f.State, after)
	f.State = after
	f.CalendarState = afterCalendar
	if len(added) != 1 {
		t.Errorf("%s: created %d attendee inbox messages, want exactly 1", probe.name, len(added))
		return nil
	}
	strictExpectRecurrenceDelivery(t, probe.name, after[added[0]], uid, probe)
	return nil
}

func strictRecurrenceAttendee(fixture *strictRecurrenceFixture, agent string) string {
	return strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, agent)
}

func strictOtherAttendee() string {
	return strictSchedulingAgentProperty("ATTENDEE", "mailto:other@example.test", "NONE")
}

func registerStrictRecurrence(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-recurrence",
		Cases: []harness.Case{
			{
				ID: "19d.34b-override-only-attendee", Group: "strict-recurrence", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.34b")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					fixture, err := strictCreateRecurrenceFixture(ctx, t, "recurrence-override-only")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.Calendar)
					aliceServer := strictRecurrenceAttendee(fixture, "SERVER")
					for _, probe := range []strictRecurrenceProbe{
						{name: "override-only", masterAttendee: strictOtherAttendee(), overrideAttendee: aliceServer, wantOverride: true},
						{name: "both-instances-control", masterAttendee: aliceServer, overrideAttendee: aliceServer, wantMaster: true, wantOverride: true},
					} {
						if err := fixture.runProbe(ctx, t, probe); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "19d.34c-excluded-instance-privacy", Group: "strict-recurrence", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.34c")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					fixture, err := strictCreateRecurrenceFixture(ctx, t, "recurrence-excluded-instance")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.Calendar)
					aliceServer := strictRecurrenceAttendee(fixture, "SERVER")
					for _, probe := range []strictRecurrenceProbe{
						{name: "excluded-override", masterAttendee: aliceServer, overrideAttendee: strictOtherAttendee(), wantMaster: true, wantEXDATE: []string{strictRecurrenceOverrideID}},
						{name: "no-exclusion-control", masterAttendee: aliceServer, overrideAttendee: aliceServer, wantMaster: true, wantOverride: true},
					} {
						if err := fixture.runProbe(ctx, t, probe); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
