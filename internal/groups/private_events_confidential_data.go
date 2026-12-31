package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictPrivateEventsConfidentialObject struct {
	component string
	name      string
	path      string
	absolute  string
	uid       string
	access    string
	body      []byte
	filtered  []byte
	secret    string
}

type strictPrivateEventsConfidentialFixture struct {
	calendar    string
	collection  string
	expectedACL []string
	privileges  strictPrivateEventsPublicPrivileges
	supported   map[string]bool
	objects     []*strictPrivateEventsConfidentialObject
}

type strictPrivateEventsConfidentialReport struct {
	owner       bool
	applyFilter bool
	method      string
	path        string
	depth       string
	label       string
	body        []byte
	want        []*strictPrivateEventsConfidentialObject
}

func strictPrivateEventsConfidentialProperties(names ...string) map[string]bool {
	result := map[string]bool{}
	for _, name := range names {
		result[name] = true
	}
	return result
}

var strictPrivateEventsConfidentialAllowlist = map[string]map[string]bool{
	"VCALENDAR": strictPrivateEventsConfidentialProperties("PRODID", "VERSION", "CALSCALE", "X-CALENDARSERVER-ACCESS"),
	"VEVENT":    strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "TRANSP", "DTSTART", "DTEND", "DURATION", "RRULE", "RDATE", "EXDATE"),
	"VTODO":     strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "COMPLETED", "DUE", "DURATION", "RRULE", "RDATE", "EXDATE"),
	"VJOURNAL":  strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "RRULE", "RDATE", "EXDATE"),
	"VFREEBUSY": strictPrivateEventsConfidentialProperties("UID", "DTSTAMP", "DTSTART", "DTEND", "DURATION", "FREEBUSY"),
	"VTIMEZONE": nil,
	"STANDARD":  nil,
	"DAYLIGHT":  nil,
}

func strictPrivateEventsConfidentialComponentAllowed(component string) bool {
	_, ok := strictPrivateEventsConfidentialAllowlist[component]
	return ok
}

func strictPrivateEventsConfidentialPropertyAllowed(component, property string) bool {
	allowed, ok := strictPrivateEventsConfidentialAllowlist[component]
	if !ok {
		return false
	}
	return allowed == nil || allowed[property]
}

func strictPrivateEventsConfidentialFilterComponent(component *strictPrivateEventsComponent) *strictPrivateEventsComponent {
	if !strictPrivateEventsConfidentialComponentAllowed(component.name) {
		return nil
	}
	result := &strictPrivateEventsComponent{name: component.name}
	for _, line := range component.properties {
		name, _, _, ok := strictPrivateEventsProperty(line)
		if ok && strictPrivateEventsConfidentialPropertyAllowed(component.name, name) {
			result.properties = append(result.properties, line)
		}
	}
	for _, child := range component.children {
		if filtered := strictPrivateEventsConfidentialFilterComponent(child); filtered != nil {
			result.children = append(result.children, filtered)
		}
	}
	return result
}

func strictPrivateEventsConfidentialRenderComponent(component *strictPrivateEventsComponent) string {
	var builder strings.Builder
	builder.WriteString("BEGIN:" + component.name + "\r\n")
	for _, property := range component.properties {
		builder.WriteString(property + "\r\n")
	}
	for _, child := range component.children {
		builder.WriteString(strictPrivateEventsConfidentialRenderComponent(child))
	}
	builder.WriteString("END:" + component.name + "\r\n")
	return builder.String()
}

func strictPrivateEventsConfidentialFiltered(body []byte) ([]byte, error) {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return nil, err
	}
	filtered := strictPrivateEventsConfidentialFilterComponent(root)
	if filtered == nil {
		return nil, fmt.Errorf("VCALENDAR root was filtered")
	}
	return []byte(strictPrivateEventsConfidentialRenderComponent(filtered)), nil
}

func strictPrivateEventsConfidentialValidateFiltered(body []byte, requireAccess bool) error {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return err
	}
	var walk func(*strictPrivateEventsComponent, string) error
	walk = func(component *strictPrivateEventsComponent, path string) error {
		current := path + "/" + component.name
		if !strictPrivateEventsConfidentialComponentAllowed(component.name) {
			return fmt.Errorf("%s is not an allowed component", current)
		}
		for _, line := range component.properties {
			name, _, _, ok := strictPrivateEventsProperty(line)
			if !ok {
				return fmt.Errorf("%s contains a malformed property", current)
			}
			if !strictPrivateEventsConfidentialPropertyAllowed(component.name, name) {
				return fmt.Errorf("%s contains non-allowlisted property %s", current, name)
			}
		}
		for _, child := range component.children {
			if err := walk(child, current); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return err
	}
	if requireAccess {
		return strictPrivateEventsCheckAccess(body, "CONFIDENTIAL")
	}
	return nil
}

func strictPrivateEventsConfidentialDocument(component, uid, access, secret string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//strict confidential filtering//EN",
		"CALSCALE:GREGORIAN",
		"METHOD:PUBLISH",
		"X-CALENDARSERVER-ACCESS;X-FIXTURE=owner-roundtrip:" + access,
		"X-ROOT-MARKER:" + secret,
		"BEGIN:VTIMEZONE",
		"TZID:America/New_York",
		"X-TIMEZONE-MARKER:keep-timezone",
		"BEGIN:DAYLIGHT",
		"DTSTART:20070311T020000",
		"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"TZNAME:EDT",
		"X-DAYLIGHT-MARKER:keep-daylight",
		"END:DAYLIGHT",
		"BEGIN:STANDARD",
		"DTSTART:20071104T020000",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"TZNAME:EST",
		"X-STANDARD-MARKER:keep-standard",
		"END:STANDARD",
		"END:VTIMEZONE",
	}
	switch component {
	case "VEVENT":
		lines = append(lines,
			"BEGIN:VEVENT",
			"UID:"+uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260102T090000",
			"DTEND;TZID=America/New_York:20260102T100000",
			"RRULE:FREQ=WEEKLY;COUNT=4",
			"RDATE;TZID=America/New_York:20260110T090000",
			"EXDATE;TZID=America/New_York:20260116T090000",
			"SEQUENCE:0",
			"STATUS;LANGUAGE=en:CONFIRMED",
			"TRANSP:OPAQUE",
			"SUMMARY;LANGUAGE=en:"+secret,
			"DESCRIPTION:"+secret,
			"ATTENDEE;PARTSTAT=ACCEPTED:mailto:owner@example.test",
			"X-OWNER-MARKER:"+secret,
			"BEGIN:VALARM",
			"ACTION:DISPLAY",
			"TRIGGER:-PT15M",
			"DESCRIPTION:"+secret,
			"X-ALARM-MARKER:"+secret,
			"END:VALARM",
			"END:VEVENT",
			"BEGIN:VEVENT",
			"UID:"+uid,
			"RECURRENCE-ID;TZID=America/New_York:20260109T090000",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260109T110000",
			"DURATION:PT1H",
			"SEQUENCE:1",
			"STATUS;LANGUAGE=en:CONFIRMED",
			"TRANSP:OPAQUE",
			"SUMMARY;LANGUAGE=en:"+secret,
			"X-OVERRIDE-MARKER:"+secret,
			"END:VEVENT")
	case "VTODO":
		lines = append(lines,
			"BEGIN:VTODO",
			"UID:"+uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260102T090000",
			"DUE;TZID=America/New_York:20260102T100000",
			"COMPLETED:20260102T120000Z",
			"RRULE:FREQ=WEEKLY;COUNT=4",
			"RDATE;TZID=America/New_York:20260110T090000",
			"EXDATE;TZID=America/New_York:20260116T090000",
			"SEQUENCE:0",
			"STATUS;LANGUAGE=en:COMPLETED",
			"SUMMARY;LANGUAGE=en:"+secret,
			"DESCRIPTION:"+secret,
			"ATTENDEE;PARTSTAT=ACCEPTED:mailto:owner@example.test",
			"X-OWNER-MARKER:"+secret,
			"BEGIN:VALARM",
			"ACTION:DISPLAY",
			"TRIGGER:-PT15M",
			"DESCRIPTION:"+secret,
			"END:VALARM",
			"END:VTODO",
			"BEGIN:VTODO",
			"UID:"+uid,
			"RECURRENCE-ID;TZID=America/New_York:20260109T090000",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260109T110000",
			"DURATION:PT1H",
			"SEQUENCE:1",
			"STATUS;LANGUAGE=en:CONFIRMED",
			"SUMMARY;LANGUAGE=en:"+secret,
			"END:VTODO")
	case "VJOURNAL":
		lines = append(lines,
			"BEGIN:VJOURNAL",
			"UID:"+uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART;VALUE=DATE:20260102",
			"RRULE:FREQ=DAILY;COUNT=4",
			"RDATE;VALUE=DATE:20260106",
			"EXDATE;VALUE=DATE:20260105",
			"SEQUENCE:0",
			"STATUS;LANGUAGE=en:FINAL",
			"SUMMARY;LANGUAGE=en:"+secret,
			"DESCRIPTION:"+secret,
			"X-OWNER-MARKER:"+secret,
			"END:VJOURNAL",
			"BEGIN:VJOURNAL",
			"UID:"+uid,
			"RECURRENCE-ID;VALUE=DATE:20260103",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;VALUE=DATE:20260104",
			"SEQUENCE:1",
			"STATUS;LANGUAGE=en:FINAL",
			"SUMMARY;LANGUAGE=en:"+secret,
			"END:VJOURNAL")
	case "VFREEBUSY":
		lines = append(lines,
			"BEGIN:VFREEBUSY",
			"UID:"+uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART:20260102T090000Z",
			"DTEND:20260102T100000Z",
			"FREEBUSY;FBTYPE=BUSY:20260102T090000Z/20260102T100000Z",
			"COMMENT;LANGUAGE=en:"+secret,
			"CONTACT:"+secret,
			"X-OWNER-MARKER:"+secret,
			"END:VFREEBUSY")
	default:
		panic("unknown confidential fixture component " + component)
	}
	lines = append(lines, "END:VCALENDAR")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsConfidentialOwnerRead(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject, label string) ([]byte, error) {
	response, err := t.Fixtures.GET(ctx, object.path)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" owner GET", response)
	if response.Status != http.StatusOK {
		return nil, strictPrivateEventsFailure(t, "%s owner GET returned HTTP %d", label, response.Status)
	}
	want, err := strictPrivateEventsCanonical(object.body)
	if err != nil {
		return nil, err
	}
	got, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		return nil, strictPrivateEventsFailure(t, "%s owner GET returned invalid hierarchical data: %v", label, err)
	}
	if got != want {
		t.Errorf("%s owner GET changed hierarchical data", label)
	}
	if err := strictPrivateEventsCheckAccess(response.Body, object.access); err != nil {
		t.Errorf("%s owner GET access property: %v", label, err)
	}
	if got != want {
		return nil, fmt.Errorf("%s owner data differs", label)
	}
	return response.Body, nil
}

func strictPrivateEventsConfidentialCheckData(t *harness.T, label string, data []byte, object *strictPrivateEventsConfidentialObject, applyFilter bool) error {
	valid := true
	if applyFilter && object.access == "CONFIDENTIAL" {
		if err := strictPrivateEventsConfidentialValidateFiltered(data, true); err != nil {
			t.Errorf("%s returned data outside the CONFIDENTIAL allowlist: %v", label, err)
			valid = false
		}
		if object.secret != "" && strings.Contains(string(data), object.secret) {
			t.Errorf("%s leaked confidential marker %q", label, object.secret)
			valid = false
		}
	}
	if applyFilter && object.access == "RESTRICTED" {
		if err := strictPrivateEventsRestrictedValidateFiltered(data, true); err != nil {
			t.Errorf("%s returned data outside the RESTRICTED allowlist: %v", label, err)
			valid = false
		}
		if object.secret != "" && strings.Contains(string(data), object.secret) {
			t.Errorf("%s leaked restricted marker %q", label, object.secret)
			valid = false
		}
	}
	expected := object.body
	if applyFilter {
		expected = object.filtered
	}
	want, err := strictPrivateEventsCanonical(expected)
	if err != nil {
		return err
	}
	got, err := strictPrivateEventsCanonical(data)
	if err != nil {
		t.Errorf("%s returned invalid hierarchical data: %v", label, err)
		return err
	}
	if got != want {
		t.Errorf("%s returned hierarchical data differing from the expected fixture", label)
		valid = false
	}
	if err := strictPrivateEventsCheckAccess(data, object.access); err != nil {
		t.Errorf("%s access property: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s data validation failed", label)
	}
	return nil
}

func strictPrivateEventsConfidentialGet(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject, label string) error {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodGet, object.absolute, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	return strictPrivateEventsConfidentialCheckData(t, label, response.Body, object, true)
}

func strictPrivateEventsConfidentialReportRun(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, report strictPrivateEventsConfidentialReport) error {
	headers := map[string]string{"Depth": report.depth, "Content-Type": "application/xml; charset=utf-8"}
	var responseStatus int
	var responseBody []byte
	if report.owner {
		response, err := t.Fixtures.Request(ctx, report.method, strings.TrimPrefix(report.path, "/"), report.body, headers)
		if err != nil {
			return err
		}
		responseStatus = response.Status
		responseBody = response.Body
		strictNoteStatus(t, report.label, response)
	} else {
		response, err := strictPrivateEventsPublicSecondRequest(ctx, t, report.method, report.path, report.body, headers)
		if err != nil {
			return err
		}
		responseStatus = response.Status
		responseBody = response.Body
		strictNoteStatus(t, report.label, response)
	}
	if responseStatus != http.StatusMultiStatus {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d, want 207", report.label, responseStatus)
	}
	root, err := strictParseXML(responseBody)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned malformed XML: %v", report.label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictPrivateEventsFailure(t, "%s response root is not DAV:multistatus", report.label)
	}
	resolver := t.Client2
	if report.owner {
		resolver = t.Client
	}
	responses := map[string]*strictXMLNode{}
	valid := true
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
			code, statusErr := dav.StatusCode(status)
			if statusErr != nil || code >= 400 {
				t.Errorf("%s response %q has error status %q", report.label, href, status)
				valid = false
			}
		}
		resolved, resolveErr := strictSharingResolvePath(resolver, "/", href)
		if resolveErr != nil {
			t.Errorf("%s response href %q is invalid: %v", report.label, href, resolveErr)
			valid = false
			continue
		}
		path := strictHrefPath(resolved)
		if responses[path] != nil {
			t.Errorf("%s returned duplicate response href %q", report.label, href)
			valid = false
			continue
		}
		responses[path] = response
	}
	if len(responses) != len(report.want) {
		t.Errorf("%s response count = %d, want %d", report.label, len(responses), len(report.want))
		valid = false
	}
	for _, object := range report.want {
		path := strictHrefPath(object.absolute)
		response := responses[path]
		if response == nil {
			t.Errorf("%s omitted expected response %s", report.label, object.absolute)
			valid = false
			continue
		}
		if report.applyFilter && object.access == "CONFIDENTIAL" && object.secret != "" && strings.Contains(string(responseBody), object.secret) {
			t.Errorf("%s leaked confidential marker %q outside calendar-data validation", report.label, object.secret)
			valid = false
		}
		if report.applyFilter && object.access == "RESTRICTED" && object.secret != "" && strings.Contains(string(responseBody), object.secret) {
			t.Errorf("%s leaked restricted marker %q outside calendar-data validation", report.label, object.secret)
			valid = false
		}
		values := strictSuccessfulCalendarData(response)
		if len(values) != 1 {
			t.Errorf("%s returned %d successful calendar-data values for %s, want 1", report.label, len(values), object.absolute)
			valid = false
			continue
		}
		if err := strictPrivateEventsConfidentialCheckData(t, report.label+" "+object.name, []byte(values[0]), object, report.applyFilter); err != nil {
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s response validation failed", report.label)
	}
	return nil
}

func strictPrivateEventsConfidentialMultigetBody(objects []*strictPrivateEventsConfidentialObject) []byte {
	hrefs := make([]string, 0, len(objects))
	for _, object := range objects {
		hrefs = append(hrefs, object.absolute)
	}
	return dav.MultigetBody("calendar-data", hrefs)
}

func strictPrivateEventsConfidentialFreeBusy(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture) error {
	return strictPrivateEventsConfidentialFreeBusyLabel(ctx, t, fixture, "19j.5 non-owner CONFIDENTIAL free-busy-query")
}

func strictPrivateEventsConfidentialFreeBusyLabel(ctx context.Context, t *harness.T, fixture *strictPrivateEventsConfidentialFixture, label string) error {
	body := dav.FreeBusyQueryBody("20260101T000000Z", "20270101T000000Z")
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "REPORT", fixture.collection, body, map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d, want 200", label, response.Status)
	}
	valid := true
	for _, object := range fixture.objects {
		if object.secret != "" && strings.Contains(string(response.Body), object.secret) {
			t.Errorf("%s leaked confidential marker %q", label, object.secret)
			valid = false
		}
	}
	if err := strictPrivateEventsConfidentialValidateFiltered(response.Body, false); err != nil {
		t.Errorf("%s returned data outside the CONFIDENTIAL allowlist: %v", label, err)
		valid = false
	}
	root, err := strictPrivateEventsParse(response.Body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned invalid hierarchical iCalendar data: %v", label, err)
	}
	freeBusyComponents := 0
	freeBusy := false
	var walk func(*strictPrivateEventsComponent)
	walk = func(component *strictPrivateEventsComponent) {
		if component.name == "VFREEBUSY" {
			freeBusyComponents++
			for _, line := range component.properties {
				name, _, _, ok := strictPrivateEventsProperty(line)
				if ok && name == "FREEBUSY" {
					freeBusy = true
				}
			}
		}
		for _, child := range component.children {
			walk(child)
		}
	}
	walk(root)
	if freeBusyComponents != 1 {
		t.Errorf("%s returned %d VFREEBUSY components, want exactly 1", label, freeBusyComponents)
		valid = false
	}
	if !freeBusy {
		t.Errorf("%s returned no VFREEBUSY FREEBUSY property for the matching opaque fixtures", label)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s validation failed", label)
	}
	return nil
}
