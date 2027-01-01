package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictAgentCategories() []string {
	return []string{"SERVER", "DEFAULT", "CLIENT", "NONE", "UNKNOWN"}
}

func strictAgentValue(category string) string {
	if category == "UNKNOWN" {
		return "X-UNKNOWN"
	}
	return category
}

func strictAgentClass(category string) string {
	switch category {
	case "SERVER", "DEFAULT":
		return "SERVER"
	case "NONE", "UNKNOWN":
		return "NONE"
	default:
		return category
	}
}

func strictAgentPropertyLine(name, address, category string) string {
	if category == "DEFAULT" {
		return name + ":" + address
	}
	return strictSchedulingAgentProperty(name, address, strictAgentValue(category))
}

func strictAgentBody(uid, organizerLine, attendeeLine string) []byte {
	text := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		organizerLine + "\r\n"
	if attendeeLine != "" {
		text += attendeeLine + "\r\n"
	}
	text += "SUMMARY:Agent baseline\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	return []byte(text)
}

func strictAgentCreateMethods(category string) []string {
	if strictAgentClass(category) == "SERVER" {
		return []string{"REQUEST"}
	}
	return nil
}

func strictAgentRemoveMethods(category string) []string {
	if strictAgentClass(category) == "SERVER" {
		return []string{"CANCEL"}
	}
	return nil
}

func strictAgentModifyMethods(original, modified string) []string {
	originalClass := strictAgentClass(original)
	modifiedClass := strictAgentClass(modified)
	if originalClass == "absent" {
		if modifiedClass == "SERVER" {
			return []string{"REQUEST", "ADD"}
		}
		return nil
	}
	if modifiedClass == "removed" {
		if originalClass == "SERVER" {
			return []string{"CANCEL"}
		}
		return nil
	}
	if modifiedClass == "SERVER" {
		if originalClass == "SERVER" {
			return []string{"REQUEST"}
		}
		return []string{"REQUEST", "ADD"}
	}
	if originalClass == "SERVER" {
		return []string{"CANCEL"}
	}
	return nil
}

func strictAgentInsertPropertyLine(body []byte, target strictAllowedChangeTarget, line string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, target)
	if !found {
		return nil, fmt.Errorf("component %+v not found", target)
	}
	lines = append(lines, "")
	copy(lines[frame.end+1:], lines[frame.end:])
	lines[frame.end] = line
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAgentTransformAttendee(body []byte, attendee, original, modified string) ([]byte, error) {
	if original == modified {
		return body, nil
	}
	target := strictAllowedChangeTarget{component: "VEVENT"}
	if original == "absent" {
		return strictAgentInsertPropertyLine(body, target, strictAgentPropertyLine("ATTENDEE", attendee, modified))
	}
	if modified == "removed" {
		return strictAllowedChangeEditProperty(body, target, "ATTENDEE", "remove", "")
	}
	if modified == "DEFAULT" {
		return strictAllowedChangeRemoveParameter(body, "ATTENDEE", attendee, "SCHEDULE-AGENT")
	}
	return strictForceSendSetParameter(body, "ATTENDEE", attendee, "SCHEDULE-AGENT", strictAgentValue(modified))
}

type strictAgentEndpoint struct {
	client      *client.Client
	inbox       string
	secondUser  bool
	trackSecond func(string)
	attendee    string
	operations  *strictAgentOperationState
}

type strictAgentMemberState struct {
	path string
	etag string
	body []byte
}

type strictAgentOperationState struct {
	inbox                    map[string]strictAgentMemberState
	calendar                 map[string]bool
	reducedInboxChangeChecks bool
}

type strictAgentOperationOptions struct {
	optional bool
	partstat string
}

type strictAgentSnapshot struct {
	inbox    map[string][]byte
	calendar map[string][]byte
}

func strictAgentCollectionState(ctx context.Context, cl *client.Client, collection string) (map[string][]byte, error) {
	requestPath := strictDefaultCalendarRequestPath(collection)
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: requestPath,
		Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", requestPath, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	canonicalCollection := strictDefaultCalendarHref(collection)
	state := map[string][]byte{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		canonical := strictDefaultCalendarHref(href)
		if canonical == "" || canonical == canonicalCollection {
			continue
		}
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if resourcetype != nil && strictXMLFirst(resourcetype, davNamespace, "collection") != nil {
			continue
		}
		member, err := cl.Do(ctx, client.Request{Method: "GET", Path: strictDefaultCalendarRequestPath(href)})
		if err != nil {
			return nil, err
		}
		if member.Status != 200 {
			return nil, fmt.Errorf("GET %s returned HTTP %d", href, member.Status)
		}
		state[canonical] = member.Body
	}
	return state, nil
}

func (e *strictAgentEndpoint) snapshot(ctx context.Context, t *harness.T) (strictAgentSnapshot, error) {
	inbox, err := strictAgentCollectionState(ctx, e.client, e.inbox)
	if err != nil {
		return strictAgentSnapshot{}, err
	}
	var calendar map[string][]byte
	if e.secondUser {
		calendar, err = strictForceSendUser2State(ctx, t)
	} else {
		calendar, err = strictDefaultCalendarObjectState(ctx, t)
	}
	if err != nil {
		return strictAgentSnapshot{}, err
	}
	return strictAgentSnapshot{inbox: inbox, calendar: calendar}, nil
}

func (e *strictAgentEndpoint) diff(t *harness.T, before, after map[string][]byte) strictForceSendChanges {
	if e.secondUser {
		return strictForceSendDiff(t, before, after, e.trackSecond)
	}
	return strictForceSendDiff(t, before, after)
}

func strictAgentVerifyMessage(t *harness.T, label string, body []byte, uid string, wantMethods []string) {
	var eventUIDs []strictICalProperty
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") {
			eventUIDs = append(eventUIDs, property)
		}
	}
	if len(eventUIDs) != 1 || eventUIDs[0].Value != uid {
		t.Errorf("%s: message VEVENT UID set = %+v, want exactly %s", label, eventUIDs, uid)
	}
	var methods []string
	for _, property := range strictICalProperties(body, "METHOD") {
		methods = append(methods, property.Value)
	}
	methodMatched := false
	for _, method := range methods {
		for _, want := range wantMethods {
			methodMatched = methodMatched || strings.EqualFold(method, want)
		}
	}
	if len(methods) != 1 || !methodMatched {
		t.Errorf("%s: message METHOD values = %q, want one of %q", label, methods, wantMethods)
	}
	for _, name := range []string{"ORGANIZER", "ATTENDEE"} {
		for _, property := range strictICalProperties(body, name) {
			if _, exists := property.Parameters["SCHEDULE-AGENT"]; exists {
				t.Errorf("%s: generated %s retains SCHEDULE-AGENT", label, name)
			}
		}
	}
}

func strictAgentCollectionMetadata(ctx context.Context, cl *client.Client, collection string) (map[string]strictAgentMemberState, error) {
	requestPath := strictDefaultCalendarRequestPath(collection)
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: requestPath,
		Body: dav.PropfindBody(false, "<D:resourcetype/>", "<D:getetag/>"), Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", requestPath, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	canonicalCollection := strictDefaultCalendarHref(collection)
	state := map[string]strictAgentMemberState{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		canonical := strictDefaultCalendarHref(href)
		if canonical == "" || canonical == canonicalCollection {
			continue
		}
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if resourcetype != nil && strictXMLFirst(resourcetype, davNamespace, "collection") != nil {
			continue
		}
		member := strictAgentMemberState{path: strictDefaultCalendarRequestPath(href)}
		if etag := strictXMLProperty(response, davNamespace, "getetag", 200); etag != nil {
			member.etag = strictXMLText(etag)
		}
		state[canonical] = member
	}
	return state, nil
}

func strictAgentGetMember(ctx context.Context, cl *client.Client, member strictAgentMemberState) ([]byte, error) {
	resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: member.path})
	if err != nil {
		return nil, err
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("GET %s returned HTTP %d", member.path, resp.Status)
	}
	return resp.Body, nil
}

func (e *strictAgentEndpoint) calendarHrefs(ctx context.Context, t *harness.T) (map[string]bool, error) {
	if !e.secondUser {
		return strictDefaultCalendarObjects(ctx, t)
	}
	members, err := strictForceSendUser2Hrefs(ctx, t)
	if err != nil {
		return nil, err
	}
	hrefs := make(map[string]bool, len(members))
	for href := range members {
		hrefs[href] = true
	}
	return hrefs, nil
}

func (e *strictAgentEndpoint) track(t *harness.T, href string) {
	if e.secondUser && e.trackSecond != nil {
		e.trackSecond(href)
		return
	}
	t.Fixtures.Track(href)
}

func (e *strictAgentEndpoint) initializeOperations(ctx context.Context, t *harness.T) error {
	inbox, err := strictAgentCollectionMetadata(ctx, e.client, e.inbox)
	if err != nil {
		return err
	}
	for href, member := range inbox {
		body, err := strictAgentGetMember(ctx, e.client, member)
		if err != nil {
			return err
		}
		member.body = body
		inbox[href] = member
	}
	calendar, err := e.calendarHrefs(ctx, t)
	if err != nil {
		return err
	}
	e.operations = &strictAgentOperationState{inbox: inbox, calendar: calendar}
	return nil
}

func (e *strictAgentEndpoint) refreshInbox(ctx context.Context, t *harness.T) (strictForceSendChanges, error) {
	current, err := strictAgentCollectionMetadata(ctx, e.client, e.inbox)
	if err != nil {
		return strictForceSendChanges{}, err
	}
	var changes strictForceSendChanges
	reduced := false
	for href, member := range current {
		previous, exists := e.operations.inbox[href]
		if !exists {
			body, err := strictAgentGetMember(ctx, e.client, member)
			if err != nil {
				return strictForceSendChanges{}, err
			}
			member.body = body
			current[href] = member
			e.track(t, href)
			changes.added = append(changes.added, href)
			continue
		}
		member.body = previous.body
		switch {
		case previous.etag != "" && member.etag != "" && previous.etag != member.etag:
			body, err := strictAgentGetMember(ctx, e.client, member)
			if err != nil {
				return strictForceSendChanges{}, err
			}
			member.body = body
			if !ical.EqualUnordered(previous.body, body) {
				changes.changed = append(changes.changed, href)
			}
		case previous.etag == "" || member.etag == "":
			reduced = true
		}
		current[href] = member
	}
	for href := range e.operations.inbox {
		if _, exists := current[href]; !exists {
			changes.removed = append(changes.removed, href)
		}
	}
	sort.Strings(changes.added)
	sort.Strings(changes.changed)
	sort.Strings(changes.removed)
	e.operations.inbox = current
	if reduced && !e.operations.reducedInboxChangeChecks {
		t.Notef("inbox members without stable ETags receive addition/removal checks only; preexisting body-change detection is reduced to bound runtime")
		e.operations.reducedInboxChangeChecks = true
	}
	return changes, nil
}

func (e *strictAgentEndpoint) refreshCalendar(ctx context.Context, t *harness.T) error {
	current, err := e.calendarHrefs(ctx, t)
	if err != nil {
		return err
	}
	var added []string
	for href := range current {
		if !e.operations.calendar[href] {
			added = append(added, href)
		}
	}
	sort.Strings(added)
	for _, href := range added {
		e.track(t, href)
	}
	e.operations.calendar = current
	return nil
}

func (e *strictAgentEndpoint) operate(ctx context.Context, t *harness.T, label, uid string, wantMethods []string, operation func() (*client.Response, error), options ...strictAgentOperationOptions) (*client.Response, error) {
	if e.operations == nil {
		if err := e.initializeOperations(ctx, t); err != nil {
			return nil, err
		}
	}
	resp, err := operation()
	if err != nil {
		return nil, err
	}
	changes, err := e.refreshInbox(ctx, t)
	if err != nil {
		return nil, err
	}
	if err := e.refreshCalendar(ctx, t); err != nil {
		return nil, err
	}
	if len(changes.changed) != 0 || len(changes.removed) != 0 {
		t.Errorf("%s: preexisting inbox messages changed or disappeared: changed=%q removed=%q", label, changes.changed, changes.removed)
	}
	if len(wantMethods) == 0 {
		if len(changes.added) != 0 {
			t.Errorf("%s: observed %d unexpected inbox messages, want none", label, len(changes.added))
		}
		return resp, nil
	}
	optional := len(options) != 0 && options[0].optional
	if optional && len(changes.added) == 0 {
		return resp, nil
	}
	if len(changes.added) != 1 {
		t.Errorf("%s: observed %d new inbox messages, want exactly one", label, len(changes.added))
		return resp, nil
	}
	body := e.operations.inbox[changes.added[0]].body
	strictAgentVerifyMessage(t, label, body, uid, wantMethods)
	if len(options) != 0 && options[0].partstat != "" {
		strictAllowedChangeExpectParameter(t, label, body, "ATTENDEE", e.attendee, "PARTSTAT", options[0].partstat, true)
	}
	return resp, nil
}

type strictAgentBaseline struct {
	path string
	uid  string
	body []byte
}

func strictAgentCreate(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category, name string) (*strictAgentBaseline, error) {
	uid := fmt.Sprintf("strict-agent-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	attendeeLine := ""
	if category != "absent" {
		attendeeLine = strictAgentPropertyLine("ATTENDEE", attendee, category)
	}
	path := fixtures.JoinPath(calendar, strings.ToLower(name)+".ics")
	body := strictAgentBody(uid, organizerLine, attendeeLine)
	resp, err := endpoint.operate(ctx, t, name, uid, strictAgentCreateMethods(category), func() (*client.Response, error) {
		return strictPutSecondUserSchedulingObject(ctx, t, path, body)
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 201 {
		return nil, fmt.Errorf("%s: create returned HTTP %d, want 201", name, resp.Status)
	}
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return nil, err
	}
	if stored.Status != 200 {
		return nil, fmt.Errorf("%s: stored source GET returned HTTP %d", name, stored.Status)
	}
	return &strictAgentBaseline{path: path, uid: uid, body: stored.Body}, nil
}

func strictAgentRunCreate(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category string) error {
	_, err := strictAgentCreate(ctx, t, endpoint, calendar, organizer, attendee, category, "create-"+strings.ToLower(category))
	return err
}

func strictAgentRunModify(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, original, modified string) error {
	name := "modify-" + strings.ToLower(original) + "-to-" + strings.ToLower(modified)
	baseline, err := strictAgentCreate(ctx, t, endpoint, calendar, organizer, attendee, original, name+"-baseline")
	if err != nil {
		return err
	}
	updated, err := strictAgentTransformAttendee(baseline.body, attendee, original, modified)
	if err != nil {
		return fmt.Errorf("%s: transform attendee: %w", name, err)
	}
	updated, err = strictAllowedChangeEditProperty(updated, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Agent matrix modified")
	if err != nil {
		return fmt.Errorf("%s: transform summary: %w", name, err)
	}
	resp, err := endpoint.operate(ctx, t, name, baseline.uid, strictAgentModifyMethods(original, modified), func() (*client.Response, error) {
		return strictPutSecondUserSchedulingObject(ctx, t, baseline.path, updated)
	})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name, resp, 200, 204) {
		return nil
	}
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: baseline.path})
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		t.Errorf("%s: modified source GET returned HTTP %d", name, stored.Status)
		return nil
	}
	strictAllowedChangeExpectProperty(t, name, stored.Body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", []string{"Agent matrix modified"})
	return nil
}

func strictAgentRunRemove(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category string) error {
	name := "remove-" + strings.ToLower(category)
	baseline, err := strictAgentCreate(ctx, t, endpoint, calendar, organizer, attendee, category, name+"-baseline")
	if err != nil {
		return err
	}
	resp, err := endpoint.operate(ctx, t, name, baseline.uid, strictAgentRemoveMethods(category), func() (*client.Response, error) {
		return t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: baseline.path})
	})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name, resp, 200, 204) {
		return nil
	}
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: baseline.path})
	if err != nil {
		return err
	}
	if stored.Status != 404 {
		t.Errorf("%s: removed source GET returned HTTP %d, want 404", name, stored.Status)
	}
	return nil
}

func registerStrictAgent(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-schedule-agent",
		Cases: []harness.Case{
			{
				ID: "19d.14b-organizer-schedule-agent", Group: "strict-schedule-agent", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.14b")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					calendar, organizer, err := strictCreateSecondUserSchedulingCalendar(ctx, t, "agent-organizer-matrix")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, calendar)
					if len(t.Feats.CalendarUserAddresses) == 0 {
						return fmt.Errorf("attendee address is required: %w", fixtures.ErrUnsupported)
					}
					attendee := t.Feats.CalendarUserAddresses[0]
					endpoint := &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL}
					categories := strictAgentCategories()
					for _, category := range categories {
						if err := strictAgentRunCreate(ctx, t, endpoint, calendar, organizer, attendee, category); err != nil {
							return err
						}
					}
					originalCategories := append([]string{"absent"}, categories...)
					modifiedCategories := append([]string{"removed"}, categories...)
					for _, original := range originalCategories {
						for _, modified := range modifiedCategories {
							if original == "absent" && modified == "removed" {
								continue
							}
							if err := strictAgentRunModify(ctx, t, endpoint, calendar, organizer, attendee, original, modified); err != nil {
								return err
							}
						}
					}
					for _, category := range categories {
						if err := strictAgentRunRemove(ctx, t, endpoint, calendar, organizer, attendee, category); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
