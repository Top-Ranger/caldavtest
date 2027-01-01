package groups

import (
	"context"
	"fmt"
	"sort"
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

type strictSchedulingMatrixEffect int

const (
	strictSchedulingMatrixNoEffect strictSchedulingMatrixEffect = iota
	strictSchedulingMatrixAdded
	strictSchedulingMatrixChanged
	strictSchedulingMatrixRemoved
)

type strictSchedulingMatrixEndpoint struct {
	agent      *strictAgentEndpoint
	component  string
	organizer  string
	attendee   string
	trackFirst func(string)
}

type strictSchedulingMatrixResult struct {
	response     *client.Response
	method       string
	calendarHref string
	calendarBody []byte
	message      []byte
}

type strictSchedulingMatrixPeriod struct {
	start time.Time
	end   time.Time
}

func strictSchedulingMatrixRequired(f *discovery.Features) bool {
	return strictDefaultCalendarRequired(f) && outboxRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictSchedulingMatrixComponents(body []byte) []string {
	var components []string
	depth := 0
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			if depth == 2 {
				components = append(components, strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):])))
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
		}
	}
	return components
}

func strictSchedulingMatrixProperties(body []byte, component, name string) []strictICalProperty {
	var properties []strictICalProperty
	for _, property := range strictICalProperties(body, name) {
		if strings.EqualFold(property.Component, component) {
			properties = append(properties, property)
		}
	}
	return properties
}

func strictSchedulingMatrixTopLevelProperties(body []byte, wanted string) []strictICalProperty {
	var properties []strictICalProperty
	depth := 0
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
			continue
		}
		if depth != 1 {
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		if !strings.EqualFold(strings.TrimSpace(nameAndParameters[0]), wanted) {
			continue
		}
		property := strictICalProperty{Component: "VCALENDAR", Instance: 1, Value: strings.Join(parts[1:], ":"), Parameters: map[string]string{}}
		for _, parameter := range nameAndParameters[1:] {
			name, value, ok := strings.Cut(parameter, "=")
			if ok {
				property.Parameters[strings.ToUpper(strings.TrimSpace(name))] = strings.ToUpper(strings.Trim(strings.TrimSpace(value), `"`))
			}
		}
		properties = append(properties, property)
	}
	return properties
}

func strictSchedulingMatrixComponentShape(t *harness.T, label string, body []byte, component string, message bool) bool {
	valid := true
	counts := map[string]int{}
	for _, name := range strictSchedulingMatrixComponents(body) {
		counts[name]++
	}
	if counts[component] != 1 {
		t.Errorf("%s: %s component count = %d, want one", label, component, counts[component])
		valid = false
	}
	for _, other := range []string{"VEVENT", "VTODO", "VFREEBUSY", "VJOURNAL"} {
		if other != component && counts[other] != 0 {
			t.Errorf("%s: unexpected %s component count = %d", label, other, counts[other])
			valid = false
		}
	}
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if message && len(methods) != 1 || !message && len(methods) != 0 {
		t.Errorf("%s: top-level METHOD count = %d, want message=%v", label, len(methods), message)
		valid = false
	}
	return valid
}

func strictSchedulingMatrixExpectCount(t *harness.T, label string, properties []strictICalProperty, minimum, maximum int, name string) bool {
	if len(properties) >= minimum && len(properties) <= maximum {
		return true
	}
	t.Errorf("%s: %s count = %d, want %d..%d", label, name, len(properties), minimum, maximum)
	return false
}

func strictSchedulingMatrixUTC(t *harness.T, label, value string) (time.Time, bool) {
	parsed, err := time.Parse("20060102T150405Z", strings.TrimSpace(value))
	if err != nil {
		t.Errorf("%s: timestamp %q is not a UTC DATE-TIME", label, value)
		return time.Time{}, false
	}
	return parsed, true
}

func strictSchedulingMatrixSequence(t *harness.T, label string, properties []strictICalProperty, required bool, positive bool) bool {
	if len(properties) == 0 {
		if required {
			t.Errorf("%s: SEQUENCE is missing", label)
			return false
		}
		return true
	}
	if len(properties) != 1 {
		t.Errorf("%s: SEQUENCE count = %d, want at most one", label, len(properties))
		return false
	}
	value, err := strconv.Atoi(strings.TrimSpace(properties[0].Value))
	if err != nil || value < 0 || positive && value == 0 {
		t.Errorf("%s: invalid SEQUENCE %q", label, properties[0].Value)
		return false
	}
	return true
}

func strictSchedulingMatrixExpectReplySequence(t *harness.T, label string, reply, request []byte, component string) bool {
	requestSequence := 0
	if properties := strictSchedulingMatrixProperties(request, component, "SEQUENCE"); len(properties) == 1 {
		parsed, err := strconv.Atoi(strings.TrimSpace(properties[0].Value))
		if err != nil {
			t.Errorf("%s: original REQUEST has invalid SEQUENCE %q", label, properties[0].Value)
			return false
		}
		requestSequence = parsed
	}
	properties := strictSchedulingMatrixProperties(reply, component, "SEQUENCE")
	if len(properties) == 0 {
		return true
	}
	if len(properties) != 1 {
		t.Errorf("%s: REPLY SEQUENCE count = %d, want at most one", label, len(properties))
		return false
	}
	sequence, err := strconv.Atoi(strings.TrimSpace(properties[0].Value))
	if err != nil || sequence < 0 {
		t.Errorf("%s: REPLY has invalid SEQUENCE %q", label, properties[0].Value)
		return false
	}
	if sequence != 0 && sequence != requestSequence {
		t.Errorf("%s: REPLY SEQUENCE = %d, want original REQUEST sequence %d", label, sequence, requestSequence)
		return false
	}
	return true
}

func strictSchedulingMatrixAddress(properties []strictICalProperty, address string) bool {
	for _, property := range properties {
		if strings.EqualFold(strings.TrimSpace(property.Value), strings.TrimSpace(address)) {
			return true
		}
	}
	return false
}

func strictSchedulingMatrixVerifyMessage(t *harness.T, label string, body []byte, component, uid, organizer, attendee string, allowed []string, partstat string) string {
	unlimited := int(^uint(0) >> 1)
	valid := strictSchedulingMatrixComponentShape(t, label, body, component, true)
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	method := ""
	if len(methods) == 1 {
		method = strings.ToUpper(strings.TrimSpace(methods[0].Value))
	}
	allowedMethod := false
	for _, candidate := range allowed {
		allowedMethod = allowedMethod || method == strings.ToUpper(candidate)
	}
	if !allowedMethod {
		t.Errorf("%s: METHOD = %q, want one of %q", label, method, allowed)
		return ""
	}
	for _, property := range []struct {
		name  string
		value string
	}{{"VERSION", "2.0"}} {
		values := strictSchedulingMatrixTopLevelProperties(body, property.name)
		if len(values) != 1 || strings.TrimSpace(values[0].Value) != property.value {
			t.Errorf("%s: top-level %s values = %+v, want exactly %s", label, property.name, values, property.value)
			valid = false
		}
	}
	if prodid := strictSchedulingMatrixTopLevelProperties(body, "PRODID"); len(prodid) != 1 || strings.TrimSpace(prodid[0].Value) == "" {
		t.Errorf("%s: top-level PRODID count = %d, want one nonempty value", label, len(prodid))
		valid = false
	}
	uids := strictSchedulingMatrixProperties(body, component, "UID")
	if len(uids) != 1 || uids[0].Value != uid {
		t.Errorf("%s: UID values = %+v, want exactly %s", label, uids, uid)
		valid = false
	}
	stamps := strictSchedulingMatrixProperties(body, component, "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s: DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else {
		_, ok := strictSchedulingMatrixUTC(t, label+" DTSTAMP", stamps[0].Value)
		valid = valid && ok
	}
	organizers := strictSchedulingMatrixProperties(body, component, "ORGANIZER")
	if len(organizers) != 1 || !strictSchedulingMatrixAddress(organizers, organizer) {
		t.Errorf("%s: ORGANIZER values = %+v, want exactly %s", label, organizers, organizer)
		valid = false
	}
	attendees := strictSchedulingMatrixProperties(body, component, "ATTENDEE")
	minimumAttendees := 0
	if method == "REQUEST" || method == "REPLY" {
		minimumAttendees = 1
	}
	maximumAttendees := unlimited
	if method == "REPLY" {
		maximumAttendees = 1
	}
	if !strictSchedulingMatrixExpectCount(t, label, attendees, minimumAttendees, maximumAttendees, "ATTENDEE") {
		valid = false
	}
	if !strictSchedulingMatrixAddress(attendees, attendee) {
		t.Errorf("%s: ATTENDEE values do not include %s", label, attendee)
		valid = false
	}
	for _, property := range append(append([]strictICalProperty{}, organizers...), attendees...) {
		if _, exists := property.Parameters["SCHEDULE-AGENT"]; exists {
			t.Errorf("%s: generated property retains SCHEDULE-AGENT", label)
			valid = false
		}
		if _, exists := property.Parameters["SCHEDULE-STATUS"]; exists {
			t.Errorf("%s: generated property retains SCHEDULE-STATUS", label)
			valid = false
		}
	}
	sequenceRequired := method == "ADD" || method == "CANCEL"
	if !strictSchedulingMatrixSequence(t, label, strictSchedulingMatrixProperties(body, component, "SEQUENCE"), sequenceRequired, method == "ADD") {
		valid = false
	}
	minimumSummary := 0
	if method == "REQUEST" || method == "ADD" {
		minimumSummary = 1
	}
	if !strictSchedulingMatrixExpectCount(t, label, strictSchedulingMatrixProperties(body, component, "SUMMARY"), minimumSummary, 1, "SUMMARY") {
		valid = false
	}
	minimumStart := 0
	if method == "REQUEST" || method == "ADD" && component == "VEVENT" {
		minimumStart = 1
	}
	if !strictSchedulingMatrixExpectCount(t, label, strictSchedulingMatrixProperties(body, component, "DTSTART"), minimumStart, 1, "DTSTART") {
		valid = false
	}
	minimumPriority := 0
	if component == "VTODO" && (method == "REQUEST" || method == "ADD") {
		minimumPriority = 1
	}
	if !strictSchedulingMatrixExpectCount(t, label, strictSchedulingMatrixProperties(body, component, "PRIORITY"), minimumPriority, 1, "PRIORITY") {
		valid = false
	}
	maximumRequestStatus := 0
	if method == "REPLY" {
		maximumRequestStatus = unlimited
	}
	if !strictSchedulingMatrixExpectCount(t, label, strictSchedulingMatrixProperties(body, component, "REQUEST-STATUS"), 0, maximumRequestStatus, "REQUEST-STATUS") {
		valid = false
	}
	maximumAlarms := unlimited
	if method == "REPLY" || method == "CANCEL" {
		maximumAlarms = 0
	}
	alarms := 0
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name == "VALARM" {
			alarms++
		}
	}
	if alarms > maximumAlarms {
		t.Errorf("%s: VALARM count = %d, want at most %d", label, alarms, maximumAlarms)
		valid = false
	}
	if method == "ADD" {
		for _, name := range []string{"RECURRENCE-ID", "RDATE", "RRULE", "EXDATE"} {
			if values := strictSchedulingMatrixProperties(body, component, name); len(values) != 0 {
				t.Errorf("%s: ADD contains forbidden %s", label, name)
				valid = false
			}
		}
	}
	if method == "CANCEL" {
		status := strictSchedulingMatrixProperties(body, component, "STATUS")
		if len(status) > 1 || len(status) == 1 && !strings.EqualFold(strings.TrimSpace(status[0].Value), "CANCELLED") {
			t.Errorf("%s: CANCEL STATUS values = %+v, want absent or CANCELLED", label, status)
			valid = false
		}
	}
	if method == "REPLY" {
		matched := false
		for _, property := range attendees {
			if strings.EqualFold(property.Value, attendee) {
				matched = true
				if !strings.EqualFold(property.Parameters["PARTSTAT"], partstat) {
					t.Errorf("%s: REPLY PARTSTAT = %q, want %s", label, property.Parameters["PARTSTAT"], partstat)
					valid = false
				}
			}
		}
		if !matched {
			valid = false
		}
	}
	if !valid {
		return ""
	}
	return method
}

func strictSchedulingMatrixVerifyStored(t *harness.T, label string, body []byte, component, uid, organizer, attendee string, attendees int) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, component, false)
	uids := strictSchedulingMatrixProperties(body, component, "UID")
	if len(uids) != 1 || uids[0].Value != uid {
		t.Errorf("%s: stored UID values = %+v, want exactly %s", label, uids, uid)
		valid = false
	}
	organizers := strictSchedulingMatrixProperties(body, component, "ORGANIZER")
	if len(organizers) != 1 || !strictSchedulingMatrixAddress(organizers, organizer) {
		t.Errorf("%s: stored ORGANIZER values = %+v, want exactly %s", label, organizers, organizer)
		valid = false
	}
	attendeeProperties := strictSchedulingMatrixProperties(body, component, "ATTENDEE")
	if len(attendeeProperties) != attendees || attendees == 1 && !strictSchedulingMatrixAddress(attendeeProperties, attendee) {
		t.Errorf("%s: stored ATTENDEE values = %+v, want %d including %s", label, attendeeProperties, attendees, attendee)
		valid = false
	}
	for _, name := range []string{"DTSTAMP", "DTSTART", "SUMMARY"} {
		if values := strictSchedulingMatrixProperties(body, component, name); len(values) != 1 {
			t.Errorf("%s: stored %s count = %d, want one", label, name, len(values))
			valid = false
		}
	}
	if stamps := strictSchedulingMatrixProperties(body, component, "DTSTAMP"); len(stamps) == 1 {
		_, ok := strictSchedulingMatrixUTC(t, label+" stored DTSTAMP", stamps[0].Value)
		valid = valid && ok
	}
	if !strictSchedulingMatrixSequence(t, label+" stored", strictSchedulingMatrixProperties(body, component, "SEQUENCE"), false, false) {
		valid = false
	}
	if component == "VTODO" {
		if values := strictSchedulingMatrixProperties(body, component, "PRIORITY"); len(values) != 1 {
			t.Errorf("%s: stored VTODO PRIORITY count = %d, want one", label, len(values))
			valid = false
		}
	}
	return valid
}

func strictSchedulingMatrixExpectProperty(t *harness.T, label string, body []byte, component, name, value string) bool {
	values := strictSchedulingMatrixProperties(body, component, name)
	if len(values) != 1 || values[0].Value != value {
		t.Errorf("%s: %s values = %+v, want exactly %s", label, name, values, value)
		return false
	}
	return true
}

func strictSchedulingMatrixExpectParameter(t *harness.T, label string, body []byte, component, name, address, parameter, value string) bool {
	for _, property := range strictSchedulingMatrixProperties(body, component, name) {
		if !strings.EqualFold(property.Value, address) {
			continue
		}
		if !strings.EqualFold(property.Parameters[parameter], value) {
			t.Errorf("%s: %s %s parameter %s = %q, want %s", label, name, address, parameter, property.Parameters[parameter], value)
			return false
		}
		return true
	}
	t.Errorf("%s: missing %s %s", label, name, address)
	return false
}

func strictSchedulingMatrixStatusCodes(body []byte, component string) []string {
	statuses := strictSchedulingMatrixProperties(body, component, "REQUEST-STATUS")
	if len(statuses) == 0 {
		return []string{"2.0"}
	}
	var codes []string
	for _, status := range statuses {
		code, _, _ := strings.Cut(status.Value, ";")
		codes = append(codes, strings.TrimSpace(code))
	}
	return codes
}

func strictSchedulingMatrixSuccessfulStatus(code string) bool {
	class, valid := strictITIPStatusClass(code + ";status")
	return valid && (class == '2' || code == "1.1" || code == "1.2")
}

func strictSchedulingMatrixExpectStatus(t *harness.T, label string, body []byte, component, name, address string, codes []string, successOnly bool) bool {
	for _, property := range strictSchedulingMatrixProperties(body, component, name) {
		if !strings.EqualFold(property.Value, address) {
			continue
		}
		encoded := property.Parameters["SCHEDULE-STATUS"]
		if encoded == "" {
			t.Errorf("%s: %s %s has no SCHEDULE-STATUS", label, name, address)
			return false
		}
		parts := strings.Split(encoded, ",")
		if !successOnly && len(parts) != len(codes) {
			t.Errorf("%s: SCHEDULE-STATUS = %q, want codes %q", label, encoded, codes)
			return false
		}
		for i, part := range parts {
			code := strings.Trim(strings.TrimSpace(part), `"`)
			valid := strictSchedulingMatrixSuccessfulStatus(code)
			if !successOnly {
				_, valid = strictITIPStatusClass(code + ";status")
				valid = valid && strings.EqualFold(code, codes[i])
			}
			if !valid {
				t.Errorf("%s: SCHEDULE-STATUS code %q is invalid, want success=%v codes=%q", label, code, successOnly, codes)
				return false
			}
		}
		return true
	}
	t.Errorf("%s: missing %s %s for SCHEDULE-STATUS", label, name, address)
	return false
}

func strictSchedulingMatrixOperate(ctx context.Context, t *harness.T, endpoint *strictSchedulingMatrixEndpoint, label, uid string, effect strictSchedulingMatrixEffect, methods []string, partstat string, operation func() (*client.Response, error)) (strictSchedulingMatrixResult, error) {
	result := strictSchedulingMatrixResult{}
	before, err := endpoint.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	resp, err := operation()
	if err != nil {
		return result, err
	}
	result.response = resp
	after, err := endpoint.agent.snapshot(ctx, t)
	if err != nil {
		return result, err
	}
	calendar := endpoint.agent.diff(t, before.calendar, after.calendar)
	inbox := endpoint.agent.diff(t, before.inbox, after.inbox)
	if endpoint.trackFirst != nil {
		for _, href := range calendar.added {
			endpoint.trackFirst(href)
		}
		for _, href := range inbox.added {
			endpoint.trackFirst(href)
		}
	}
	if len(inbox.changed) != 0 || len(inbox.removed) != 0 {
		t.Errorf("%s: preexisting inbox messages changed or disappeared: changed=%q removed=%q", label, inbox.changed, inbox.removed)
	}
	if len(methods) == 0 && len(inbox.added) != 0 || len(methods) != 0 && len(inbox.added) != 1 {
		t.Errorf("%s: new inbox messages = %q, want methods %q", label, inbox.added, methods)
	}
	effectValid := true
	switch effect {
	case strictSchedulingMatrixNoEffect:
		effectValid = len(calendar.added) == 0 && len(calendar.changed) == 0 && len(calendar.removed) == 0
	case strictSchedulingMatrixAdded:
		effectValid = len(calendar.added) == 1 && len(calendar.changed) == 0 && len(calendar.removed) == 0
		if len(calendar.added) == 1 {
			result.calendarHref = calendar.added[0]
			result.calendarBody = after.calendar[calendar.added[0]]
		}
	case strictSchedulingMatrixChanged:
		effectValid = len(calendar.added) == 0 && len(calendar.changed) == 1 && len(calendar.removed) == 0
		if len(calendar.changed) == 1 {
			result.calendarHref = calendar.changed[0]
			result.calendarBody = after.calendar[calendar.changed[0]]
		}
	case strictSchedulingMatrixRemoved:
		effectValid = len(calendar.added) == 0 && len(calendar.changed) == 0 && len(calendar.removed) == 1
		if len(calendar.removed) == 1 {
			result.calendarHref = calendar.removed[0]
			result.calendarBody = before.calendar[calendar.removed[0]]
		}
	}
	if !effectValid {
		t.Errorf("%s: calendar changes = added %q changed %q removed %q, want effect %d", label, calendar.added, calendar.changed, calendar.removed, effect)
	}
	if len(methods) != 0 && len(inbox.added) == 1 {
		result.message = after.inbox[inbox.added[0]]
		result.method = strictSchedulingMatrixVerifyMessage(t, label, result.message, endpoint.component, uid, endpoint.organizer, endpoint.attendee, methods, partstat)
	}
	return result, nil
}

func strictSchedulingMatrixSourceBody(component, uid, organizer, attendee, summary string) []byte {
	end := "DTEND:20260202T100000Z"
	priority := ""
	if component == "VTODO" {
		end = "DUE:20260202T100000Z"
		priority = "PRIORITY:5\r\n"
	}
	attendeeLine := ""
	if attendee != "" {
		attendeeLine = "ATTENDEE;SCHEDULE-AGENT=SERVER;PARTSTAT=NEEDS-ACTION:" + attendee + "\r\n"
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:" + component + "\r\nUID:" + uid + "\r\nSEQUENCE:0\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\n" + end + "\r\n" +
		"ORGANIZER;SCHEDULE-AGENT=SERVER:" + organizer + "\r\n" + attendeeLine + priority + "SUMMARY:" + summary + "\r\nEND:" + component + "\r\nEND:VCALENDAR\r\n")
}

func strictSchedulingMatrixGet(ctx context.Context, cl *client.Client, path string, status int) ([]byte, error) {
	resp, err := cl.Do(ctx, client.Request{Method: "GET", Path: strictDefaultCalendarRequestPath(path)})
	if err != nil {
		return nil, err
	}
	if resp.Status != status {
		return nil, fmt.Errorf("GET %s returned HTTP %d, want %d", path, resp.Status, status)
	}
	return resp.Body, nil
}

func strictSchedulingMatrixPut(ctx context.Context, cl *client.Client, path string, body []byte) (*client.Response, error) {
	return cl.Do(ctx, client.Request{Method: "PUT", Path: strictDefaultCalendarRequestPath(path), Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
}

func strictSchedulingMatrixDelete(ctx context.Context, cl *client.Client, path string) (*client.Response, error) {
	return cl.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(path)})
}

func strictSchedulingMatrixExpectResponse(t *harness.T, label string, resp *client.Response, create bool) bool {
	if create {
		return strictExpectStatus(t, label, resp, 201)
	}
	return strictExpectStatus(t, label, resp, 200, 204)
}

func strictSchedulingMatrixRunComponent(ctx context.Context, t *harness.T, component, calendar, organizer, attendee string, first, second *strictSchedulingMatrixEndpoint) error {
	first.component = component
	second.component = component
	first.organizer = organizer
	second.organizer = organizer
	first.attendee = attendee
	second.attendee = attendee
	uid := func(name string) string {
		return fmt.Sprintf("strict-matrix-%s-%s-%x@caldavtest.local", strings.ToLower(component), name, t.Fixtures.RNG().Uint64())
	}
	target := strictAllowedChangeTarget{component: component}
	requestUID := uid("request")
	requestPath := fixtures.JoinPath(calendar, "request-"+strings.ToLower(component)+".ics")
	requestBody := strictSchedulingMatrixSourceBody(component, requestUID, organizer, attendee, "Matrix request")
	created, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" organizer create", requestUID, strictSchedulingMatrixAdded, []string{"REQUEST"}, "", func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, requestPath, requestBody)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" organizer create", created.response, true) || created.method == "" || created.calendarHref == "" {
		return fmt.Errorf("%s organizer create did not produce REQUEST and a delivered object", component)
	}
	source, err := strictSchedulingMatrixGet(ctx, t.Client2, requestPath, 200)
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixVerifyStored(t, "19e.16 "+component+" organizer source", source, component, requestUID, organizer, attendee, 1) || !strictSchedulingMatrixExpectStatus(t, "19e.16 "+component+" organizer create status", source, component, "ATTENDEE", attendee, nil, true) {
		return fmt.Errorf("%s organizer source is invalid", component)
	}
	if !strictSchedulingMatrixVerifyStored(t, "19e.16 "+component+" delivered REQUEST", created.calendarBody, component, requestUID, organizer, attendee, 1) {
		return fmt.Errorf("%s delivered REQUEST is invalid", component)
	}
	deliveredPath := created.calendarHref
	modifiedBody, err := strictAllowedChangeEditProperty(source, target, "SUMMARY", "modify", "Matrix request modified")
	if err != nil {
		return err
	}
	modified, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" organizer modify", requestUID, strictSchedulingMatrixChanged, []string{"REQUEST"}, "", func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, requestPath, modifiedBody)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" organizer modify", modified.response, false) || modified.method == "" || modified.calendarHref == "" {
		return fmt.Errorf("%s organizer modify did not produce REQUEST and an updated object", component)
	}
	if strictDefaultCalendarHref(modified.calendarHref) != strictDefaultCalendarHref(deliveredPath) {
		return fmt.Errorf("%s organizer modify changed delivered href from %s to %s", component, deliveredPath, modified.calendarHref)
	}
	if !strictSchedulingMatrixExpectProperty(t, "19e.16 "+component+" modified delivery", modified.calendarBody, component, "SUMMARY", "Matrix request modified") {
		return fmt.Errorf("%s modified delivery has wrong SUMMARY", component)
	}
	source, err = strictSchedulingMatrixGet(ctx, t.Client2, requestPath, 200)
	if err != nil {
		return err
	}
	attendeeSource, err := strictSchedulingMatrixGet(ctx, t.Client, deliveredPath, 200)
	if err != nil {
		return err
	}
	replyBody, err := strictForceSendSetParameter(attendeeSource, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
	if err != nil {
		return err
	}
	reply, err := strictSchedulingMatrixOperate(ctx, t, second, "19e.16 "+component+" attendee reply", requestUID, strictSchedulingMatrixChanged, []string{"REPLY"}, "ACCEPTED", func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client, deliveredPath, replyBody)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" attendee reply", reply.response, false) || reply.method == "" || reply.calendarHref == "" {
		return fmt.Errorf("%s attendee reply did not produce REPLY and an organizer update", component)
	}
	if strictDefaultCalendarHref(reply.calendarHref) != strictDefaultCalendarHref(requestPath) {
		return fmt.Errorf("%s attendee reply updated %s instead of organizer source %s", component, reply.calendarHref, requestPath)
	}
	if !strictSchedulingMatrixExpectReplySequence(t, "19e.16 "+component+" attendee reply", reply.message, modified.message, component) {
		return fmt.Errorf("%s attendee reply has wrong SEQUENCE", component)
	}
	codes := strictSchedulingMatrixStatusCodes(reply.message, component)
	if !strictSchedulingMatrixExpectParameter(t, "19e.16 "+component+" organizer reply PARTSTAT", reply.calendarBody, component, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED") || !strictSchedulingMatrixExpectStatus(t, "19e.16 "+component+" organizer reply status", reply.calendarBody, component, "ATTENDEE", attendee, codes, false) {
		return fmt.Errorf("%s organizer reply effect is invalid", component)
	}
	attendeeSource, err = strictSchedulingMatrixGet(ctx, t.Client, deliveredPath, 200)
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectParameter(t, "19e.16 "+component+" attendee source PARTSTAT", attendeeSource, component, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED") || !strictSchedulingMatrixExpectStatus(t, "19e.16 "+component+" attendee source status", attendeeSource, component, "ORGANIZER", organizer, []string{"1.2"}, false) {
		return fmt.Errorf("%s attendee source reply effect is invalid", component)
	}
	removedReply, err := strictSchedulingMatrixOperate(ctx, t, second, "19e.16 "+component+" attendee delete", requestUID, strictSchedulingMatrixChanged, []string{"REPLY"}, "DECLINED", func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client, deliveredPath)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" attendee delete", removedReply.response, false) || removedReply.method == "" || removedReply.calendarHref == "" {
		return fmt.Errorf("%s attendee delete did not produce DECLINED REPLY and an organizer update", component)
	}
	if strictDefaultCalendarHref(removedReply.calendarHref) != strictDefaultCalendarHref(requestPath) {
		return fmt.Errorf("%s attendee delete updated %s instead of organizer source %s", component, removedReply.calendarHref, requestPath)
	}
	if !strictSchedulingMatrixExpectReplySequence(t, "19e.16 "+component+" attendee delete", removedReply.message, modified.message, component) {
		return fmt.Errorf("%s attendee delete reply has wrong SEQUENCE", component)
	}
	codes = strictSchedulingMatrixStatusCodes(removedReply.message, component)
	if !strictSchedulingMatrixExpectParameter(t, "19e.16 "+component+" organizer delete PARTSTAT", removedReply.calendarBody, component, "ATTENDEE", attendee, "PARTSTAT", "DECLINED") || !strictSchedulingMatrixExpectStatus(t, "19e.16 "+component+" organizer delete status", removedReply.calendarBody, component, "ATTENDEE", attendee, codes, false) {
		return fmt.Errorf("%s organizer delete reply effect is invalid", component)
	}
	if _, err := strictSchedulingMatrixGet(ctx, t.Client, deliveredPath, 404); err != nil {
		return err
	}
	cancelled, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" organizer cleanup cancel", requestUID, strictSchedulingMatrixNoEffect, []string{"CANCEL"}, "", func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client2, requestPath)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" organizer cleanup cancel", cancelled.response, false) || cancelled.method == "" {
		return fmt.Errorf("%s organizer cleanup did not produce CANCEL", component)
	}
	if _, err := strictSchedulingMatrixGet(ctx, t.Client2, requestPath, 404); err != nil {
		return err
	}
	addUID := uid("add")
	addPath := fixtures.JoinPath(calendar, "add-"+strings.ToLower(component)+".ics")
	addBaseline := strictSchedulingMatrixSourceBody(component, addUID, organizer, "", "Matrix add baseline")
	baseline, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" add baseline", addUID, strictSchedulingMatrixNoEffect, nil, "", func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, addPath, addBaseline)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" add baseline", baseline.response, true) {
		return fmt.Errorf("%s add baseline was rejected", component)
	}
	source, err = strictSchedulingMatrixGet(ctx, t.Client2, addPath, 200)
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixVerifyStored(t, "19e.16 "+component+" add baseline source", source, component, addUID, organizer, attendee, 0) {
		return fmt.Errorf("%s add baseline source is invalid", component)
	}
	attendeeLine := "ATTENDEE;SCHEDULE-AGENT=SERVER;PARTSTAT=NEEDS-ACTION:" + attendee
	addBody, err := strictAgentInsertPropertyLine(source, target, attendeeLine)
	if err != nil {
		return err
	}
	added, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" add attendee", addUID, strictSchedulingMatrixAdded, []string{"REQUEST", "ADD"}, "", func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, addPath, addBody)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" add attendee", added.response, false) || added.method == "" || added.calendarHref == "" {
		return fmt.Errorf("%s add attendee did not produce REQUEST or ADD and a delivered object", component)
	}
	t.Notef("19e.16 %s add-attendee operation generated %s", component, added.method)
	if !strictSchedulingMatrixVerifyStored(t, "19e.16 "+component+" add delivery", added.calendarBody, component, addUID, organizer, attendee, 1) {
		return fmt.Errorf("%s add delivery is invalid", component)
	}
	source, err = strictSchedulingMatrixGet(ctx, t.Client2, addPath, 200)
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectStatus(t, "19e.16 "+component+" add source status", source, component, "ATTENDEE", attendee, nil, true) {
		return fmt.Errorf("%s add source has no delivery status", component)
	}
	addCancelled, err := strictSchedulingMatrixOperate(ctx, t, first, "19e.16 "+component+" organizer cancel", addUID, strictSchedulingMatrixChanged, []string{"CANCEL"}, "", func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client2, addPath)
	})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 "+component+" organizer cancel", addCancelled.response, false) || addCancelled.method == "" {
		return fmt.Errorf("%s organizer cancel did not produce CANCEL", component)
	}
	if addCancelled.calendarHref != "" {
		if !strictSchedulingMatrixExpectProperty(t, "19e.16 "+component+" organizer cancel delivered STATUS", addCancelled.calendarBody, component, "STATUS", "CANCELLED") {
			return fmt.Errorf("%s organizer cancel did not mark the delivered object cancelled", component)
		}
	}
	_, err = strictSchedulingMatrixGet(ctx, t.Client2, addPath, 404)
	return err
}

func strictSchedulingMatrixCalendarComponents(ctx context.Context, t *harness.T, calendar string) (map[string]bool, bool, error) {
	resp, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(calendar), Body: dav.PropfindBody(false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), Headers: map[string]string{"Depth": "0"}})
	if err != nil {
		return nil, false, err
	}
	if resp.Status != 207 {
		return nil, false, fmt.Errorf("second-user component PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, false, err
	}
	response := strictXMLResponse(root, calendar)
	if response == nil {
		return nil, false, fmt.Errorf("second-user component PROPFIND omitted %s", calendar)
	}
	property := strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 200)
	if property == nil {
		if strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 404) != nil {
			return map[string]bool{}, false, nil
		}
		return nil, false, fmt.Errorf("supported-calendar-component-set propstat missing")
	}
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	if len(components) == 0 {
		return nil, false, fmt.Errorf("supported-calendar-component-set is empty")
	}
	return components, true, nil
}

func strictSchedulingMatrixCalendarOpaque(ctx context.Context, t *harness.T, calendar string) (bool, error) {
	resp, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(calendar), Body: dav.PropfindBody(false, `<C:schedule-calendar-transp xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), Headers: map[string]string{"Depth": "0"}})
	if err != nil {
		return false, err
	}
	if resp.Status != 207 {
		return false, fmt.Errorf("second-user transparency PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return false, err
	}
	response := strictXMLResponse(root, calendar)
	if response == nil {
		return false, fmt.Errorf("second-user transparency PROPFIND omitted %s", calendar)
	}
	property := strictXMLProperty(response, caldavNamespace, "schedule-calendar-transp", 200)
	if property == nil {
		return true, nil
	}
	if len(property.Children) != 1 || strings.TrimSpace(property.Text) != "" {
		return false, fmt.Errorf("schedule-calendar-transp must contain exactly one CALDAV:opaque or CALDAV:transparent element")
	}
	value := property.Children[0]
	if value.Name.Space != caldavNamespace || len(value.Children) != 0 || strings.TrimSpace(value.Text) != "" {
		return false, fmt.Errorf("schedule-calendar-transp contains an invalid value element {%s}%s", value.Name.Space, value.Name.Local)
	}
	switch value.Name.Local {
	case "opaque":
		return true, nil
	case "transparent":
		return false, nil
	default:
		return false, fmt.Errorf("schedule-calendar-transp = %q, want opaque or transparent", value.Name.Local)
	}
}

func strictSchedulingMatrixFreeBusyRequest(uid, organizer, attendee string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\n" +
		"ORGANIZER:" + organizer + "\r\nATTENDEE:" + attendee + "\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
}

func strictSchedulingMatrixBusyBody(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		"SUMMARY:Matrix busy\r\nTRANSP:OPAQUE\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictSchedulingMatrixCover(periods []strictSchedulingMatrixPeriod, start, end time.Time) bool {
	sort.Slice(periods, func(i, j int) bool { return periods[i].start.Before(periods[j].start) })
	current := start
	for _, period := range periods {
		if period.end.Before(current) || period.end.Equal(current) {
			continue
		}
		if period.start.After(current) {
			return false
		}
		current = period.end
		if !current.Before(end) {
			return true
		}
	}
	return false
}

func strictSchedulingMatrixVerifyFreeBusy(t *harness.T, label string, resp *client.Response, uid, organizer, attendee string) bool {
	valid := strictExpectStatus(t, label, resp, 200)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed schedule-response: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" {
		t.Errorf("%s: root is not CALDAV:schedule-response", label)
		return false
	}
	responses := strictXMLChildren(root, caldavNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: recipient response count = %d, want one", label, len(responses))
		return false
	}
	response := responses[0]
	recipients := strictXMLChildren(response, caldavNamespace, "recipient")
	statuses := strictXMLChildren(response, caldavNamespace, "request-status")
	data := strictXMLChildren(response, caldavNamespace, "calendar-data")
	if len(recipients) != 1 || len(statuses) != 1 || len(data) != 1 {
		t.Errorf("%s: recipient/request-status/calendar-data counts = %d/%d/%d, want 1/1/1", label, len(recipients), len(statuses), len(data))
		return false
	}
	hrefs := strictXMLChildren(recipients[0], davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) != attendee {
		t.Errorf("%s: recipient hrefs = %+v, want %s", label, hrefs, attendee)
		valid = false
	}
	class, ok := strictITIPStatusClass(strings.TrimSpace(strictXMLText(statuses[0])))
	if !ok || class != '2' {
		t.Errorf("%s: request-status = %q, want success", label, strictXMLText(statuses[0]))
		valid = false
	}
	body := []byte(strictXMLText(data[0]))
	if !strictSchedulingMatrixComponentShape(t, label+" calendar-data", body, "VFREEBUSY", true) {
		valid = false
	}
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REPLY") {
		t.Errorf("%s: free-busy METHOD values = %+v, want REPLY", label, methods)
		valid = false
	}
	if versions := strictSchedulingMatrixTopLevelProperties(body, "VERSION"); len(versions) != 1 || strings.TrimSpace(versions[0].Value) != "2.0" {
		t.Errorf("%s: free-busy VERSION values = %+v, want 2.0", label, versions)
		valid = false
	}
	if prodid := strictSchedulingMatrixTopLevelProperties(body, "PRODID"); len(prodid) != 1 || strings.TrimSpace(prodid[0].Value) == "" {
		t.Errorf("%s: free-busy PRODID count = %d, want one nonempty value", label, len(prodid))
		valid = false
	}
	for _, property := range []struct {
		name  string
		value string
	}{{"UID", uid}, {"DTSTART", "20260202T000000Z"}, {"DTEND", "20260203T000000Z"}} {
		if !strictSchedulingMatrixExpectProperty(t, label+" free-busy", body, "VFREEBUSY", property.name, property.value) {
			valid = false
		}
	}
	stamps := strictSchedulingMatrixProperties(body, "VFREEBUSY", "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s: free-busy DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else if _, ok := strictSchedulingMatrixUTC(t, label+" free-busy DTSTAMP", stamps[0].Value); !ok {
		valid = false
	}
	organizers := strictSchedulingMatrixProperties(body, "VFREEBUSY", "ORGANIZER")
	if len(organizers) != 1 || !strictSchedulingMatrixAddress(organizers, organizer) {
		t.Errorf("%s: free-busy ORGANIZER values = %+v, want %s", label, organizers, organizer)
		valid = false
	}
	attendees := strictSchedulingMatrixProperties(body, "VFREEBUSY", "ATTENDEE")
	if len(attendees) != 1 || !strictSchedulingMatrixAddress(attendees, attendee) {
		t.Errorf("%s: free-busy ATTENDEE values = %+v, want exactly %s", label, attendees, attendee)
		valid = false
	}
	for _, property := range append(append([]strictICalProperty{}, organizers...), attendees...) {
		if _, exists := property.Parameters["SCHEDULE-AGENT"]; exists {
			t.Errorf("%s: free-busy reply retains SCHEDULE-AGENT", label)
			valid = false
		}
		if _, exists := property.Parameters["SCHEDULE-STATUS"]; exists {
			t.Errorf("%s: free-busy reply retains SCHEDULE-STATUS", label)
			valid = false
		}
	}
	if sequences := strictSchedulingMatrixProperties(body, "VFREEBUSY", "SEQUENCE"); len(sequences) != 0 {
		t.Errorf("%s: VFREEBUSY REPLY contains forbidden SEQUENCE", label)
		valid = false
	}
	queryStart, _ := time.Parse("20060102T150405Z", "20260202T000000Z")
	queryEnd, _ := time.Parse("20060102T150405Z", "20260203T000000Z")
	busyStart, _ := time.Parse("20060102T150405Z", "20260202T090000Z")
	busyEnd, _ := time.Parse("20060102T150405Z", "20260202T100000Z")
	var periods []strictSchedulingMatrixPeriod
	for _, property := range strictSchedulingMatrixProperties(body, "VFREEBUSY", "FREEBUSY") {
		for _, encoded := range strictICalSplitUnquoted(property.Value, ',') {
			startValue, endValue, found := strings.Cut(strings.TrimSpace(encoded), "/")
			if !found {
				t.Errorf("%s: invalid FREEBUSY period %q", label, encoded)
				valid = false
				continue
			}
			start, startOK := strictSchedulingMatrixUTC(t, label+" FREEBUSY start", startValue)
			end, endOK := strictSchedulingMatrixUTC(t, label+" FREEBUSY end", endValue)
			if !startOK || !endOK {
				valid = false
				continue
			}
			if !start.Before(end) || start.Before(queryStart) || end.After(queryEnd) {
				t.Errorf("%s: FREEBUSY period %q is outside the request or has invalid chronology", label, encoded)
				valid = false
				continue
			}
			periods = append(periods, strictSchedulingMatrixPeriod{start: start, end: end})
		}
	}
	if !strictSchedulingMatrixCover(periods, busyStart, busyEnd) {
		t.Errorf("%s: FREEBUSY periods do not cover the opaque busy interval", label)
		valid = false
	}
	return valid
}

func strictSchedulingMatrixRunFreeBusy(ctx context.Context, t *harness.T, calendar, organizer, attendee string) error {
	uid := fmt.Sprintf("strict-matrix-freebusy-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	busyUID := fmt.Sprintf("strict-matrix-busy-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	busyPath := fixtures.JoinPath(calendar, "freebusy.ics")
	busyBody := strictSchedulingMatrixBusyBody(busyUID)
	resp, err := strictSchedulingMatrixPut(ctx, t.Client2, busyPath, busyBody)
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixExpectResponse(t, "19e.16 free-busy fixture", resp, true) {
		return fmt.Errorf("free-busy fixture returned HTTP %d", resp.Status)
	}
	request := strictSchedulingMatrixFreeBusyRequest(uid, attendee, organizer)
	resp, err = t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleOutboxURL, "/"), request, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	if !strictSchedulingMatrixVerifyFreeBusy(t, "19e.16 VFREEBUSY REQUEST", resp, uid, attendee, organizer) {
		return fmt.Errorf("VFREEBUSY RESPONSE is invalid")
	}
	stored, err := strictSchedulingMatrixGet(ctx, t.Client2, busyPath, 200)
	if err != nil {
		return err
	}
	if !ical.EqualUnordered(busyBody, stored) {
		t.Errorf("19e.16 free-busy POST changed the busy source object")
	}
	return nil
}

func strictSchedulingMatrixRun(ctx context.Context, t *harness.T) error {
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
	calendar := fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path("strict-scheduling-matrix"))
	resp, err := t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendar, Body: dav.MkcalendarBody("strict-scheduling-matrix", "VEVENT", "VTODO", "VFREEBUSY")})
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 || resp.Status == 501 {
		return fmt.Errorf("second-user matrix calendar returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("second-user matrix MKCALENDAR returned HTTP %d", resp.Status)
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
				t.Errorf("first-user matrix object cleanup %s: %v", href, err)
			} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
				t.Errorf("first-user matrix object cleanup %s returned HTTP %d", href, cleanup.Status)
			}
		}
	}
	defer func() {
		cleanupFirst()
		beforeInbox, inboxErr := strictAgentCollectionState(ctx, t.Client, t.Feats.ScheduleInboxURL)
		if inboxErr != nil {
			t.Errorf("second-user matrix cleanup inbox snapshot: %v", inboxErr)
		}
		beforeCalendar, calendarErr := strictDefaultCalendarObjectState(ctx, t)
		if calendarErr != nil {
			t.Errorf("second-user matrix cleanup calendar snapshot: %v", calendarErr)
		}
		cleanup, deleteErr := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(calendar)})
		if deleteErr != nil {
			t.Errorf("second-user matrix calendar cleanup: %v", deleteErr)
		} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
			t.Errorf("second-user matrix calendar cleanup returned HTTP %d", cleanup.Status)
		}
		for i := len(secondUserObjects) - 1; i >= 0; i-- {
			href := secondUserObjects[i]
			cleanup, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
			if err != nil {
				t.Errorf("second-user matrix object cleanup %s: %v", href, err)
			} else if (cleanup.Status < 200 || cleanup.Status >= 300) && cleanup.Status != 404 {
				t.Errorf("second-user matrix object cleanup %s returned HTTP %d", href, cleanup.Status)
			}
		}
		afterInbox, afterInboxErr := strictAgentCollectionState(ctx, t.Client, t.Feats.ScheduleInboxURL)
		if afterInboxErr != nil {
			t.Errorf("second-user matrix final inbox check: %v", afterInboxErr)
		} else if inboxErr == nil {
			strictForceSendDiff(t, beforeInbox, afterInbox, func(href string) {
				trackFirst(href)
				t.Fixtures.Track(href)
			})
		}
		afterCalendar, afterCalendarErr := strictDefaultCalendarObjectState(ctx, t)
		if afterCalendarErr != nil {
			t.Errorf("second-user matrix final calendar check: %v", afterCalendarErr)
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
	enabled := func(component string) bool {
		return !present || components[component]
	}
	first := &strictSchedulingMatrixEndpoint{agent: &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL}, trackFirst: trackFirst}
	second := &strictSchedulingMatrixEndpoint{agent: &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond}}
	ran := false
	for _, component := range []string{"VEVENT", "VTODO"} {
		if !enabled(component) {
			t.Notef("19e.16 %s variants skipped: component is not advertised", component)
			continue
		}
		ran = true
		if err := strictSchedulingMatrixRunComponent(ctx, t, component, calendar, organizer, attendee, first, second); err != nil {
			return err
		}
	}
	if enabled("VEVENT") {
		opaque, err := strictSchedulingMatrixCalendarOpaque(ctx, t, calendar)
		if err != nil {
			return err
		}
		if !opaque {
			t.Notef("19e.16 VFREEBUSY variant skipped: fixture calendar is transparent")
		} else if err := strictSchedulingMatrixRunFreeBusy(ctx, t, calendar, organizer, attendee); err != nil {
			return err
		}
	} else {
		t.Notef("19e.16 VFREEBUSY variant skipped: VEVENT busy-time fixture is not advertised")
	}
	if !ran {
		t.Notef("19e.16 no VEVENT or VTODO scheduling variants are advertised")
	}
	return nil
}

func registerStrictSchedulingMatrix(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling-matrix",
		Cases: []harness.Case{
			{
				ID: "19e.16-scheduling-method-matrix", Group: "strict-scheduling-matrix", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingMatrixRequired,
				Run: strictSchedulingDeliveryCase("19e.16", strictSchedulingMatrixRun),
			},
		},
	})
}
