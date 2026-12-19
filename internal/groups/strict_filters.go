package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	strictFallbackZone   = "Caldavtest-Fallback-Plus0200"
	strictRequestZone    = "Caldavtest-Request-Minus0500"
	strictFallbackOffset = "+0200"
	strictRequestOffset  = "-0500"
)

type strictFloatingFixture struct {
	Calendar string
	Objects  map[string]string
}

func strictFilterTimezoneComponent(tzid, offset string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:" + offset + "\r\nTZOFFSETTO:" + offset + "\r\nTZNAME:" + tzid + "\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
}

func strictFilterTimezoneDocument(tzid, offset string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" + strictFilterTimezoneComponent(tzid, offset) + "END:VCALENDAR\r\n"
}

func strictFloatingCalendarBody(timezone string) []byte {
	return []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>strict-floating-filter</D:displayname><C:supported-calendar-component-set><C:comp name="VEVENT"/></C:supported-calendar-component-set><C:calendar-timezone>` + xmlEsc(timezone) + `</C:calendar-timezone></D:prop></D:set></C:mkcalendar>`)
}

func strictFloatingEvent(uid, zone, start, end string) []byte {
	timezone := ""
	dtstart := "DTSTART:" + start
	dtend := "DTEND:" + end
	if zone != "" {
		offset := strictFallbackOffset
		if zone == strictRequestZone {
			offset = strictRequestOffset
		}
		timezone = strictFilterTimezoneComponent(zone, offset)
		dtstart = "DTSTART;TZID=" + zone + ":" + start
		dtend = "DTEND;TZID=" + zone + ":" + end
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" + timezone +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + dtstart + "\r\n" + dtend + "\r\nSUMMARY:" + uid + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictCreateFloatingFixture(ctx context.Context, t *harness.T) (*strictFloatingFixture, error) {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-floating-filter"), "/")
	t.Fixtures.Track(calendar)
	timezone := strictFilterTimezoneDocument(strictFallbackZone, strictFallbackOffset)
	resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", calendar, strictFloatingCalendarBody(timezone), nil)
	if err != nil {
		return nil, err
	}
	switch resp.Status {
	case 403, 405, 409, 415, 501:
		return nil, fmt.Errorf("calendar-timezone fixture MKCALENDAR returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return nil, fmt.Errorf("floating-filter MKCALENDAR returned HTTP %d, want 201", resp.Status)
	}
	stored, present, err := strictReadCalendarProperty(ctx, t, calendar, caldavNamespace, "calendar-timezone")
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, fmt.Errorf("floating-filter calendar omitted the requested calendar-timezone")
	}
	if !strictTimezoneSemanticEqual(stored, timezone) {
		return nil, fmt.Errorf("floating-filter calendar-timezone changed semantically during creation")
	}
	fixture := &strictFloatingFixture{Calendar: calendar, Objects: map[string]string{}}
	for _, object := range []struct {
		name       string
		zone       string
		start, end string
	}{
		{name: "floating", start: "20260601T120000", end: "20260601T130000"},
		{name: "fallback-zoned", zone: strictFallbackZone, start: "20260601T120000", end: "20260601T130000"},
		{name: "request-zoned", zone: strictRequestZone, start: "20260601T120000", end: "20260601T130000"},
		{name: "fallback-utc", start: "20260601T100000Z", end: "20260601T110000Z"},
		{name: "request-utc", start: "20260601T170000Z", end: "20260601T180000Z"},
	} {
		path := fixtures.JoinPath(calendar, object.name+".ics")
		uid := fmt.Sprintf("strict-floating-%s-%x@caldavtest.local", object.name, t.Fixtures.RNG().Uint64())
		if err := t.Fixtures.PUT(ctx, path, "text/calendar; charset=utf-8", strictFloatingEvent(uid, object.zone, object.start, object.end)); err != nil {
			return nil, err
		}
		fixture.Objects[object.name] = path
	}
	return fixture, nil
}

func strictFloatingQueryBody(start, end, timezone string, cdata bool) []byte {
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="` + start + `" end="` + end + `"/></C:comp-filter></C:comp-filter>`
	timezoneXML := ""
	if timezone != "" {
		value := xmlEsc(timezone)
		if cdata {
			value = "<![CDATA[" + timezone + "]]>"
		}
		timezoneXML = `<C:timezone>` + value + `</C:timezone>`
	}
	return []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter>` + filter + `</C:filter>` + timezoneXML + `</C:calendar-query>`)
}

func strictRunFloatingQuery(ctx context.Context, t *harness.T, fixture *strictFloatingFixture, label, start, end, timezone string, cdata bool, wantNames ...string) error {
	resp, err := t.Fixtures.Request(ctx, "REPORT", fixture.Calendar, strictFloatingQueryBody(start, end, timezone, cdata), map[string]string{"Depth": "1"})
	if err != nil {
		return err
	}
	if resp.Status != 207 {
		return fmt.Errorf("%s: REPORT returned HTTP %d, want 207", label, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return fmt.Errorf("%s: malformed multistatus: %w", label, err)
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return fmt.Errorf("%s: response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
	}
	var got []string
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if href == "" {
			t.Errorf("%s: response omitted DAV:href", label)
			continue
		}
		for _, previous := range got {
			if strictSameHref(previous, href) {
				t.Errorf("%s: duplicate response href %q", label, href)
			}
		}
		if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
			if code, statusErr := dav.StatusCode(status); statusErr != nil || code >= 400 {
				t.Errorf("%s: matching response %q has error status %q", label, href, status)
			}
		}
		got = append(got, href)
	}
	want := make([]string, 0, len(wantNames))
	for _, name := range wantNames {
		path, ok := fixture.Objects[name]
		if !ok {
			return fmt.Errorf("%s: unknown expected object %q", label, name)
		}
		want = append(want, "/"+path)
	}
	if !strictHrefSetEqual(got, want) {
		t.Errorf("%s: response hrefs = %q, want exactly %q", label, got, want)
	}
	return nil
}

func strictRunFloatingTimeFiltering(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateFloatingFixture(ctx, t)
	if err != nil {
		return err
	}
	requestTimezone := strictFilterTimezoneDocument(strictRequestZone, strictRequestOffset)
	for _, query := range []struct {
		label      string
		start, end string
		timezone   string
		cdata      bool
		want       []string
	}{
		{label: "calendar-timezone fallback", start: "20260601T093000Z", end: "20260601T103000Z", want: []string{"floating", "fallback-zoned", "fallback-utc"}},
		{label: "request timezone overrides fallback", start: "20260601T093000Z", end: "20260601T103000Z", timezone: requestTimezone, want: []string{"fallback-zoned", "fallback-utc"}},
		{label: "request timezone CDATA and late UTC equivalence", start: "20260601T163000Z", end: "20260601T173000Z", timezone: requestTimezone, cdata: true, want: []string{"floating", "request-zoned", "request-utc"}},
		{label: "explicit zones ignore calendar fallback", start: "20260601T163000Z", end: "20260601T173000Z", want: []string{"request-zoned", "request-utc"}},
		{label: "outside range returns no objects", start: "20260602T000000Z", end: "20260603T000000Z", timezone: requestTimezone},
	} {
		if err := strictRunFloatingQuery(ctx, t, fixture, query.label, query.start, query.end, query.timezone, query.cdata, query.want...); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictFilters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-filters",
		Cases: []harness.Case{
			{
				ID: "19d.8-floating-time-filter-timezone", Group: "strict-filters", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunFloatingTimeFiltering,
			},
		},
	})
}
