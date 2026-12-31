package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAllowedChangeProbe struct {
	name             string
	component        string
	top              []string
	properties       []string
	omitDTSTAMP      bool
	attendeeAgent    string
	attendeePartstat string
	attendeeStatus   string
	extra            func(string, string, string) [][]string
	prepare          func([]byte) ([]byte, error)
	verifyPrepare    func(*harness.T, string, []byte) bool
	transform        func([]byte, string) ([]byte, error)
	verify           func(*harness.T, string, []byte, string) bool
}

func strictAllowedChangeBody(probe strictAllowedChangeProbe, uid, organizerLine, attendeeLine string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	lines = append(lines, probe.top...)
	lines = append(lines, "BEGIN:"+probe.component, "UID:"+uid)
	if !probe.omitDTSTAMP {
		lines = append(lines, "DTSTAMP:20260101T000000Z")
	}
	switch probe.component {
	case "VEVENT":
		lines = append(lines, "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z")
	case "VTODO":
		lines = append(lines, "DTSTART:20260202T090000Z", "DUE:20260202T100000Z")
	}
	lines = append(lines, organizerLine, attendeeLine)
	lines = append(lines, probe.properties...)
	lines = append(lines, "END:"+probe.component)
	if probe.extra != nil {
		for _, component := range probe.extra(uid, organizerLine, attendeeLine) {
			lines = append(lines, component...)
		}
	}
	lines = append(lines, "END:VCALENDAR")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictAllowedChangePropertyProbe(name, operation, builderComponent string, target strictAllowedChangeTarget, property, oldValue, newValue string, topLevel, defaultProperty, omitForAdd bool) strictAllowedChangeProbe {
	probe := strictAllowedChangeProbe{
		name: name, component: builderComponent, omitDTSTAMP: omitForAdd && operation == "add",
		transform: func(body []byte, _ string) ([]byte, error) {
			return strictAllowedChangeEditProperty(body, target, property, operation, newValue)
		},
		verify: func(t *harness.T, label string, body []byte, _ string) bool {
			if operation == "remove" {
				return strictAllowedChangeExpectProperty(t, label, body, target, property, nil)
			}
			return strictAllowedChangeExpectProperty(t, label, body, target, property, []string{newValue})
		},
	}
	if operation != "add" && !defaultProperty {
		if topLevel {
			probe.top = []string{property + ":" + oldValue}
		} else {
			probe.properties = []string{property + ":" + oldValue}
		}
	}
	return probe
}

func strictAllowedChangePropertyFamily(group, builderComponent string, target strictAllowedChangeTarget, property, oldValue, newValue string, topLevel, defaultProperty, omitForAdd bool) []strictAllowedChangeProbe {
	var probes []strictAllowedChangeProbe
	for _, operation := range []string{"add", "modify", "remove"} {
		probes = append(probes, strictAllowedChangePropertyProbe(group+"-"+operation, operation, builderComponent, target, property, oldValue, newValue, topLevel, defaultProperty, omitForAdd))
	}
	return probes
}

func strictAllowedChangeParameterProbe(name, operation, parameter, oldValue, newValue string) strictAllowedChangeProbe {
	probe := strictAllowedChangeProbe{
		name: name, component: "VEVENT", attendeeAgent: "CLIENT", attendeePartstat: "NEEDS-ACTION",
		transform: func(body []byte, attendee string) ([]byte, error) {
			if operation == "remove" {
				return strictAllowedChangeRemoveParameter(body, "ATTENDEE", attendee, parameter)
			}
			return strictForceSendSetParameter(body, "ATTENDEE", attendee, parameter, newValue)
		},
		verify: func(t *harness.T, label string, body []byte, attendee string) bool {
			ok := strictAllowedChangeExpectParameter(t, label, body, "ATTENDEE", attendee, "SCHEDULE-AGENT", "CLIENT", true)
			return strictAllowedChangeExpectParameter(t, label, body, "ATTENDEE", attendee, parameter, newValue, operation != "remove") && ok
		},
	}
	if operation != "add" {
		probe.attendeeStatus = oldValue
	}
	return probe
}

func strictAllowedChangeAlarm(trigger string) []string {
	return []string{"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:Reminder", "TRIGGER:" + trigger, "END:VALARM"}
}

func strictAllowedChangeValarmProbes() []strictAllowedChangeProbe {
	master := strictAllowedChangeTarget{component: "VEVENT"}
	alarm := strictAllowedChangeTarget{component: "VALARM"}
	return []strictAllowedChangeProbe{
		{
			name: "valarm-add", component: "VEVENT",
			transform: func(body []byte, _ string) ([]byte, error) {
				return strictAllowedChangeInsertComponent(body, master, alarm, strictAllowedChangeAlarm("-PT15M"))
			},
			verify: func(t *harness.T, label string, body []byte, _ string) bool {
				ok := strictAllowedChangeExpectComponent(t, label, body, alarm, 1)
				return strictAllowedChangeExpectProperty(t, label, body, alarm, "TRIGGER", []string{"-PT15M"}) && ok
			},
		},
		{
			name: "valarm-modify", component: "VEVENT", properties: strictAllowedChangeAlarm("-PT15M"),
			transform: func(body []byte, _ string) ([]byte, error) {
				return strictAllowedChangeEditProperty(body, alarm, "TRIGGER", "modify", "-PT30M")
			},
			verify: func(t *harness.T, label string, body []byte, _ string) bool {
				ok := strictAllowedChangeExpectComponent(t, label, body, alarm, 1)
				return strictAllowedChangeExpectProperty(t, label, body, alarm, "TRIGGER", []string{"-PT30M"}) && ok
			},
		},
		{
			name: "valarm-remove", component: "VEVENT", properties: strictAllowedChangeAlarm("-PT15M"),
			transform: func(body []byte, _ string) ([]byte, error) {
				return strictAllowedChangeRemoveComponent(body, alarm)
			},
			verify: func(t *harness.T, label string, body []byte, _ string) bool {
				return strictAllowedChangeExpectComponent(t, label, body, alarm, 0)
			},
		},
	}
}

func strictAllowedChangeOverrideLines(uid, organizerLine, attendeeLine, recurrenceID string, extra ...string) []string {
	start, _ := time.Parse("20060102T150405Z", recurrenceID)
	lines := []string{
		"BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z", "RECURRENCE-ID:" + recurrenceID,
		"DTSTART:" + recurrenceID, "DTEND:" + start.Add(time.Hour).Format("20060102T150405Z"), organizerLine, attendeeLine,
	}
	lines = append(lines, extra...)
	return append(lines, "END:VEVENT")
}

func strictAllowedChangeRecurrenceProbes() []strictAllowedChangeProbe {
	const recurrenceID = "20260203T090000Z"
	master := strictAllowedChangeTarget{component: "VEVENT"}
	override := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: recurrenceID}
	calendar := strictAllowedChangeTarget{component: "VCALENDAR"}
	exdate := strictAllowedChangePropertyProbe("exdate-add", "add", "VEVENT", master, "EXDATE", "", recurrenceID, false, false, false)
	exdate.properties = []string{"RRULE:FREQ=DAILY;COUNT=3"}
	removeOverride := strictAllowedChangeProbe{
		name: "exdate-remove-override", component: "VEVENT", properties: []string{"RRULE:FREQ=DAILY;COUNT=3"},
		extra: func(uid, organizerLine, attendeeLine string) [][]string {
			return [][]string{strictAllowedChangeOverrideLines(uid, organizerLine, attendeeLine, recurrenceID)}
		},
		transform: func(body []byte, _ string) ([]byte, error) {
			updated, err := strictAllowedChangeEditProperty(body, master, "EXDATE", "add", recurrenceID)
			if err != nil {
				return nil, err
			}
			return strictAllowedChangeRemoveComponent(updated, override)
		},
		verify: func(t *harness.T, label string, body []byte, _ string) bool {
			ok := strictAllowedChangeExpectProperty(t, label, body, master, "EXDATE", []string{recurrenceID})
			return strictAllowedChangeExpectComponent(t, label, body, override, 0) && ok
		},
	}
	addOverride := strictAllowedChangeProbe{
		name: "override-add", component: "VEVENT", properties: []string{"RRULE:FREQ=DAILY;COUNT=3"},
		transform: func(body []byte, attendee string) ([]byte, error) {
			uids := strictICalProperties(body, "UID")
			organizers := strictICalProperties(body, "ORGANIZER")
			if len(uids) == 0 || len(organizers) == 0 {
				return nil, fmt.Errorf("recurrence baseline lacks UID or ORGANIZER")
			}
			organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizers[0].Value, "SERVER")
			attendeeLine := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", attendee, "SERVER"), "PARTSTAT", "ACCEPTED")
			component := strictAllowedChangeOverrideLines(uids[0].Value, organizerLine, attendeeLine, recurrenceID, "TRANSP:TRANSPARENT")
			return strictAllowedChangeInsertComponent(body, calendar, override, component)
		},
		verify: func(t *harness.T, label string, body []byte, attendee string) bool {
			ok := strictAllowedChangeExpectComponent(t, label, body, override, 1)
			ok = strictAllowedChangeExpectProperty(t, label, body, override, "TRANSP", []string{"TRANSPARENT"}) && ok
			ok = strictAllowedChangeExpectProperty(t, label, body, override, "DTSTART", []string{recurrenceID}) && ok
			ok = strictAllowedChangeExpectProperty(t, label, body, override, "DTEND", []string{"20260203T100000Z"}) && ok
			ok = strictAllowedChangeExpectProperty(t, label, body, master, "RRULE", []string{"FREQ=DAILY;COUNT=3"}) && ok
			fragment, err := strictAllowedChangeComponentBody(body, override)
			if err != nil {
				t.Errorf("%s: %v", label, err)
				return false
			}
			return strictAllowedChangeExpectParameter(t, label, fragment, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED", true) && ok
		},
	}
	return []strictAllowedChangeProbe{exdate, removeOverride, addOverride}
}

func strictAllowedChangeProbes() []strictAllowedChangeProbe {
	event := strictAllowedChangeTarget{component: "VEVENT"}
	todo := strictAllowedChangeTarget{component: "VTODO"}
	calendar := strictAllowedChangeTarget{component: "VCALENDAR"}
	probes := []strictAllowedChangeProbe{
		{
			name: "partstat-modify", component: "VEVENT", attendeePartstat: "NEEDS-ACTION",
			transform: func(body []byte, attendee string) ([]byte, error) {
				return strictForceSendSetParameter(body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
			},
			verify: func(t *harness.T, label string, body []byte, attendee string) bool {
				return strictAllowedChangeExpectParameter(t, label, body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED", true)
			},
		},
	}
	probes = append(probes, strictAllowedChangePropertyFamily("transp", "VEVENT", event, "TRANSP", "OPAQUE", "TRANSPARENT", false, false, false)...)
	probes = append(probes, strictAllowedChangePropertyFamily("percent-complete", "VTODO", todo, "PERCENT-COMPLETE", "20", "50", false, false, false)...)
	probes = append(probes, strictAllowedChangePropertyFamily("completed", "VTODO", todo, "COMPLETED", "20260202T120000Z", "20260203T120000Z", false, false, false)...)
	probes = append(probes, strictAllowedChangeValarmProbes()...)
	probes = append(probes, strictAllowedChangePropertyFamily("calscale", "VEVENT", calendar, "CALSCALE", "GREGORIAN", "JULIAN", true, false, false)...)
	probes = append(probes, strictAllowedChangePropertyProbe("prodid-modify", "modify", "VEVENT", calendar, "PRODID", "-//caldavtest//EN", "-//caldavtest//allowed-change", true, true, false))
	recurrence := strictAllowedChangeRecurrenceProbes()
	probes = append(probes, recurrence[:2]...)
	probes = append(probes, strictAllowedChangePropertyFamily("created", "VEVENT", event, "CREATED", "20260101T000000Z", "20260102T000000Z", false, false, false)...)
	dtstamp := strictAllowedChangePropertyFamily("dtstamp", "VEVENT", event, "DTSTAMP", "20260101T000000Z", "20260102T000000Z", false, true, true)
	dtstamp[0].omitDTSTAMP = false
	dtstamp[0].prepare = func(body []byte) ([]byte, error) {
		return strictAllowedChangeEditProperty(body, event, "DTSTAMP", "remove", "")
	}
	dtstamp[0].verifyPrepare = func(t *harness.T, label string, body []byte) bool {
		return strictAllowedChangeExpectProperty(t, label+" preparation", body, event, "DTSTAMP", nil)
	}
	probes = append(probes, dtstamp...)
	probes = append(probes, strictAllowedChangePropertyFamily("last-modified", "VEVENT", event, "LAST-MODIFIED", "20260101T000000Z", "20260102T000000Z", false, false, false)...)
	for _, operation := range []string{"add", "modify", "remove"} {
		probes = append(probes, strictAllowedChangeParameterProbe("schedule-status-"+operation, operation, "SCHEDULE-STATUS", "2.0", "2.1"))
	}
	probes = append(probes, recurrence[2])
	return probes
}

func strictAllowedChangeRunProbe(ctx context.Context, t *harness.T, calendar, organizer, attendee string, probe strictAllowedChangeProbe, track func(string)) error {
	label := probe.name
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	agent := probe.attendeeAgent
	if agent == "" {
		agent = "SERVER"
	}
	partstat := probe.attendeePartstat
	if partstat == "" {
		partstat = "NEEDS-ACTION"
	}
	attendeeLine := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", attendee, agent), "PARTSTAT", partstat)
	if probe.attendeeStatus != "" {
		attendeeLine = strictForceSendParameter(attendeeLine, "SCHEDULE-STATUS", probe.attendeeStatus)
	}
	uid := fmt.Sprintf("strict-allowed-change-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, probe.name+".ics")
	body := strictAllowedChangeBody(probe, uid, organizerLine, attendeeLine)
	before, err := strictForceSendUser2State(ctx, t)
	if err != nil {
		return err
	}
	if err := strictForceSendFirstUserPut(ctx, t, path, body, true); err != nil {
		return err
	}
	after, err := strictForceSendUser2State(ctx, t)
	if err != nil {
		return err
	}
	strictForceSendDiff(t, before, after, track)
	baseline, err := strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	if probe.prepare != nil {
		prepared, err := probe.prepare(baseline)
		if err != nil {
			return fmt.Errorf("%s: build preparation: %w", label, err)
		}
		before = after
		resp, err := t.Client.Do(ctx, client.Request{
			Method: "PUT", Path: path, Body: prepared,
			Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
		})
		if err != nil {
			return err
		}
		after, err = strictForceSendUser2State(ctx, t)
		if err != nil {
			return err
		}
		strictForceSendDiff(t, before, after, track)
		if !strictExpectStatus(t, label+" preparation", resp, 200, 204) {
			return nil
		}
		baseline, err = strictForceSendFirstUserSource(ctx, t, path)
		if err != nil {
			return err
		}
		if probe.verifyPrepare != nil && !probe.verifyPrepare(t, label, baseline) {
			return nil
		}
	}
	modified, err := probe.transform(baseline, attendee)
	if err != nil {
		return fmt.Errorf("%s: build modification: %w", label, err)
	}
	if ical.EqualUnordered(baseline, modified) {
		t.Errorf("%s: modification fixture is semantically identical to its baseline", label)
		return nil
	}
	before = after
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "PUT", Path: path, Body: modified,
		Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
	})
	if err != nil {
		return err
	}
	after, err = strictForceSendUser2State(ctx, t)
	if err != nil {
		return err
	}
	strictForceSendDiff(t, before, after, track)
	if !strictExpectStatus(t, label, resp, 200, 204) {
		return nil
	}
	stored, err := strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	probe.verify(t, label, stored, attendee)
	return nil
}

func registerStrictAllowedChanges(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-allowed-changes",
		Cases: []harness.Case{
			{
				ID: "19d.13a-allowed-attendee-changes", Group: "strict-allowed-changes", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "allowed-attendee-changes", "VEVENT", "VTODO")
					if err != nil {
						return err
					}
					organizer, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if organizer == "" || len(t.Feats.CalendarUserAddresses) == 0 {
						return fmt.Errorf("scheduling user addresses are required: %w", fixtures.ErrUnsupported)
					}
					attendee := t.Feats.CalendarUserAddresses[0]
					var added []string
					track := func(href string) { added = append(added, href) }
					defer func() {
						for _, href := range added {
							resp, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
							if err != nil {
								t.Errorf("allowed-change organizer cleanup %s: %v", href, err)
							} else if resp.Status != 204 && resp.Status != 404 {
								t.Errorf("allowed-change organizer cleanup %s returned HTTP %d", href, resp.Status)
							}
						}
					}()
					for _, probe := range strictAllowedChangeProbes() {
						if err := strictAllowedChangeRunProbe(ctx, t, calendar, organizer, attendee, probe, track); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
