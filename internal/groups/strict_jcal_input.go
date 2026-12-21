package groups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictJCalInputFixture struct {
	name      string
	component string
	document  func(string) any
}

func strictJCalInputParams() map[string]any {
	return map[string]any{}
}

func strictJCalInputProperty(name string, parameters map[string]any, valueType string, values ...any) []any {
	property := []any{name, parameters, valueType}
	return append(property, values...)
}

func strictJCalInputComponent(name string, properties []any, components ...any) []any {
	children := append([]any{}, components...)
	return []any{name, properties, children}
}

func strictJCalInputRootProperties(extra ...any) []any {
	properties := []any{
		strictJCalInputProperty("version", strictJCalInputParams(), "text", "2.0"),
		strictJCalInputProperty("prodid", strictJCalInputParams(), "text", "-//caldavtest//EN"),
	}
	return append(properties, extra...)
}

func strictJCalInputDocument(properties []any, components ...any) any {
	children := append([]any{}, components...)
	return []any{"vcalendar", properties, children}
}

func strictJCalInputTimezone() []any {
	standard := strictJCalInputComponent("standard", []any{
		strictJCalInputProperty("dtstart", strictJCalInputParams(), "date-time", "1970-11-01T02:00:00"),
		strictJCalInputProperty("tzoffsetfrom", strictJCalInputParams(), "utc-offset", "-04:00"),
		strictJCalInputProperty("tzoffsetto", strictJCalInputParams(), "utc-offset", "-05:00"),
		strictJCalInputProperty("tzname", strictJCalInputParams(), "text", "EST"),
		strictJCalInputProperty("rrule", strictJCalInputParams(), "recur", map[string]any{
			"freq": "YEARLY", "bymonth": json.Number("11"), "byday": "1SU",
		}),
	})
	daylight := strictJCalInputComponent("daylight", []any{
		strictJCalInputProperty("dtstart", strictJCalInputParams(), "date-time", "1970-03-08T02:00:00"),
		strictJCalInputProperty("tzoffsetfrom", strictJCalInputParams(), "utc-offset", "-05:00"),
		strictJCalInputProperty("tzoffsetto", strictJCalInputParams(), "utc-offset", "-04:00"),
		strictJCalInputProperty("tzname", map[string]any{"language": "en"}, "text", "EDT"),
		strictJCalInputProperty("rdate", strictJCalInputParams(), "date-time", "2026-03-08T02:00:00", "2027-03-14T02:00:00"),
	})
	return strictJCalInputComponent("vtimezone", []any{
		strictJCalInputProperty("tzid", strictJCalInputParams(), "text", "Caldavtest-Input-Zone"),
		strictJCalInputProperty("last-modified", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("tzurl", strictJCalInputParams(), "uri", "https://example.test/timezones/input.ics"),
	}, standard, daylight)
}

func strictJCalInputEventDocument(uid string) any {
	alarm := strictJCalInputComponent("valarm", []any{
		strictJCalInputProperty("action", strictJCalInputParams(), "text", "DISPLAY"),
		strictJCalInputProperty("trigger", strictJCalInputParams(), "duration", "-PT15M"),
		strictJCalInputProperty("description", strictJCalInputParams(), "text", "Reminder"),
		strictJCalInputProperty("duration", strictJCalInputParams(), "duration", "PT5M"),
		strictJCalInputProperty("repeat", strictJCalInputParams(), "integer", json.Number("2")),
	})
	master := strictJCalInputComponent("vevent", []any{
		strictJCalInputProperty("uid", strictJCalInputParams(), "text", uid),
		strictJCalInputProperty("dtstamp", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("organizer", map[string]any{"cn": "Organizer", "sent-by": "mailto:assistant@example.test"}, "cal-address", "mailto:organizer@example.test"),
		strictJCalInputProperty("dtstart", map[string]any{"tzid": "Caldavtest-Input-Zone"}, "date-time", "2026-02-02T09:00:00"),
		strictJCalInputProperty("dtend", map[string]any{"tzid": "Caldavtest-Input-Zone"}, "date-time", "2026-02-02T10:00:00"),
		strictJCalInputProperty("rrule", strictJCalInputParams(), "recur", map[string]any{
			"freq": "WEEKLY", "interval": json.Number("2"), "count": json.Number("4"), "byday": []any{"MO", "WE"},
		}),
		strictJCalInputProperty("summary", strictJCalInputParams(), "text", "Aggregate, input\nSecond line\\path"),
		strictJCalInputProperty("geo", strictJCalInputParams(), "float", []any{json.Number("37.386013"), json.Number("-122.082932")}),
		strictJCalInputProperty("request-status", strictJCalInputParams(), "text", []any{"2.0", "Success"}),
		strictJCalInputProperty("attendee", map[string]any{
			"delegated-to": []any{"mailto:jdoe@example.test", "mailto:jqpublic@example.test"},
			"partstat":     []any{"ACCEPTED"},
			"rsvp":         "TRUE",
			"x-input-meta": "Metadata",
		}, "cal-address", "mailto:attendee@example.test"),
		strictJCalInputProperty("categories", strictJCalInputParams(), "text", "Meetings", "Work"),
		strictJCalInputProperty("attach", map[string]any{"fmttype": "application/octet-stream"}, "binary", "AAEC/w=="),
		strictJCalInputProperty("x-coffee-data", map[string]any{"x-input-meta": "Metadata"}, "unknown", "Stenophylla;Guinea\\,Africa"),
		strictJCalInputProperty("x-input-deadline", strictJCalInputParams(), "date-time", "2011-05-12T12:00:00Z"),
		strictJCalInputProperty("x-input-enabled", strictJCalInputParams(), "boolean", true),
		strictJCalInputProperty("x-input-count", strictJCalInputParams(), "integer", json.Number("10")),
		strictJCalInputProperty("x-input-ratio", strictJCalInputParams(), "float", json.Number("1.25")),
		strictJCalInputProperty("x-input-period", strictJCalInputParams(), "period", []any{"2026-02-02T09:00:00Z", "PT1H"}),
		strictJCalInputProperty("x-input-time", strictJCalInputParams(), "time", "12:30:00Z"),
		strictJCalInputProperty("x-input-offset", strictJCalInputParams(), "utc-offset", "+12:45"),
		strictJCalInputProperty("x-input-uri", strictJCalInputParams(), "uri", "https://example.test/a,b;c:d"),
	}, alarm)
	override := strictJCalInputComponent("vevent", []any{
		strictJCalInputProperty("uid", strictJCalInputParams(), "text", uid),
		strictJCalInputProperty("dtstamp", strictJCalInputParams(), "date-time", "2026-01-02T00:00:00Z"),
		strictJCalInputProperty("recurrence-id", map[string]any{"tzid": "Caldavtest-Input-Zone"}, "date-time", "2026-02-04T09:00:00"),
		strictJCalInputProperty("dtstart", map[string]any{"tzid": "Caldavtest-Input-Zone"}, "date-time", "2026-02-04T11:00:00"),
		strictJCalInputProperty("dtend", map[string]any{"tzid": "Caldavtest-Input-Zone"}, "date-time", "2026-02-04T12:00:00"),
		strictJCalInputProperty("summary", strictJCalInputParams(), "text", "Moved instance"),
		strictJCalInputProperty("status", strictJCalInputParams(), "text", "CONFIRMED"),
		strictJCalInputProperty("sequence", strictJCalInputParams(), "integer", json.Number("1")),
	})
	return strictJCalInputDocument(strictJCalInputRootProperties(
		strictJCalInputProperty("calscale", strictJCalInputParams(), "text", "GREGORIAN"),
	), strictJCalInputTimezone(), master, override)
}

func strictJCalInputTodoDocument(uid string) any {
	alarm := strictJCalInputComponent("valarm", []any{
		strictJCalInputProperty("action", strictJCalInputParams(), "text", "AUDIO"),
		strictJCalInputProperty("trigger", strictJCalInputParams(), "duration", "PT5M"),
		strictJCalInputProperty("attach", map[string]any{"fmttype": "audio/basic"}, "binary", "UENDVQ=="),
		strictJCalInputProperty("duration", strictJCalInputParams(), "duration", "PT10M"),
		strictJCalInputProperty("repeat", strictJCalInputParams(), "integer", json.Number("1")),
	})
	todo := strictJCalInputComponent("vtodo", []any{
		strictJCalInputProperty("uid", strictJCalInputParams(), "text", uid),
		strictJCalInputProperty("dtstamp", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("dtstart", strictJCalInputParams(), "date-time", "2026-02-02T09:00:00Z"),
		strictJCalInputProperty("due", strictJCalInputParams(), "date-time", "2026-02-03T09:00:00Z"),
		strictJCalInputProperty("summary", strictJCalInputParams(), "text", "Aggregate task"),
		strictJCalInputProperty("description", strictJCalInputParams(), "text", "Task, details\nSecond line"),
		strictJCalInputProperty("status", strictJCalInputParams(), "text", "NEEDS-ACTION"),
		strictJCalInputProperty("percent-complete", strictJCalInputParams(), "integer", json.Number("0")),
		strictJCalInputProperty("priority", strictJCalInputParams(), "integer", json.Number("0")),
		strictJCalInputProperty("sequence", strictJCalInputParams(), "integer", json.Number("0")),
		strictJCalInputProperty("categories", strictJCalInputParams(), "text", "Home", "Later"),
		strictJCalInputProperty("resources", strictJCalInputParams(), "text", "Projector", "Room"),
		strictJCalInputProperty("organizer", strictJCalInputParams(), "cal-address", "mailto:organizer@example.test"),
		strictJCalInputProperty("attendee", map[string]any{"role": "REQ-PARTICIPANT", "partstat": "NEEDS-ACTION"}, "cal-address", "mailto:attendee@example.test"),
		strictJCalInputProperty("attach", map[string]any{"fmttype": "text/plain"}, "uri", "https://example.test/task.txt"),
		strictJCalInputProperty("x-input-disabled", strictJCalInputParams(), "boolean", false),
		strictJCalInputProperty("x-input-raw", strictJCalInputParams(), "unknown", "raw;value\\,unchanged"),
	}, alarm)
	return strictJCalInputDocument(strictJCalInputRootProperties(), todo)
}

func strictJCalInputJournalDocument(uid string) any {
	journal := strictJCalInputComponent("vjournal", []any{
		strictJCalInputProperty("uid", strictJCalInputParams(), "text", uid),
		strictJCalInputProperty("dtstamp", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("dtstart", strictJCalInputParams(), "date", "2026-02-02"),
		strictJCalInputProperty("summary", strictJCalInputParams(), "text", "Aggregate journal"),
		strictJCalInputProperty("description", strictJCalInputParams(), "text", "Journal, details"),
		strictJCalInputProperty("class", strictJCalInputParams(), "text", "PRIVATE"),
		strictJCalInputProperty("status", strictJCalInputParams(), "text", "FINAL"),
		strictJCalInputProperty("categories", strictJCalInputParams(), "text", "Notes", "Work"),
		strictJCalInputProperty("rrule", strictJCalInputParams(), "recur", map[string]any{"freq": "DAILY", "count": json.Number("3")}),
		strictJCalInputProperty("rdate", strictJCalInputParams(), "date", "2026-02-04", "2026-02-05"),
		strictJCalInputProperty("exdate", strictJCalInputParams(), "date", "2026-02-03"),
		strictJCalInputProperty("comment", strictJCalInputParams(), "text", "First"),
		strictJCalInputProperty("comment", strictJCalInputParams(), "text", "Second"),
		strictJCalInputProperty("contact", map[string]any{"altrep": "https://example.test/journal.vcf"}, "text", "Editor"),
		strictJCalInputProperty("related-to", map[string]any{"reltype": "PARENT"}, "text", "strict-jcal-parent@example.test"),
		strictJCalInputProperty("url", strictJCalInputParams(), "uri", "https://example.test/journal"),
		strictJCalInputProperty("attach", map[string]any{"fmttype": "text/plain"}, "uri", "https://example.test/journal.txt"),
		strictJCalInputProperty("sequence", strictJCalInputParams(), "integer", json.Number("2")),
		strictJCalInputProperty("created", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("last-modified", strictJCalInputParams(), "date-time", "2026-01-02T00:00:00Z"),
	})
	return strictJCalInputDocument(strictJCalInputRootProperties(), journal)
}

func strictJCalInputFreeBusyDocument(uid string) any {
	freeBusy := strictJCalInputComponent("vfreebusy", []any{
		strictJCalInputProperty("uid", strictJCalInputParams(), "text", uid),
		strictJCalInputProperty("dtstamp", strictJCalInputParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInputProperty("dtstart", strictJCalInputParams(), "date-time", "2026-02-02T09:00:00Z"),
		strictJCalInputProperty("dtend", strictJCalInputParams(), "date-time", "2026-02-02T17:00:00Z"),
		strictJCalInputProperty("organizer", strictJCalInputParams(), "cal-address", "mailto:organizer@example.test"),
		strictJCalInputProperty("freebusy", map[string]any{"fbtype": "BUSY-UNAVAILABLE"}, "period",
			[]any{"2026-02-02T09:00:00Z", "2026-02-02T09:30:00Z"},
			[]any{"2026-02-02T09:30:00Z", "PT15M"},
		),
		strictJCalInputProperty("freebusy", map[string]any{"fbtype": "BUSY-TENTATIVE"}, "period", []any{"2026-02-02T10:00:00Z", "2026-02-02T10:45:00Z"}),
		strictJCalInputProperty("contact", map[string]any{"altrep": "https://example.test/helpdesk.vcf"}, "text", "Helpdesk"),
		strictJCalInputProperty("url", strictJCalInputParams(), "uri", "https://example.test/freebusy"),
		strictJCalInputProperty("comment", strictJCalInputParams(), "text", "Published busy time"),
	})
	return strictJCalInputDocument(strictJCalInputRootProperties(), freeBusy)
}

func strictJCalInputFixtures() []strictJCalInputFixture {
	return []strictJCalInputFixture{
		{name: "event-recurrence-set", component: "VEVENT", document: strictJCalInputEventDocument},
		{name: "todo-aggregate", component: "VTODO", document: strictJCalInputTodoDocument},
		{name: "journal-date-list", component: "VJOURNAL", document: strictJCalInputJournalDocument},
		{name: "freebusy-periods", component: "VFREEBUSY", document: strictJCalInputFreeBusyDocument},
	}
}

func strictJCalInputMainComponent(name string) bool {
	switch name {
	case "vevent", "vtodo", "vjournal", "vfreebusy":
		return true
	}
	return false
}

func strictJCalInputNoMethod(component strictJCalStructuredComponent) error {
	for _, property := range component.Properties {
		if property.Name == "method" {
			return fmt.Errorf("stored calendar object contains METHOD")
		}
	}
	for _, child := range component.Components {
		if err := strictJCalInputNoMethod(child); err != nil {
			return err
		}
	}
	return nil
}

func strictJCalInputValidate(root strictJCalStructuredComponent, componentName string) error {
	if root.Name != "vcalendar" {
		return fmt.Errorf("root component = %q", root.Name)
	}
	for _, check := range []struct {
		name  string
		value string
	}{{"version", "2.0"}, {"prodid", "-//caldavtest//EN"}} {
		properties := strictJCalStructuredProperties(root, check.name)
		if len(properties) != 1 || properties[0].Type != "text" || len(properties[0].Values) != 1 || properties[0].Values[0] != check.value {
			return fmt.Errorf("invalid root %s property", check.name)
		}
	}
	if err := strictJCalInputNoMethod(root); err != nil {
		return err
	}
	var main []strictJCalStructuredComponent
	for _, child := range root.Components {
		if strictJCalInputMainComponent(child.Name) {
			main = append(main, child)
		}
	}
	if len(main) == 0 {
		return fmt.Errorf("calendar object has no main component")
	}
	uid := ""
	for _, component := range main {
		if component.Name != strings.ToLower(componentName) {
			return fmt.Errorf("calendar object mixes %s with %s", componentName, component.Name)
		}
		uids := strictJCalStructuredProperties(component, "uid")
		if len(uids) != 1 || len(uids[0].Values) != 1 {
			return fmt.Errorf("%s requires exactly one UID", component.Name)
		}
		value, ok := uids[0].Values[0].(string)
		if !ok || value == "" {
			return fmt.Errorf("%s has an invalid UID", component.Name)
		}
		if uid == "" {
			uid = value
		} else if uid != value {
			return fmt.Errorf("calendar object mixes UID values")
		}
		if stamps := strictJCalStructuredProperties(component, "dtstamp"); len(stamps) != 1 {
			return fmt.Errorf("%s requires exactly one DTSTAMP", component.Name)
		}
	}
	return nil
}

func strictJCalInputExpected(fixture strictJCalInputFixture, uid string) ([]byte, strictJCalStructuredComponent, error) {
	body, err := json.Marshal(fixture.document(uid))
	if err != nil {
		return nil, strictJCalStructuredComponent{}, err
	}
	expected, err := strictJCalStructuredDecode(body)
	if err != nil {
		return nil, strictJCalStructuredComponent{}, fmt.Errorf("invalid %s jCal fixture: %w", fixture.name, err)
	}
	if err := strictJCalInputValidate(expected, fixture.component); err != nil {
		return nil, strictJCalStructuredComponent{}, fmt.Errorf("invalid %s calendar object: %w", fixture.name, err)
	}
	if _, err := strictJCalValueCanonicalComponent(expected); err != nil {
		return nil, strictJCalStructuredComponent{}, fmt.Errorf("invalid %s value semantics: %w", fixture.name, err)
	}
	return body, expected, nil
}

func strictJCalInputVerifyPayload(t *harness.T, label, format string, body []byte, expected strictJCalStructuredComponent) bool {
	var actual strictJCalStructuredComponent
	var err error
	if format == strictJCalStructuredMediaType {
		actual, err = strictJCalStructuredDecode(body)
	} else {
		actual, err = strictJCalValuePlainComponent(body)
	}
	if err != nil {
		t.Errorf("%s: invalid %s payload: %v", label, format, err)
		return false
	}
	equal, err := strictJCalValueEqual(expected, actual)
	if err != nil {
		t.Errorf("%s: invalid %s semantics: %v", label, format, err)
		return false
	}
	if !equal {
		t.Errorf("%s: %s conversion changed property, parameter, value, or component semantics", label, format)
		return false
	}
	return true
}

func strictJCalInputGET(ctx context.Context, t *harness.T, path, format string, fixture strictJCalInputFixture, expected strictJCalStructuredComponent) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": format})
	if err != nil {
		return err
	}
	label := "19e.19g " + fixture.name + " " + format + " GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
	valid := strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), format)
	if !strictJCalInputVerifyPayload(t, label, format, resp.Body, expected) {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s failed semantic verification", label)
	}
	return nil
}

func strictJCalInputVerifyReport(t *harness.T, label string, body []byte, path, format string, expected strictJCalStructuredComponent) bool {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed REPORT XML: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root is not DAV:multistatus", label)
		return false
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: response count = %d, want one", label, len(responses))
		return false
	}
	response := responses[0]
	href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
	if strictHrefPath(href) != strictHrefPath(path) {
		t.Errorf("%s: response href = %q, want %q", label, href, path)
		return false
	}
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		if code := strictStatusCode(t, label+" response status", status); code < 200 || code >= 300 {
			t.Errorf("%s: response status = %q, want 2xx", label, status)
			return false
		}
	}
	if strictXMLFirst(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful response contains DAV:error", label)
		return false
	}
	nodes := strictJCalStructuredDataNodes(response)
	data := strictXMLProperty(response, caldavNamespace, "calendar-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: calendar-data count = %d with 200 propstat %v, want exactly one", label, len(nodes), data != nil)
		return false
	}
	contentType := strictXMLAttr(data, "", "content-type")
	if contentType == "" {
		contentType = "text/calendar"
	}
	valid := strictJCalStructuredExpectMediaType(t, label, contentType, format)
	if version := strictXMLAttr(data, "", "version"); version != "" && version != "2.0" {
		t.Errorf("%s: calendar-data version = %q, want 2.0", label, version)
		valid = false
	}
	if !strictJCalInputVerifyPayload(t, label, format, []byte(strictXMLText(data)), expected) {
		valid = false
	}
	return valid
}

func strictJCalInputReport(ctx context.Context, t *harness.T, calendar, path, format, report string, fixture strictJCalInputFixture, expected strictJCalStructuredComponent) error {
	property := `<D:prop><C:calendar-data content-type="` + format + `"/></D:prop>`
	depth := "1"
	var body []byte
	if report == "calendar-multiget" {
		depth = "0"
		body = []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + `<D:href>` + xmlEsc(path) + `</D:href></C:calendar-multiget>`)
	} else {
		body = []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + `<C:filter><C:comp-filter name="VCALENDAR"/></C:filter></C:calendar-query>`)
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", calendar, body, map[string]string{"Depth": depth, "Accept": format, "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	label := "19e.19g " + fixture.name + " " + format + " " + report
	strictNoteStatus(t, label, resp)
	if resp.Status != 207 {
		t.Errorf("%s: HTTP %d, want 207", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
	if !strictJCalInputVerifyReport(t, label, resp.Body, path, format, expected) {
		return fmt.Errorf("%s failed semantic verification", label)
	}
	return nil
}

func strictJCalInputRunFixture(ctx context.Context, t *harness.T, calendar string, fixture strictJCalInputFixture, textSupported bool) error {
	uid := fmt.Sprintf("strict-jcal-input-%s-%x@caldavtest.local", fixture.name, t.Fixtures.RNG().Uint64())
	body, expected, err := strictJCalInputExpected(fixture, uid)
	if err != nil {
		return err
	}
	path := fixtures.JoinPath(calendar, fixture.name+".json")
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": strictJCalStructuredMediaType})
	if err != nil {
		return err
	}
	label := "19e.19g " + fixture.name + " jCal PUT"
	strictNoteStatus(t, label, created)
	if created.Status != 200 && created.Status != 201 && created.Status != 204 {
		t.Errorf("%s: HTTP %d, want 200, 201, or 204", label, created.Status)
		return fmt.Errorf("%s fixture was not stored", fixture.name)
	}
	formats := []string{strictJCalStructuredMediaType}
	if textSupported {
		formats = append(formats, "text/calendar")
	}
	for _, format := range formats {
		if err := strictJCalInputGET(ctx, t, path, format, fixture, expected); err != nil {
			return err
		}
	}
	for _, format := range formats {
		for _, report := range []string{"calendar-query", "calendar-multiget"} {
			if err := strictJCalInputReport(ctx, t, calendar, path, format, report, fixture, expected); err != nil {
				return err
			}
		}
	}
	return nil
}

func strictJCalInputRunCalendar(ctx context.Context, t *harness.T, component string, items []strictJCalInputFixture) error {
	if len(items) == 0 {
		return fmt.Errorf("no jCal input fixtures allocated for %s", component)
	}
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-input-"+strings.ToLower(component)), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-input-"+strings.ToLower(component), component); err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components[component] {
		return fmt.Errorf("fixture calendar does not advertise %s support: %w", component, fixtures.ErrUnsupported)
	}
	media, err := strictCalendarMediaTypes(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "2.0") {
		return fmt.Errorf("jCal input is not advertised for this calendar: %w", fixtures.ErrUnsupported)
	}
	textSupported := strictCalendarMediaSupported(media, "text/calendar", "2.0")
	if !textSupported {
		t.Notef("19e.19g %s iCalendar GET/REPORT variants skipped: text/calendar 2.0 is not advertised", component)
	}
	for _, fixture := range items {
		if err := strictJCalInputRunFixture(ctx, t, calendar, fixture, textSupported); err != nil {
			return err
		}
	}
	return nil
}

func strictJCalInputRun(ctx context.Context, t *harness.T) error {
	items := strictJCalInputFixtures()
	supported := 0
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		var selected []strictJCalInputFixture
		for _, fixture := range items {
			if fixture.component == component {
				selected = append(selected, fixture)
			}
		}
		if err := strictJCalInputRunCalendar(ctx, t, component, selected); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19e.19g %s variants skipped: %v", component, err)
				continue
			}
			return err
		}
		supported++
	}
	if supported == 0 {
		return fmt.Errorf("no jCal input fixtures supported: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictJCalInput(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-input",
		Cases: []harness.Case{
			{
				ID: "19e.19g-jcal-input-roundtrips", Group: "strict-jcal-input", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalInputRun,
			},
		},
	})
}
