package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictForceSendChanges struct {
	added   []string
	changed []string
	removed []string
}

func strictForceSendBody(uid, organizer, attendee string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		organizer + "\r\n" + attendee + "\r\nSUMMARY:Force send\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictForceSendWaitNextSecond(ctx context.Context) error {
	now := time.Now()
	timer := time.NewTimer(now.Truncate(time.Second).Add(time.Second).Sub(now))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func strictForceSendExpectNewDTSTAMP(t *harness.T, label string, before, after []byte) {
	beforeProperties := strictICalProperties(before, "DTSTAMP")
	afterProperties := strictICalProperties(after, "DTSTAMP")
	if len(beforeProperties) == 0 || len(afterProperties) == 0 {
		t.Errorf("%s: generated message DTSTAMP missing before=%d after=%d", label, len(beforeProperties), len(afterProperties))
		return
	}
	if beforeProperties[0].Value == afterProperties[0].Value {
		t.Errorf("%s: generated message DTSTAMP stayed %q across separate generation seconds", label, afterProperties[0].Value)
	}
}

func strictForceSendParameter(line, name, value string) string {
	colon := strings.Index(line, ":")
	if colon < 0 {
		return line
	}
	return line[:colon] + ";" + name + "=" + value + line[colon:]
}

func strictForceSendSetParameter(body []byte, propertyName, address, name, value string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	found := false
	for i, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		baseName := nameAndParameters[0]
		if dot := strings.LastIndex(baseName, "."); dot >= 0 {
			baseName = baseName[dot+1:]
		}
		propertyValue := strings.Join(parts[1:], ":")
		if !strings.EqualFold(strings.TrimSpace(baseName), propertyName) || !strings.EqualFold(strings.TrimSpace(propertyValue), address) {
			continue
		}
		found = true
		parameters := nameAndParameters[1:]
		replaced := false
		for j, parameter := range parameters {
			parameterName, _, ok := strings.Cut(parameter, "=")
			if ok && strings.EqualFold(strings.TrimSpace(parameterName), name) {
				parameters[j] = name + "=" + value
				replaced = true
			}
		}
		if !replaced {
			parameters = append(parameters, name+"="+value)
		}
		lines[i] = strings.Join(append([]string{nameAndParameters[0]}, parameters...), ";") + ":" + propertyValue
	}
	if !found {
		return nil, fmt.Errorf("stored source is missing %s %s", propertyName, address)
	}
	return ical.Serialize(lines), nil
}

func strictForceSendDiff(t *harness.T, before, after map[string][]byte, track ...func(string)) strictForceSendChanges {
	trackAdd := t.Fixtures.Track
	if len(track) != 0 {
		trackAdd = track[0]
	}
	var changes strictForceSendChanges
	for href, afterBody := range after {
		beforeBody, exists := before[href]
		if !exists {
			trackAdd(href)
			changes.added = append(changes.added, href)
			continue
		}
		if !ical.EqualUnordered(beforeBody, afterBody) {
			changes.changed = append(changes.changed, href)
		}
	}
	for href := range before {
		if _, exists := after[href]; !exists {
			changes.removed = append(changes.removed, href)
		}
	}
	sort.Strings(changes.added)
	sort.Strings(changes.changed)
	sort.Strings(changes.removed)
	return changes
}

func strictForceSendDelivery(t *harness.T, label string, before, after map[string][]byte, want int, track ...func(string)) []byte {
	changes := strictForceSendDiff(t, before, after, track...)
	got := len(changes.added) + len(changes.changed)
	if len(changes.removed) != 0 {
		t.Errorf("%s: calendar objects removed during delivery check: %q", label, changes.removed)
	}
	if got != want {
		t.Errorf("%s: observed %d added/changed calendar objects (%d added, %d changed), want %d", label, got, len(changes.added), len(changes.changed), want)
		return nil
	}
	if want == 0 {
		return nil
	}
	var href string
	if len(changes.added) != 0 {
		href = changes.added[0]
	} else {
		href = changes.changed[0]
	}
	return after[href]
}

func strictForceSendCreateReply(t *harness.T, before, after map[string][]byte, track ...func(string)) []byte {
	changes := strictForceSendDiff(t, before, after, track...)
	got := len(changes.added) + len(changes.changed)
	if len(changes.removed) != 0 {
		t.Errorf("attendee create: organizer objects removed during delivery check: %q", changes.removed)
	}
	if got > 1 {
		t.Errorf("attendee create: observed %d added/changed organizer objects, want zero or one", got)
		return nil
	}
	if got == 0 {
		return nil
	}
	if len(changes.added) != 0 {
		return after[changes.added[0]]
	}
	return after[changes.changed[0]]
}

func strictForceSendDeliveryPair(t *harness.T, label string, before, after strictAgentSnapshot, want int, track ...func(string)) []byte {
	strictForceSendDelivery(t, label+" calendar", before.calendar, after.calendar, want, track...)
	return strictForceSendDelivery(t, label+" message", before.inbox, after.inbox, want, track...)
}

func strictForceSendDeliveryPairAdaptive(t *harness.T, label string, before, after strictAgentSnapshot, want int, track ...func(string)) []byte {
	changes := strictForceSendDiff(t, before.calendar, after.calendar, track...)
	got := len(changes.added) + len(changes.changed)
	if len(changes.removed) != 0 {
		t.Errorf("%s: calendar objects removed during delivery check: %q", label+" calendar", changes.removed)
	}
	if got > want {
		t.Errorf("%s: observed %d added/changed calendar objects (%d added, %d changed), want at most %d", label+" calendar", got, len(changes.added), len(changes.changed), want)
	}
	return strictForceSendDelivery(t, label+" message", before.inbox, after.inbox, want, track...)
}

func strictForceSendCreateReplyPair(t *harness.T, before, after strictAgentSnapshot, track ...func(string)) []byte {
	strictForceSendCreateReply(t, before.calendar, after.calendar, track...)
	return strictForceSendCreateReply(t, before.inbox, after.inbox, track...)
}

func strictForceSendPut(ctx context.Context, t *harness.T, path string, body []byte, create bool) error {
	resp, err := strictPutSecondUserSchedulingObject(ctx, t, path, body)
	if err != nil {
		return err
	}
	if create && resp.Status != 201 {
		return fmt.Errorf("scheduling PUT create returned HTTP %d, want 201", resp.Status)
	}
	if !create && resp.Status != 200 && resp.Status != 204 {
		return fmt.Errorf("scheduling PUT overwrite returned HTTP %d, want 200 or 204", resp.Status)
	}
	return nil
}

func strictForceSendSource(ctx context.Context, t *harness.T, path string) ([]byte, error) {
	resp, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return nil, err
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("organizer source GET returned HTTP %d", resp.Status)
	}
	return resp.Body, nil
}

func strictForceSendExpectAbsent(t *harness.T, label string, body []byte, includeStatus bool) {
	for _, name := range []string{"ORGANIZER", "ATTENDEE"} {
		for _, property := range strictICalProperties(body, name) {
			if _, exists := property.Parameters["SCHEDULE-FORCE-SEND"]; exists {
				t.Errorf("%s: %s retains SCHEDULE-FORCE-SEND", label, name)
			}
			if includeStatus {
				if _, exists := property.Parameters["SCHEDULE-STATUS"]; exists {
					t.Errorf("%s: generated %s contains SCHEDULE-STATUS", label, name)
				}
			}
		}
	}
}

func strictForceSendExpectUnknownStatus(t *harness.T, body []byte, name, address string) {
	matched := false
	for _, property := range strictICalProperties(body, name) {
		if !strings.EqualFold(property.Value, address) {
			continue
		}
		matched = true
		status := property.Parameters["SCHEDULE-STATUS"]
		found := false
		for _, code := range strictICalSplitUnquoted(status, ',') {
			if strings.Trim(strings.TrimSpace(code), `"`) == "2.3" {
				found = true
			}
		}
		if !found {
			t.Errorf("unknown force-send %s SCHEDULE-STATUS = %q, want 2.3", name, status)
		}
	}
	if !matched {
		t.Errorf("stored scheduling source is missing %s %s", name, address)
	}
}

func strictForceSendUser2DepthOne(ctx context.Context, t *harness.T, path string) (*strictXMLNode, error) {
	requestPath := strictDefaultCalendarRequestPath(path)
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPFIND", Path: requestPath,
		Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("second-user PROPFIND %s returned HTTP %d", requestPath, resp.Status)
	}
	return strictParseXML(resp.Body)
}

func strictForceSendUser2Hrefs(ctx context.Context, t *harness.T) (map[string]string, error) {
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return nil, err
	}
	if home == "" {
		return nil, fmt.Errorf("second user has no calendar home: %w", fixtures.ErrUnsupported)
	}
	root, err := strictForceSendUser2DepthOne(ctx, t, home)
	if err != nil {
		return nil, err
	}
	homeCanonical := strictDefaultCalendarHref(home)
	collections := map[string]string{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		canonical := strictDefaultCalendarHref(href)
		if canonical == "" || canonical == homeCanonical {
			continue
		}
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if strictStateCollection(resourcetype) {
			collections[canonical] = strictDefaultCalendarRequestPath(href)
		}
	}
	members := map[string]string{}
	for canonical, collection := range collections {
		root, err := strictForceSendUser2DepthOne(ctx, t, collection)
		if err != nil {
			return nil, err
		}
		for _, response := range strictXMLChildren(root, davNamespace, "response") {
			href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
			member := strictDefaultCalendarHref(href)
			if member == "" || member == canonical {
				continue
			}
			resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
			if resourcetype != nil && strictXMLFirst(resourcetype, davNamespace, "collection") != nil {
				continue
			}
			members[member] = strictDefaultCalendarRequestPath(href)
		}
	}
	return members, nil
}

func strictForceSendUser2State(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	members, err := strictForceSendUser2Hrefs(ctx, t)
	if err != nil {
		return nil, err
	}
	state := map[string][]byte{}
	for member, requestPath := range members {
		resp, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: requestPath})
		if err != nil {
			return nil, err
		}
		if resp.Status != 200 {
			return nil, fmt.Errorf("second-user GET %s returned HTTP %d", requestPath, resp.Status)
		}
		state[member] = resp.Body
	}
	return state, nil
}

func strictForceSendFirstUserPut(ctx context.Context, t *harness.T, path string, body []byte, create bool) error {
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "PUT", Path: path, Body: body,
		Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
	})
	if err != nil {
		return err
	}
	if create && resp.Status != 201 {
		return fmt.Errorf("attendee scheduling PUT create returned HTTP %d, want 201", resp.Status)
	}
	if !create && resp.Status != 200 && resp.Status != 204 {
		return fmt.Errorf("attendee scheduling PUT overwrite returned HTTP %d, want 200 or 204", resp.Status)
	}
	return nil
}

func strictForceSendFirstUserSource(ctx context.Context, t *harness.T, path string) ([]byte, error) {
	resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return nil, err
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("attendee source GET returned HTTP %d", resp.Status)
	}
	return resp.Body, nil
}

func strictForceSendRunReply(ctx context.Context, t *harness.T, fixture *strictRecurrenceFixture) error {
	calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "force-send-reply")
	if err != nil {
		return err
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" {
		return fmt.Errorf("second user has no calendar-user address: %w", fixtures.ErrUnsupported)
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	endpoint := &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true}
	var added []string
	track := func(href string) { added = append(added, href) }
	defer func() {
		errs := harness.RunCleanup(ctx, "second-user reply cleanup", 20*time.Second, func(cleanupCtx context.Context) []error {
			var errs []error
			for _, href := range added {
				resp, err := t.Client2.Do(cleanupCtx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
				if err != nil {
					errs = append(errs, fmt.Errorf("second-user reply cleanup %s: %w", href, err))
				} else if resp.Status != 204 && resp.Status != 404 {
					errs = append(errs, fmt.Errorf("second-user reply cleanup %s returned HTTP %d", href, resp.Status))
				}
			}
			return errs
		})
		for _, err := range errs {
			t.Errorf("%v", err)
		}
	}()

	organizerServer := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	attendee := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, "SERVER"), "PARTSTAT", "ACCEPTED")
	uid := fmt.Sprintf("strict-force-send-reply-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, "reply.ics")
	before, err := endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	if err := strictForceSendFirstUserPut(ctx, t, path, strictForceSendBody(uid, organizerServer, attendee), true); err != nil {
		return err
	}
	after, err := endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	initialDelivery := strictForceSendCreateReplyPair(t, before, after, track)
	if initialDelivery != nil {
		strictForceSendExpectAbsent(t, "initial REPLY generated message", initialDelivery, true)
	}
	before = after

	baseline, err := strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	if err := strictForceSendFirstUserPut(ctx, t, path, baseline, false); err != nil {
		return err
	}
	after, err = endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	strictForceSendDeliveryPair(t, "identical attendee overwrite control", before, after, 0, track)
	before = after

	baseline, err = strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	if initialDelivery != nil {
		if err := strictForceSendWaitNextSecond(ctx); err != nil {
			return err
		}
	}
	forced, err := strictForceSendSetParameter(baseline, "ORGANIZER", organizer, "SCHEDULE-FORCE-SEND", "REPLY")
	if err != nil {
		return err
	}
	if err := strictForceSendFirstUserPut(ctx, t, path, forced, false); err != nil {
		return err
	}
	after, err = endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	delivered := strictForceSendDeliveryPairAdaptive(t, "forced REPLY", before, after, 1, track)
	if initialDelivery != nil {
		strictForceSendExpectNewDTSTAMP(t, "forced REPLY", initialDelivery, delivered)
	}
	strictForceSendExpectAbsent(t, "forced REPLY generated message", delivered, true)
	source, err := strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	strictForceSendExpectAbsent(t, "forced REPLY attendee source", source, false)
	before = after

	unknown, err := strictForceSendSetParameter(source, "ORGANIZER", organizer, "SCHEDULE-FORCE-SEND", "X-UNKNOWN")
	if err != nil {
		return err
	}
	if err := strictForceSendFirstUserPut(ctx, t, path, unknown, false); err != nil {
		return err
	}
	after, err = endpoint.snapshot(ctx, t)
	if err != nil {
		return err
	}
	strictForceSendDeliveryPair(t, "unknown REPLY token", before, after, 0, track)
	source, err = strictForceSendFirstUserSource(ctx, t, path)
	if err != nil {
		return err
	}
	strictForceSendExpectAbsent(t, "unknown REPLY attendee source", source, false)
	strictForceSendExpectUnknownStatus(t, source, "ORGANIZER", organizer)
	return nil
}

func registerStrictForceSend(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-force-send",
		Cases: []harness.Case{
			{
				ID: "19d.15-force-send-status", Group: "strict-force-send", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.15")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					fixture, err := strictCreateRecurrenceFixture(ctx, t, "force-send")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.Calendar)
					recipient := &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL}

					uid := fmt.Sprintf("strict-force-send-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
					path := fixtures.JoinPath(fixture.Calendar, "force-send.ics")
					attendee := strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, "SERVER")
					baseline := strictForceSendBody(uid, fixture.OrganizerLine, attendee)
					before, err := recipient.snapshot(ctx, t)
					if err != nil {
						return err
					}
					if err := strictForceSendPut(ctx, t, path, baseline, true); err != nil {
						return err
					}
					after, err := recipient.snapshot(ctx, t)
					if err != nil {
						return err
					}
					delivered := strictForceSendDeliveryPair(t, "initial scheduling control", before, after, 1)
					strictForceSendExpectAbsent(t, "initial generated message", delivered, true)
					baseline, err = strictForceSendSource(ctx, t, path)
					if err != nil {
						return err
					}

					before = after
					if err := strictForceSendPut(ctx, t, path, baseline, false); err != nil {
						return err
					}
					after, err = recipient.snapshot(ctx, t)
					if err != nil {
						return err
					}
					strictForceSendDeliveryPair(t, "identical overwrite control", before, after, 0)

					previousDelivery := delivered
					if err := strictForceSendWaitNextSecond(ctx); err != nil {
						return err
					}
					forced, err := strictForceSendSetParameter(baseline, "ATTENDEE", fixture.Attendee, "SCHEDULE-FORCE-SEND", "REQUEST")
					if err != nil {
						return err
					}
					before = after
					if err := strictForceSendPut(ctx, t, path, forced, false); err != nil {
						return err
					}
					after, err = recipient.snapshot(ctx, t)
					if err != nil {
						return err
					}
					delivered = strictForceSendDeliveryPairAdaptive(t, "forced REQUEST", before, after, 1)
					strictForceSendExpectNewDTSTAMP(t, "forced REQUEST", previousDelivery, delivered)
					strictForceSendExpectAbsent(t, "forced generated message", delivered, true)
					source, err := strictForceSendSource(ctx, t, path)
					if err != nil {
						return err
					}
					strictForceSendExpectAbsent(t, "forced organizer source", source, false)

					unknownUID := fmt.Sprintf("strict-force-send-unknown-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
					unknownPath := fixtures.JoinPath(fixture.Calendar, "force-send-unknown.ics")
					unknownAttendee := strictForceSendParameter(attendee, "SCHEDULE-FORCE-SEND", "X-UNKNOWN")
					unknown := strictForceSendBody(unknownUID, fixture.OrganizerLine, unknownAttendee)
					before = after
					if err := strictForceSendPut(ctx, t, unknownPath, unknown, true); err != nil {
						return err
					}
					after, err = recipient.snapshot(ctx, t)
					if err != nil {
						return err
					}
					delivered = strictForceSendDeliveryPair(t, "unknown token initial delivery", before, after, 1)
					strictForceSendExpectAbsent(t, "unknown-token generated message", delivered, true)
					source, err = strictForceSendSource(ctx, t, unknownPath)
					if err != nil {
						return err
					}
					strictForceSendExpectAbsent(t, "unknown-token organizer source", source, false)
					strictForceSendExpectUnknownStatus(t, source, "ATTENDEE", fixture.Attendee)
					return strictForceSendRunReply(ctx, t, fixture)
				},
			},
		},
	})
}
