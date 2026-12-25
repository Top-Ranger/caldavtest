package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

const strictPrivateAttendeeCommentProperty = "X-CALENDARSERVER-ATTENDEE-COMMENT"
const strictPrivateAttendeeCommentDTSTAMP = "X-CALENDARSERVER-DTSTAMP"
const strictPrivateAttendeeCommentRef = "X-CALENDARSERVER-ATTENDEE-REF"

type strictPrivateCommentOrganizerParameter struct {
	name   string
	value  string
	quoted bool
}

type strictPrivateCommentOrganizerProperty struct {
	value      string
	parameters []strictPrivateCommentOrganizerParameter
}

type strictPrivateCommentOrganizerFixture struct {
	batch                 string
	comments              *strictPrivateCommentsFixture
	attendeeHome          string
	organizerHome         string
	attendeeHomeBaseline  map[string]bool
	organizerHomeBaseline map[string]bool
	organizerCalendars    []string
	organizerObjects      []string
	cleaned               bool
}

func strictPrivateCommentOrganizerBatch(fixture *strictPrivateCommentOrganizerFixture) string {
	if fixture.batch != "" {
		return fixture.batch
	}
	return "19k.2"
}

func strictPrivateCommentOrganizerProperties(body []byte, component, name string) []strictPrivateCommentOrganizerProperty {
	lines := ical.Unfold(string(body))
	properties := []strictPrivateCommentOrganizerProperty{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != strings.ToUpper(component) || frame.recurrenceID != "" {
			continue
		}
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
			parts := strictICalSplitUnquoted(lines[i], ':')
			if len(parts) < 2 {
				continue
			}
			nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
			if !strings.EqualFold(strings.TrimSpace(nameAndParameters[0]), name) {
				continue
			}
			property := strictPrivateCommentOrganizerProperty{value: strings.Join(parts[1:], ":")}
			for _, candidate := range nameAndParameters[1:] {
				parameterName, value, ok := strings.Cut(candidate, "=")
				if !ok {
					continue
				}
				value = strings.TrimSpace(value)
				quoted := len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)
				if quoted {
					value = value[1 : len(value)-1]
				}
				property.parameters = append(property.parameters, strictPrivateCommentOrganizerParameter{name: strings.ToUpper(strings.TrimSpace(parameterName)), value: value, quoted: quoted})
			}
			properties = append(properties, property)
		}
	}
	return properties
}

func strictPrivateCommentOrganizerParameters(property strictPrivateCommentOrganizerProperty, name string) []strictPrivateCommentOrganizerParameter {
	parameters := []strictPrivateCommentOrganizerParameter{}
	for _, parameter := range property.parameters {
		if parameter.name == name {
			parameters = append(parameters, parameter)
		}
	}
	return parameters
}

func strictPrivateCommentOrganizerVerify(t *harness.T, label string, body []byte, component, attendee string, source strictPrivateCommentOrganizerProperty, started, ended time.Time, current bool) bool {
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		t.Errorf("%s attendee comment count = %d, want exactly one for the attendee reference", label, len(properties))
		return false
	}
	property := properties[0]
	valid := true
	if property.value != source.value {
		t.Errorf("%s attendee comment value = %q, want %q", label, property.value, source.value)
		valid = false
	}
	stamps := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP)
	if len(stamps) != 1 {
		t.Errorf("%s attendee comment DTSTAMP parameter count = %d, want one", label, len(stamps))
		valid = false
	} else {
		if stamps[0].quoted {
			t.Errorf("%s attendee comment DTSTAMP parameter is quoted, want date-time syntax", label)
			valid = false
		}
		stamp, ok := strictSchedulingMatrixUTC(t, label+" attendee comment DTSTAMP", stamps[0].value)
		valid = valid && ok
		if ok && current && (stamp.Before(started) || stamp.After(ended)) {
			t.Errorf("%s attendee comment DTSTAMP = %s, outside processing window %s..%s", label, stamps[0].value, started.Format("20060102T150405Z"), ended.Format("20060102T150405Z"))
			valid = false
		}
	}
	refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
	if len(refs) != 1 {
		t.Errorf("%s attendee comment ATTENDEE-REF parameter count = %d, want one", label, len(refs))
		valid = false
	} else {
		if !refs[0].quoted {
			t.Errorf("%s attendee comment ATTENDEE-REF parameter is not DQUOTE enclosed", label)
			valid = false
		}
		if refs[0].value != attendee {
			t.Errorf("%s attendee comment ATTENDEE-REF = %q, want %q", label, refs[0].value, attendee)
			valid = false
		}
	}
	available := map[string]int{}
	for _, parameter := range source.parameters {
		name := strings.ToUpper(parameter.name)
		if name == strictPrivateAttendeeCommentDTSTAMP || name == strictPrivateAttendeeCommentRef {
			continue
		}
		available[name+"\x00"+parameter.value]++
	}
	used := map[string]int{}
	singleton := map[string]int{}
	copied := map[string]bool{}
	for _, parameter := range property.parameters {
		if parameter.name == strictPrivateAttendeeCommentDTSTAMP || parameter.name == strictPrivateAttendeeCommentRef {
			continue
		}
		key := parameter.name + "\x00" + parameter.value
		used[key]++
		if used[key] > available[key] {
			t.Errorf("%s attendee comment optional parameter %s=%q was not copied from the scheduling message", label, parameter.name, parameter.value)
			valid = false
		}
		if parameter.name == "ALTREP" || parameter.name == "LANGUAGE" {
			singleton[parameter.name]++
			if singleton[parameter.name] > 1 {
				t.Errorf("%s attendee comment singleton parameter %s occurs %d times", label, parameter.name, singleton[parameter.name])
				valid = false
			}
		}
		copied[parameter.name] = true
	}
	if current {
		names := make([]string, 0, len(copied))
		for name := range copied {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) == 0 {
			t.Notef("%s copied no optional private-comment parameters", label)
		} else {
			t.Notef("%s copied optional private-comment parameters: %s", label, strings.Join(names, ","))
		}
	}
	return valid
}

func strictPrivateCommentOrganizerHomeSnapshot(ctx context.Context, cl *client.Client, home string) (map[string]bool, error) {
	resolved, err := strictSharingResolvePath(cl, "/", home)
	if err != nil {
		return nil, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return nil, &strictPrivateEventsPublicUnavailable{label: "calendar home " + resolved, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("calendar home PROPFIND %s returned HTTP %d", resolved, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("calendar home PROPFIND %s returned malformed XML: %w", resolved, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("calendar home PROPFIND %s root is not DAV:multistatus", resolved)
	}
	state := map[string]bool{}
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(responseNode, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("calendar home %s returned an empty href", resolved)
		}
		candidate, err := strictSharingResolvePath(cl, resolved, href)
		if err != nil {
			return nil, err
		}
		if strictHrefPath(candidate) == strictHrefPath(resolved) {
			continue
		}
		if _, exists := state[candidate]; exists {
			return nil, fmt.Errorf("calendar home %s returned duplicate href %s", resolved, candidate)
		}
		resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200)
		state[candidate] = resourcetype != nil && strictXMLFirst(resourcetype, davNamespace, "collection") != nil
	}
	return state, nil
}

func strictPrivateCommentOrganizerCreateCalendar(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOrganizerFixture, cl *client.Client, home, component string, primary bool) (string, error) {
	batch := strictPrivateCommentOrganizerBatch(fixture)
	name := "strict-private-comments-organizer-" + strings.ToLower(component)
	calendar := fixtures.JoinPath(home, t.Fixtures.Path(name))
	if err := strictNotificationAbsent(ctx, cl, calendar); err != nil {
		return "", err
	}
	body := dav.MkcalendarBody(name, component)
	var response *client.Response
	var err error
	if primary {
		path := strings.TrimPrefix(calendar, "/")
		t.Fixtures.Track(path)
		fixture.comments.calendars = append(fixture.comments.calendars, calendar)
		response, err = t.Fixtures.RequestNoRedirect(ctx, "MKCALENDAR", path, body, nil)
	} else {
		fixture.organizerCalendars = append(fixture.organizerCalendars, calendar)
		response, err = cl.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendar, Body: body, NoRedirect: true})
	}
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, batch+" "+component+" calendar MKCALENDAR", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return "", fmt.Errorf("%s %s calendar returned HTTP %d: %w", batch, component, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s %s calendar MKCALENDAR returned HTTP %d, want 201", batch, component, response.Status)
		return "", fmt.Errorf("%s %s calendar status differs", batch, component)
	}
	return calendar, nil
}

func strictPrivateCommentOrganizerComponents(ctx context.Context, t *harness.T, cl *client.Client, calendar string) (map[string]bool, bool, error) {
	return strictPrivateCommentOrganizerComponentsBatch(ctx, t, cl, calendar, "19k.2")
}

func strictPrivateCommentOrganizerComponentsBatch(ctx context.Context, t *harness.T, cl *client.Client, calendar, batch string) (map[string]bool, bool, error) {
	resolved, err := strictSharingResolvePath(cl, "/", calendar)
	if err != nil {
		return nil, false, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, false, err
	}
	strictNoteStatus(t, batch+" "+resolved+" component discovery", response)
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return nil, false, &strictPrivateEventsPublicUnavailable{label: "component discovery " + resolved, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s component discovery %s returned HTTP %d", batch, resolved, response.Status)
		return nil, false, fmt.Errorf("component discovery status differs")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s component discovery %s returned malformed XML: %v", batch, resolved, err)
		return nil, false, err
	}
	responseNode := strictXMLResponse(root, resolved)
	if responseNode == nil {
		t.Errorf("%s component discovery %s omitted the collection response", batch, resolved)
		return nil, false, fmt.Errorf("component response missing")
	}
	property := strictXMLProperty(responseNode, caldavNamespace, "supported-calendar-component-set", 200)
	if property == nil {
		if strictXMLProperty(responseNode, caldavNamespace, "supported-calendar-component-set", 404) != nil {
			return map[string]bool{}, false, nil
		}
		t.Errorf("%s component discovery %s omitted supported-calendar-component-set", batch, resolved)
		return nil, false, fmt.Errorf("component property missing")
	}
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	if len(components) == 0 {
		t.Errorf("%s component discovery %s returned an empty component set", batch, resolved)
		return nil, false, fmt.Errorf("component set empty")
	}
	return components, true, nil
}

func strictPrivateCommentOrganizerGet(ctx context.Context, t *harness.T, cl *client.Client, path, label string) ([]byte, error) {
	resolved, err := strictSharingResolvePath(cl, "/", path)
	if err != nil {
		return nil, err
	}
	response, err := cl.Do(ctx, client.Request{Method: http.MethodGet, Path: resolved, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s GET status differs", label)
	}
	return response.Body, nil
}

func strictPrivateCommentOrganizerBaseline(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOrganizerFixture, calendar, component, uid, organizer, attendee string) (*strictPrivateCommentsObject, error) {
	batch := strictPrivateCommentOrganizerBatch(fixture)
	absolute := fixtures.JoinPath(calendar, "organizer.ics")
	if err := strictNotificationAbsent(ctx, t.Client2, absolute); err != nil {
		return nil, err
	}
	object := &strictPrivateCommentsObject{component: component, path: strings.TrimPrefix(absolute, "/"), absolute: absolute, uid: uid}
	object.body = strictPrivateCommentsBody(component, uid, organizer, attendee, fixture.comments.namespace)
	fixture.comments.uids[uid] = true
	fixture.organizerObjects = append(fixture.organizerObjects, absolute)
	response, err := t.Client2.Do(ctx, client.Request{Method: http.MethodPut, Path: absolute, Body: object.body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8", "Schedule-Reply": "F"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, batch+" "+component+" organizer baseline PUT", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, 413, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return nil, fmt.Errorf("%s %s organizer baseline PUT returned HTTP %d: %w", batch, component, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s %s organizer baseline PUT returned HTTP %d, want 201", batch, component, response.Status)
		return nil, fmt.Errorf("%s organizer baseline status differs", component)
	}
	stored, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, absolute, batch+" "+component+" organizer baseline")
	if err != nil {
		return nil, err
	}
	if !strictPrivateCommentsVerifyStored(t, batch+" "+component+" organizer baseline", stored, object.body, object, organizer, attendee, nil) {
		return nil, fmt.Errorf("%s organizer baseline validation failed", component)
	}
	object.body = stored
	return object, nil
}

func strictPrivateCommentOrganizerLine(component string, comment strictPrivateCommentValue, update bool) string {
	operation := "initial"
	if update {
		operation = "updated"
	}
	line := strictPrivateCommentProperty + ";LANGUAGE=en;X-FIXTURE=" + comment.fixture
	if !update {
		line += ";ALTREP=\"https://example.test/" + strings.ToLower(component) + "/initial\""
	}
	return line + ";X-FIXTURE-MODE=" + operation + ":" + comment.value
}

func strictPrivateCommentOrganizerUpdatedBody(object *strictPrivateCommentsObject, comment strictPrivateCommentValue, update bool) ([]byte, error) {
	body := object.body
	var err error
	if update {
		body, err = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: object.component}, strictPrivateCommentProperty, "remove", "")
		if err != nil {
			return nil, err
		}
	}
	return strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: object.component}, strictPrivateCommentOrganizerLine(object.component, comment, update))
}

func strictPrivateCommentOrganizerMutate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOrganizerFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, organizer, attendee string, comment strictPrivateCommentValue, update bool) error {
	operation := "add"
	if update {
		operation = "update"
	}
	label := strictPrivateCommentOrganizerBatch(fixture) + " " + attendeeObject.component + " comment " + operation
	updated, err := strictPrivateCommentOrganizerUpdatedBody(attendeeObject, comment, update)
	if err != nil {
		return fmt.Errorf("%s build update: %w", label, err)
	}
	beforeOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer before")
	if err != nil {
		return err
	}
	beforeComments := strictPrivateCommentOrganizerProperties(beforeOrganizer, attendeeObject.component, strictPrivateAttendeeCommentProperty)
	wantBefore := 0
	if update {
		wantBefore = 1
	}
	if len(beforeComments) != wantBefore {
		t.Errorf("%s organizer before comment count = %d, want %d", label, len(beforeComments), wantBefore)
		return fmt.Errorf("%s organizer before state differs", label)
	}
	before, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, label+" before")
	if err != nil {
		return err
	}
	started := time.Now().UTC().Add(-time.Second)
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, attendeeObject.path, updated, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" attendee PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s attendee PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s attendee PUT status differs", label)
	}
	stored, err := strictPrivateCommentsReadStored(ctx, t, attendeeObject, updated, organizer, attendee, &comment, label+" attendee stored")
	if err != nil {
		return err
	}
	after, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, label+" after")
	if err != nil {
		return err
	}
	changes := strictPrivateCommentsDiff(t, fixture.comments, before, after, label)
	if len(changes.added) != 1 {
		t.Errorf("%s produced %d new organizer messages, want exactly one REPLY", label, len(changes.added))
		return fmt.Errorf("%s reply count differs", label)
	}
	href := changes.added[0]
	if !strictPrivateCommentsVerifyReply(t, label+" reply "+href, after[href], attendeeObject, organizer, attendee, &comment) {
		return fmt.Errorf("%s reply validation failed", label)
	}
	sources := strictPrivateCommentOrganizerProperties(after[href], attendeeObject.component, strictPrivateCommentProperty)
	if len(sources) != 1 {
		t.Errorf("%s reply private comment count = %d, want one", label, len(sources))
		return fmt.Errorf("%s reply source differs", label)
	}
	afterOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer after")
	if err != nil {
		return err
	}
	ended := time.Now().UTC().Add(time.Second)
	valid := strictSchedulingMatrixComponentShape(t, label+" organizer stored", afterOrganizer, attendeeObject.component, false)
	valid = strictPrivateCommentsVerifyAddressProperties(t, label+" organizer stored", afterOrganizer, organizerObject, organizer, attendee) && valid
	valid = strictPrivateCommentOrganizerVerify(t, label+" organizer stored", afterOrganizer, attendeeObject.component, attendee, sources[0], started, ended, true) && valid
	if !valid {
		return fmt.Errorf("%s organizer comment validation failed", label)
	}
	attendeeObject.body = stored
	organizerObject.body = afterOrganizer
	return nil
}

func strictPrivateCommentOrganizerDeleteVerified(ctx context.Context, cl *client.Client, path, label string) error {
	resolved, err := strictSharingResolvePath(cl, "/", path)
	if err != nil {
		return err
	}
	response, err := cl.Do(ctx, client.Request{Method: "DELETE", Path: resolved, Headers: map[string]string{"Schedule-Reply": "F"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
		return fmt.Errorf("%s DELETE returned HTTP %d", label, response.Status)
	}
	check, err := cl.Do(ctx, client.Request{Method: http.MethodGet, Path: resolved, NoRedirect: true})
	if err != nil {
		return err
	}
	if check.Status == http.StatusNotFound {
		return nil
	}
	probe, probeErr := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if probeErr == nil && probe.Status == http.StatusNotFound {
		return nil
	}
	probeStatus := 0
	if probe != nil {
		probeStatus = probe.Status
	}
	return fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d (%v)", label, check.Status, probeStatus, probeErr)
}

func strictPrivateCommentOrganizerCleanup(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOrganizerFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	record(strictPrivateCommentsCleanup(ctx, t, fixture.comments, label+" attendee and Inbox"))
	for i := len(fixture.organizerObjects) - 1; i >= 0; i-- {
		record(strictPrivateCommentOrganizerDeleteVerified(ctx, t.Client2, fixture.organizerObjects[i], label+" organizer object "+fixture.organizerObjects[i]))
	}
	for i := len(fixture.organizerCalendars) - 1; i >= 0; i-- {
		record(strictPrivateCommentOrganizerDeleteVerified(ctx, t.Client2, fixture.organizerCalendars[i], label+" organizer calendar "+fixture.organizerCalendars[i]))
	}
	attendeeHome, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, fixture.attendeeHome)
	record(err)
	if err == nil && !reflect.DeepEqual(attendeeHome, fixture.attendeeHomeBaseline) {
		t.Notef("%s attendee calendar home differs from its original baseline", label)
		record(fmt.Errorf("%s attendee calendar home baseline differs", label))
	}
	organizerHome, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, fixture.organizerHome)
	record(err)
	if err == nil && !reflect.DeepEqual(organizerHome, fixture.organizerHomeBaseline) {
		t.Notef("%s organizer calendar home differs from its original baseline", label)
		record(fmt.Errorf("%s organizer calendar home baseline differs", label))
	}
	return first
}

func strictPrivateCommentOrganizerSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.2 initial organizer state snapshot: %v", err)
	return err
}

func strictPrivateCommentOrganizerRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.2 second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" || inbox == "" || home == "" {
		return fmt.Errorf("19k.2 organizer address, Inbox, or calendar home is unavailable: %w", fixtures.ErrUnsupported)
	}
	inbox, err = strictSharingResolvePath(t.Client2, "/", inbox)
	if err != nil {
		return err
	}
	home, err = strictSharingResolvePath(t.Client2, "/", home)
	if err != nil {
		return err
	}
	attendeeHome, err := strictSharingResolvePath(t.Client, "/", t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	initialInbox, err := strictPrivateCommentsSnapshot(ctx, t.Client2, inbox)
	if err != nil {
		return strictPrivateCommentOrganizerSetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentOrganizerSetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, home)
	if err != nil {
		return strictPrivateCommentOrganizerSetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.2", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	fixture := &strictPrivateCommentOrganizerFixture{comments: comments, attendeeHome: attendeeHome, organizerHome: home, attendeeHomeBaseline: attendeeBaseline, organizerHomeBaseline: organizerBaseline}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentOrganizerCleanup(cleanupCtx, t, fixture, "19k.2 deferred cleanup"); err != nil {
			t.Notef("19k.2 deferred cleanup: %v", err)
		}
	}()
	ran := 0
	for _, component := range []string{"VEVENT", "VTODO"} {
		organizerCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, fixture, t.Client2, home, component, false)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.2 %s organizer calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, fixture, t.Client, attendeeHome, component, true)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.2 %s attendee calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		organizerComponents, organizerPresent, err := strictPrivateCommentOrganizerComponents(ctx, t, t.Client2, organizerCalendar)
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		attendeeComponents, attendeePresent, err := strictPrivateCommentsCalendarComponentsBatch(ctx, t, attendeeCalendar, "19k.2")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if organizerPresent && !organizerComponents[component] || attendeePresent && !attendeeComponents[component] {
			t.Notef("19k.2 %s variants skipped: component is not advertised on both calendars", component)
			continue
		}
		uid := t.Fixtures.Path("strict-private-comments-organizer-"+strings.ToLower(component)) + "@caldavtest.local"
		organizerObject, err := strictPrivateCommentOrganizerBaseline(ctx, t, fixture, organizerCalendar, component, uid, organizer, comments.attendee)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.2 %s organizer baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeObject, err := strictPrivateCommentsBaselineWithUID(ctx, t, comments, attendeeCalendar, component, uid)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.2 %s attendee baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		add := strictPrivateCommentValue{value: "Initial private comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentOrganizerMutate(ctx, t, fixture, attendeeObject, organizerObject, organizer, comments.attendee, add, false); err != nil {
			return err
		}
		update := strictPrivateCommentValue{value: "Updated private comment for " + component + " with more detail", fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentOrganizerMutate(ctx, t, fixture, attendeeObject, organizerObject, organizer, comments.attendee, update, true); err != nil {
			return err
		}
		ran++
	}
	if ran == 0 {
		return fmt.Errorf("19k.2 no VEVENT or VTODO organizer comment profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentOrganizerCleanup(ctx, t, fixture, "19k.2 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	t.Notef("19k.2 completed organizer comment creation and update validation for %d component profiles with baseline-preserving cleanup", ran)
	return nil
}
