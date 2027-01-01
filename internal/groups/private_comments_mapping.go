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
	"caldavtest/internal/ical"
)

const strictPrivateCommentMappingOverrideOne = "20260203T090000Z"
const strictPrivateCommentMappingOverrideTwo = "20260204T090000Z"

type strictPrivateCommentMappingTarget struct {
	component    string
	recurrenceID string
	name         string
}

type strictPrivateCommentMappingComment struct {
	target     strictPrivateCommentMappingTarget
	respondent string
	value      string
	fixture    string
}

type strictPrivateCommentMappingResource struct {
	cl   *client.Client
	path string
}

type strictPrivateCommentMappingProfile struct {
	component    string
	uid          string
	organizer    *strictPrivateCommentsObject
	attendee     *strictPrivateCommentsObject
	third        *strictPrivateCommentsObject
	commentState map[string]string
}

type strictPrivateCommentMappingFixture struct {
	comments          *strictPrivateCommentsFixture
	thirdAddress      string
	attendeeHome      string
	organizerHome     string
	thirdHome         string
	attendeeBaseline  map[string]bool
	organizerBaseline map[string]bool
	thirdBaseline     map[string]bool
	objects           []strictPrivateCommentMappingResource
	calendars         []strictPrivateCommentMappingResource
	cleaned           bool
}

func strictPrivateCommentMappingRequired(f *discovery.Features) bool {
	return strictPrivateCommentsRequired(f) && f.HasThirdUser
}

func strictPrivateCommentMappingTargets(component string, includeNew bool) []strictPrivateCommentMappingTarget {
	targets := []strictPrivateCommentMappingTarget{
		{component: component, name: "master"},
		{component: component, recurrenceID: strictPrivateCommentMappingOverrideOne, name: "override-one"},
	}
	if includeNew {
		targets = append(targets, strictPrivateCommentMappingTarget{component: component, recurrenceID: strictPrivateCommentMappingOverrideTwo, name: "override-two"})
	}
	return targets
}

func strictPrivateCommentMappingTargetFor(component, recurrenceID string) strictPrivateCommentMappingTarget {
	for _, target := range strictPrivateCommentMappingTargets(component, true) {
		if target.recurrenceID == recurrenceID {
			return target
		}
	}
	return strictPrivateCommentMappingTarget{component: component, recurrenceID: recurrenceID, name: "unknown"}
}

func strictPrivateCommentMappingStart(target strictPrivateCommentMappingTarget) string {
	if target.recurrenceID != "" {
		return target.recurrenceID
	}
	return "20260202T090000Z"
}

func strictPrivateCommentMappingSummary(target strictPrivateCommentMappingTarget) string {
	return "Private comment mapping " + target.component + " " + target.name
}

func strictPrivateCommentMappingBody(component, uid, organizer, namespace, role string, attendees []string, includeNew bool) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//strict private comment mapping//EN",
		"X-FIXTURE-RUN:" + namespace,
		"X-FIXTURE-ROLE:" + role,
	}
	for _, target := range strictPrivateCommentMappingTargets(component, includeNew) {
		start, _ := time.Parse("20060102T150405Z", strictPrivateCommentMappingStart(target))
		lines = append(lines, "BEGIN:"+component, "UID:"+uid, "DTSTAMP:20260101T000000Z")
		if target.recurrenceID != "" {
			lines = append(lines, "RECURRENCE-ID:"+target.recurrenceID)
		}
		lines = append(lines, "DTSTART:"+start.Format("20060102T150405Z"))
		if component == "VEVENT" {
			lines = append(lines, "DTEND:"+start.Add(time.Hour).Format("20060102T150405Z"))
		} else {
			lines = append(lines, "DUE:"+start.Add(time.Hour).Format("20060102T150405Z"), "PRIORITY:5")
		}
		if target.recurrenceID == "" {
			lines = append(lines, "RRULE:FREQ=DAILY;COUNT=4")
		}
		lines = append(lines, "ORGANIZER:"+organizer)
		for _, attendee := range attendees {
			lines = append(lines, "ATTENDEE;PARTSTAT=NEEDS-ACTION;RSVP=FALSE:"+attendee)
		}
		lines = append(lines, "SEQUENCE:0", "SUMMARY:"+strictPrivateCommentMappingSummary(target), "END:"+component)
	}
	lines = append(lines, "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictPrivateCommentMappingComments(component, respondent, flavor string) []strictPrivateCommentMappingComment {
	comments := []strictPrivateCommentMappingComment{}
	for _, target := range strictPrivateCommentMappingTargets(component, true) {
		comments = append(comments, strictPrivateCommentMappingComment{
			target: target, respondent: respondent,
			value:   flavor + " " + target.name + " comment for " + component,
			fixture: "mapping-" + flavor + "-" + target.name + "-" + strings.ToLower(component),
		})
	}
	return comments
}

func strictPrivateCommentMappingAddComments(body []byte, comments []strictPrivateCommentMappingComment) ([]byte, error) {
	updated := append([]byte(nil), body...)
	for _, comment := range comments {
		line := strictPrivateCommentProperty + ";LANGUAGE=en;X-FIXTURE=" + comment.fixture + ":" + comment.value
		var err error
		updated, err = strictAgentInsertPropertyLine(updated, strictAllowedChangeTarget{component: comment.target.component, recurrenceID: comment.target.recurrenceID}, line)
		if err != nil {
			return nil, err
		}
	}
	return updated, nil
}

func strictPrivateCommentMappingProperties(body []byte, target strictPrivateCommentMappingTarget, name string) []strictPrivateCommentOrganizerProperty {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID})
	if !found {
		return nil
	}
	properties := []strictPrivateCommentOrganizerProperty{}
	depth := 0
	for index := frame.start + 1; index < frame.end; index++ {
		trimmed := strings.TrimSpace(lines[index])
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
		propertyName, _, _ := strictAllowedChangeLineProperty(lines[index])
		if propertyName == strings.ToUpper(name) {
			properties = append(properties, strictPrivateCommentOutputProperty(lines[index]))
		}
	}
	return properties
}

func strictPrivateCommentMappingValues(t *harness.T, label string, body []byte, target strictPrivateCommentMappingTarget, name string) []string {
	properties := strictPrivateCommentMappingProperties(body, target, name)
	values := make([]string, 0, len(properties))
	for _, property := range properties {
		values = append(values, strings.TrimSpace(property.value))
	}
	return values
}

func strictPrivateCommentMappingExpectValues(t *harness.T, label string, body []byte, target strictPrivateCommentMappingTarget, name string, want []string) bool {
	got := strictPrivateCommentMappingValues(t, label, body, target, name)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s %s %s values = %q, want %q", label, target.name, name, got, want)
		return false
	}
	return true
}

func strictPrivateCommentMappingVerifyAddress(t *harness.T, label string, body []byte, target strictPrivateCommentMappingTarget, organizer string, attendees []string, reply bool) bool {
	valid := true
	uids := strictPrivateCommentMappingValues(t, label, body, target, "UID")
	if len(uids) != 1 || uids[0] == "" {
		t.Errorf("%s %s UID values = %q, want one nonempty value", label, target.name, uids)
		valid = false
	}
	if !strictPrivateCommentMappingExpectValues(t, label, body, target, "ORGANIZER", []string{organizer}) {
		valid = false
	}
	properties := strictPrivateCommentMappingProperties(body, target, "ATTENDEE")
	matched := map[string]int{}
	for _, property := range properties {
		for _, attendee := range attendees {
			if strings.EqualFold(strings.TrimSpace(property.value), attendee) {
				matched[attendee]++
			}
		}
	}
	for _, attendee := range attendees {
		if matched[attendee] != 1 {
			t.Errorf("%s %s matching ATTENDEE count for %s = %d, want one", label, target.name, attendee, matched[attendee])
			valid = false
		}
	}
	if reply && target.component == "VEVENT" && len(properties) != 1 {
		t.Errorf("%s %s VEVENT REPLY ATTENDEE count = %d, want one", label, target.name, len(properties))
		valid = false
	}
	if !reply && len(properties) != len(attendees) {
		t.Errorf("%s %s stored ATTENDEE count = %d, want %d", label, target.name, len(properties), len(attendees))
		valid = false
	}
	return valid
}

func strictPrivateCommentMappingVerifyReply(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer string, expected []strictPrivateCommentMappingComment) bool {
	if _, err := strictPrivateEventsCanonical(body); err != nil {
		t.Errorf("%s REPLY is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	valid := strictPrivateCommentOutputValidate(t, label+" REPLY", body)
	if methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD"); len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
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
	if properties := strictICalProperties(body, strictPrivateCommentProperty); len(properties) != len(expected) {
		t.Errorf("%s private comment count = %d, want %d", label, len(properties), len(expected))
		valid = false
	}
	componentCount := 0
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name == object.component {
			componentCount++
		}
		if frame.name == "VEVENT" || frame.name == "VTODO" || frame.name == "VJOURNAL" || frame.name == "VFREEBUSY" {
			if frame.name != object.component {
				t.Errorf("%s REPLY contains crossing component type %s", label, frame.name)
				valid = false
			}
		}
	}
	if componentCount != len(expected) {
		t.Errorf("%s REPLY component count = %d, want %d", label, componentCount, len(expected))
		valid = false
	}
	for _, comment := range expected {
		target := comment.target
		componentLabel := label + " " + target.name
		if count := strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}); count != 1 {
			t.Errorf("%s component count = %d, want one", componentLabel, count)
			valid = false
			continue
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "UID", []string{object.uid}) {
			valid = false
		}
		respondents := []string{comment.respondent}
		if !strictPrivateCommentMappingVerifyAddress(t, componentLabel, body, target, organizer, respondents, true) {
			valid = false
		}
		wantRecurrence := []string{}
		if target.recurrenceID != "" {
			wantRecurrence = []string{target.recurrenceID}
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "RECURRENCE-ID", wantRecurrence) {
			valid = false
		}
		stamps := strictPrivateCommentMappingValues(t, componentLabel, body, target, "DTSTAMP")
		if len(stamps) != 1 {
			t.Errorf("%s DTSTAMP values = %q, want one", componentLabel, stamps)
			valid = false
		} else if _, ok := strictSchedulingMatrixUTC(t, componentLabel+" DTSTAMP", stamps[0]); !ok {
			valid = false
		}
		if target.component == "VTODO" {
			statuses := strictPrivateCommentMappingProperties(body, target, "REQUEST-STATUS")
			if len(statuses) == 0 {
				t.Errorf("%s VTODO REPLY omitted required REQUEST-STATUS", componentLabel)
				valid = false
			}
			for _, status := range statuses {
				class, ok := strictITIPStatusClass(status.value)
				parts := strings.SplitN(status.value, ";", 2)
				if !ok || class != '2' || len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
					t.Errorf("%s REQUEST-STATUS = %q, want successful status with text", componentLabel, status.value)
					valid = false
				}
			}
		}
		sources := strictPrivateCommentMappingProperties(body, target, strictPrivateCommentProperty)
		if len(sources) != 1 {
			t.Errorf("%s private comment count = %d, want one", componentLabel, len(sources))
			valid = false
			continue
		}
		source := sources[0]
		if source.value != comment.value {
			t.Errorf("%s private comment value = %q, want %q", componentLabel, source.value, comment.value)
			valid = false
		}
		if values := strictPrivateCommentOrganizerParameters(source, "LANGUAGE"); len(values) != 1 || values[0].value != "en" {
			t.Errorf("%s private comment LANGUAGE parameters = %+v, want one en", componentLabel, values)
			valid = false
		}
		if values := strictPrivateCommentOrganizerParameters(source, "X-FIXTURE"); len(values) != 1 || values[0].value != comment.fixture {
			t.Errorf("%s private comment X-FIXTURE parameters = %+v, want %s", componentLabel, values, comment.fixture)
			valid = false
		}
	}
	return valid
}

func strictPrivateCommentMappingVerifyNormalReply(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, respondent string) bool {
	valid := true
	if _, err := strictPrivateEventsCanonical(body); err != nil {
		t.Errorf("%s normal REPLY is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	if methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD"); len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
		t.Errorf("%s normal METHOD values = %+v, want one REPLY", label, methods)
		valid = false
	}
	if properties := strictICalProperties(body, strictPrivateCommentProperty); len(properties) != 0 {
		t.Errorf("%s normal REPLY contains %d private comments, want none", label, len(properties))
		valid = false
	}
	components := 0
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name != object.component {
			if frame.name == "VEVENT" || frame.name == "VTODO" || frame.name == "VJOURNAL" || frame.name == "VFREEBUSY" {
				t.Errorf("%s normal REPLY contains crossing component type %s", label, frame.name)
				valid = false
			}
			continue
		}
		components++
		target := strictPrivateCommentMappingTargetFor(object.component, frame.recurrenceID)
		if !strictPrivateCommentMappingExpectValues(t, label+" normal "+target.name, body, target, "UID", []string{object.uid}) {
			valid = false
		}
		if !strictPrivateCommentMappingVerifyAddress(t, label+" normal "+target.name, body, target, organizer, []string{respondent}, true) {
			valid = false
		}
	}
	if components == 0 {
		t.Errorf("%s normal REPLY contains no %s components", label, object.component)
		valid = false
	}
	return valid
}

func strictPrivateCommentMappingPropertyCanonical(property strictPrivateCommentOrganizerProperty) string {
	parameters := []string{}
	for _, parameter := range property.parameters {
		quoted := ""
		if parameter.quoted {
			quoted = "quoted"
		}
		parameters = append(parameters, parameter.name+"="+parameter.value+"="+quoted)
	}
	sort.Strings(parameters)
	return property.value + "\x00" + strings.Join(parameters, "\x00")
}

func strictPrivateCommentMappingCommentSnapshot(body []byte, component string) map[string]string {
	state := map[string]string{}
	for _, target := range strictPrivateCommentMappingTargets(component, true) {
		for _, property := range strictPrivateCommentMappingProperties(body, target, strictPrivateAttendeeCommentProperty) {
			refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
			if len(refs) != 1 {
				continue
			}
			key := target.name + "\x00" + refs[0].value
			state[key] = strictPrivateCommentMappingPropertyCanonical(property)
		}
	}
	return state
}

func strictPrivateCommentMappingVerifyStored(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer string, attendees []string, targets []strictPrivateCommentMappingTarget, expected []strictPrivateCommentMappingComment) bool {
	if _, err := strictPrivateEventsCanonical(body); err != nil {
		t.Errorf("%s stored object is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	valid := strictPrivateCommentOutputValidate(t, label+" stored", body)
	if methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD"); len(methods) != 0 {
		t.Errorf("%s stored METHOD values = %+v, want none", label, methods)
		valid = false
	}
	if properties := strictICalProperties(body, strictPrivateCommentProperty); len(properties) != 0 {
		t.Errorf("%s stored object contains %d attendee PRIVATE-COMMENT properties, want none", label, len(properties))
		valid = false
	}
	componentCount := 0
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name == object.component {
			componentCount++
		}
		if (frame.name == "VEVENT" || frame.name == "VTODO" || frame.name == "VJOURNAL" || frame.name == "VFREEBUSY") && frame.name != object.component {
			t.Errorf("%s stored object contains crossing component type %s", label, frame.name)
			valid = false
		}
	}
	if componentCount != len(targets) {
		t.Errorf("%s stored component count = %d, want %d", label, componentCount, len(targets))
		valid = false
	}
	for _, target := range targets {
		componentLabel := label + " " + target.name
		if count := strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}); count != 1 {
			t.Errorf("%s component count = %d, want one", componentLabel, count)
			valid = false
			continue
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "UID", []string{object.uid}) {
			valid = false
		}
		if !strictPrivateCommentMappingVerifyAddress(t, componentLabel, body, target, organizer, attendees, false) {
			valid = false
		}
		wantRecurrence := []string{}
		if target.recurrenceID != "" {
			wantRecurrence = []string{target.recurrenceID}
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "RECURRENCE-ID", wantRecurrence) {
			valid = false
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "DTSTART", []string{strictPrivateCommentMappingStart(target)}) {
			valid = false
		}
		if !strictPrivateCommentMappingExpectValues(t, componentLabel, body, target, "SUMMARY", []string{strictPrivateCommentMappingSummary(target)}) {
			valid = false
		}
		wantComments := []strictPrivateCommentMappingComment{}
		for _, comment := range expected {
			if comment.target.recurrenceID == target.recurrenceID {
				wantComments = append(wantComments, comment)
			}
		}
		properties := strictPrivateCommentMappingProperties(body, target, strictPrivateAttendeeCommentProperty)
		if len(properties) != len(wantComments) {
			t.Errorf("%s ATTENDEE-COMMENT count = %d, want %d", componentLabel, len(properties), len(wantComments))
			valid = false
		}
		used := map[int]bool{}
		for _, comment := range wantComments {
			matched := false
			for index, property := range properties {
				if used[index] {
					continue
				}
				refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
				if len(refs) != 1 || refs[0].value != comment.respondent {
					continue
				}
				used[index] = true
				matched = true
				if property.value != comment.value {
					t.Errorf("%s ATTENDEE-COMMENT for %s value = %q, want %q", componentLabel, comment.respondent, property.value, comment.value)
					valid = false
				}
				break
			}
			if !matched {
				t.Errorf("%s missing ATTENDEE-COMMENT for %s with value %q", componentLabel, comment.respondent, comment.value)
				valid = false
			}
		}
	}
	return valid
}

func strictPrivateCommentMappingGet(ctx context.Context, t *harness.T, cl *client.Client, path, label string) ([]byte, error) {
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

func strictPrivateCommentMappingCreateCalendar(ctx context.Context, t *harness.T, fixture *strictPrivateCommentMappingFixture, cl *client.Client, home, component, role string) (string, error) {
	calendar := fixtures.JoinPath(home, t.Fixtures.Path("strict-private-comments-mapping-"+role+"-"+strings.ToLower(component)))
	if err := strictNotificationAbsent(ctx, cl, calendar); err != nil {
		return "", err
	}
	name := t.Fixtures.Path("mapping-" + role + "-" + strings.ToLower(component))
	response, err := cl.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendar, Body: dav.MkcalendarBody(name, component), NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, "19k.6 "+role+" "+component+" MKCALENDAR", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return "", fmt.Errorf("19k.6 %s %s calendar returned HTTP %d: %w", role, component, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("19k.6 %s %s MKCALENDAR returned HTTP %d, want 201", role, component, response.Status)
		return "", fmt.Errorf("19k.6 calendar status differs")
	}
	fixture.calendars = append(fixture.calendars, strictPrivateCommentMappingResource{cl: cl, path: calendar})
	if cl == t.Client {
		t.Fixtures.Track(strings.TrimPrefix(calendar, "/"))
	}
	return calendar, nil
}

func strictPrivateCommentMappingBaseline(ctx context.Context, t *harness.T, fixture *strictPrivateCommentMappingFixture, cl *client.Client, calendar, role, component, uid, organizer, respondent, third string, organizerObject bool) (*strictPrivateCommentsObject, error) {
	absolute := fixtures.JoinPath(calendar, role+".ics")
	if err := strictNotificationAbsent(ctx, cl, absolute); err != nil {
		return nil, err
	}
	attendees := []string{respondent}
	targets := strictPrivateCommentMappingTargets(component, true)
	if organizerObject {
		attendees = []string{respondent, third}
		targets = strictPrivateCommentMappingTargets(component, false)
	}
	object := &strictPrivateCommentsObject{component: component, path: strings.TrimPrefix(absolute, "/"), absolute: absolute, uid: uid}
	object.body = strictPrivateCommentMappingBody(component, uid, organizer, fixture.comments.namespace, role, attendees, !organizerObject)
	fixture.comments.uids[uid] = true
	fixture.objects = append(fixture.objects, strictPrivateCommentMappingResource{cl: cl, path: absolute})
	if cl == t.Client {
		t.Fixtures.Track(object.path)
	}
	before, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, "19k.6 "+role+" "+component+" baseline before")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	if organizerObject {
		headers["Schedule-Reply"] = "F"
	}
	response, err := cl.Do(ctx, client.Request{Method: http.MethodPut, Path: absolute, Body: object.body, Headers: headers, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, "19k.6 "+role+" "+component+" baseline PUT", response)
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, 413, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return nil, fmt.Errorf("19k.6 %s %s baseline PUT returned HTTP %d: %w", role, component, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("19k.6 %s %s baseline PUT returned HTTP %d, want 201", role, component, response.Status)
		return nil, fmt.Errorf("19k.6 %s baseline status differs", role)
	}
	stored, err := strictPrivateCommentMappingGet(ctx, t, cl, absolute, "19k.6 "+role+" "+component+" baseline")
	if err != nil {
		return nil, err
	}
	wantCanonical, err := strictPrivateEventsCanonical(object.body)
	if err != nil {
		return nil, err
	}
	gotCanonical, err := strictPrivateEventsCanonical(stored)
	if err != nil {
		t.Errorf("19k.6 %s %s stored baseline is invalid: %v", role, component, err)
		return nil, err
	}
	if gotCanonical != wantCanonical {
		t.Errorf("19k.6 %s %s stored baseline differs from the fixture", role, component)
		return nil, fmt.Errorf("19k.6 %s baseline data differs", role)
	}
	if !strictPrivateCommentMappingVerifyStored(t, "19k.6 "+role+" "+component+" baseline", stored, object, organizer, attendees, targets, nil) {
		return nil, fmt.Errorf("19k.6 %s baseline validation failed", role)
	}
	object.body = stored
	after, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, "19k.6 "+role+" "+component+" baseline after")
	if err != nil {
		return nil, err
	}
	changes := strictPrivateCommentsDiff(t, fixture.comments, before, after, "19k.6 "+role+" "+component+" baseline")
	allowed := 1
	if organizerObject {
		allowed = 0
	}
	if len(changes.added) > allowed {
		t.Errorf("19k.6 %s %s baseline produced %d normal messages, want at most %d", role, component, len(changes.added), allowed)
		return nil, fmt.Errorf("19k.6 %s baseline message count differs", role)
	}
	for _, href := range changes.added {
		if !strictPrivateCommentMappingVerifyNormalReply(t, "19k.6 "+role+" "+component+" normal REPLY "+href, after[href], object, organizer, respondent) {
			return nil, fmt.Errorf("19k.6 %s normal REPLY validation failed", role)
		}
	}
	if len(changes.added) == 0 && !organizerObject {
		t.Notef("19k.6 %s %s baseline produced no initial normal REPLY; comment-driven REPLYs remain independently measured", role, component)
	}
	return object, nil
}

func strictPrivateCommentMappingSetupProfile(ctx context.Context, t *harness.T, fixture *strictPrivateCommentMappingFixture, component string) (*strictPrivateCommentMappingProfile, error) {
	organizerCalendar, err := strictPrivateCommentMappingCreateCalendar(ctx, t, fixture, t.Client2, fixture.organizerHome, component, "organizer")
	if err != nil {
		return nil, err
	}
	attendeeCalendar, err := strictPrivateCommentMappingCreateCalendar(ctx, t, fixture, t.Client, fixture.attendeeHome, component, "alice")
	if err != nil {
		return nil, err
	}
	thirdCalendar, err := strictPrivateCommentMappingCreateCalendar(ctx, t, fixture, t.Client3, fixture.thirdHome, component, "charlie")
	if err != nil {
		return nil, err
	}
	for _, item := range []struct {
		cl       *client.Client
		calendar string
		role     string
	}{{t.Client2, organizerCalendar, "organizer"}, {t.Client, attendeeCalendar, "alice"}, {t.Client3, thirdCalendar, "charlie"}} {
		components, present, err := strictPrivateCommentOrganizerComponentsBatch(ctx, t, item.cl, item.calendar, "19k.6")
		if err != nil {
			return nil, strictPrivateCommentsSetupError(err)
		}
		if present && !components[component] {
			return nil, fmt.Errorf("19k.6 %s calendar does not advertise %s: %w", item.role, component, fixtures.ErrUnsupported)
		}
	}
	uid := t.Fixtures.Path("strict-private-comments-mapping-"+strings.ToLower(component)) + "@caldavtest.local"
	organizer := fixture.comments.organizer
	attendee := fixture.comments.attendee
	organizerObject, err := strictPrivateCommentMappingBaseline(ctx, t, fixture, t.Client2, organizerCalendar, "organizer", component, uid, organizer, attendee, fixture.thirdAddress, true)
	if err != nil {
		return nil, err
	}
	attendeeObject, err := strictPrivateCommentMappingBaseline(ctx, t, fixture, t.Client, attendeeCalendar, "alice", component, uid, organizer, attendee, fixture.thirdAddress, false)
	if err != nil {
		return nil, err
	}
	thirdObject, err := strictPrivateCommentMappingBaseline(ctx, t, fixture, t.Client3, thirdCalendar, "charlie", component, uid, organizer, fixture.thirdAddress, attendee, false)
	if err != nil {
		return nil, err
	}
	current, err := strictPrivateCommentMappingGet(ctx, t, t.Client2, organizerObject.absolute, "19k.6 "+component+" organizer pre-comment")
	if err != nil {
		return nil, err
	}
	if !strictPrivateCommentMappingVerifyStored(t, "19k.6 "+component+" organizer pre-comment", current, organizerObject, organizer, []string{attendee, fixture.thirdAddress}, strictPrivateCommentMappingTargets(component, false), nil) {
		return nil, fmt.Errorf("19k.6 %s organizer pre-comment state differs", component)
	}
	organizerObject.body = current
	return &strictPrivateCommentMappingProfile{component: component, uid: uid, organizer: organizerObject, attendee: attendeeObject, third: thirdObject}, nil
}

func strictPrivateCommentMappingMutate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentMappingFixture, profile *strictPrivateCommentMappingProfile, cl *client.Client, attendeeObject *strictPrivateCommentsObject, flavor, respondent string, expected, allExpected []strictPrivateCommentMappingComment) error {
	label := "19k.6 " + profile.component + " " + flavor + " multi-component comment"
	updated, err := strictPrivateCommentMappingAddComments(attendeeObject.body, expected)
	if err != nil {
		return fmt.Errorf("%s build update: %w", label, err)
	}
	beforeState := strictPrivateCommentMappingCommentSnapshot(profile.organizer.body, profile.component)
	before, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, label+" before")
	if err != nil {
		return err
	}
	response, err := cl.Do(ctx, client.Request{Method: http.MethodPut, Path: attendeeObject.absolute, Body: updated, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" attendee PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s attendee PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s PUT status differs", label)
	}
	stored, err := strictPrivateCommentMappingGet(ctx, t, cl, attendeeObject.absolute, label+" attendee stored")
	if err != nil {
		return err
	}
	wantCanonical, err := strictPrivateEventsCanonical(updated)
	if err != nil {
		return err
	}
	gotCanonical, err := strictPrivateEventsCanonical(stored)
	if err != nil {
		t.Errorf("%s attendee stored data is invalid: %v", label, err)
		return err
	}
	if gotCanonical != wantCanonical {
		t.Errorf("%s attendee stored data differs from the actual fixture", label)
		return fmt.Errorf("%s attendee stored data differs", label)
	}
	after, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.comments, label+" after")
	if err != nil {
		return err
	}
	changes := strictPrivateCommentsDiff(t, fixture.comments, before, after, label)
	if len(changes.added) != 1 {
		t.Errorf("%s produced %d new organizer messages, want exactly one multi-component REPLY", label, len(changes.added))
		return fmt.Errorf("%s REPLY count differs", label)
	}
	href := changes.added[0]
	if !strictPrivateCommentMappingVerifyReply(t, label+" REPLY "+href, after[href], attendeeObject, fixture.comments.organizer, expected) {
		return fmt.Errorf("%s REPLY validation failed", label)
	}
	organizerStored, err := strictPrivateCommentMappingGet(ctx, t, t.Client2, profile.organizer.absolute, label+" organizer stored")
	if err != nil {
		return err
	}
	attendees := []string{fixture.comments.attendee, fixture.thirdAddress}
	if !strictPrivateCommentMappingVerifyStored(t, label+" organizer", organizerStored, profile.organizer, fixture.comments.organizer, attendees, strictPrivateCommentMappingTargets(profile.component, true), allExpected) {
		return fmt.Errorf("%s organizer mapping validation failed", label)
	}
	afterState := strictPrivateCommentMappingCommentSnapshot(organizerStored, profile.component)
	for key, value := range beforeState {
		if afterState[key] != value {
			t.Errorf("%s changed preexisting comment %q while processing %s", label, key, respondent)
			return fmt.Errorf("%s crossed attendee comment state", label)
		}
	}
	attendeeObject.body = stored
	profile.organizer.body = organizerStored
	profile.commentState = afterState
	t.Notef("%s mapped %d source components for %s without changing preexisting attendee references", label, len(expected), respondent)
	return nil
}

func strictPrivateCommentMappingThirdDiscovery(ctx context.Context, t *harness.T) (string, string, error) {
	basePath, err := strictSharingBasePath(t.Client3)
	if err != nil {
		return "", "", err
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client3, basePath, dav.PropfindBody(false, "<D:current-user-principal/>"), "0")
	if err != nil {
		return "", "", err
	}
	response := strictXMLResponse(root, basePath)
	if response == nil {
		return "", "", fmt.Errorf("third-user principal discovery omitted %s", basePath)
	}
	principal, err := strictSharingSingleHref(strictXMLProperty(response, davNamespace, "current-user-principal", 200))
	if err != nil {
		return "", "", err
	}
	principalPath, err := strictSharingResolvePath(t.Client3, "/", principal)
	if err != nil {
		return "", "", err
	}
	address, err := strictShareePrincipalProperty(ctx, t.Client3, principalPath, caldavNamespace, "calendar-user-address-set", `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return "", "", err
	}
	home, err := strictShareePrincipalProperty(ctx, t.Client3, principalPath, caldavNamespace, "calendar-home-set", `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return "", "", err
	}
	if address == "" || home == "" {
		return "", "", fmt.Errorf("third-user address or calendar home is unavailable: %w", fixtures.ErrUnsupported)
	}
	homePath, err := strictSharingResolvePath(t.Client3, "/", home)
	if err != nil {
		return "", "", err
	}
	return address, homePath, nil
}

func strictPrivateCommentMappingCleanup(ctx context.Context, t *harness.T, fixture *strictPrivateCommentMappingFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for index := len(fixture.objects) - 1; index >= 0; index-- {
		resource := fixture.objects[index]
		record(strictPrivateCommentOrganizerDeleteVerified(ctx, resource.cl, resource.path, label+" object "+resource.path))
	}
	for index := len(fixture.calendars) - 1; index >= 0; index-- {
		resource := fixture.calendars[index]
		record(strictPrivateCommentOrganizerDeleteVerified(ctx, resource.cl, resource.path, label+" calendar "+resource.path))
	}
	record(strictPrivateCommentsCleanup(ctx, t, fixture.comments, label+" organizer Inbox"))
	for _, home := range []struct {
		cl       *client.Client
		path     string
		baseline map[string]bool
		role     string
	}{{t.Client, fixture.attendeeHome, fixture.attendeeBaseline, "attendee"}, {t.Client2, fixture.organizerHome, fixture.organizerBaseline, "organizer"}, {t.Client3, fixture.thirdHome, fixture.thirdBaseline, "third"}} {
		current, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, home.cl, home.path)
		record(err)
		if err == nil && !reflect.DeepEqual(current, home.baseline) {
			t.Notef("%s %s calendar home differs from its original baseline", label, home.role)
			record(fmt.Errorf("%s %s calendar home baseline differs", label, home.role))
		}
	}
	return first
}

func strictPrivateCommentMappingSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.6 initial mapping state snapshot: %v", err)
	return err
}

func strictPrivateCommentMappingRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil || t.Client3 == nil {
		return fmt.Errorf("19k.6 second or third user is unavailable: %w", fixtures.ErrUnsupported)
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	organizerHome, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" || inbox == "" || organizerHome == "" {
		return fmt.Errorf("19k.6 organizer address, Inbox, or calendar home is unavailable: %w", fixtures.ErrUnsupported)
	}
	inbox, err = strictSharingResolvePath(t.Client2, "/", inbox)
	if err != nil {
		return err
	}
	organizerHome, err = strictSharingResolvePath(t.Client2, "/", organizerHome)
	if err != nil {
		return err
	}
	attendeeHome, err := strictSharingResolvePath(t.Client, "/", t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	thirdAddress, thirdHome, err := strictPrivateCommentMappingThirdDiscovery(ctx, t)
	if err != nil {
		return err
	}
	if strictSameHref(thirdAddress, organizer) || strictSameHref(thirdAddress, t.Feats.CalendarUserAddresses[0]) || strictHrefPath(thirdHome) == strictHrefPath(organizerHome) || strictHrefPath(thirdHome) == strictHrefPath(attendeeHome) {
		return fmt.Errorf("19k.6 third-user discovery is not distinct: %w", fixtures.ErrUnsupported)
	}
	initialInbox, err := strictPrivateCommentsSnapshot(ctx, t.Client2, inbox)
	if err != nil {
		return strictPrivateCommentMappingSetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentMappingSetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, organizerHome)
	if err != nil {
		return strictPrivateCommentMappingSetupError(t, err)
	}
	thirdBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client3, thirdHome)
	if err != nil {
		return strictPrivateCommentMappingSetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.6", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	fixture := &strictPrivateCommentMappingFixture{comments: comments, thirdAddress: thirdAddress, attendeeHome: attendeeHome, organizerHome: organizerHome, thirdHome: thirdHome, attendeeBaseline: attendeeBaseline, organizerBaseline: organizerBaseline, thirdBaseline: thirdBaseline}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := harness.CleanupContext(ctx, 30*time.Second)
		defer cancel()
		if err := strictPrivateCommentMappingCleanup(cleanupCtx, t, fixture, "19k.6 deferred cleanup"); err != nil {
			t.Notef("19k.6 deferred cleanup: %v", err)
		}
	}()
	t.Notef("19k.6 frozen RFC 4791 prohibits mixed calendar component types in one object; VEVENT and VTODO isolation use separate objects and UTC RECURRENCE-ID keys")
	profiles := []*strictPrivateCommentMappingProfile{}
	for _, component := range []string{"VEVENT", "VTODO"} {
		profile, err := strictPrivateCommentMappingSetupProfile(ctx, t, fixture, component)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.6 %s mapping profile unavailable: %v", component, err)
				continue
			}
			return err
		}
		profiles = append(profiles, profile)
	}
	if len(profiles) == 0 {
		return fmt.Errorf("19k.6 no VEVENT or VTODO recurrence mapping profile is supported: %w", fixtures.ErrUnsupported)
	}
	for _, profile := range profiles {
		alice := strictPrivateCommentMappingComments(profile.component, fixture.comments.attendee, "alice")
		if err := strictPrivateCommentMappingMutate(ctx, t, fixture, profile, t.Client, profile.attendee, "alice", fixture.comments.attendee, alice, alice); err != nil {
			return err
		}
		charlie := strictPrivateCommentMappingComments(profile.component, fixture.thirdAddress, "charlie")
		combined := append(append([]strictPrivateCommentMappingComment{}, alice...), charlie...)
		if err := strictPrivateCommentMappingMutate(ctx, t, fixture, profile, t.Client3, profile.third, "charlie", fixture.thirdAddress, charlie, combined); err != nil {
			return err
		}
	}
	for _, profile := range profiles {
		alice := strictPrivateCommentMappingComments(profile.component, fixture.comments.attendee, "alice")
		charlie := strictPrivateCommentMappingComments(profile.component, fixture.thirdAddress, "charlie")
		combined := append(append([]strictPrivateCommentMappingComment{}, alice...), charlie...)
		current, err := strictPrivateCommentMappingGet(ctx, t, t.Client2, profile.organizer.absolute, "19k.6 "+profile.component+" final organizer")
		if err != nil {
			return err
		}
		if !strictPrivateCommentMappingVerifyStored(t, "19k.6 "+profile.component+" final", current, profile.organizer, fixture.comments.organizer, []string{fixture.comments.attendee, fixture.thirdAddress}, strictPrivateCommentMappingTargets(profile.component, true), combined) {
			return fmt.Errorf("19k.6 %s final mapping validation failed", profile.component)
		}
		if currentState := strictPrivateCommentMappingCommentSnapshot(current, profile.component); !reflect.DeepEqual(currentState, profile.commentState) {
			t.Errorf("19k.6 %s final comment state changed while processing another component type", profile.component)
			return fmt.Errorf("19k.6 %s final comment state differs", profile.component)
		}
	}
	if err := strictPrivateCommentMappingCleanup(ctx, t, fixture, "19k.6 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	t.Notef("19k.6 completed recurring and multi-component mapping for %d component types with two-attendee isolation and baseline-preserving cleanup", len(profiles))
	return nil
}
