package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictDefaultCalendarProperty = "schedule-default-calendar-URL"

type strictDefaultCalendarState struct {
	Present bool
	Href    string
}

type strictDefaultCalendarPrecondition struct {
	space string
	local string
}

type strictDefaultCalendarPatchOutcome struct {
	Success      bool
	Precondition strictDefaultCalendarPrecondition
}

var (
	strictDefaultCalendarValidURL  = strictDefaultCalendarPrecondition{space: caldavNamespace, local: "valid-schedule-default-calendar-URL"}
	strictDefaultCalendarNeeded    = strictDefaultCalendarPrecondition{space: caldavNamespace, local: "default-calendar-needed"}
	strictDefaultCalendarProtected = strictDefaultCalendarPrecondition{space: davNamespace, local: "cannot-modify-protected-property"}
)

func strictDefaultCalendarRequired(f *discovery.Features) bool {
	return inboxRequired(f) && calRequired(f)
}

func strictDefaultCalendarHref(href string) string {
	return strictHrefPath(strings.TrimSpace(href))
}

func strictDefaultCalendarRequestPath(href string) string {
	trimmed := strings.TrimSpace(href)
	path := strictDefaultCalendarHref(trimmed)
	if strings.HasSuffix(trimmed, "/") && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func strictDefaultCalendarSameState(a, b strictDefaultCalendarState) bool {
	return a.Present == b.Present && strictDefaultCalendarHref(a.Href) == strictDefaultCalendarHref(b.Href)
}

func strictExpectDefaultCalendarState(t *harness.T, label string, got, want strictDefaultCalendarState) {
	if !strictDefaultCalendarSameState(got, want) {
		t.Errorf("%s: default calendar state = %+v, want %+v", label, got, want)
	}
}

func strictReadDefaultCalendar(ctx context.Context, t *harness.T, label, inbox string) (strictDefaultCalendarState, error) {
	state := strictDefaultCalendarState{}
	_, resp, err := t.Fixtures.Propfind(ctx, inbox, "0", false, `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return state, err
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return state, nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed PROPFIND XML: %v", label, err)
		return state, nil
	}
	response := strictXMLResponse(root, inbox)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, inbox)
		return state, nil
	}
	found := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		property := strictXMLFirst(prop, caldavNamespace, strictDefaultCalendarProperty)
		if property == nil {
			continue
		}
		found++
		status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
		code, statusErr := dav.StatusCode(status)
		if statusErr != nil {
			t.Errorf("%s: invalid propstat status %q", label, status)
			continue
		}
		switch code {
		case 200:
			state.Present = true
			hrefs := strictXMLChildren(property, davNamespace, "href")
			if len(hrefs) > 1 {
				t.Errorf("%s: default calendar property has %d hrefs, want zero or one", label, len(hrefs))
			}
			if len(hrefs) == 1 {
				state.Href = strings.TrimSpace(strictXMLText(hrefs[0]))
				if state.Href == "" {
					t.Errorf("%s: default calendar property contains an empty DAV:href", label)
				}
			}
		case 404:
			state.Present = false
			state.Href = ""
		default:
			t.Errorf("%s: default calendar property returned HTTP %d", label, code)
		}
	}
	if found != 1 {
		t.Errorf("%s: found %d default calendar propstats, want exactly one", label, found)
	}
	return state, nil
}

func strictDefaultCalendarPatch(t *harness.T, label, inbox string, resp *client.Response, allowed ...strictDefaultCalendarPrecondition) strictDefaultCalendarPatchOutcome {
	outcome := strictDefaultCalendarPatchOutcome{}
	strictNoteStatus(t, label, resp)
	if resp.Status == 207 {
		ms := t.ExpectMultistatus(resp)
		response := strictResponse(t, ms, inbox, label)
		propstat := strictPropstat(response, caldavNamespace, strictDefaultCalendarProperty)
		if propstat == nil {
			t.Errorf("%s: missing default calendar propstat", label)
			return outcome
		}
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			t.Errorf("%s: invalid default calendar propstat status %q", label, propstat.Status)
			return outcome
		}
		if code >= 200 && code < 300 {
			for _, other := range response.Propstats {
				otherCode, otherErr := dav.StatusCode(other.Status)
				if otherErr == nil && (otherCode < 200 || otherCode >= 300) {
					t.Errorf("%s: successful property update contains failing propstat %d", label, otherCode)
				}
			}
			outcome.Success = true
			return outcome
		}
		if len(allowed) == 0 {
			return outcome
		}
		strictExpectFailedPropstat(t, label, response, caldavNamespace, strictDefaultCalendarProperty, 403)
		strictExpectNo200Propstats(t, label, response)
	} else if resp.Status < 400 || resp.Status >= 500 {
		t.Errorf("%s: status %d, want 207 property result or high-level 4xx rejection", label, resp.Status)
		return outcome
	}
	if len(allowed) == 0 {
		return outcome
	}
	for _, candidate := range allowed {
		found, err := strictHasXMLElement(resp.Body, candidate.space, candidate.local)
		if err != nil {
			t.Errorf("%s: malformed error XML: %v", label, err)
			return outcome
		}
		if found {
			outcome.Precondition = candidate
			return outcome
		}
	}
	t.Errorf("%s: rejection lacks an allowed default-calendar precondition", label)
	return outcome
}

func strictWriteDefaultCalendar(ctx context.Context, t *harness.T, inbox string, state strictDefaultCalendarState) (*client.Response, error) {
	if !state.Present {
		body := dav.PropPatchRemoveBody(`<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
		return t.Fixtures.Request(ctx, "PROPPATCH", inbox, body, nil)
	}
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
	if state.Href != "" {
		property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + xmlEsc(state.Href) + `</D:href></C:schedule-default-calendar-URL>`
	}
	return t.Fixtures.Request(ctx, "PROPPATCH", inbox, dav.PropPatchSetBody(property), nil)
}

func strictRestoreDefaultCalendar(ctx context.Context, t *harness.T, label, inbox string, state strictDefaultCalendarState) error {
	resp, err := strictWriteDefaultCalendar(ctx, t, inbox, state)
	if err != nil {
		return err
	}
	outcome := strictDefaultCalendarPatch(t, label, inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarNeeded, strictDefaultCalendarProtected)
	if !outcome.Success {
		return fmt.Errorf("restore rejected with HTTP %d", resp.Status)
	}
	return nil
}

func strictCalendarCollectionExists(ctx context.Context, t *harness.T, label, path string) (bool, error) {
	path = strictDefaultCalendarRequestPath(path)
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	if resp.Status == 404 {
		return false, nil
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return false, nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed PROPFIND XML: %v", label, err)
		return false, nil
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return false, nil
	}
	resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
	if resourcetype == nil {
		t.Errorf("%s: missing successful resourcetype propstat", label)
		return false, nil
	}
	return strictXMLFirst(resourcetype, davNamespace, "collection") != nil && strictXMLFirst(resourcetype, caldavNamespace, "calendar") != nil, nil
}

func strictCreateDefaultCalendarFixture(ctx context.Context, t *harness.T, suffix string, components ...string) (string, error) {
	if len(components) == 0 {
		components = []string{"VEVENT"}
	}
	path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, suffix), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, path, suffix, components...); err != nil {
		return "", err
	}
	return path, nil
}

func strictDefaultCalendarDepthOne(ctx context.Context, t *harness.T, path string) (*strictXMLNode, error) {
	path = strictDefaultCalendarRequestPath(path)
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "1"})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	return strictParseXML(resp.Body)
}

func strictStateCollection(resourcetype *strictXMLNode) bool {
	if resourcetype == nil || strictXMLFirst(resourcetype, davNamespace, "collection") == nil {
		return false
	}
	return strictXMLFirst(resourcetype, caldavNamespace, "calendar") != nil
}

func strictDefaultCalendarObjects(ctx context.Context, t *harness.T) (map[string]bool, error) {
	homes := append([]string{}, t.Feats.CalendarHomeSet...)
	if len(homes) == 0 && t.Feats.CalendarHome != "" {
		homes = append(homes, t.Feats.CalendarHome)
	}
	collections := map[string]string{}
	for _, home := range homes {
		root, err := strictDefaultCalendarDepthOne(ctx, t, home)
		if err != nil {
			return nil, err
		}
		homeCanonical := strictDefaultCalendarHref(home)
		for _, response := range strictXMLChildren(root, davNamespace, "response") {
			href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
			canonical := strictDefaultCalendarHref(href)
			if canonical == "" || canonical == homeCanonical {
				continue
			}
			if strictStateCollection(strictXMLProperty(response, davNamespace, "resourcetype", 200)) {
				collections[canonical] = strictDefaultCalendarRequestPath(href)
			}
		}
	}
	objects := map[string]bool{}
	for canonical, collection := range collections {
		root, err := strictDefaultCalendarDepthOne(ctx, t, collection)
		if err != nil {
			return nil, err
		}
		for _, response := range strictXMLChildren(root, davNamespace, "response") {
			href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
			member := strictDefaultCalendarHref(href)
			if member == "" || member == canonical {
				continue
			}
			resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
			if resourcetype == nil || strictXMLFirst(resourcetype, davNamespace, "collection") != nil {
				continue
			}
			objects[member] = true
		}
	}
	return objects, nil
}

func strictVerifyDefaultCalendarDelivery(ctx context.Context, t *harness.T) (bool, error) {
	if t.Client2 == nil {
		t.Notef("default calendar delivery variant skipped because no second user is configured")
		return false, nil
	}
	if len(t.Feats.CalendarUserAddresses) == 0 {
		t.Notef("default calendar delivery variant skipped because the first user has no calendar-user address")
		return false, nil
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return false, err
	}
	if organizer == "" {
		t.Notef("default calendar delivery variant skipped because the second user has no calendar-user address")
		return false, nil
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return false, err
	}
	if home == "" {
		t.Notef("default calendar delivery variant skipped because the second user has no calendar home")
		return false, nil
	}
	before, err := strictDefaultCalendarObjects(ctx, t)
	if err != nil {
		return true, err
	}
	home = strictDefaultCalendarRequestPath(home)
	calendarPath := fixtures.JoinPath(home, t.Fixtures.Path("strict-default-delivery"))
	resp, err := t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendarPath, Body: dav.MkcalendarBody("strict-default-delivery", "VEVENT")})
	if err != nil {
		return false, err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		t.Notef("default calendar delivery variant skipped because the second-user calendar fixture returned HTTP %d", resp.Status)
		return false, nil
	}
	if resp.Status != 201 {
		return false, fmt.Errorf("second-user MKCALENDAR returned HTTP %d", resp.Status)
	}
	defer func() {
		cleanup, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: calendarPath})
		if err != nil {
			t.Errorf("second-user calendar cleanup: %v", err)
		} else if cleanup.Status != 204 && cleanup.Status != 404 {
			t.Errorf("second-user calendar cleanup returned HTTP %d", cleanup.Status)
		}
	}()
	uid := fmt.Sprintf("strict-default-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nORGANIZER:" + organizer + "\r\nATTENDEE:" + t.Feats.CalendarUserAddresses[0] + "\r\nSUMMARY:Default calendar delivery\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	objectPath := fixtures.JoinPath(calendarPath, "delivery.ics")
	resp, err = t.Client2.Do(ctx, client.Request{Method: "PUT", Path: objectPath, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
	if err != nil {
		return true, err
	}
	if resp.Status != 201 {
		t.Errorf("second-user implicit scheduling PUT returned HTTP %d, want 201", resp.Status)
		return true, nil
	}
	after, err := strictDefaultCalendarObjects(ctx, t)
	if err != nil {
		return true, err
	}
	var delivered []string
	for href := range after {
		if !before[href] {
			delivered = append(delivered, href)
		}
	}
	sort.Strings(delivered)
	for _, href := range delivered {
		t.Fixtures.Track(href)
	}
	if len(delivered) != 1 {
		t.Errorf("default calendar delivery created %d new calendar objects %v, want exactly one", len(delivered), delivered)
		return true, nil
	}
	get, err := t.Fixtures.GET(ctx, strings.TrimPrefix(delivered[0], "/"))
	if err != nil {
		return true, err
	}
	if !strictExpectStatus(t, "delivered default calendar object GET", get, 200) {
		return true, nil
	}
	found := false
	for _, line := range ical.Unfold(string(get.Body)) {
		name, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(name, "UID") && value == uid {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("delivered object %s does not contain UID %s", delivered[0], uid)
	}
	t.Notef("default calendar delivery created %s in a server-chosen calendar", delivered[0])
	return true, nil
}

type strictICalProperty struct {
	Component  string
	Instance   int
	Value      string
	Parameters map[string]string
}

func strictICalSplitUnquoted(value string, separator byte) []string {
	var parts []string
	start := 0
	quoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
		case '"':
			quoted = !quoted
		default:
			if value[i] == separator && !quoted {
				parts = append(parts, value[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, value[start:])
}

func strictICalProperties(body []byte, wanted string) []strictICalProperty {
	var properties []strictICalProperty
	component := ""
	instance := 0
	for _, line := range ical.Unfold(string(body)) {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if strings.HasPrefix(upper, "BEGIN:") {
			component = strings.TrimSpace(line[len("BEGIN:"):])
			instance++
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			component = ""
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		if !strings.EqualFold(nameAndParameters[0], wanted) {
			continue
		}
		property := strictICalProperty{Component: component, Instance: instance, Value: strings.Join(parts[1:], ":"), Parameters: map[string]string{}}
		for _, parameter := range nameAndParameters[1:] {
			name, value, ok := strings.Cut(parameter, "=")
			if ok {
				property.Parameters[strings.ToUpper(name)] = strings.ToUpper(strings.Trim(value, `"`))
			}
		}
		properties = append(properties, property)
	}
	return properties
}

func strictICalScheduleAgent(property strictICalProperty) string {
	if agent := property.Parameters["SCHEDULE-AGENT"]; agent != "" {
		return agent
	}
	return "SERVER"
}

func strictSchedulingAgentProperty(name, value, agent string) string {
	if agent == "" {
		return name + ":" + value
	}
	return name + ";SCHEDULE-AGENT=" + agent + ":" + value
}

func strictSchedulingRecurrenceBody(uid, masterOrganizer, overrideOrganizer, masterAttendee, overrideAttendee string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" + masterOrganizer + "\r\n" + masterAttendee + "\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nRECURRENCE-ID:20260203T090000Z\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260203T090000Z\r\nDTEND:20260203T100000Z\r\n" + overrideOrganizer + "\r\n" + overrideAttendee + "\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictSchedulingObjectRequired(f *discovery.Features) bool {
	return strictDefaultCalendarRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictCreateSecondUserSchedulingCalendar(ctx context.Context, t *harness.T, suffix string) (string, string, error) {
	if t.Client2 == nil {
		return "", "", fmt.Errorf("second user is required: %w", fixtures.ErrUnsupported)
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return "", "", err
	}
	if organizer == "" {
		return "", "", fmt.Errorf("second user has no calendar-user address: %w", fixtures.ErrUnsupported)
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return "", "", err
	}
	if home == "" {
		return "", "", fmt.Errorf("second user has no calendar home: %w", fixtures.ErrUnsupported)
	}
	calendarPath := fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path(suffix))
	resp, err := t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendarPath, Body: dav.MkcalendarBody(suffix, "VEVENT")})
	if err != nil {
		return "", "", err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return "", "", fmt.Errorf("second-user calendar fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return "", "", fmt.Errorf("second-user MKCALENDAR returned HTTP %d", resp.Status)
	}
	return calendarPath, organizer, nil
}

func strictCleanupSecondUserSchedulingCalendar(ctx context.Context, t *harness.T, path string) {
	errs := harness.RunCleanup(ctx, "second-user scheduling calendar cleanup "+path, 20*time.Second, func(cleanupCtx context.Context) []error {
		resp, err := t.Client2.Do(cleanupCtx, client.Request{Method: "DELETE", Path: path})
		if err != nil {
			return []error{fmt.Errorf("second-user scheduling calendar cleanup: %w", err)}
		}
		if resp.Status != 204 && resp.Status != 404 {
			return []error{fmt.Errorf("second-user scheduling calendar cleanup returned HTTP %d", resp.Status)}
		}
		return nil
	})
	for _, err := range errs {
		t.Errorf("%v", err)
	}
}

func strictPutSecondUserSchedulingObject(ctx context.Context, t *harness.T, path string, body []byte) (*client.Response, error) {
	return t.Client2.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
}

func strictSchedulingMessageObjectState(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	return strictAgentCollectionState(ctx, t.Client, t.Feats.ScheduleInboxURL)
}

func strictDefaultCalendarObjectState(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	hrefs, err := strictDefaultCalendarObjects(ctx, t)
	if err != nil {
		return nil, err
	}
	state := map[string][]byte{}
	for href := range hrefs {
		resp, err := t.Fixtures.GET(ctx, strings.TrimPrefix(href, "/"))
		if err != nil {
			return nil, err
		}
		if resp.Status != 200 {
			return nil, fmt.Errorf("GET %s returned HTTP %d", href, resp.Status)
		}
		state[href] = resp.Body
	}
	return state, nil
}

func strictTrackCalendarChanges(t *harness.T, before, after map[string][]byte) []string {
	var added []string
	for href, afterBody := range after {
		beforeBody, exists := before[href]
		if !exists {
			t.Fixtures.Track(href)
			added = append(added, href)
			continue
		}
		if !ical.EqualUnordered(beforeBody, afterBody) {
			t.Errorf("delivered calendar object %s changed semantically", href)
		}
	}
	sort.Strings(added)
	return added
}

func strictExpectCalendarObjectState(t *harness.T, label string, before, after map[string][]byte) {
	strictTrackCalendarChanges(t, before, after)
	if len(before) != len(after) {
		t.Errorf("%s: calendar object count changed from %d to %d", label, len(before), len(after))
	}
	for href := range before {
		if _, exists := after[href]; !exists {
			t.Errorf("%s: calendar object %s disappeared", label, href)
		}
	}
}

type strictSchedulingSourceFixture struct {
	CalendarPath  string
	SourcePath    string
	Organizer     string
	Attendee      string
	UID           string
	SourceBody    []byte
	DeliveryState map[string][]byte
}

func strictCreateSchedulingSourceFixture(ctx context.Context, t *harness.T, suffix string) (*strictSchedulingSourceFixture, error) {
	calendarPath, organizer, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			strictCleanupSecondUserSchedulingCalendar(ctx, t, calendarPath)
		}
	}()
	before, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	attendee := t.Feats.CalendarUserAddresses[0]
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	attendeeLine := strictSchedulingAgentProperty("ATTENDEE", attendee, "SERVER")
	uid := fmt.Sprintf("strict-source-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictSchedulingRecurrenceBody(uid, organizerLine, organizerLine, attendeeLine, attendeeLine)
	sourcePath := fixtures.JoinPath(calendarPath, "source.ics")
	resp, err := strictPutSecondUserSchedulingObject(ctx, t, sourcePath, body)
	if err != nil {
		return nil, err
	}
	if resp.Status != 201 {
		return nil, fmt.Errorf("valid scheduling source PUT returned HTTP %d", resp.Status)
	}
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: sourcePath})
	if err != nil {
		return nil, err
	}
	if stored.Status != 200 {
		return nil, fmt.Errorf("valid scheduling source GET returned HTTP %d", stored.Status)
	}
	after, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	strictTrackCalendarChanges(t, before, after)
	complete = true
	return &strictSchedulingSourceFixture{CalendarPath: calendarPath, SourcePath: sourcePath, Organizer: organizer, Attendee: attendee, UID: uid, SourceBody: stored.Body, DeliveryState: after}, nil
}

func registerStrictScheduling(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling",
		Cases: []harness.Case{
			{
				ID: "19d.17-default-calendar-invalid-and-delete", Group: "strict-scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictDefaultCalendarRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					inbox := strings.TrimPrefix(strictDefaultCalendarRequestPath(t.Feats.ScheduleInboxURL), "/")
					original, err := strictReadDefaultCalendar(ctx, t, "default calendar original state", inbox)
					if err != nil {
						return err
					}
					if original.Present && original.Href != "" {
						exists, err := strictCalendarCollectionExists(ctx, t, "original default calendar", original.Href)
						if err != nil {
							return err
						}
						if !exists {
							t.Errorf("original default calendar %s is not a valid calendar collection", original.Href)
						}
					}
					fresh, err := strictCreateDefaultCalendarFixture(ctx, t, "strict-default")
					if err != nil {
						return err
					}
					restoreNeeded := false
					defer func() {
						if restoreNeeded {
							if err := strictRestoreDefaultCalendar(ctx, t, "restore original default calendar", inbox, original); err != nil {
								t.Errorf("restore original default calendar: %v", err)
							}
						}
					}()
					object := fresh + "/object.ics"
					if err := t.Fixtures.PUT(ctx, object, "text/calendar; charset=utf-8", icalEvent("strict-default-object@caldavtest.local", "20260202T090000Z", "20260202T100000Z", "Default calendar object")); err != nil {
						return err
					}
					freshHref := "/" + fresh
					resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: freshHref})
					if err != nil {
						return err
					}
					outcome := strictDefaultCalendarPatch(t, "set valid default calendar", inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarProtected)
					mutable := false
					currentDefault := original.Href
					if outcome.Success {
						mutable = true
						restoreNeeded = true
						currentDefault = freshHref
					} else {
						mutable = outcome.Precondition == strictDefaultCalendarValidURL
						if mutable {
							t.Errorf("valid calendar collection %s was rejected with valid-schedule-default-calendar-URL", freshHref)
						}
					}
					for _, probe := range []struct {
						name string
						href string
					}{
						{name: "missing collection", href: freshHref + "/missing.ics"},
						{name: "scheduling inbox", href: t.Feats.ScheduleInboxURL},
						{name: "calendar object", href: "/" + object},
					} {
						label := "invalid default calendar " + probe.name
						before, err := strictReadDefaultCalendar(ctx, t, label+" before", inbox)
						if err != nil {
							return err
						}
						resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: probe.href})
						if err != nil {
							return err
						}
						outcome := strictDefaultCalendarPatch(t, label, inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarProtected)
						if outcome.Success {
							t.Errorf("%s: invalid target %s was accepted", label, probe.href)
							if err := strictRestoreDefaultCalendar(ctx, t, label+" rollback", inbox, before); err != nil {
								return fmt.Errorf("%s rollback: %w", label, err)
							}
							continue
						}
						if mutable && outcome.Precondition != strictDefaultCalendarValidURL {
							t.Errorf("%s: mutable server returned %s, want valid-schedule-default-calendar-URL", label, outcome.Precondition.local)
						}
						after, err := strictReadDefaultCalendar(ctx, t, label+" after", inbox)
						if err != nil {
							return err
						}
						strictExpectDefaultCalendarState(t, label+" rollback", after, before)
					}
					if currentDefault == "" {
						t.Notef("default calendar DELETE variant skipped because no default calendar is configured")
						return nil
					}
					before, err := strictReadDefaultCalendar(ctx, t, "default calendar DELETE before", inbox)
					if err != nil {
						return err
					}
					if strictDefaultCalendarHref(before.Href) != strictDefaultCalendarHref(currentDefault) {
						t.Errorf("default calendar before DELETE = %q, want %q", before.Href, currentDefault)
					}
					resp, err = t.Fixtures.Request(ctx, "DELETE", strings.TrimPrefix(strictDefaultCalendarRequestPath(currentDefault), "/"), nil, nil)
					if err != nil {
						return err
					}
					strictExpectError(t, "DELETE default calendar", resp, 403, caldavNamespace, "default-calendar-needed")
					after, err := strictReadDefaultCalendar(ctx, t, "default calendar DELETE after", inbox)
					if err != nil {
						return err
					}
					strictExpectDefaultCalendarState(t, "default calendar DELETE rollback", after, before)
					exists, err := strictCalendarCollectionExists(ctx, t, "default calendar after DELETE", currentDefault)
					if err != nil {
						return err
					}
					if !exists {
						t.Errorf("default calendar %s no longer exists after rejected DELETE", currentDefault)
					}
					return nil
				},
			},
			{
				ID: "19d.17a-default-calendar-mutable-removal", Group: "strict-scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictDefaultCalendarRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					inbox := strings.TrimPrefix(strictDefaultCalendarRequestPath(t.Feats.ScheduleInboxURL), "/")
					original, err := strictReadDefaultCalendar(ctx, t, "mutable removal original state", inbox)
					if err != nil {
						return err
					}
					restoreNeeded := false
					defer func() {
						if restoreNeeded {
							if err := strictRestoreDefaultCalendar(ctx, t, "restore default after mutable removal", inbox, original); err != nil {
								t.Errorf("restore default after mutable removal: %v", err)
							}
						}
					}()
					if !original.Present || original.Href == "" {
						fresh, err := strictCreateDefaultCalendarFixture(ctx, t, "strict-default-remove")
						if err != nil {
							return err
						}
						resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: "/" + fresh})
						if err != nil {
							return err
						}
						outcome := strictDefaultCalendarPatch(t, "establish default for mutable removal", inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarNeeded, strictDefaultCalendarProtected)
						if !outcome.Success {
							if outcome.Precondition == strictDefaultCalendarValidURL {
								t.Errorf("valid calendar collection /%s was rejected while establishing the mutable-removal fixture", fresh)
								return nil
							}
							if outcome.Precondition == strictDefaultCalendarNeeded || outcome.Precondition == strictDefaultCalendarProtected {
								return fmt.Errorf("default calendar property is protected: %w", fixtures.ErrUnsupported)
							}
							return nil
						}
						restoreNeeded = true
					}
					before, err := strictReadDefaultCalendar(ctx, t, "mutable removal before", inbox)
					if err != nil {
						return err
					}
					if !before.Present || before.Href == "" {
						t.Errorf("mutable removal fixture has no default calendar before PROPPATCH")
						return nil
					}
					resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{})
					if err != nil {
						return err
					}
					outcome := strictDefaultCalendarPatch(t, "remove mutable default calendar", inbox, resp, strictDefaultCalendarNeeded, strictDefaultCalendarProtected)
					if !outcome.Success {
						if outcome.Precondition == strictDefaultCalendarNeeded || outcome.Precondition == strictDefaultCalendarProtected {
							return fmt.Errorf("default calendar removal is protected: %w", fixtures.ErrUnsupported)
						}
						return nil
					}
					restoreNeeded = true
					after, err := strictReadDefaultCalendar(ctx, t, "mutable removal after", inbox)
					if err != nil {
						return err
					}
					if after.Present && after.Href != "" {
						t.Errorf("default calendar %s remains after successful mutable removal", after.Href)
						return nil
					}
					attempted, err := strictVerifyDefaultCalendarDelivery(ctx, t)
					if err != nil {
						return err
					}
					if attempted {
						final, err := strictReadDefaultCalendar(ctx, t, "default state after delivery", inbox)
						if err != nil {
							return err
						}
						if final.Present && final.Href != "" {
							t.Errorf("default calendar %s reappeared after server-chosen delivery", final.Href)
						}
					}
					return nil
				},
			},
			{
				ID: "19d.13-same-organizer-in-all-components", Group: "strict-scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					fixture, err := strictCreateSchedulingSourceFixture(ctx, t, "strict-same-organizer")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.CalendarPath)
					masterOrganizer := strictSchedulingAgentProperty("ORGANIZER", fixture.Organizer, "")
					otherOrganizer := strictSchedulingAgentProperty("ORGANIZER", "mailto:other@example.test", "")
					attendee := strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, "")
					createUID := fmt.Sprintf("strict-organizer-create-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
					for _, probe := range []struct {
						name      string
						path      string
						body      []byte
						overwrite bool
					}{
						{name: "create", path: fixtures.JoinPath(fixture.CalendarPath, "invalid-create.ics"), body: strictSchedulingRecurrenceBody(createUID, masterOrganizer, otherOrganizer, attendee, attendee)},
						{name: "overwrite", path: fixture.SourcePath, body: strictSchedulingRecurrenceBody(fixture.UID, masterOrganizer, otherOrganizer, attendee, attendee), overwrite: true},
					} {
						label := "different ORGANIZER " + probe.name
						before := fixture.DeliveryState
						resp, err := strictPutSecondUserSchedulingObject(ctx, t, probe.path, probe.body)
						if err != nil {
							return err
						}
						strictExpectError(t, label, resp, 403, caldavNamespace, "same-organizer-in-all-components")
						after, err := strictDefaultCalendarObjectState(ctx, t)
						if err != nil {
							return err
						}
						strictExpectCalendarObjectState(t, label+" delivery rollback", before, after)
						fixture.DeliveryState = after
						stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: probe.path})
						if err != nil {
							return err
						}
						if probe.overwrite {
							if !strictExpectStatus(t, label+" stored source", stored, 200) {
								continue
							}
							if !ical.EqualUnordered(fixture.SourceBody, stored.Body) {
								t.Errorf("%s: stored source changed after rejected overwrite", label)
							}
						} else if !strictExpectStatus(t, label+" stored target", stored, 404) {
							continue
						}
					}
					return nil
				},
			},
			{
				ID: "19d.14a-inconsistent-schedule-agent", Group: "strict-scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					fixture, err := strictCreateSchedulingSourceFixture(ctx, t, "strict-schedule-agent")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.CalendarPath)
					organizerServer := strictSchedulingAgentProperty("ORGANIZER", fixture.Organizer, "SERVER")
					organizerClient := strictSchedulingAgentProperty("ORGANIZER", fixture.Organizer, "CLIENT")
					attendeeServer := strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, "SERVER")
					attendeeClient := strictSchedulingAgentProperty("ATTENDEE", fixture.Attendee, "CLIENT")
					for variantIndex, variant := range []struct {
						name                               string
						masterOrganizer, overrideOrganizer string
						masterAttendee, overrideAttendee   string
					}{
						{name: "ORGANIZER", masterOrganizer: organizerServer, overrideOrganizer: organizerClient, masterAttendee: attendeeServer, overrideAttendee: attendeeServer},
						{name: "matching ATTENDEE", masterOrganizer: organizerServer, overrideOrganizer: organizerServer, masterAttendee: attendeeServer, overrideAttendee: attendeeClient},
					} {
						createUID := fmt.Sprintf("strict-agent-%d-%x@caldavtest.local", variantIndex, t.Fixtures.RNG().Uint64())
						for _, probe := range []struct {
							name      string
							path      string
							body      []byte
							overwrite bool
						}{
							{name: "create", path: fixtures.JoinPath(fixture.CalendarPath, fmt.Sprintf("invalid-agent-%d-create.ics", variantIndex)), body: strictSchedulingRecurrenceBody(createUID, variant.masterOrganizer, variant.overrideOrganizer, variant.masterAttendee, variant.overrideAttendee)},
							{name: "overwrite", path: fixture.SourcePath, body: strictSchedulingRecurrenceBody(fixture.UID, variant.masterOrganizer, variant.overrideOrganizer, variant.masterAttendee, variant.overrideAttendee), overwrite: true},
						} {
							label := "inconsistent SCHEDULE-AGENT " + variant.name + " " + probe.name
							before := fixture.DeliveryState
							resp, err := strictPutSecondUserSchedulingObject(ctx, t, probe.path, probe.body)
							if err != nil {
								return err
							}
							strictExpectErrorIn(t, label, resp, caldavNamespace, "valid-calendar-data", 403, 409)
							after, err := strictDefaultCalendarObjectState(ctx, t)
							if err != nil {
								return err
							}
							strictExpectCalendarObjectState(t, label+" delivery rollback", before, after)
							fixture.DeliveryState = after
							stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: probe.path})
							if err != nil {
								return err
							}
							if probe.overwrite {
								if !strictExpectStatus(t, label+" stored source", stored, 200) {
									continue
								}
								if !ical.EqualUnordered(fixture.SourceBody, stored.Body) {
									t.Errorf("%s: stored source changed after rejected overwrite", label)
								}
							} else if !strictExpectStatus(t, label+" stored target", stored, 404) {
								continue
							}
						}
					}
					return nil
				},
			},
		},
	})
}
