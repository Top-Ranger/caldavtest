package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictScheduleReplyProbe struct {
	name         string
	method       string
	header       string
	agent        string
	defaultAgent bool
	wantDelivery int
	needsPlain   bool
}

func strictScheduleReplyProbes() []strictScheduleReplyProbe {
	return []strictScheduleReplyProbe{
		{name: "delete-default", method: "DELETE", agent: "SERVER", wantDelivery: 1},
		{name: "delete-implicit-agent-default", method: "DELETE", agent: "SERVER", defaultAgent: true, wantDelivery: 1},
		{name: "delete-true", method: "DELETE", header: "T", agent: "SERVER", wantDelivery: 1},
		{name: "delete-false", method: "DELETE", header: "F", agent: "SERVER"},
		{name: "move-default", method: "MOVE", agent: "SERVER", wantDelivery: 1, needsPlain: true},
		{name: "move-true", method: "MOVE", header: "T", agent: "SERVER", wantDelivery: 1, needsPlain: true},
		{name: "move-false", method: "MOVE", header: "F", agent: "SERVER", needsPlain: true},
		{name: "copy-default", method: "COPY", agent: "SERVER", needsPlain: true},
		{name: "copy-true", method: "COPY", header: "T", agent: "SERVER", needsPlain: true},
		{name: "copy-false", method: "COPY", header: "F", agent: "SERVER", needsPlain: true},
		{name: "delete-client-default", method: "DELETE", agent: "CLIENT"},
		{name: "delete-none-default", method: "DELETE", agent: "NONE"},
		{name: "move-client-default", method: "MOVE", agent: "CLIENT", needsPlain: true},
		{name: "move-none-default", method: "MOVE", agent: "NONE", needsPlain: true},
	}
}

func strictScheduleReplyExpectDeclined(t *harness.T, label string, body []byte, uid, organizer, attendee string) {
	methods := strictICalProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
		t.Errorf("%s: delivered METHOD set = %+v, want exactly REPLY", label, methods)
	}
	var eventUIDs []strictICalProperty
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			eventUIDs = append(eventUIDs, property)
		}
	}
	if len(eventUIDs) != 1 || eventUIDs[0].Value != uid {
		t.Errorf("%s: delivered REPLY VEVENT UID set = %+v, want exactly %s", label, eventUIDs, uid)
	}
	matchedOrganizer := false
	for _, property := range strictICalProperties(body, "ORGANIZER") {
		if strings.EqualFold(property.Value, organizer) {
			matchedOrganizer = true
		}
	}
	if !matchedOrganizer {
		t.Errorf("%s: delivered REPLY is missing ORGANIZER %s", label, organizer)
	}
	matchedAttendee := false
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if !strings.EqualFold(property.Value, attendee) {
			continue
		}
		matchedAttendee = true
		if property.Parameters["PARTSTAT"] != "DECLINED" {
			t.Errorf("%s: delivered ATTENDEE PARTSTAT = %q, want DECLINED", label, property.Parameters["PARTSTAT"])
		}
	}
	if !matchedAttendee {
		t.Errorf("%s: delivered REPLY is missing ATTENDEE %s", label, attendee)
	}
}

func strictScheduleReplyRunProbe(ctx context.Context, t *harness.T, calendar, plain, organizer, attendee string, probe strictScheduleReplyProbe, track func(string)) error {
	label := probe.name
	agent := probe.agent
	if agent == "" {
		agent = "SERVER"
	}
	organizerAgent := agent
	if probe.defaultAgent {
		organizerAgent = ""
	}
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, organizerAgent)
	attendeeLine := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", attendee, "SERVER"), "PARTSTAT", "ACCEPTED")
	uid := fmt.Sprintf("strict-schedule-reply-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
	source := fixtures.JoinPath(calendar, probe.name+".ics")
	destination := ""
	if probe.method != "DELETE" {
		destination = fixtures.JoinPath(plain, probe.name+".ics")
		t.Fixtures.Track(destination)
	}

	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if inbox == "" {
		return fmt.Errorf("organizer scheduling inbox is required: %w", fixtures.ErrUnsupported)
	}
	endpoint := &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: track}
	before, err := endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	body := strictForceSendBody(uid, organizerLine, attendeeLine)
	if err := strictForceSendFirstUserPut(ctx, t, source, body, true); err != nil {
		return err
	}
	after, err := endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	var initialDelivery []byte
	if agent == "SERVER" {
		initialDelivery = strictForceSendCreateReplyPair(t, before, after, track)
	} else {
		strictForceSendDeliveryPair(t, label+" non-SERVER create", before, after, 0, track)
	}
	if initialDelivery != nil {
		strictForceSendExpectAbsent(t, label+" initial generated REPLY", initialDelivery, true)
	}
	baseline, err := strictForceSendFirstUserSource(ctx, t, source)
	if err != nil {
		return err
	}
	before = after
	if initialDelivery != nil && probe.wantDelivery != 0 {
		if err := strictForceSendWaitNextSecond(ctx); err != nil {
			return err
		}
	}

	headers := map[string]string{}
	if probe.header != "" {
		headers["Schedule-Reply"] = probe.header
	}
	if probe.method != "DELETE" {
		headers["Destination"] = t.Client.Root() + destination
		headers["Overwrite"] = "F"
	}
	resp, err := t.Fixtures.Request(ctx, probe.method, source, nil, headers)
	if err != nil {
		return err
	}
	if probe.method == "DELETE" {
		if !strictExpectStatus(t, label, resp, 200, 204) {
			return nil
		}
	} else if !strictExpectStatus(t, label, resp, 201, 204) {
		return nil
	}
	after, err = endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	delivered := strictForceSendDeliveryPairAdaptive(t, label+" organizer delivery", before, after, probe.wantDelivery, track)
	if probe.wantDelivery != 0 {
		strictScheduleReplyExpectDeclined(t, label, delivered, uid, organizer, attendee)
		strictForceSendExpectAbsent(t, label+" generated REPLY", delivered, true)
		if initialDelivery != nil {
			strictForceSendExpectNewDTSTAMP(t, label, initialDelivery, delivered)
		}
	}

	sourceResp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: source})
	if err != nil {
		return err
	}
	if probe.method == "COPY" {
		if sourceResp.Status != 200 {
			t.Errorf("%s: COPY source GET returned HTTP %d, want 200", label, sourceResp.Status)
		} else if !ical.EqualUnordered(sourceResp.Body, baseline) {
			t.Errorf("%s: COPY changed the source scheduling object", label)
		}
	} else if sourceResp.Status != 404 {
		t.Errorf("%s: source GET returned HTTP %d after removal, want 404", label, sourceResp.Status)
	}
	if probe.method != "DELETE" {
		destinationResp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: destination})
		if err != nil {
			return err
		}
		if destinationResp.Status != 200 {
			t.Errorf("%s: destination GET returned HTTP %d, want 200", label, destinationResp.Status)
		} else if !ical.EqualUnordered(destinationResp.Body, baseline) {
			t.Errorf("%s: destination differs semantically from the source", label)
		}
	}
	return nil
}

func registerStrictScheduleReply(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-schedule-reply",
		Cases: []harness.Case{
			{
				ID: "19d.16-schedule-reply-attendee-removal", Group: "strict-schedule-reply", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.16")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "schedule-reply")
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
								t.Errorf("schedule-reply organizer cleanup %s: %v", href, err)
							} else if resp.Status != 204 && resp.Status != 404 {
								t.Errorf("schedule-reply organizer cleanup %s returned HTTP %d", href, resp.Status)
							}
						}
					}()

					plain := davGenericCol(t, "schedule-reply-plain")
					plainAvailable := true
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						if !errors.Is(err, fixtures.ErrUnsupported) {
							return err
						}
						plainAvailable = false
						t.Notef("COPY/MOVE plain-collection variants skipped: %v", err)
					}
					for _, probe := range strictScheduleReplyProbes() {
						if probe.needsPlain && !plainAvailable {
							continue
						}
						if err := strictScheduleReplyRunProbe(ctx, t, calendar, plain, organizer, attendee, probe, track); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
