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
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictPrivateCommentProperty = "X-CALENDARSERVER-PRIVATE-COMMENT"

type strictPrivateCommentValue struct {
	value   string
	fixture string
}

type strictPrivateCommentsObject struct {
	component string
	path      string
	absolute  string
	uid       string
	body      []byte
}

type strictPrivateCommentsFixture struct {
	batch        string
	organizer    string
	attendee     string
	namespace    string
	inbox        string
	initialInbox map[string][]byte
	trackedInbox map[string]bool
	uids         map[string]bool
	objects      []string
	calendars    []string
	cleaned      bool
}

func strictPrivateCommentsRequired(f *discovery.Features) bool {
	return f.HasCalendar && f.CalendarHome != "" && f.HasSecondUser && len(f.CalendarUserAddresses) > 0 && f.DAVTokens["calendarserver-private-comments"]
}

func strictPrivateCommentsBatch(fixture *strictPrivateCommentsFixture) string {
	if fixture.batch != "" {
		return fixture.batch
	}
	return "19k.1"
}

func strictPrivateCommentsReplyComponent(component string) bool {
	return component == "VEVENT" || component == "VTODO"
}

func strictPrivateCommentsSetupError(err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return fmt.Errorf("%v: %w", err, fixtures.ErrUnsupported)
	}
	return err
}

func strictPrivateCommentsOptions(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.Options(ctx, strings.TrimPrefix(path, "/"))
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" OPTIONS", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s OPTIONS returned HTTP %d", label, response.Status)
		return fmt.Errorf("%s OPTIONS status differs", label)
	}
	if !strictHeaderToken(response.Headers, "DAV", "calendarserver-private-comments") {
		t.Errorf("%s OPTIONS omitted DAV token calendarserver-private-comments", label)
		return fmt.Errorf("%s OPTIONS token missing", label)
	}
	return nil
}

func strictPrivateCommentsSnapshot(ctx context.Context, cl *client.Client, collection string) (map[string][]byte, error) {
	return strictPrivateCommentsSnapshotLabel(ctx, cl, collection, "organizer Inbox")
}

func strictPrivateCommentsSnapshotLabel(ctx context.Context, cl *client.Client, collection, label string) (map[string][]byte, error) {
	state := map[string][]byte{}
	resolved, err := strictSharingResolvePath(cl, "/", collection)
	if err != nil {
		return nil, err
	}
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return nil, &strictPrivateEventsPublicUnavailable{label: label + " " + resolved, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s PROPFIND %s returned HTTP %d", label, resolved, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s PROPFIND %s returned malformed XML: %w", label, resolved, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("%s PROPFIND %s root is not DAV:multistatus", label, resolved)
	}
	members := map[string]bool{}
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(responseNode, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("%s %s returned an empty href", label, resolved)
		}
		candidate, err := strictSharingResolvePath(cl, resolved, href)
		if err != nil {
			return nil, err
		}
		if strictHrefPath(candidate) == strictHrefPath(resolved) {
			continue
		}
		if resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200); resourcetype != nil && strictXMLFirst(resourcetype, davNamespace, "collection") != nil {
			continue
		}
		if members[candidate] {
			return nil, fmt.Errorf("%s %s returned duplicate href %s", label, resolved, candidate)
		}
		members[candidate] = true
	}
	paths := make([]string, 0, len(members))
	for href := range members {
		paths = append(paths, href)
	}
	sort.Strings(paths)
	for _, href := range paths {
		message, err := cl.Do(ctx, client.Request{Method: http.MethodGet, Path: href, NoRedirect: true})
		if err != nil {
			return nil, err
		}
		if message.Status == http.StatusForbidden || message.Status == http.StatusNotFound {
			return nil, &strictPrivateEventsPublicUnavailable{label: label + " message " + href, status: message.Status}
		}
		if message.Status != http.StatusOK {
			return nil, fmt.Errorf("%s message GET %s returned HTTP %d", label, href, message.Status)
		}
		state[href] = append([]byte(nil), message.Body...)
	}
	return state, nil
}

func strictPrivateCommentsOperationalSnapshot(ctx context.Context, t *harness.T, fixture *strictPrivateCommentsFixture, label string) (map[string][]byte, error) {
	state, err := strictPrivateCommentsSnapshot(ctx, t.Client2, fixture.inbox)
	if err != nil {
		t.Errorf("%s organizer Inbox snapshot: %v", label, err)
		return nil, err
	}
	return state, nil
}

func strictPrivateCommentsDiff(t *harness.T, fixture *strictPrivateCommentsFixture, before, after map[string][]byte, label string) strictForceSendChanges {
	changes := strictForceSendDiff(t, before, after, func(href string) {
		fixture.trackedInbox[href] = true
	})
	if len(changes.changed) != 0 || len(changes.removed) != 0 {
		t.Errorf("%s changed or removed preexisting organizer messages: changed=%q removed=%q", label, changes.changed, changes.removed)
	}
	return changes
}

func strictPrivateCommentsBody(component, uid, organizer, attendee, namespace string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//strict private comments//EN",
		"X-FIXTURE-RUN:" + namespace,
		"BEGIN:" + component,
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260202T090000Z",
	}
	if component == "VEVENT" {
		lines = append(lines, "DTEND:20260202T100000Z")
	} else if component == "VTODO" {
		lines = append(lines, "DUE:20260202T100000Z", "PRIORITY:5")
	}
	lines = append(lines,
		"ORGANIZER:"+organizer,
		"ATTENDEE;PARTSTAT=NEEDS-ACTION;RSVP=FALSE:"+attendee,
		"SEQUENCE:0",
		"SUMMARY:Private comment "+component+" baseline",
		"END:"+component,
		"END:VCALENDAR",
	)
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateCommentLine(value strictPrivateCommentValue) string {
	return strictPrivateCommentProperty + ";LANGUAGE=en;X-FIXTURE=" + value.fixture + ":" + value.value
}

func strictPrivateCommentsComponentProperties(body []byte, component, name string) []strictICalProperty {
	return strictSchedulingMatrixProperties(body, component, name)
}

func strictPrivateCommentsVerifyComment(t *harness.T, label string, body []byte, component string, want *strictPrivateCommentValue) bool {
	properties := strictPrivateCommentsComponentProperties(body, component, strictPrivateCommentProperty)
	if want == nil {
		if len(properties) != 0 {
			t.Errorf("%s private comment count = %d, want none", label, len(properties))
			return false
		}
		return true
	}
	valid := true
	if len(properties) != 1 {
		t.Errorf("%s private comment count = %d, want one", label, len(properties))
		return false
	}
	property := properties[0]
	if property.Value != want.value {
		t.Errorf("%s private comment value = %q, want %q", label, property.Value, want.value)
		valid = false
	}
	if !strings.EqualFold(property.Parameters["LANGUAGE"], "en") {
		t.Errorf("%s private comment LANGUAGE = %q, want en", label, property.Parameters["LANGUAGE"])
		valid = false
	}
	if !strings.EqualFold(property.Parameters["X-FIXTURE"], want.fixture) {
		t.Errorf("%s private comment X-FIXTURE = %q, want %s", label, property.Parameters["X-FIXTURE"], want.fixture)
		valid = false
	}
	return valid
}

func strictPrivateCommentsVerifyAddressProperties(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, attendee string, expectedPartstat ...string) bool {
	partstat := "NEEDS-ACTION"
	if len(expectedPartstat) != 0 {
		partstat = expectedPartstat[0]
	}
	valid := true
	if values := strictPrivateCommentsComponentProperties(body, object.component, "UID"); len(values) != 1 || values[0].Value != object.uid {
		t.Errorf("%s UID values = %+v, want %s", label, values, object.uid)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(body, object.component, "ORGANIZER"); len(values) != 1 || !strings.EqualFold(values[0].Value, organizer) {
		t.Errorf("%s ORGANIZER values = %+v, want %s", label, values, organizer)
		valid = false
	}
	attendees := strictPrivateCommentsComponentProperties(body, object.component, "ATTENDEE")
	if object.component == "VTODO" {
		matches := 0
		for _, candidate := range attendees {
			if !strings.EqualFold(candidate.Value, attendee) {
				continue
			}
			matches++
			if partstat != "" && !strings.EqualFold(candidate.Parameters["PARTSTAT"], partstat) {
				t.Errorf("%s ATTENDEE PARTSTAT = %q, want %s", label, candidate.Parameters["PARTSTAT"], partstat)
				valid = false
			}
		}
		if matches != 1 {
			t.Errorf("%s ATTENDEE values = %+v, want exactly one matching respondent %s; additional VTODO attendees are allowed", label, attendees, attendee)
			valid = false
		}
	} else if len(attendees) != 1 || !strings.EqualFold(attendees[0].Value, attendee) {
		t.Errorf("%s ATTENDEE values = %+v, want only %s", label, attendees, attendee)
		valid = false
	} else if partstat != "" && !strings.EqualFold(attendees[0].Parameters["PARTSTAT"], partstat) {
		t.Errorf("%s ATTENDEE PARTSTAT = %q, want %s", label, attendees[0].Parameters["PARTSTAT"], partstat)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(body, object.component, "DTSTAMP"); len(values) != 1 {
		t.Errorf("%s DTSTAMP count = %d, want one", label, len(values))
		valid = false
	} else {
		_, ok := strictSchedulingMatrixUTC(t, label+" DTSTAMP", values[0].Value)
		valid = valid && ok
	}
	return valid
}

func strictPrivateCommentsVerifyStored(t *harness.T, label string, body, expected []byte, object *strictPrivateCommentsObject, organizer, attendee string, comment *strictPrivateCommentValue, expectedPartstat ...string) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, object.component, false)
	if versions := strictSchedulingMatrixTopLevelProperties(body, "VERSION"); len(versions) != 1 || versions[0].Value != "2.0" {
		t.Errorf("%s VERSION values = %+v, want one 2.0", label, versions)
		valid = false
	}
	if prodid := strictSchedulingMatrixTopLevelProperties(body, "PRODID"); len(prodid) != 1 || strings.TrimSpace(prodid[0].Value) == "" {
		t.Errorf("%s PRODID values = %+v, want one nonempty value", label, prodid)
		valid = false
	}
	valid = strictPrivateCommentsVerifyAddressProperties(t, label, body, object, organizer, attendee, expectedPartstat...) && valid
	valid = strictPrivateCommentsVerifyComment(t, label, body, object.component, comment) && valid
	want, err := strictPrivateEventsCanonical(expected)
	if err != nil {
		t.Errorf("%s expected fixture is invalid: %v", label, err)
		return false
	}
	got, err := strictPrivateEventsCanonical(body)
	if err != nil {
		t.Errorf("%s stored data is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	if got != want {
		t.Errorf("%s stored hierarchical data differs from the actual fixture", label)
		valid = false
	}
	return valid
}

func strictPrivateCommentsVerifyReply(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, attendee string, comment *strictPrivateCommentValue, expectedPartstat ...string) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, object.component, true)
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
		t.Errorf("%s METHOD values = %+v, want one REPLY", label, methods)
		valid = false
	}
	if versions := strictSchedulingMatrixTopLevelProperties(body, "VERSION"); len(versions) != 1 || versions[0].Value != "2.0" {
		t.Errorf("%s VERSION values = %+v, want one 2.0", label, versions)
		valid = false
	}
	if prodid := strictSchedulingMatrixTopLevelProperties(body, "PRODID"); len(prodid) != 1 || strings.TrimSpace(prodid[0].Value) == "" {
		t.Errorf("%s PRODID values = %+v, want one nonempty value", label, prodid)
		valid = false
	}
	valid = strictPrivateCommentsVerifyAddressProperties(t, label, body, object, organizer, attendee, expectedPartstat...) && valid
	valid = strictPrivateCommentsVerifyComment(t, label, body, object.component, comment) && valid
	if object.component == "VTODO" {
		statuses := strictPrivateCommentsComponentProperties(body, "VTODO", "REQUEST-STATUS")
		if len(statuses) == 0 {
			t.Errorf("%s VTODO REPLY omitted required REQUEST-STATUS", label)
			valid = false
		}
		for _, status := range statuses {
			class, ok := strictITIPStatusClass(status.Value)
			parts := strings.SplitN(status.Value, ";", 2)
			if !ok || class != '2' || len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
				t.Errorf("%s VTODO REQUEST-STATUS = %q, want successful status with text", label, status.Value)
				valid = false
			}
		}
	}
	return valid
}

func strictPrivateCommentsReadStored(ctx context.Context, t *harness.T, object *strictPrivateCommentsObject, expected []byte, organizer, attendee string, comment *strictPrivateCommentValue, label string, expectedPartstat ...string) ([]byte, error) {
	response, err := t.Fixtures.GET(ctx, object.path)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" stored GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s stored GET returned HTTP %d", label, response.Status)
		return nil, fmt.Errorf("%s stored GET status differs", label)
	}
	if !strictPrivateCommentsVerifyStored(t, label, response.Body, expected, object, organizer, attendee, comment, expectedPartstat...) {
		return nil, fmt.Errorf("%s stored validation failed", label)
	}
	return response.Body, nil
}

func strictPrivateCommentsCalendarComponents(ctx context.Context, t *harness.T, calendar string) (map[string]bool, bool, error) {
	return strictPrivateCommentsCalendarComponentsBatch(ctx, t, calendar, "19k.1")
}

func strictPrivateCommentsCalendarComponentsBatch(ctx context.Context, t *harness.T, calendar, batch string) (map[string]bool, bool, error) {
	absolute := "/" + strings.TrimPrefix(calendar, "/")
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", calendar, dav.PropfindBody(false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return nil, false, err
	}
	strictNoteStatus(t, batch+" "+absolute+" component discovery", response)
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return nil, false, &strictPrivateEventsPublicUnavailable{label: "component discovery " + absolute, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s component discovery %s returned HTTP %d", batch, absolute, response.Status)
		return nil, false, fmt.Errorf("component discovery status differs")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s component discovery %s returned malformed XML: %v", batch, absolute, err)
		return nil, false, err
	}
	responseNode := strictXMLResponse(root, absolute)
	if responseNode == nil {
		t.Errorf("%s component discovery %s omitted the collection response", batch, absolute)
		return nil, false, fmt.Errorf("component response missing")
	}
	property := strictXMLProperty(responseNode, caldavNamespace, "supported-calendar-component-set", 200)
	if property == nil {
		if strictXMLProperty(responseNode, caldavNamespace, "supported-calendar-component-set", 404) != nil {
			return map[string]bool{}, false, nil
		}
		t.Errorf("%s component discovery %s omitted supported-calendar-component-set", batch, absolute)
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
		t.Errorf("%s component discovery %s returned an empty component set", batch, absolute)
		return nil, false, fmt.Errorf("component set empty")
	}
	return components, true, nil
}

func strictPrivateCommentsBaseline(ctx context.Context, t *harness.T, fixture *strictPrivateCommentsFixture, calendar, component string) (*strictPrivateCommentsObject, error) {
	return strictPrivateCommentsBaselineWithUID(ctx, t, fixture, calendar, component, "")
}

func strictPrivateCommentsBaselineWithUID(ctx context.Context, t *harness.T, fixture *strictPrivateCommentsFixture, calendar, component, uid string) (*strictPrivateCommentsObject, error) {
	batch := strictPrivateCommentsBatch(fixture)
	absolute := fixtures.JoinPath(calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
		return nil, err
	}
	if uid == "" {
		uid = t.Fixtures.Path("strict-private-comments-"+strings.ToLower(component)) + "@caldavtest.local"
	}
	fixture.uids[uid] = true
	object := &strictPrivateCommentsObject{component: component, path: strings.TrimPrefix(absolute, "/"), absolute: absolute, uid: uid}
	object.body = strictPrivateCommentsBody(component, uid, fixture.organizer, fixture.attendee, fixture.namespace)
	t.Fixtures.Track(object.path)
	fixture.objects = append(fixture.objects, object.absolute)
	before, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture, batch+" "+component+" baseline before")
	if err != nil {
		return nil, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, object.path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, batch+" "+component+" baseline PUT", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, 413, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return nil, fmt.Errorf("%s %s baseline PUT returned HTTP %d: %w", batch, component, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s %s baseline PUT returned HTTP %d, want 201", batch, component, response.Status)
		return nil, fmt.Errorf("%s baseline PUT status differs", component)
	}
	stored, err := strictPrivateCommentsReadStored(ctx, t, object, object.body, fixture.organizer, fixture.attendee, nil, batch+" "+component+" baseline")
	if err != nil {
		return nil, err
	}
	object.body = stored
	after, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture, batch+" "+component+" baseline after")
	if err != nil {
		return nil, err
	}
	changes := strictPrivateCommentsDiff(t, fixture, before, after, batch+" "+component+" baseline")
	if len(changes.added) > 1 {
		t.Errorf("%s %s baseline produced %d normal messages, want zero or one", batch, component, len(changes.added))
		return nil, fmt.Errorf("%s baseline message count differs", component)
	}
	for _, href := range changes.added {
		if !strictPrivateCommentsVerifyReply(t, batch+" "+component+" initial normal reply "+href, after[href], object, fixture.organizer, fixture.attendee, nil) {
			return nil, fmt.Errorf("%s initial normal reply validation failed", component)
		}
	}
	if len(changes.added) == 0 {
		t.Notef("%s %s baseline produced no initial normal reply; comment-driven replies remain independently measured", batch, component)
	}
	return object, nil
}

func strictPrivateCommentsMutate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentsFixture, object *strictPrivateCommentsObject, comment strictPrivateCommentValue, update bool) error {
	operation := "add"
	if update {
		operation = "update"
	}
	label := "19k.1 " + object.component + " comment " + operation + "-" + strings.ToLower(object.component)
	var updated []byte
	var err error
	if update {
		updated, err = strictAllowedChangeEditProperty(object.body, strictAllowedChangeTarget{component: object.component}, strictPrivateCommentProperty, "modify", comment.value)
	} else {
		updated, err = strictAgentInsertPropertyLine(object.body, strictAllowedChangeTarget{component: object.component}, strictPrivateCommentLine(comment))
	}
	if err != nil {
		return fmt.Errorf("%s build update: %w", label, err)
	}
	before, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture, label+" before")
	if err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, object.path, updated, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s PUT status differs", label)
	}
	stored, err := strictPrivateCommentsReadStored(ctx, t, object, updated, fixture.organizer, fixture.attendee, &comment, label+" stored")
	if err != nil {
		return err
	}
	object.body = stored
	after, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture, label+" after")
	if err != nil {
		return err
	}
	changes := strictPrivateCommentsDiff(t, fixture, before, after, label)
	if len(changes.added) != 1 {
		t.Errorf("%s produced %d new organizer messages, want exactly one REPLY", label, len(changes.added))
		return fmt.Errorf("%s reply count differs", label)
	}
	href := changes.added[0]
	if !strictPrivateCommentsVerifyReply(t, label+" reply "+href, after[href], object, fixture.organizer, fixture.attendee, &comment) {
		return fmt.Errorf("%s reply validation failed", label)
	}
	return nil
}

func strictPrivateCommentsContainsUID(body []byte, uids map[string]bool, namespace string) bool {
	text := string(body)
	if namespace != "" && strings.Contains(text, namespace) {
		return true
	}
	for uid := range uids {
		if strings.Contains(text, uid) {
			return true
		}
	}
	return false
}

func strictPrivateCommentsCleanup(ctx context.Context, t *harness.T, fixture *strictPrivateCommentsFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for i := len(fixture.objects) - 1; i >= 0; i-- {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.objects[i], label+" attendee object "+fixture.objects[i]))
	}
	for i := len(fixture.calendars) - 1; i >= 0; i-- {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.calendars[i], label+" attendee calendar "+fixture.calendars[i]))
	}
	current, err := strictPrivateCommentsSnapshot(ctx, t.Client2, fixture.inbox)
	record(err)
	if err == nil {
		paths := make([]string, 0, len(current))
		for href := range current {
			paths = append(paths, href)
		}
		sort.Strings(paths)
		for _, href := range paths {
			if _, baseline := fixture.initialInbox[href]; baseline {
				continue
			}
			if !fixture.trackedInbox[href] && !strictPrivateCommentsContainsUID(current[href], fixture.uids, fixture.namespace) {
				continue
			}
			record(strictSharingDeleteVerified(ctx, t.Client2, href, label+" organizer message "+href))
		}
	}
	after, err := strictPrivateCommentsSnapshot(ctx, t.Client2, fixture.inbox)
	record(err)
	if err == nil && !reflect.DeepEqual(after, fixture.initialInbox) {
		t.Errorf("%s organizer Inbox differs from its original baseline after cleanup", label)
		record(fmt.Errorf("%s organizer Inbox baseline differs", label))
	}
	return first
}

func strictPrivateCommentsRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.1 second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" || inbox == "" {
		return fmt.Errorf("19k.1 organizer address or Inbox is unavailable: %w", fixtures.ErrUnsupported)
	}
	inbox, err = strictSharingResolvePath(t.Client2, "/", inbox)
	if err != nil {
		return err
	}
	initialInbox, err := strictPrivateCommentsSnapshot(ctx, t.Client2, inbox)
	if err != nil {
		var unavailable *strictPrivateEventsPublicUnavailable
		if errors.As(err, &unavailable) {
			return strictPrivateCommentsSetupError(err)
		}
		t.Errorf("19k.1 initial organizer Inbox snapshot: %v", err)
		return err
	}
	fixture := &strictPrivateCommentsFixture{
		organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox,
		initialInbox: initialInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{},
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentsCleanup(cleanupCtx, t, fixture, "19k.1 deferred cleanup"); err != nil {
			t.Notef("19k.1 deferred cleanup: %v", err)
		}
	}()
	t.Notef("19k.1 frozen RFC 2446 REPLY and private-comment property matrices intersect only for VEVENT and VTODO; VJOURNAL REPLY is not allowed and VFREEBUSY does not allow the property")
	t.Notef("19k.1 RFC 2446 VTODO REPLY permits 1+ ATTENDEE despite §3.2's one-attendee prose; additional attendees are allowed with exactly one matching respondent, and the table's anomalous UID wording is recorded while preserving the original UID")
	if err := strictPrivateCommentsOptions(ctx, t, t.Feats.CalendarHome, "19k.1 calendar home"); err != nil {
		return err
	}
	ran := 0
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !strictPrivateCommentsReplyComponent(component) {
			continue
		}
		calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-private-comments-"+strings.ToLower(component)), "/")
		if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-private-comments-"+strings.ToLower(component), component); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.1 %s calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		fixture.calendars = append(fixture.calendars, "/"+calendar)
		if err := strictPrivateCommentsOptions(ctx, t, "/"+calendar, "19k.1 "+component+" collection"); err != nil {
			return err
		}
		components, present, err := strictPrivateCommentsCalendarComponents(ctx, t, calendar)
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if present && !components[component] {
			t.Notef("19k.1 %s variants skipped: component is not advertised", component)
			continue
		}
		object, err := strictPrivateCommentsBaseline(ctx, t, fixture, calendar, component)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.1 %s baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		if err := strictPrivateCommentsOptions(ctx, t, object.absolute, "19k.1 "+component+" object"); err != nil {
			return err
		}
		add := strictPrivateCommentValue{value: "Initial private comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentsMutate(ctx, t, fixture, object, add, false); err != nil {
			return err
		}
		update := strictPrivateCommentValue{value: "Updated private comment for " + component + " with more detail", fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentsMutate(ctx, t, fixture, object, update, true); err != nil {
			return err
		}
		ran++
	}
	if ran == 0 {
		return fmt.Errorf("19k.1 no VEVENT or VTODO private-comment profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentsCleanup(ctx, t, fixture, "19k.1 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	t.Notef("19k.1 completed comment addition and update REPLY validation for %d component profiles with baseline-preserving cleanup", ran)
	return nil
}

func registerPrivateComments(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "private-comments",
		Cases: []harness.Case{
			{
				ID: "19k.1-attendee-private-comment-reply", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentsRun,
			},
			{
				ID: "19k.2-organizer-attendee-comment", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentOrganizerRun,
			},
			{
				ID: "19k.3-comment-clearing-attendee-removal", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentClearingRun,
			},
			{
				ID: "19k.3a-no-no-state", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentNoNoRun,
			},
			{
				ID: "19k.4-forged-duplicate-comments", Group: "private-comments", Kind: harness.Negative,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentForgeryRun,
			},
			{
				ID: "19k.5-server-output-validation", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentsRequired,
				SkipDetail: "calendar access, calendar home, second user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentOutputRun,
			},
			{
				ID: "19k.6-recurring-multi-component-mapping", Group: "private-comments", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-comments"}, RequiresFunc: strictPrivateCommentMappingRequired,
				SkipDetail: "calendar access, calendar home, second or third user, primary calendar user address, or calendarserver-private-comments not advertised",
				Run:        strictPrivateCommentMappingRun,
			},
		},
	})
}
