package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictRevisionEffect int

const (
	strictRevisionUnchanged strictRevisionEffect = iota
	strictRevisionAdded
	strictRevisionChanged
	strictRevisionRemoved
)

type strictRevisionKey struct {
	uid          string
	recurrenceID string
}

type strictRevisionComponent struct {
	key      strictRevisionKey
	sequence int
	dtstamp  time.Time
	summary  string
}

type strictRevisionExpectation struct {
	sequence int
	summary  string
}

type strictRevisionEndpoint struct {
	agent      *strictAgentEndpoint
	trackFirst func(string)
}

type strictRevisionResult struct {
	response     *client.Response
	message      []byte
	calendarHref string
	calendarBody []byte
	sourceBody   []byte
	started      time.Time
	ended        time.Time
}

func strictRevisionRequired(f *discovery.Features) bool {
	return strictDefaultCalendarRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictRevisionReadComponents(body []byte) (map[strictRevisionKey]strictRevisionComponent, error) {
	lines := ical.Unfold(string(body))
	components := map[strictRevisionKey]strictRevisionComponent{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VEVENT" {
			continue
		}
		values := func(wanted string) []string {
			var result []string
			depth := 0
			for i := frame.start + 1; i < frame.end; i++ {
				trimmed := strings.TrimSpace(lines[i])
				upper := strings.ToUpper(trimmed)
				if strings.HasPrefix(upper, "BEGIN:") {
					depth++
					continue
				}
				if strings.HasPrefix(upper, "END:") {
					depth--
					continue
				}
				if depth != 0 {
					continue
				}
				name, value, _ := strictAllowedChangeLineProperty(lines[i])
				if name == wanted {
					result = append(result, strings.TrimSpace(value))
				}
			}
			return result
		}
		uids := values("UID")
		stamps := values("DTSTAMP")
		summaries := values("SUMMARY")
		recurrenceIDs := values("RECURRENCE-ID")
		sequences := values("SEQUENCE")
		if len(uids) != 1 || uids[0] == "" || len(stamps) != 1 || len(summaries) != 1 || len(recurrenceIDs) > 1 || len(sequences) > 1 {
			return nil, fmt.Errorf("VEVENT UID/DTSTAMP/SUMMARY/RECURRENCE-ID/SEQUENCE counts = %d/%d/%d/%d/%d", len(uids), len(stamps), len(summaries), len(recurrenceIDs), len(sequences))
		}
		sequence := 0
		if len(sequences) == 1 {
			parsed, err := strconv.Atoi(sequences[0])
			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("invalid SEQUENCE %q", sequences[0])
			}
			sequence = parsed
		}
		stamp, err := time.Parse("20060102T150405Z", stamps[0])
		if err != nil {
			return nil, fmt.Errorf("invalid UTC DTSTAMP %q", stamps[0])
		}
		recurrenceID := ""
		if len(recurrenceIDs) == 1 {
			recurrenceID = recurrenceIDs[0]
		}
		key := strictRevisionKey{uid: uids[0], recurrenceID: recurrenceID}
		if _, exists := components[key]; exists {
			return nil, fmt.Errorf("duplicate VEVENT revision key %+v", key)
		}
		components[key] = strictRevisionComponent{key: key, sequence: sequence, dtstamp: stamp, summary: summaries[0]}
	}
	return components, nil
}

func strictRevisionCompare(incoming, stored strictRevisionComponent) (int, error) {
	if incoming.key != stored.key {
		return 0, fmt.Errorf("revision keys differ: incoming %+v stored %+v", incoming.key, stored.key)
	}
	if incoming.sequence > stored.sequence {
		return 1, nil
	}
	if incoming.sequence < stored.sequence {
		return -1, nil
	}
	if incoming.dtstamp.After(stored.dtstamp) {
		return 1, nil
	}
	if incoming.dtstamp.Before(stored.dtstamp) {
		return -1, nil
	}
	return 0, nil
}

func strictRevisionBody(uid, organizer, attendee, stamp, masterSummary, overrideSummary string, masterSequence, overrideSequence int, reorder bool) []byte {
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	attendeeLine := "ATTENDEE;SCHEDULE-AGENT=SERVER;PARTSTAT=NEEDS-ACTION:" + attendee
	master := []string{
		"UID:" + uid,
		"SEQUENCE:" + strconv.Itoa(masterSequence),
		"DTSTAMP:" + stamp,
		"DTSTART:20260202T090000Z",
		"DTEND:20260202T100000Z",
		"RRULE:FREQ=DAILY;COUNT=3",
		organizerLine,
		attendeeLine,
		"SUMMARY:" + masterSummary,
	}
	override := []string{
		"UID:" + uid,
		"SEQUENCE:" + strconv.Itoa(overrideSequence),
		"DTSTAMP:" + stamp,
		"RECURRENCE-ID:20260203T090000Z",
		"DTSTART:20260203T090000Z",
		"DTEND:20260203T100000Z",
		organizerLine,
		attendeeLine,
		"SUMMARY:" + overrideSummary,
	}
	if reorder {
		for _, properties := range [][]string{master, override} {
			for i, j := 0, len(properties)-1; i < j; i, j = i+1, j-1 {
				properties[i], properties[j] = properties[j], properties[i]
			}
		}
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VEVENT"}
	lines = append(lines, master...)
	lines = append(lines, "END:VEVENT", "BEGIN:VEVENT")
	lines = append(lines, override...)
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictRevisionEffectState(t *harness.T, label string, changes strictForceSendChanges, before, after map[string][]byte, effect strictRevisionEffect, href string) (string, []byte, bool) {
	expectedHref := href
	valid := true
	matched := false
	switch effect {
	case strictRevisionUnchanged:
		matched = len(changes.added) == 0 && len(changes.changed) == 0 && len(changes.removed) == 0
	case strictRevisionAdded:
		matched = len(changes.added) == 1 && len(changes.changed) == 0 && len(changes.removed) == 0
		if matched {
			href = changes.added[0]
		}
	case strictRevisionChanged:
		matched = len(changes.added) == 0 && len(changes.changed) == 1 && len(changes.removed) == 0 && (expectedHref == "" || len(changes.changed) == 1 && changes.changed[0] == expectedHref)
		if matched && href == "" {
			href = changes.changed[0]
		}
	case strictRevisionRemoved:
		matched = len(changes.added) == 0 && len(changes.changed) == 0 && len(changes.removed) == 1 && (expectedHref == "" || len(changes.removed) == 1 && changes.removed[0] == expectedHref)
		if matched && href == "" {
			href = changes.removed[0]
		}
	}
	if !matched {
		t.Errorf("%s: calendar changes = added %q changed %q removed %q, want effect %d for %s", label, changes.added, changes.changed, changes.removed, effect, expectedHref)
		valid = false
	}
	if effect == strictRevisionUnchanged && href != "" {
		beforeBody, beforeOK := before[href]
		afterBody, afterOK := after[href]
		if !beforeOK || !afterOK || !ical.EqualUnordered(beforeBody, afterBody) {
			t.Errorf("%s: expected unchanged object %s is missing or different", label, href)
			valid = false
		}
	}
	return href, after[href], valid
}

func strictRevisionOperate(ctx context.Context, t *harness.T, alice, bob *strictRevisionEndpoint, label string, aliceEffect, bobEffect strictRevisionEffect, aliceHref, bobHref string, wantMessage bool, operation func() (*client.Response, error)) (strictRevisionResult, error) {
	result := strictRevisionResult{}
	aliceBefore, err := alice.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	bobBefore, err := bob.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	result.started = time.Now().UTC().Add(-time.Second)
	resp, err := operation()
	if err != nil {
		return result, err
	}
	result.response = resp
	aliceAfter, err := alice.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	bobAfter, err := bob.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	result.ended = time.Now().UTC().Add(time.Second)
	aliceCalendar := alice.agent.diff(t, aliceBefore.calendar, aliceAfter.calendar)
	aliceInbox := alice.agent.diff(t, aliceBefore.inbox, aliceAfter.inbox)
	bobCalendar := bob.agent.diff(t, bobBefore.calendar, bobAfter.calendar)
	bobInbox := bob.agent.diff(t, bobBefore.inbox, bobAfter.inbox)
	if alice.trackFirst != nil {
		for _, href := range aliceCalendar.added {
			alice.trackFirst(href)
		}
	}
	valid := true
	for _, state := range []struct {
		label   string
		changes strictForceSendChanges
		added   int
	}{{"attendee inbox", aliceInbox, 0}, {"organizer inbox", bobInbox, 0}} {
		if len(state.changes.changed) != 0 || len(state.changes.removed) != 0 {
			t.Errorf("%s: %s preexisting messages changed or disappeared: changed=%q removed=%q", label, state.label, state.changes.changed, state.changes.removed)
			valid = false
		}
		if wantMessage && state.label == "attendee inbox" {
			state.added = 1
		}
		if len(state.changes.added) != state.added {
			t.Errorf("%s: %s new messages = %q, want %d", label, state.label, state.changes.added, state.added)
			valid = false
		}
	}
	if wantMessage && len(aliceInbox.added) == 1 {
		result.message = aliceAfter.inbox[aliceInbox.added[0]]
	}
	var calendarValid, sourceValid bool
	result.calendarHref, result.calendarBody, calendarValid = strictRevisionEffectState(t, label+" attendee calendar", aliceCalendar, aliceBefore.calendar, aliceAfter.calendar, aliceEffect, aliceHref)
	_, result.sourceBody, sourceValid = strictRevisionEffectState(t, label+" organizer calendar", bobCalendar, bobBefore.calendar, bobAfter.calendar, bobEffect, bobHref)
	if !valid || !calendarValid || !sourceValid {
		return result, fmt.Errorf("%s state transition is invalid (HTTP %d)", label, resp.Status)
	}
	return result, nil
}

func strictRevisionExpectMessage(t *harness.T, label string, result strictRevisionResult, uid, organizer, attendee, method string, expected map[strictRevisionKey]strictRevisionExpectation) (map[strictRevisionKey]strictRevisionComponent, bool) {
	valid := true
	methods := strictSchedulingMatrixTopLevelProperties(result.message, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(strings.TrimSpace(methods[0].Value), method) {
		t.Errorf("%s: METHOD values = %+v, want %s", label, methods, method)
		valid = false
	}
	components, err := strictRevisionReadComponents(result.message)
	if err != nil {
		t.Errorf("%s: invalid message components: %v", label, err)
		return nil, false
	}
	if len(components) != len(expected) {
		t.Errorf("%s: VEVENT count = %d, want %d", label, len(components), len(expected))
		valid = false
	}
	for key := range components {
		if key.uid != uid {
			t.Errorf("%s: unexpected revision UID %q, want %q", label, key.uid, uid)
			valid = false
		}
	}
	for key, want := range expected {
		component, exists := components[key]
		if !exists {
			t.Errorf("%s: missing revision component %+v", label, key)
			valid = false
			continue
		}
		if component.sequence != want.sequence || component.summary != want.summary {
			t.Errorf("%s: component %+v SEQUENCE/SUMMARY = %d/%q, want %d/%q", label, key, component.sequence, component.summary, want.sequence, want.summary)
			valid = false
		}
		if component.dtstamp.Before(result.started) || component.dtstamp.After(result.ended) {
			t.Errorf("%s: component %+v DTSTAMP = %s, want current time in %s..%s", label, key, component.dtstamp.Format("20060102T150405Z"), result.started.Format("20060102T150405Z"), result.ended.Format("20060102T150405Z"))
			valid = false
		}
		target := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: key.recurrenceID}
		for _, address := range []struct {
			name  string
			value string
		}{{"ORGANIZER", organizer}, {"ATTENDEE", attendee}} {
			values, err := strictAllowedChangePropertyValues(result.message, target, address.name)
			if err != nil || len(values) != 1 || !strings.EqualFold(values[0], address.value) {
				t.Errorf("%s: component %+v %s values = %q, want %s", label, key, address.name, values, address.value)
				valid = false
			}
		}
	}
	for _, property := range strictICalProperties(result.message, "ORGANIZER") {
		if _, exists := property.Parameters["SCHEDULE-AGENT"]; exists {
			t.Errorf("%s: generated ORGANIZER retains SCHEDULE-AGENT", label)
			valid = false
		}
	}
	for _, property := range strictICalProperties(result.message, "ATTENDEE") {
		for _, name := range []string{"SCHEDULE-AGENT", "SCHEDULE-STATUS"} {
			if _, exists := property.Parameters[name]; exists {
				t.Errorf("%s: generated ATTENDEE retains %s", label, name)
				valid = false
			}
		}
	}
	return components, valid
}

func strictRevisionExpectStored(t *harness.T, label string, body []byte, expected map[strictRevisionKey]strictRevisionExpectation) bool {
	valid := true
	if methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD"); len(methods) != 0 {
		t.Errorf("%s: stored object contains METHOD values %+v", label, methods)
		valid = false
	}
	components, err := strictRevisionReadComponents(body)
	if err != nil {
		t.Errorf("%s: invalid stored components: %v", label, err)
		return false
	}
	if len(components) != len(expected) {
		t.Errorf("%s: stored VEVENT count = %d, want %d", label, len(components), len(expected))
		valid = false
	}
	for key, want := range expected {
		component, exists := components[key]
		if !exists {
			t.Errorf("%s: missing stored revision component %+v", label, key)
			valid = false
			continue
		}
		if component.sequence != want.sequence || component.summary != want.summary {
			t.Errorf("%s: stored component %+v SEQUENCE/SUMMARY = %d/%q, want %d/%q", label, key, component.sequence, component.summary, want.sequence, want.summary)
			valid = false
		}
	}
	return valid
}

func strictRevisionRunPut(ctx context.Context, t *harness.T, alice, bob *strictRevisionEndpoint, label, path, uid, organizer, attendee string, body []byte, create bool, aliceEffect strictRevisionEffect, aliceHref, bobHref string, expected map[strictRevisionKey]strictRevisionExpectation) (strictRevisionResult, map[strictRevisionKey]strictRevisionComponent, error) {
	bobEffect := strictRevisionChanged
	if create {
		bobEffect = strictRevisionAdded
	}
	result, err := strictRevisionOperate(ctx, t, alice, bob, label, aliceEffect, bobEffect, aliceHref, bobHref, true, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, path, body)
	})
	if err != nil {
		return result, nil, err
	}
	if !strictSchedulingMatrixExpectResponse(t, label, result.response, create) {
		return result, nil, fmt.Errorf("%s returned HTTP %d", label, result.response.Status)
	}
	message, valid := strictRevisionExpectMessage(t, label+" message", result, uid, organizer, attendee, "REQUEST", expected)
	if !valid {
		return result, message, fmt.Errorf("%s generated message is invalid", label)
	}
	if !strictRevisionExpectStored(t, label+" organizer source", result.sourceBody, expected) {
		return result, message, fmt.Errorf("%s organizer source is invalid", label)
	}
	return result, message, nil
}

func strictRevisionRun(ctx context.Context, t *harness.T) error {
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" {
		return fmt.Errorf("second-user calendar address is required: %w", fixtures.ErrUnsupported)
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if home == "" {
		return fmt.Errorf("second-user calendar home is required: %w", fixtures.ErrUnsupported)
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if inbox == "" {
		return fmt.Errorf("second-user scheduling inbox is required: %w", fixtures.ErrUnsupported)
	}
	attendee := t.Feats.CalendarUserAddresses[0]
	calendar := fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path("strict-revision"))
	resp, err := t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendar, Body: dav.MkcalendarBody("strict-revision", "VEVENT")})
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 || resp.Status == 501 {
		return fmt.Errorf("second-user revision calendar returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("second-user revision MKCALENDAR returned HTTP %d", resp.Status)
	}
	var secondUserObjects []string
	trackSecond := func(href string) {
		secondUserObjects = append(secondUserObjects, href)
	}
	firstUserSeen := map[string]bool{}
	var firstUserObjects []string
	trackFirst := func(href string) {
		canonical := strictDefaultCalendarHref(href)
		if canonical != "" && !firstUserSeen[canonical] {
			firstUserSeen[canonical] = true
			firstUserObjects = append(firstUserObjects, canonical)
		}
	}
	cleanupFirst := func() {
		inbox := strings.TrimSuffix(strictDefaultCalendarHref(t.Feats.ScheduleInboxURL), "/")
		outbox := strings.TrimSuffix(strictDefaultCalendarHref(t.Feats.ScheduleOutboxURL), "/")
		for _, href := range firstUserObjects {
			if href == inbox || strings.HasPrefix(href, inbox+"/") || href == outbox || strings.HasPrefix(href, outbox+"/") {
				continue
			}
			cleanup, err := t.Client.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href), Headers: map[string]string{"Schedule-Reply": "F"}})
			if err != nil {
				t.Errorf("first-user revision object cleanup %s: %v", href, err)
			} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
				t.Errorf("first-user revision object cleanup %s returned HTTP %d", href, cleanup.Status)
			}
		}
	}
	defer func() {
		cleanupFirst()
		beforeInbox, inboxErr := strictAgentCollectionState(ctx, t.Client, t.Feats.ScheduleInboxURL)
		if inboxErr != nil {
			t.Errorf("revision cleanup inbox snapshot: %v", inboxErr)
		}
		beforeCalendar, calendarErr := strictDefaultCalendarObjectState(ctx, t)
		if calendarErr != nil {
			t.Errorf("revision cleanup calendar snapshot: %v", calendarErr)
		}
		cleanup, deleteErr := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(calendar)})
		if deleteErr != nil {
			t.Errorf("second-user revision calendar cleanup: %v", deleteErr)
		} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
			t.Errorf("second-user revision calendar cleanup returned HTTP %d", cleanup.Status)
		}
		for i := len(secondUserObjects) - 1; i >= 0; i-- {
			href := secondUserObjects[i]
			cleanup, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
			if err != nil {
				t.Errorf("second-user revision object cleanup %s: %v", href, err)
			} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
				t.Errorf("second-user revision object cleanup %s returned HTTP %d", href, cleanup.Status)
			}
		}
		afterInbox, afterInboxErr := strictAgentCollectionState(ctx, t.Client, t.Feats.ScheduleInboxURL)
		if afterInboxErr != nil {
			t.Errorf("revision final inbox check: %v", afterInboxErr)
		} else if inboxErr == nil {
			strictForceSendDiff(t, beforeInbox, afterInbox, func(href string) {
				trackFirst(href)
				t.Fixtures.Track(href)
			})
		}
		afterCalendar, afterCalendarErr := strictDefaultCalendarObjectState(ctx, t)
		if afterCalendarErr != nil {
			t.Errorf("revision final calendar check: %v", afterCalendarErr)
		} else if calendarErr == nil {
			strictForceSendDiff(t, beforeCalendar, afterCalendar, func(href string) {
				trackFirst(href)
				t.Fixtures.Track(href)
			})
		}
		cleanupFirst()
	}()
	components, present, err := strictSchedulingMatrixCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components["VEVENT"] {
		t.Notef("19e.18a revision variants skipped: VEVENT is not advertised")
		return nil
	}
	alice := &strictRevisionEndpoint{agent: &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL}, trackFirst: trackFirst}
	bob := &strictRevisionEndpoint{agent: &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond}}
	uid := fmt.Sprintf("strict-revision-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	masterKey := strictRevisionKey{uid: uid}
	overrideKey := strictRevisionKey{uid: uid, recurrenceID: "20260203T090000Z"}
	expectations := func(masterSequence, overrideSequence int, masterSummary, overrideSummary string) map[strictRevisionKey]strictRevisionExpectation {
		return map[strictRevisionKey]strictRevisionExpectation{
			masterKey:   {sequence: masterSequence, summary: masterSummary},
			overrideKey: {sequence: overrideSequence, summary: overrideSummary},
		}
	}
	sourcePath := fixtures.JoinPath(calendar, "revision.ics")
	baselineExpected := expectations(1, 2, "Revision master", "Revision baseline")
	baselineBody := strictRevisionBody(uid, organizer, attendee, "20260101T000000Z", "Revision master", "Revision baseline", 1, 2, false)
	baseline, _, err := strictRevisionRunPut(ctx, t, alice, bob, "19e.18a baseline", sourcePath, uid, organizer, attendee, baselineBody, true, strictRevisionAdded, "", "", baselineExpected)
	if err != nil {
		return err
	}
	if !strictRevisionExpectStored(t, "19e.18a baseline delivery", baseline.calendarBody, baselineExpected) {
		return fmt.Errorf("baseline delivery is invalid")
	}
	deliveredPath := baseline.calendarHref
	if deliveredPath == "" {
		return fmt.Errorf("baseline delivery href is empty")
	}
	higherExpected := expectations(2, 4, "Revision master", "Revision higher")
	higherBody := strictRevisionBody(uid, organizer, attendee, "20260102T000000Z", "Revision master", "Revision higher", 2, 4, true)
	higher, _, err := strictRevisionRunPut(ctx, t, alice, bob, "19e.18a higher SEQUENCE", sourcePath, uid, organizer, attendee, higherBody, false, strictRevisionChanged, deliveredPath, sourcePath, higherExpected)
	if err != nil {
		return err
	}
	if !strictRevisionExpectStored(t, "19e.18a higher delivery", higher.calendarBody, higherExpected) {
		return fmt.Errorf("higher-SEQUENCE delivery is invalid")
	}
	lowerExpected := expectations(1, 3, "Revision master lower", "Revision lower")
	lowerBody := strictRevisionBody(uid, organizer, attendee, "20990101T000000Z", "Revision master lower", "Revision lower", 1, 3, false)
	lower, _, err := strictRevisionRunPut(ctx, t, alice, bob, "19e.18a lower SEQUENCE", sourcePath, uid, organizer, attendee, lowerBody, false, strictRevisionUnchanged, deliveredPath, sourcePath, lowerExpected)
	if err != nil {
		return err
	}
	if !strictRevisionExpectStored(t, "19e.18a lower-SEQUENCE stored revision", lower.calendarBody, higherExpected) || !ical.EqualUnordered(higher.calendarBody, lower.calendarBody) {
		return fmt.Errorf("lower SEQUENCE changed the stored revision")
	}
	if err := strictForceSendWaitNextSecond(ctx); err != nil {
		return err
	}
	equalExpected := expectations(2, 4, "Revision master", "Revision equal newer")
	equalBody := strictRevisionBody(uid, organizer, attendee, "20260103T000000Z", "Revision master", "Revision equal newer", 2, 4, true)
	equal, _, err := strictRevisionRunPut(ctx, t, alice, bob, "19e.18a equal SEQUENCE newer DTSTAMP", sourcePath, uid, organizer, attendee, equalBody, false, strictRevisionChanged, deliveredPath, sourcePath, equalExpected)
	if err != nil {
		return err
	}
	if !strictRevisionExpectStored(t, "19e.18a equal-sequence newer delivery", equal.calendarBody, equalExpected) {
		return fmt.Errorf("equal-sequence newer delivery is invalid")
	}
	higherComponents, err := strictRevisionReadComponents(higher.calendarBody)
	if err != nil {
		return err
	}
	equalComponents, err := strictRevisionReadComponents(equal.calendarBody)
	if err != nil {
		return err
	}
	for _, key := range []strictRevisionKey{masterKey, overrideKey} {
		if !equalComponents[key].dtstamp.After(higherComponents[key].dtstamp) {
			t.Errorf("19e.18a equal-sequence component %+v DTSTAMP did not advance from %s to %s", key, higherComponents[key].dtstamp.Format("20060102T150405Z"), equalComponents[key].dtstamp.Format("20060102T150405Z"))
			return fmt.Errorf("equal-sequence DTSTAMP did not advance")
		}
	}
	futureBody, err := strictAllowedChangeEditProperty(equal.calendarBody, strictAllowedChangeTarget{component: "VEVENT"}, "DTSTAMP", "modify", "20990101T000000Z")
	if err != nil {
		return err
	}
	futureBody, err = strictAllowedChangeEditProperty(futureBody, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: overrideKey.recurrenceID}, "DTSTAMP", "modify", "20990101T000000Z")
	if err != nil {
		return err
	}
	future, err := strictRevisionOperate(ctx, t, alice, bob, "19e.18a attendee future DTSTAMP", strictRevisionChanged, strictRevisionUnchanged, deliveredPath, sourcePath, false, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{Method: "PUT", Path: strictDefaultCalendarRequestPath(deliveredPath), Body: futureBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.18a attendee future DTSTAMP", future.response, false) {
		return fmt.Errorf("attendee DTSTAMP update returned HTTP %d", future.response.Status)
	}
	semanticMatch := ical.EqualUnordered(futureBody, future.calendarBody)
	storedValid := strictRevisionExpectStored(t, "19e.18a attendee future stored revision", future.calendarBody, equalExpected)
	if !semanticMatch {
		t.Errorf("19e.18a attendee DTSTAMP-only update changed data beyond DTSTAMP")
	}
	if !semanticMatch || !storedValid {
		return fmt.Errorf("attendee DTSTAMP-only update changed unexpected data")
	}
	futureComponents, err := strictRevisionReadComponents(future.calendarBody)
	if err != nil {
		return err
	}
	futureStamp, _ := time.Parse("20060102T150405Z", "20990101T000000Z")
	for _, key := range []strictRevisionKey{masterKey, overrideKey} {
		if !futureComponents[key].dtstamp.Equal(futureStamp) {
			t.Errorf("19e.18a attendee component %+v DTSTAMP = %s, want %s", key, futureComponents[key].dtstamp.Format("20060102T150405Z"), futureStamp.Format("20060102T150405Z"))
			return fmt.Errorf("attendee future DTSTAMP was not stored")
		}
	}
	staleEqualExpected := expectations(2, 4, "Revision master stale", "Revision equal stale")
	staleEqualBody := strictRevisionBody(uid, organizer, attendee, "20260104T000000Z", "Revision master stale", "Revision equal stale", 2, 4, false)
	staleEqual, _, err := strictRevisionRunPut(ctx, t, alice, bob, "19e.18a equal SEQUENCE older DTSTAMP", sourcePath, uid, organizer, attendee, staleEqualBody, false, strictRevisionUnchanged, deliveredPath, sourcePath, staleEqualExpected)
	if err != nil {
		return err
	}
	if !strictRevisionExpectStored(t, "19e.18a equal-sequence older stored revision", staleEqual.calendarBody, equalExpected) || !ical.EqualUnordered(future.calendarBody, staleEqual.calendarBody) {
		return fmt.Errorf("older equal-sequence DTSTAMP changed the stored revision")
	}
	cancelExpected := expectations(3, 5, "Revision master stale", "Revision equal stale")
	cancelled, err := strictRevisionOperate(ctx, t, alice, bob, "19e.18a organizer CANCEL", strictRevisionChanged, strictRevisionRemoved, deliveredPath, sourcePath, true, func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client2, sourcePath)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.18a organizer CANCEL", cancelled.response, false) {
		return fmt.Errorf("organizer DELETE returned HTTP %d", cancelled.response.Status)
	}
	if _, valid := strictRevisionExpectMessage(t, "19e.18a CANCEL message", cancelled, uid, organizer, attendee, "CANCEL", cancelExpected); !valid {
		return fmt.Errorf("CANCEL message is invalid")
	}
	if _, err := strictSchedulingMatrixGet(ctx, t.Client2, sourcePath, 404); err != nil {
		return err
	}
	if _, err = strictSchedulingMatrixGet(ctx, t.Client, deliveredPath, 200); err != nil {
		return err
	}
	for _, target := range []strictAllowedChangeTarget{{component: "VEVENT"}, {component: "VEVENT", recurrenceID: overrideKey.recurrenceID}} {
		values, valueErr := strictAllowedChangePropertyValues(cancelled.calendarBody, target, "STATUS")
		if valueErr != nil || len(values) != 1 || !strings.EqualFold(values[0], "CANCELLED") {
			t.Errorf("19e.18a organizer CANCEL delivered STATUS = %q, want CANCELLED", values)
			return fmt.Errorf("organizer CANCEL did not mark every delivered component cancelled")
		}
	}
	return nil
}

func registerStrictRevision(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-revision",
		Cases: []harness.Case{
			{
				ID: "19e.18a-revision-processing", Group: "strict-revision", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictRevisionRequired,
				Run: strictSchedulingDeliveryCase("19e.18a", strictRevisionRun),
			},
		},
	})
}
