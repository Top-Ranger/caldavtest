package groups

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictScheduleTagState struct {
	Body   []byte
	Tag    string
	RawTag string
}

type strictScheduleTagFixture struct {
	CalendarPath     string
	OrganizerPath    string
	AttendeePath     string
	Organizer        string
	Attendee         string
	OtherAttendee    string
	UID              string
	OrganizerInitial strictScheduleTagState
	AttendeeInitial  strictScheduleTagState
}

func strictScheduleTagProperty(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (string, string, error) {
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path,
		Body:    dav.PropfindBody(false, `<C:schedule-tag xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", "", err
	}
	if !strictExpectStatus(t, label+" schedule-tag PROPFIND", resp, 207) {
		return "", "", fmt.Errorf("%s: schedule-tag PROPFIND returned HTTP %d", label, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed schedule-tag PROPFIND XML: %v", label, err)
		return "", "", fmt.Errorf("%s: malformed schedule-tag response", label)
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s: schedule-tag multistatus missing %s", label, path)
		return "", "", fmt.Errorf("%s: schedule-tag response missing", label)
	}
	property := strictXMLProperty(response, caldavNamespace, "schedule-tag", 200)
	if property == nil {
		t.Errorf("%s: successful CALDAV:schedule-tag property missing", label)
		return "", "", fmt.Errorf("%s: schedule-tag property missing", label)
	}
	raw := strictXMLText(property)
	tag := strictScheduleTagValue(t, label+" schedule-tag property", raw)
	if tag == "" {
		return "", "", fmt.Errorf("%s: invalid schedule-tag property", label)
	}
	return tag, raw, nil
}

func strictScheduleTagRead(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (strictScheduleTagState, error) {
	state := strictScheduleTagState{}
	resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return state, err
	}
	if !strictExpectStatus(t, label+" GET", resp, 200) {
		return state, fmt.Errorf("%s: GET returned HTTP %d", label, resp.Status)
	}
	state.Body = resp.Body
	tag, raw, err := strictScheduleTagProperty(ctx, t, cl, path, label)
	if err != nil {
		return state, err
	}
	state.Tag = tag
	state.RawTag = raw
	strictScheduleTagHeader(t, label+" GET", resp, tag)
	return state, nil
}

func strictScheduleTagSleep(ctx context.Context) error {
	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func strictScheduleTagWaitState(ctx context.Context, t *harness.T, cl *client.Client, path, label string, ready func(strictScheduleTagState) bool) (strictScheduleTagState, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, err := strictScheduleTagRead(ctx, t, cl, path, label)
		if err != nil {
			return state, err
		}
		if ready(state) || time.Now().After(deadline) {
			return state, nil
		}
		if err := strictScheduleTagSleep(ctx); err != nil {
			return state, err
		}
	}
}

func strictScheduleTagPartstat(body []byte, address string) (string, bool) {
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if strings.EqualFold(property.Value, address) {
			partstat := property.Parameters["PARTSTAT"]
			if partstat == "" {
				partstat = "NEEDS-ACTION"
			}
			return partstat, true
		}
	}
	return "", false
}

func strictScheduleTagSummary(body []byte) (string, bool) {
	for _, property := range strictICalProperties(body, "SUMMARY") {
		if strings.EqualFold(property.Component, "VEVENT") {
			return property.Value, true
		}
	}
	return "", false
}

func strictScheduleTagHasUID(body []byte, uid string) bool {
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") && property.Value == uid {
			return true
		}
	}
	return false
}

func strictScheduleTagBody(uid, organizer, attendee, other string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER") + "\r\n" +
		strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", attendee, "SERVER"), "PARTSTAT", "NEEDS-ACTION") + "\r\n" +
		strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", other, "CLIENT"), "PARTSTAT", "NEEDS-ACTION") + "\r\n" +
		"SUMMARY:Schedule tag baseline\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictScheduleTagAwaitAttendee(ctx context.Context, t *harness.T, before map[string][]byte, uid string) (string, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		after, err := strictDefaultCalendarObjectState(ctx, t)
		if err != nil {
			return "", err
		}
		var matches []string
		for href, body := range after {
			if _, exists := before[href]; !exists && strictScheduleTagHasUID(body, uid) {
				matches = append(matches, href)
			}
		}
		if len(matches) != 0 {
			sort.Strings(matches)
			for _, href := range matches {
				t.Fixtures.Track(href)
			}
			if len(matches) != 1 {
				t.Errorf("attendee delivery created %d objects with UID %s: %q, want exactly one", len(matches), uid, matches)
				return "", fmt.Errorf("unexpected attendee delivery count")
			}
			return matches[0], nil
		}
		if time.Now().After(deadline) {
			t.Errorf("attendee delivery for UID %s was not created", uid)
			return "", fmt.Errorf("attendee delivery missing")
		}
		if err := strictScheduleTagSleep(ctx); err != nil {
			return "", err
		}
	}
}

func strictScheduleTagCleanupCalendar(ctx context.Context, t *harness.T, path string) {
	strictCleanupSecondUserSchedulingCalendar(ctx, t, path)
	resp, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}})
	if err != nil {
		t.Errorf("second-user schedule-tag calendar cleanup verification %s: %v", path, err)
	} else if resp.Status != 404 {
		t.Errorf("second-user schedule-tag calendar cleanup %s returned HTTP %d on verification, want 404", path, resp.Status)
	}
}

func strictScheduleTagCreateFixture(ctx context.Context, t *harness.T, suffix string) (*strictScheduleTagFixture, error) {
	calendar, organizer, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			strictScheduleTagCleanupCalendar(ctx, t, calendar)
		}
	}()
	if len(t.Feats.CalendarUserAddresses) == 0 {
		return nil, fmt.Errorf("attendee address is required: %w", fixtures.ErrUnsupported)
	}
	attendee := t.Feats.CalendarUserAddresses[0]
	other := "mailto:other@example.test"
	uid := fmt.Sprintf("strict-schedule-tag-%s-%x@caldavtest.local", suffix, t.Fixtures.RNG().Uint64())
	before, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	organizerPath := fixtures.JoinPath(calendar, "organizer.ics")
	resp, err := strictPutSecondUserSchedulingObject(ctx, t, organizerPath, strictScheduleTagBody(uid, organizer, attendee, other))
	if err != nil {
		return nil, err
	}
	if !strictExpectStatus(t, suffix+" organizer create", resp, 201) {
		return nil, fmt.Errorf("%s: organizer create returned HTTP %d", suffix, resp.Status)
	}
	attendeePath, err := strictScheduleTagAwaitAttendee(ctx, t, before, uid)
	if err != nil {
		return nil, err
	}
	organizerInitial, err := strictScheduleTagRead(ctx, t, t.Client2, organizerPath, suffix+" initial organizer")
	if err != nil {
		return nil, err
	}
	attendeeInitial, err := strictScheduleTagRead(ctx, t, t.Client, attendeePath, suffix+" initial attendee")
	if err != nil {
		return nil, err
	}
	strictScheduleTagHeader(t, suffix+" organizer create", resp, organizerInitial.Tag)
	complete = true
	return &strictScheduleTagFixture{
		CalendarPath: calendar, OrganizerPath: organizerPath, AttendeePath: attendeePath,
		Organizer: organizer, Attendee: attendee, OtherAttendee: other, UID: uid,
		OrganizerInitial: organizerInitial, AttendeeInitial: attendeeInitial,
	}, nil
}

func strictScheduleTagExpectChange(t *harness.T, label, before, after string, wantChange bool) {
	if before == "" || after == "" {
		return
	}
	if wantChange && before == after {
		t.Errorf("%s: schedule-tag stayed %q, want a consequential change", label, after)
	}
	if !wantChange && before != after {
		t.Errorf("%s: schedule-tag changed from %q to %q after an inconsequential update", label, before, after)
	}
}

func strictScheduleTagExpectUnchanged(t *harness.T, label string, before, after strictScheduleTagState) {
	if before.Tag != after.Tag {
		t.Errorf("%s: schedule-tag changed from %q to %q after rejected request", label, before.Tag, after.Tag)
	}
	if !ical.EqualUnordered(before.Body, after.Body) {
		t.Errorf("%s: stored scheduling object changed after rejected request", label)
	}
}

func strictScheduleTagAttendee(body []byte, address string) (strictICalProperty, bool) {
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if strings.EqualFold(property.Value, address) {
			return property, true
		}
	}
	return strictICalProperty{}, false
}

func strictScheduleTagExpectAttendeePreserved(t *harness.T, label string, current, merged []byte, address string, allowScheduleStatusChange bool) {
	before, found := strictScheduleTagAttendee(current, address)
	if !found {
		t.Errorf("%s: current object is missing ATTENDEE %s", label, address)
		return
	}
	after, found := strictScheduleTagAttendee(merged, address)
	if !found {
		t.Errorf("%s: merged object is missing ATTENDEE %s", label, address)
		return
	}
	parameters := func(input map[string]string) map[string]string {
		output := map[string]string{}
		for name, value := range input {
			if allowScheduleStatusChange && name == "SCHEDULE-STATUS" {
				continue
			}
			output[name] = value
		}
		return output
	}
	if !strings.EqualFold(before.Component, after.Component) || !strings.EqualFold(before.Value, after.Value) || !reflect.DeepEqual(parameters(before.Parameters), parameters(after.Parameters)) {
		t.Errorf("%s: ATTENDEE %s changed from %+v to %+v instead of preserving the current server property", label, address, before, after)
	}
}

func strictScheduleTagPut(ctx context.Context, cl *client.Client, path string, body []byte, rawTag string) (*client.Response, error) {
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	if rawTag != "" {
		headers["If-Schedule-Tag-Match"] = rawTag
	}
	return cl.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: headers})
}

func strictScheduleTagRunOrganizer(ctx context.Context, t *harness.T) error {
	fixture, err := strictScheduleTagCreateFixture(ctx, t, "organizer-reply-merge")
	if err != nil {
		return err
	}
	defer strictScheduleTagCleanupCalendar(ctx, t, fixture.CalendarPath)
	reply, err := strictForceSendSetParameter(fixture.AttendeeInitial.Body, "ATTENDEE", fixture.Attendee, "PARTSTAT", "ACCEPTED")
	if err != nil {
		return err
	}
	resp, err := strictScheduleTagPut(ctx, t.Client, fixture.AttendeePath, reply, fixture.AttendeeInitial.RawTag)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, "attendee direct reply PUT", resp, 200, 204) {
		return nil
	}
	attendeeDirect, err := strictScheduleTagRead(ctx, t, t.Client, fixture.AttendeePath, "attendee direct reply")
	if err != nil {
		return err
	}
	strictScheduleTagHeader(t, "attendee direct reply PUT", resp, attendeeDirect.Tag)
	strictScheduleTagExpectChange(t, "attendee direct reply PUT", fixture.AttendeeInitial.Tag, attendeeDirect.Tag, true)
	organizerAfter, err := strictScheduleTagWaitState(ctx, t, t.Client2, fixture.OrganizerPath, "organizer automatic reply", func(state strictScheduleTagState) bool {
		partstat, found := strictScheduleTagPartstat(state.Body, fixture.Attendee)
		return found && partstat == "ACCEPTED"
	})
	if err != nil {
		return err
	}
	if partstat, found := strictScheduleTagPartstat(organizerAfter.Body, fixture.Attendee); !found || partstat != "ACCEPTED" {
		t.Errorf("organizer automatic reply did not store ATTENDEE PARTSTAT=ACCEPTED")
		return nil
	}
	strictScheduleTagExpectChange(t, "organizer automatic reply", fixture.OrganizerInitial.Tag, organizerAfter.Tag, false)
	merge, err := strictAllowedChangeEditProperty(fixture.OrganizerInitial.Body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Organizer client merge")
	if err != nil {
		return err
	}
	resp, err = strictScheduleTagPut(ctx, t.Client2, fixture.OrganizerPath, merge, fixture.OrganizerInitial.RawTag)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, "organizer matching-tag merge PUT", resp, 200, 204) {
		return nil
	}
	merged, err := strictScheduleTagRead(ctx, t, t.Client2, fixture.OrganizerPath, "organizer matching-tag merge")
	if err != nil {
		return err
	}
	strictScheduleTagHeader(t, "organizer matching-tag merge PUT", resp, merged.Tag)
	strictScheduleTagExpectChange(t, "organizer direct merge PUT", organizerAfter.Tag, merged.Tag, true)
	strictAllowedChangeExpectProperty(t, "organizer matching-tag merge", merged.Body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", []string{"Organizer client merge"})
	strictAllowedChangeExpectParameter(t, "organizer matching-tag merge", merged.Body, "ATTENDEE", fixture.Attendee, "PARTSTAT", "ACCEPTED", true)
	strictAllowedChangeExpectParameter(t, "organizer matching-tag merge", merged.Body, "ATTENDEE", fixture.OtherAttendee, "PARTSTAT", "NEEDS-ACTION", true)
	strictScheduleTagExpectAttendeePreserved(t, "organizer matching-tag merge", organizerAfter.Body, merged.Body, fixture.Attendee, true)
	strictScheduleTagExpectAttendeePreserved(t, "organizer matching-tag merge", organizerAfter.Body, merged.Body, fixture.OtherAttendee, false)
	stale, err := strictAllowedChangeEditProperty(merged.Body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Stale organizer overwrite")
	if err != nil {
		return err
	}
	resp, err = strictScheduleTagPut(ctx, t.Client2, fixture.OrganizerPath, stale, fixture.OrganizerInitial.RawTag)
	if err != nil {
		return err
	}
	strictExpectStatus(t, "organizer stale-tag PUT", resp, 412)
	afterStale, err := strictScheduleTagRead(ctx, t, t.Client2, fixture.OrganizerPath, "organizer after stale-tag PUT")
	if err != nil {
		return err
	}
	strictScheduleTagExpectUnchanged(t, "organizer stale-tag PUT", merged, afterStale)
	return nil
}

func strictScheduleTagRunAttendeeConsequential(ctx context.Context, t *harness.T) error {
	fixture, err := strictScheduleTagCreateFixture(ctx, t, "attendee-consequential")
	if err != nil {
		return err
	}
	defer strictScheduleTagCleanupCalendar(ctx, t, fixture.CalendarPath)
	updated, err := strictAllowedChangeEditProperty(fixture.OrganizerInitial.Body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Consequential organizer update")
	if err != nil {
		return err
	}
	resp, err := strictScheduleTagPut(ctx, t.Client2, fixture.OrganizerPath, updated, "")
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, "consequential organizer PUT", resp, 200, 204) {
		return nil
	}
	organizerDirect, err := strictScheduleTagRead(ctx, t, t.Client2, fixture.OrganizerPath, "consequential organizer direct")
	if err != nil {
		return err
	}
	strictScheduleTagHeader(t, "consequential organizer PUT", resp, organizerDirect.Tag)
	strictScheduleTagExpectChange(t, "consequential organizer direct PUT", fixture.OrganizerInitial.Tag, organizerDirect.Tag, true)
	attendeeAfter, err := strictScheduleTagWaitState(ctx, t, t.Client, fixture.AttendeePath, "attendee consequential automatic update", func(state strictScheduleTagState) bool {
		summary, found := strictScheduleTagSummary(state.Body)
		return found && summary == "Consequential organizer update"
	})
	if err != nil {
		return err
	}
	if summary, found := strictScheduleTagSummary(attendeeAfter.Body); !found || summary != "Consequential organizer update" {
		t.Errorf("attendee consequential automatic update did not store the new SUMMARY")
		return nil
	}
	strictScheduleTagExpectChange(t, "attendee consequential automatic update", fixture.AttendeeInitial.Tag, attendeeAfter.Tag, true)
	resp, err = t.Client.Do(ctx, client.Request{
		Method: "DELETE", Path: fixture.AttendeePath,
		Headers: map[string]string{"If-Schedule-Tag-Match": fixture.AttendeeInitial.RawTag, "Schedule-Reply": "F"},
	})
	if err != nil {
		return err
	}
	strictExpectStatus(t, "attendee stale-tag DELETE", resp, 412)
	afterStale, err := strictScheduleTagRead(ctx, t, t.Client, fixture.AttendeePath, "attendee after stale-tag DELETE")
	if err != nil {
		return err
	}
	strictScheduleTagExpectUnchanged(t, "attendee stale-tag DELETE", attendeeAfter, afterStale)
	return nil
}

func strictScheduleTagRunAttendeePartstat(ctx context.Context, t *harness.T) error {
	fixture, err := strictScheduleTagCreateFixture(ctx, t, "attendee-partstat-merge")
	if err != nil {
		return err
	}
	defer strictScheduleTagCleanupCalendar(ctx, t, fixture.CalendarPath)
	updated, err := strictForceSendSetParameter(fixture.OrganizerInitial.Body, "ATTENDEE", fixture.OtherAttendee, "PARTSTAT", "DECLINED")
	if err != nil {
		return err
	}
	resp, err := strictScheduleTagPut(ctx, t.Client2, fixture.OrganizerPath, updated, "")
	if err != nil {
		return err
	}
	if resp.Status == 403 {
		allowed, xmlErr := strictHasXMLElement(resp.Body, caldavNamespace, "allowed-organizer-scheduling-object-change")
		if xmlErr != nil {
			return xmlErr
		}
		if allowed {
			t.Notef("attendee partstat-only variant skipped because the server rejected the organizer's CLIENT-attendee PARTSTAT change")
			return nil
		}
	}
	if !strictExpectStatus(t, "partstat-only organizer PUT", resp, 200, 204) {
		return nil
	}
	organizerDirect, err := strictScheduleTagRead(ctx, t, t.Client2, fixture.OrganizerPath, "partstat-only organizer direct")
	if err != nil {
		return err
	}
	strictScheduleTagHeader(t, "partstat-only organizer PUT", resp, organizerDirect.Tag)
	strictScheduleTagExpectChange(t, "partstat-only organizer direct PUT", fixture.OrganizerInitial.Tag, organizerDirect.Tag, true)
	attendeeAfter, err := strictScheduleTagWaitState(ctx, t, t.Client, fixture.AttendeePath, "attendee partstat-only automatic update", func(state strictScheduleTagState) bool {
		partstat, found := strictScheduleTagPartstat(state.Body, fixture.OtherAttendee)
		return found && partstat == "DECLINED"
	})
	if err != nil {
		return err
	}
	if partstat, found := strictScheduleTagPartstat(attendeeAfter.Body, fixture.OtherAttendee); !found || partstat != "DECLINED" {
		t.Errorf("attendee partstat-only automatic update did not store the other ATTENDEE PARTSTAT=DECLINED")
		return nil
	}
	strictScheduleTagExpectChange(t, "attendee partstat-only automatic update", fixture.AttendeeInitial.Tag, attendeeAfter.Tag, false)
	merge, err := strictForceSendSetParameter(fixture.AttendeeInitial.Body, "ATTENDEE", fixture.Attendee, "PARTSTAT", "ACCEPTED")
	if err != nil {
		return err
	}
	resp, err = strictScheduleTagPut(ctx, t.Client, fixture.AttendeePath, merge, fixture.AttendeeInitial.RawTag)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, "attendee matching-tag merge PUT", resp, 200, 204) {
		return nil
	}
	merged, err := strictScheduleTagRead(ctx, t, t.Client, fixture.AttendeePath, "attendee matching-tag merge")
	if err != nil {
		return err
	}
	strictScheduleTagHeader(t, "attendee matching-tag merge PUT", resp, merged.Tag)
	strictScheduleTagExpectChange(t, "attendee direct merge PUT", attendeeAfter.Tag, merged.Tag, true)
	strictAllowedChangeExpectParameter(t, "attendee matching-tag merge", merged.Body, "ATTENDEE", fixture.Attendee, "PARTSTAT", "ACCEPTED", true)
	strictAllowedChangeExpectParameter(t, "attendee matching-tag merge", merged.Body, "ATTENDEE", fixture.OtherAttendee, "PARTSTAT", "DECLINED", true)
	strictScheduleTagExpectAttendeePreserved(t, "attendee matching-tag merge", attendeeAfter.Body, merged.Body, fixture.OtherAttendee, false)
	resp, err = t.Client.Do(ctx, client.Request{
		Method: "DELETE", Path: fixture.AttendeePath,
		Headers: map[string]string{"If-Schedule-Tag-Match": fixture.AttendeeInitial.RawTag, "Schedule-Reply": "F"},
	})
	if err != nil {
		return err
	}
	strictExpectStatus(t, "attendee direct-update stale-tag DELETE", resp, 412)
	afterStale, err := strictScheduleTagRead(ctx, t, t.Client, fixture.AttendeePath, "attendee direct update after stale-tag DELETE")
	if err != nil {
		return err
	}
	strictScheduleTagExpectUnchanged(t, "attendee direct-update stale-tag DELETE", merged, afterStale)
	return nil
}

func registerStrictScheduleTag(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-schedule-tag",
		Cases: []harness.Case{
			{
				ID: "19d.16b-schedule-tag-merge-automatic-update", Group: "strict-schedule-tag", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.16b")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					if err := strictScheduleTagRunOrganizer(ctx, t); err != nil {
						return err
					}
					if err := strictScheduleTagRunAttendeeConsequential(ctx, t); err != nil {
						return err
					}
					return strictScheduleTagRunAttendeePartstat(ctx, t)
				},
			},
		},
	})
}
