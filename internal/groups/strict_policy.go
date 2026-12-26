package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPolicyFixture struct {
	role        string
	client      *client.Client
	calendarA   string
	calendarB   string
	organizer   string
	attendee    string
	cleanup     []string
	trackSecond func(string)
}

func strictPolicyNewFixture(ctx context.Context, t *harness.T, role, suffix string, duplicate bool, trackSecond func(string)) (*strictPolicyFixture, error) {
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return nil, err
	}
	if organizer == "" || len(t.Feats.CalendarUserAddresses) == 0 {
		return nil, fmt.Errorf("scheduling user addresses are required: %w", fixtures.ErrUnsupported)
	}
	fixture := &strictPolicyFixture{
		role: role, organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], trackSecond: trackSecond,
	}
	if role == "organizer" {
		fixture.client = t.Client2
		calendarA, organizerAddress, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix+"-a")
		if err != nil {
			return nil, err
		}
		fixture.calendarA = calendarA
		fixture.organizer = organizerAddress
		fixture.cleanup = append(fixture.cleanup, calendarA)
		if duplicate {
			calendarB, _, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix+"-b")
			if err != nil {
				strictCleanupSecondUserSchedulingCalendar(ctx, t, calendarA)
				return nil, err
			}
			fixture.calendarB = calendarB
			fixture.cleanup = append(fixture.cleanup, calendarB)
		}
		return fixture, nil
	}
	if role != "attendee" {
		return nil, fmt.Errorf("unknown policy role %q", role)
	}
	fixture.client = t.Client
	fixture.calendarA, err = strictCreateDefaultCalendarFixture(ctx, t, suffix+"-a")
	if err != nil {
		return nil, err
	}
	if duplicate {
		fixture.calendarB, err = strictCreateDefaultCalendarFixture(ctx, t, suffix+"-b")
		if err != nil {
			return nil, err
		}
	}
	return fixture, nil
}

func (f *strictPolicyFixture) close(ctx context.Context, t *harness.T) {
	for _, path := range f.cleanup {
		strictCleanupSecondUserSchedulingCalendar(ctx, t, path)
	}
}

func (f *strictPolicyFixture) put(ctx context.Context, path string, body []byte) (*client.Response, error) {
	return f.client.Do(ctx, client.Request{
		Method: "PUT", Path: path, Body: body,
		Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
	})
}

func (f *strictPolicyFixture) get(ctx context.Context, path string) (*client.Response, error) {
	return f.client.Do(ctx, client.Request{Method: "GET", Path: path})
}

func (f *strictPolicyFixture) recipientState(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	if f.role == "organizer" {
		return strictDefaultCalendarObjectState(ctx, t)
	}
	return strictForceSendUser2State(ctx, t)
}

func (f *strictPolicyFixture) ownerState(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	if f.role == "organizer" {
		return strictForceSendUser2State(ctx, t)
	}
	return strictDefaultCalendarObjectState(ctx, t)
}

func (f *strictPolicyFixture) trackDeliveries(t *harness.T, before, after map[string][]byte) {
	if f.role == "organizer" {
		strictForceSendDiff(t, before, after)
		return
	}
	strictForceSendDiff(t, before, after, f.trackSecond)
}

func strictPolicySameState(t *harness.T, label string, before, after map[string][]byte) {
	if len(before) != len(after) {
		t.Errorf("%s: recipient object count changed from %d to %d", label, len(before), len(after))
	}
	for href, beforeBody := range before {
		afterBody, exists := after[href]
		if !exists {
			t.Errorf("%s: recipient object %s disappeared", label, href)
			continue
		}
		if !ical.EqualUnordered(beforeBody, afterBody) {
			t.Errorf("%s: recipient object %s changed semantically", label, href)
		}
	}
	for href := range after {
		if _, exists := before[href]; !exists {
			t.Errorf("%s: recipient object %s was added", label, href)
		}
	}
}

func strictPolicyExpectPrecondition(t *harness.T, label string, resp *client.Response, expected string) {
	found, err := strictHasXMLElement(resp.Body, caldavNamespace, expected)
	if err != nil {
		t.Errorf("%s: malformed precondition XML: %v", label, err)
		return
	}
	if !found {
		t.Errorf("%s: rejection lacks CALDAV:%s", label, expected)
	}
}

func strictPolicySourceState(ctx context.Context, t *harness.T, fixture *strictPolicyFixture, label, path string, baseline []byte, wantStatus int) {
	resp, err := fixture.get(ctx, path)
	if err != nil {
		t.Errorf("%s: GET %s: %v", label, path, err)
		return
	}
	if resp.Status != wantStatus {
		t.Errorf("%s: GET %s returned HTTP %d, want %d", label, path, resp.Status, wantStatus)
		return
	}
	if wantStatus == 200 && !ical.EqualUnordered(resp.Body, baseline) {
		t.Errorf("%s: stored object %s changed semantically", label, path)
	}
}

func strictPolicyRunDuplicate(ctx context.Context, t *harness.T, role, method string, trackSecond func(string)) error {
	label := role + " duplicate " + method
	fixture, err := strictPolicyNewFixture(ctx, t, role, "duplicate-"+role+"-"+strings.ToLower(method), true, trackSecond)
	if err != nil {
		return err
	}
	defer fixture.close(ctx, t)
	organizerAgent := "NONE"
	attendeeAgent := "SERVER"
	if role == "organizer" {
		organizerAgent = "SERVER"
		attendeeAgent = "NONE"
	}
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", fixture.organizer, organizerAgent)
	attendeeLine := strictSchedulingAgentProperty("ATTENDEE", fixture.attendee, attendeeAgent)
	uid := fmt.Sprintf("strict-policy-duplicate-%s-%s-%x@caldavtest.local", role, strings.ToLower(method), t.Fixtures.RNG().Uint64())
	body := strictForceSendBody(uid, organizerLine, attendeeLine)
	source := fixtures.JoinPath(fixture.calendarA, "source.ics")
	destination := fixtures.JoinPath(fixture.calendarB, "destination.ics")
	initialBefore, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	resp, err := fixture.put(ctx, source, body)
	if err != nil {
		return err
	}
	initialAfter, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	fixture.trackDeliveries(t, initialBefore, initialAfter)
	if resp.Status != 201 {
		return fmt.Errorf("%s: source PUT returned HTTP %d", label, resp.Status)
	}
	stored, err := fixture.get(ctx, source)
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		return fmt.Errorf("%s: source GET returned HTTP %d", label, stored.Status)
	}
	baseline := stored.Body
	before, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	ownerBefore, err := fixture.ownerState(ctx, t)
	if err != nil {
		return err
	}
	if method == "PUT" {
		resp, err = fixture.put(ctx, destination, baseline)
	} else {
		resp, err = fixture.client.Do(ctx, client.Request{
			Method: method, Path: source,
			Headers: map[string]string{"Destination": fixture.client.Root() + destination, "Overwrite": "F"},
		})
	}
	if err != nil {
		return err
	}
	after, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	ownerAfter, err := fixture.ownerState(ctx, t)
	if err != nil {
		return err
	}
	fixture.trackDeliveries(t, before, after)
	switch {
	case resp.Status == 403:
		strictPolicyExpectPrecondition(t, label, resp, "unique-scheduling-object-resource")
		strictPolicySourceState(ctx, t, fixture, label+" source rollback", source, baseline, 200)
		strictPolicySourceState(ctx, t, fixture, label+" destination rollback", destination, nil, 404)
		strictPolicySameState(t, label+" recipient rollback", before, after)
		strictPolicySameState(t, label+" owner calendar rollback", ownerBefore, ownerAfter)
	case resp.Status >= 200 && resp.Status < 300:
		t.Notef("%s: duplicate UID accepted by server policy", label)
		strictPolicySourceState(ctx, t, fixture, label+" destination", destination, baseline, 200)
		if method == "MOVE" {
			strictPolicySourceState(ctx, t, fixture, label+" moved source", source, nil, 404)
		} else {
			strictPolicySourceState(ctx, t, fixture, label+" preserved source", source, baseline, 200)
		}
	default:
		t.Errorf("%s: status = %d, want policy rejection 403 or accepted 2xx", label, resp.Status)
	}
	return nil
}

type strictPolicyRestriction struct {
	name     string
	role     string
	agent    string
	expected string
}

func strictPolicyRunRestriction(ctx context.Context, t *harness.T, probe strictPolicyRestriction, trackSecond func(string)) error {
	fixture, err := strictPolicyNewFixture(ctx, t, probe.role, "restriction-"+probe.name, false, trackSecond)
	if err != nil {
		return err
	}
	defer fixture.close(ctx, t)
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", fixture.organizer, "SERVER")
	attendeeLine := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", fixture.attendee, "SERVER"), "PARTSTAT", "NEEDS-ACTION")
	if probe.role == "organizer" {
		attendeeLine = strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", fixture.attendee, probe.agent), "PARTSTAT", "NEEDS-ACTION")
	}
	uid := fmt.Sprintf("strict-policy-restriction-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
	source := fixtures.JoinPath(fixture.calendarA, "source.ics")
	initialBefore, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	resp, err := fixture.put(ctx, source, strictForceSendBody(uid, organizerLine, attendeeLine))
	if err != nil {
		return err
	}
	initialAfter, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	fixture.trackDeliveries(t, initialBefore, initialAfter)
	if resp.Status != 201 {
		return fmt.Errorf("%s: source PUT returned HTTP %d", probe.name, resp.Status)
	}
	stored, err := fixture.get(ctx, source)
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		return fmt.Errorf("%s: source GET returned HTTP %d", probe.name, stored.Status)
	}
	baseline := stored.Body
	var modified []byte
	verifyAccepted := func(t *harness.T, label string, body []byte, attendee string) bool {
		return strictAllowedChangeExpectParameter(t, label, body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED", true)
	}
	if probe.role == "organizer" {
		modified, err = strictForceSendSetParameter(baseline, "ATTENDEE", fixture.attendee, "PARTSTAT", "ACCEPTED")
	} else {
		modified, err = strictAllowedChangeEditProperty(baseline, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Attendee policy change")
		verifyAccepted = func(t *harness.T, label string, body []byte, _ string) bool {
			return strictAllowedChangeExpectProperty(t, label, body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", []string{"Attendee policy change"})
		}
	}
	if err != nil {
		return fmt.Errorf("%s: build modification: %w", probe.name, err)
	}
	before, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	ownerBefore, err := fixture.ownerState(ctx, t)
	if err != nil {
		return err
	}
	resp, err = fixture.put(ctx, source, modified)
	if err != nil {
		return err
	}
	after, err := fixture.recipientState(ctx, t)
	if err != nil {
		return err
	}
	ownerAfter, err := fixture.ownerState(ctx, t)
	if err != nil {
		return err
	}
	fixture.trackDeliveries(t, before, after)
	switch {
	case resp.Status == 403:
		strictPolicyExpectPrecondition(t, probe.name, resp, probe.expected)
		strictPolicySourceState(ctx, t, fixture, probe.name+" source rollback", source, baseline, 200)
		strictPolicySameState(t, probe.name+" recipient rollback", before, after)
		strictPolicySameState(t, probe.name+" owner calendar rollback", ownerBefore, ownerAfter)
	case resp.Status >= 200 && resp.Status < 300:
		t.Notef("%s: restriction accepted by server policy", probe.name)
		stored, err = fixture.get(ctx, source)
		if err != nil {
			return err
		}
		if stored.Status != 200 {
			t.Errorf("%s: accepted source GET returned HTTP %d", probe.name, stored.Status)
			return nil
		}
		verifyAccepted(t, probe.name, stored.Body, fixture.attendee)
	default:
		t.Errorf("%s: status = %d, want policy rejection 403 or accepted 2xx", probe.name, resp.Status)
	}
	return nil
}

func registerStrictPolicy(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling-policy",
		Cases: []harness.Case{
			{
				ID: "19d.13b-policy-gated-restrictions", Group: "strict-scheduling-policy", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					var added []string
					trackSecond := func(href string) { added = append(added, href) }
					defer func() {
						for _, href := range added {
							resp, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
							if err != nil {
								t.Errorf("policy organizer cleanup %s: %v", href, err)
							} else if resp.Status != 204 && resp.Status != 404 {
								t.Errorf("policy organizer cleanup %s returned HTTP %d", href, resp.Status)
							}
						}
					}()
					for _, role := range []string{"organizer", "attendee"} {
						for _, method := range []string{"PUT", "COPY", "MOVE"} {
							if err := strictPolicyRunDuplicate(ctx, t, role, method, trackSecond); err != nil {
								return err
							}
						}
					}
					for _, probe := range []strictPolicyRestriction{
						{name: "organizer-partstat-server", role: "organizer", agent: "SERVER", expected: "allowed-organizer-scheduling-object-change"},
						{name: "organizer-partstat-default", role: "organizer", expected: "allowed-organizer-scheduling-object-change"},
						{name: "attendee-summary", role: "attendee", expected: "allowed-attendee-scheduling-object-change"},
					} {
						if err := strictPolicyRunRestriction(ctx, t, probe, trackSecond); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
