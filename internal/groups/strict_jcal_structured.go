package groups

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"sort"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictJCalStructuredMediaType = "application/calendar+json"

type strictJCalStructuredProperty struct {
	Name       string
	Parameters map[string]any
	Type       string
	Values     []any
}

type strictJCalStructuredComponent struct {
	Name       string
	Properties []strictJCalStructuredProperty
	Components []strictJCalStructuredComponent
}

func strictJCalStructuredParameterValue(value any) bool {
	switch typed := value.(type) {
	case string:
		return true
	case []any:
		if len(typed) == 0 {
			return false
		}
		for _, element := range typed {
			if _, ok := element.(string); !ok {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func strictJCalStructuredParseProperty(raw any) (strictJCalStructuredProperty, error) {
	array, ok := raw.([]any)
	if !ok || len(array) < 4 {
		return strictJCalStructuredProperty{}, fmt.Errorf("property is not an array with at least four elements")
	}
	name, ok := array[0].(string)
	if !ok || name == "" || name != strings.ToLower(name) {
		return strictJCalStructuredProperty{}, fmt.Errorf("property name is not a lowercase string: %v", array[0])
	}
	parameters, ok := array[1].(map[string]any)
	if !ok {
		return strictJCalStructuredProperty{}, fmt.Errorf("%s parameters are not an object", name)
	}
	for parameter, value := range parameters {
		if parameter == "" || parameter != strings.ToLower(parameter) {
			return strictJCalStructuredProperty{}, fmt.Errorf("%s has non-lowercase parameter %q", name, parameter)
		}
		if parameter == "value" {
			return strictJCalStructuredProperty{}, fmt.Errorf("%s leaks the VALUE parameter", name)
		}
		if !strictJCalStructuredParameterValue(value) {
			return strictJCalStructuredProperty{}, fmt.Errorf("%s parameter %s is not a string or string array", name, parameter)
		}
	}
	valueType, ok := array[2].(string)
	if !ok || valueType == "" || valueType != strings.ToLower(valueType) {
		return strictJCalStructuredProperty{}, fmt.Errorf("%s has invalid value type %v", name, array[2])
	}
	return strictJCalStructuredProperty{Name: name, Parameters: parameters, Type: valueType, Values: array[3:]}, nil
}

func strictJCalStructuredParseComponent(raw any) (strictJCalStructuredComponent, error) {
	array, ok := raw.([]any)
	if !ok || len(array) != 3 {
		return strictJCalStructuredComponent{}, fmt.Errorf("component is not a three-element array")
	}
	name, ok := array[0].(string)
	if !ok || name == "" || name != strings.ToLower(name) {
		return strictJCalStructuredComponent{}, fmt.Errorf("component name is not a lowercase string: %v", array[0])
	}
	propertyArrays, ok := array[1].([]any)
	if !ok {
		return strictJCalStructuredComponent{}, fmt.Errorf("%s properties are not an array", name)
	}
	componentArrays, ok := array[2].([]any)
	if !ok {
		return strictJCalStructuredComponent{}, fmt.Errorf("%s subcomponents are not an array", name)
	}
	component := strictJCalStructuredComponent{Name: name}
	for _, rawProperty := range propertyArrays {
		property, err := strictJCalStructuredParseProperty(rawProperty)
		if err != nil {
			return strictJCalStructuredComponent{}, fmt.Errorf("%s: %w", name, err)
		}
		component.Properties = append(component.Properties, property)
	}
	for _, rawComponent := range componentArrays {
		child, err := strictJCalStructuredParseComponent(rawComponent)
		if err != nil {
			return strictJCalStructuredComponent{}, err
		}
		component.Components = append(component.Components, child)
	}
	return component, nil
}

func strictJCalStructuredDecode(body []byte) (strictJCalStructuredComponent, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return strictJCalStructuredComponent{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return strictJCalStructuredComponent{}, fmt.Errorf("multiple JSON values")
		}
		return strictJCalStructuredComponent{}, err
	}
	root, err := strictJCalStructuredParseComponent(raw)
	if err != nil {
		return strictJCalStructuredComponent{}, err
	}
	if root.Name != "vcalendar" {
		return strictJCalStructuredComponent{}, fmt.Errorf("root component = %q, want vcalendar", root.Name)
	}
	return root, nil
}

func strictJCalStructuredProperties(component strictJCalStructuredComponent, name string) []strictJCalStructuredProperty {
	var properties []strictJCalStructuredProperty
	for _, property := range component.Properties {
		if property.Name == name {
			properties = append(properties, property)
		}
	}
	return properties
}

func strictJCalStructuredComponents(component strictJCalStructuredComponent, name string) []strictJCalStructuredComponent {
	var components []strictJCalStructuredComponent
	for _, child := range component.Components {
		if child.Name == name {
			components = append(components, child)
		}
	}
	return components
}

func strictJCalStructuredExpectProperties(t *harness.T, label string, component strictJCalStructuredComponent, name, valueType string, count int) []strictJCalStructuredProperty {
	properties := strictJCalStructuredProperties(component, name)
	if len(properties) != count {
		t.Errorf("%s: %s property count = %d, want %d", label, name, len(properties), count)
	}
	for _, property := range properties {
		if property.Type != valueType {
			t.Errorf("%s: %s type = %q, want %q", label, name, property.Type, valueType)
		}
	}
	return properties
}

func strictJCalStructuredString(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok
}

func strictJCalStructuredExpectStringValue(t *harness.T, label string, property strictJCalStructuredProperty, want string) bool {
	if len(property.Values) != 1 {
		t.Errorf("%s: %s value count = %d, want one", label, property.Name, len(property.Values))
		return false
	}
	got, ok := strictJCalStructuredString(property.Values[0])
	if !ok || got != want {
		t.Errorf("%s: %s value = %v, want %q", label, property.Name, property.Values[0], want)
		return false
	}
	return true
}

func strictJCalStructuredExpectStringProperty(t *harness.T, label string, component strictJCalStructuredComponent, name, valueType, want string) bool {
	properties := strictJCalStructuredExpectProperties(t, label, component, name, valueType, 1)
	if len(properties) != 1 {
		return false
	}
	return strictJCalStructuredExpectStringValue(t, label, properties[0], want)
}

func strictJCalStructuredStrings(value any) ([]string, bool) {
	array, ok := value.([]any)
	if !ok {
		return nil, false
	}
	values := make([]string, 0, len(array))
	for _, element := range array {
		text, ok := element.(string)
		if !ok {
			return nil, false
		}
		values = append(values, text)
	}
	return values, true
}

func strictJCalStructuredSameStrings(a, b []string, ordered bool) bool {
	if len(a) != len(b) {
		return false
	}
	if !ordered {
		a = append([]string(nil), a...)
		b = append([]string(nil), b...)
		sort.Strings(a)
		sort.Strings(b)
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func strictJCalStructuredExpectParameterString(t *harness.T, label string, property strictJCalStructuredProperty, name, want string, allowSingletonArray bool) bool {
	value, exists := property.Parameters[name]
	if !exists {
		t.Errorf("%s: %s lacks parameter %s", label, property.Name, name)
		return false
	}
	if text, ok := value.(string); ok {
		if text != want {
			t.Errorf("%s: %s parameter %s = %q, want %q", label, property.Name, name, text, want)
			return false
		}
		return true
	}
	values, ok := strictJCalStructuredStrings(value)
	if allowSingletonArray && ok && len(values) == 1 && values[0] == want {
		return true
	}
	t.Errorf("%s: %s parameter %s = %v, want %q", label, property.Name, name, value, want)
	return false
}

func strictJCalStructuredExpectParameterSet(t *harness.T, label string, property strictJCalStructuredProperty, name string, want []string) bool {
	value, exists := property.Parameters[name]
	if !exists {
		t.Errorf("%s: %s lacks parameter %s", label, property.Name, name)
		return false
	}
	values, ok := strictJCalStructuredStrings(value)
	if !ok {
		t.Errorf("%s: %s parameter %s = %v, want a string array", label, property.Name, name, value)
		return false
	}
	if !strictJCalStructuredSameStrings(values, want, false) {
		t.Errorf("%s: %s parameter %s = %q, want %q", label, property.Name, name, values, want)
		return false
	}
	return true
}

func strictJCalStructuredNumber(value any) (float64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(number.String(), 64)
	return parsed, err == nil
}

func strictJCalStructuredVerifyGEO(t *harness.T, label string, component strictJCalStructuredComponent) {
	properties := strictJCalStructuredExpectProperties(t, label, component, "geo", "float", 1)
	if len(properties) != 1 || len(properties[0].Values) != 1 {
		if len(properties) == 1 {
			t.Errorf("%s: geo value count = %d, want one coordinate array", label, len(properties[0].Values))
		}
		return
	}
	coordinates, ok := properties[0].Values[0].([]any)
	if !ok || len(coordinates) != 2 {
		t.Errorf("%s: geo value = %v, want two numeric coordinates", label, properties[0].Values[0])
		return
	}
	latitude, latOK := strictJCalStructuredNumber(coordinates[0])
	longitude, lonOK := strictJCalStructuredNumber(coordinates[1])
	if !latOK || !lonOK || latitude != 37.386013 || longitude != -122.082932 {
		t.Errorf("%s: geo coordinates = %v, want [37.386013 -122.082932]", label, coordinates)
	}
}

func strictJCalStructuredVerifyRequestStatus(t *harness.T, label string, component strictJCalStructuredComponent) {
	properties := strictJCalStructuredExpectProperties(t, label, component, "request-status", "text", 2)
	expected := map[string][]string{
		"2.0": {"2.0", "Success"},
		"3.7": {"3.7", "Invalid calendar user", "ATTENDEE:mailto:jsmith@example.org"},
	}
	seen := map[string]bool{}
	for _, property := range properties {
		if len(property.Values) != 1 {
			t.Errorf("%s: request-status value count = %d, want one array", label, len(property.Values))
			continue
		}
		values, ok := strictJCalStructuredStrings(property.Values[0])
		if !ok || len(values) == 0 {
			t.Errorf("%s: request-status value = %v, want a string array", label, property.Values[0])
			continue
		}
		want, exists := expected[values[0]]
		if !exists || seen[values[0]] || !strictJCalStructuredSameStrings(values, want, true) {
			t.Errorf("%s: request-status value = %q, want the matching two-/three-part value", label, values)
			continue
		}
		seen[values[0]] = true
	}
	for code := range expected {
		if !seen[code] {
			t.Errorf("%s: request-status %s is missing or invalid", label, code)
		}
	}
}

func strictJCalStructuredVerify(t *harness.T, label string, body []byte, uid string) {
	root, err := strictJCalStructuredDecode(body)
	if err != nil {
		t.Errorf("%s: invalid jCal: %v", label, err)
		return
	}
	if len(root.Properties) != 2 {
		t.Errorf("%s: VCALENDAR property count = %d, want 2", label, len(root.Properties))
	}
	strictJCalStructuredExpectStringProperty(t, label, root, "version", "text", "2.0")
	strictJCalStructuredExpectStringProperty(t, label, root, "prodid", "text", "-//caldavtest//EN")
	if len(root.Components) != 2 {
		t.Errorf("%s: VCALENDAR component count = %d, want 2", label, len(root.Components))
	}
	vevents := strictJCalStructuredComponents(root, "vevent")
	extensions := strictJCalStructuredComponents(root, "x-caldavtest-component")
	if len(vevents) != 1 {
		t.Errorf("%s: VEVENT count = %d, want one", label, len(vevents))
	}
	if len(extensions) != 1 {
		t.Errorf("%s: extension component count = %d, want one", label, len(extensions))
	}
	if len(vevents) == 1 {
		event := vevents[0]
		if len(event.Properties) != 12 {
			t.Errorf("%s: VEVENT property count = %d, want 12", label, len(event.Properties))
		}
		if len(event.Components) != 0 {
			t.Errorf("%s: VEVENT subcomponent count = %d, want zero", label, len(event.Components))
		}
		strictJCalStructuredExpectStringProperty(t, label, event, "uid", "text", uid)
		strictJCalStructuredExpectStringProperty(t, label, event, "dtstamp", "date-time", "2026-01-01T00:00:00Z")
		strictJCalStructuredExpectStringProperty(t, label, event, "dtstart", "date-time", "2026-02-02T09:00:00Z")
		strictJCalStructuredExpectStringProperty(t, label, event, "dtend", "date-time", "2026-02-02T10:00:00Z")
		strictJCalStructuredExpectStringProperty(t, label, event, "summary", "text", "Structured values")
		strictJCalStructuredVerifyGEO(t, label, event)
		strictJCalStructuredVerifyRequestStatus(t, label, event)
		attendees := strictJCalStructuredExpectProperties(t, label, event, "attendee", "cal-address", 1)
		if len(attendees) == 1 {
			attendee := attendees[0]
			strictJCalStructuredExpectStringValue(t, label, attendee, "mailto:jsmith@example.org")
			strictJCalStructuredExpectParameterSet(t, label, attendee, "delegated-to", []string{"mailto:jdoe@example.org", "mailto:jqpublic@example.org"})
			strictJCalStructuredExpectParameterString(t, label, attendee, "partstat", "ACCEPTED", true)
			strictJCalStructuredExpectParameterString(t, label, attendee, "x-caldavtest-meta", "Metadata", false)
		}
		categories := strictJCalStructuredExpectProperties(t, label, event, "categories", "text", 1)
		if len(categories) == 1 {
			values, ok := strictJCalStructuredStrings(categories[0].Values)
			if !ok || !strictJCalStructuredSameStrings(values, []string{"Meetings", "Work"}, false) {
				t.Errorf("%s: categories values = %v, want Meetings and Work", label, categories[0].Values)
			}
		}
		coffee := strictJCalStructuredExpectProperties(t, label, event, "x-caldavtest-coffee-data", "unknown", 1)
		if len(coffee) == 1 {
			strictJCalStructuredExpectStringValue(t, label, coffee[0], "Stenophylla;Guinea\\,Africa")
			strictJCalStructuredExpectParameterString(t, label, coffee[0], "x-caldavtest-meta", "Metadata", false)
		}
		deadlines := strictJCalStructuredExpectProperties(t, label, event, "x-caldavtest-deadline", "date-time", 1)
		if len(deadlines) == 1 {
			strictJCalStructuredExpectStringValue(t, label, deadlines[0], "2011-05-12T12:00:00Z")
			if len(deadlines[0].Parameters) != 0 {
				t.Errorf("%s: typed extension parameters = %v, want none", label, deadlines[0].Parameters)
			}
		}
		starts := strictJCalStructuredProperties(event, "dtstart")
		if len(starts) == 1 && len(starts[0].Parameters) != 0 {
			t.Errorf("%s: DTSTART parameters = %v, want none", label, starts[0].Parameters)
		}
	}
	if len(extensions) == 1 {
		extension := extensions[0]
		if len(extension.Properties) != 1 || len(extension.Components) != 0 {
			t.Errorf("%s: extension property/subcomponent counts = %d/%d, want 1/0", label, len(extension.Properties), len(extension.Components))
		}
		strictJCalStructuredExpectStringProperty(t, label, extension, "x-caldavtest-inner", "unknown", "inner-value")
	}
}

func strictJCalStructuredBody(uid string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//EN",
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART;VALUE=DATE-TIME:20260202T090000Z",
		"DTEND:20260202T100000Z",
		"SUMMARY:Structured values",
		"GEO:37.386013;-122.082932",
		"REQUEST-STATUS:2.0;Success",
		"REQUEST-STATUS:3.7;Invalid calendar user;ATTENDEE:\r\n mailto:jsmith@example.org",
		"ATTENDEE;DELEGATED-TO=\"mailto:jdoe@example.org\",\"mailto:jqpublic@example.org\";PARTSTAT=ACCEPTED;X-CALDAVTEST-META=Metadata:\r\n mailto:jsmith@example.org",
		"CATEGORIES:Meetings,Work",
		"X-CALDAVTEST-COFFEE-DATA;X-CALDAVTEST-META=Metadata:Stenophylla;Guinea\\,Africa",
		"X-CALDAVTEST-DEADLINE;VALUE=DATE-TIME:20110512T120000Z",
		"END:VEVENT",
		"BEGIN:X-CALDAVTEST-COMPONENT",
		"X-CALDAVTEST-INNER:inner-value",
		"END:X-CALDAVTEST-COMPONENT",
		"END:VCALENDAR",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictJCalStructuredExpectMediaType(t *harness.T, label, contentType, want string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Errorf("%s: invalid Content-Type %q: %v", label, contentType, err)
		return false
	}
	if !strings.EqualFold(mediaType, want) {
		t.Errorf("%s: media type = %q, want %q", label, mediaType, want)
		return false
	}
	return true
}

func strictJCalStructuredGET(ctx context.Context, t *harness.T, path, uid string) error {
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "GET", Path: path,
		Headers: map[string]string{"Accept": strictJCalStructuredMediaType},
	})
	if err != nil {
		return err
	}
	label := "19e.19a jCal GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return nil
	}
	strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), strictJCalStructuredMediaType)
	strictJCalStructuredVerify(t, label, resp.Body, uid)
	return nil
}

func strictJCalStructuredDataNodes(node *strictXMLNode) []*strictXMLNode {
	var nodes []*strictXMLNode
	if node.Name.Space == caldavNamespace && node.Name.Local == "calendar-data" {
		nodes = append(nodes, node)
	}
	for _, child := range node.Children {
		nodes = append(nodes, strictJCalStructuredDataNodes(child)...)
	}
	return nodes
}

func strictJCalStructuredVerifyReport(t *harness.T, label string, body []byte, path, uid string) {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed REPORT XML: %v", label, err)
		return
	}
	if root == nil || root.Name.Space == "" || root.Name.Local != "multistatus" || root.Name.Space != davNamespace {
		t.Errorf("%s: response root is not DAV:multistatus", label)
		return
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: response count = %d, want one", label, len(responses))
		return
	}
	response := responses[0]
	href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
	if strictHrefPath(href) != strictHrefPath(path) {
		t.Errorf("%s: response href = %q, want %q", label, href, path)
	}
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		code := strictStatusCode(t, label+" response status", status)
		if code < 200 || code >= 300 {
			t.Errorf("%s: response status = %q, want 2xx", label, status)
		}
	}
	if strictXMLFirst(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful response contains DAV:error", label)
	}
	nodes := strictJCalStructuredDataNodes(response)
	data := strictXMLProperty(response, caldavNamespace, "calendar-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: calendar-data count = %d with 200 propstat %v, want exactly one", label, len(nodes), data != nil)
		return
	}
	contentType := strictXMLAttr(data, "", "content-type")
	if contentType == "" {
		contentType = "text/calendar"
	}
	strictJCalStructuredExpectMediaType(t, label, contentType, strictJCalStructuredMediaType)
	strictJCalStructuredVerify(t, label, []byte(strictXMLText(data)), uid)
}

func strictJCalStructuredReport(ctx context.Context, t *harness.T, calendar, path, uid, report string) error {
	property := `<D:prop><C:calendar-data content-type="application/calendar+json"/></D:prop>`
	depth := "1"
	var body []byte
	if report == "calendar-multiget" {
		depth = "0"
		body = []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + `<D:href>` + xmlEsc(path) + `</D:href></C:calendar-multiget>`)
	} else {
		body = []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + `<C:filter><C:comp-filter name="VCALENDAR"/></C:filter></C:calendar-query>`)
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", calendar, body, map[string]string{"Depth": depth, "Accept": strictJCalStructuredMediaType, "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	label := "19e.19a jCal " + report
	strictNoteStatus(t, label, resp)
	if resp.Status != 207 {
		t.Errorf("%s: HTTP %d, want 207", label, resp.Status)
		return nil
	}
	strictJCalStructuredVerifyReport(t, label, resp.Body, path, uid)
	return nil
}

func strictJCalStructuredICalendarLines(body []byte) []string {
	lines := ical.Unfold(string(body))
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	sort.Strings(lines)
	return lines
}

func strictJCalStructuredICalendarEqual(a, b []byte) bool {
	first := strictJCalStructuredICalendarLines(a)
	second := strictJCalStructuredICalendarLines(b)
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

func strictJCalStructuredRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-structured"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-structured", "VEVENT"); err != nil {
		return err
	}
	media, err := strictCalendarMediaTypes(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !strictCalendarMediaSupported(media, "text/calendar", "2.0") {
		return fmt.Errorf("fixture calendar does not advertise text/calendar 2.0 storage: %w", fixtures.ErrUnsupported)
	}
	uid := fmt.Sprintf("strict-jcal-structured-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, "structured.ics")
	body := strictJCalStructuredBody(uid)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19e.19a structured source PUT", created)
	if created.Status != 200 && created.Status != 201 && created.Status != 204 {
		t.Errorf("19e.19a structured source PUT: HTTP %d, want 200, 201, or 204", created.Status)
		return fmt.Errorf("structured source fixture was not stored")
	}
	if err := strictJCalStructuredGET(ctx, t, path, uid); err != nil {
		return err
	}
	if strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "2.0") {
		for _, report := range []string{"calendar-query", "calendar-multiget"} {
			if err := strictJCalStructuredReport(ctx, t, calendar, path, uid, report); err != nil {
				return err
			}
		}
	} else {
		t.Notef("19e.19a REPORT variants skipped: application/calendar+json is not advertised for this calendar")
	}
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "GET", Path: path,
		Headers: map[string]string{"Accept": "text/calendar"},
	})
	if err != nil {
		return err
	}
	label := "19e.19a source preservation"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
	} else {
		strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), "text/calendar")
		if !strictJCalStructuredICalendarEqual(resp.Body, body) {
			t.Errorf("%s: conversion changed the source iCalendar semantically", label)
		}
	}
	return nil
}

func registerStrictJCalStructured(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-structured",
		Cases: []harness.Case{
			{
				ID: "19e.19a-jcal-structured-values", Group: "strict-jcal-structured", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalStructuredRun,
			},
		},
	})
}
