package groups

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

func strictCalendarQueryResponses(ctx context.Context, t *harness.T, calendar, label string, body []byte, want []string) (map[string]*strictXMLNode, error) {
	resp, err := t.Fixtures.Request(ctx, "REPORT", calendar, body, map[string]string{"Depth": "1"})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("%s: REPORT returned HTTP %d, want 207", label, resp.Status)
	}
	responses, _, err := strictCalendarQueryResponseDocument(t, label, resp.Body, want)
	return responses, err
}

func strictCalendarQueryResponseDocument(t *harness.T, label string, body []byte, want []string) (map[string]*strictXMLNode, bool, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return nil, false, fmt.Errorf("%s: malformed multistatus: %w", label, err)
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, false, fmt.Errorf("%s: response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
	}
	valid := true
	var got []string
	responses := map[string]*strictXMLNode{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if href == "" {
			t.Errorf("%s: response omitted DAV:href", label)
			valid = false
			continue
		}
		for _, previous := range got {
			if strictSameHref(previous, href) {
				t.Errorf("%s: duplicate response href %q", label, href)
				valid = false
			}
		}
		if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
			if code, statusErr := dav.StatusCode(status); statusErr != nil || code >= 400 {
				t.Errorf("%s: matching response %q has error status %q", label, href, status)
				valid = false
			}
		}
		got = append(got, href)
		responses[strictHrefPath(href)] = response
	}
	if !strictHrefSetEqual(got, want) {
		t.Errorf("%s: response hrefs = %q, want exactly %q", label, got, want)
		valid = false
	}
	return responses, valid, nil
}

func strictRunFloatingQuery(ctx context.Context, t *harness.T, fixture *strictFloatingFixture, label, start, end, timezone string, cdata bool, wantNames ...string) error {
	want := make([]string, 0, len(wantNames))
	for _, name := range wantNames {
		path, ok := fixture.Objects[name]
		if !ok {
			return fmt.Errorf("%s: unknown expected object %q", label, name)
		}
		want = append(want, strictFilterHrefPath(path))
	}
	_, err := strictCalendarQueryResponses(ctx, t, fixture.Calendar, label, strictFloatingQueryBody(start, end, timezone, cdata), want)
	return err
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

type strictFilterMatrixFixture struct {
	Calendar string
	Objects  map[string]string
	UIDs     map[string]string
}

type strictFilterObject struct {
	name string
	uid  string
	body []byte
}

type strictFreeBusyPeriod struct {
	Value  string
	FBType string
}

func strictFilterEvent(uid string, attendees []string) []byte {
	properties := ""
	if len(attendees) > 0 {
		properties = strings.Join(attendees, "\r\n") + "\r\n"
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDTEND:20260601T110000Z\r\n" + properties + "END:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictFilterFreeBusy(uid string, properties []string) []byte {
	freeBusy := ""
	if len(properties) > 0 {
		freeBusy = strings.Join(properties, "\r\n") + "\r\n"
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + freeBusy + "END:VFREEBUSY\r\nEND:VCALENDAR\r\n")
}

func strictCreateFilterFixture(ctx context.Context, t *harness.T, suffix, component string, objects []strictFilterObject) (*strictFilterMatrixFixture, error) {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, suffix), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, suffix, component); err != nil {
		return nil, err
	}
	fixture := &strictFilterMatrixFixture{Calendar: calendar, Objects: map[string]string{}, UIDs: map[string]string{}}
	for _, object := range objects {
		path := fixtures.JoinPath(calendar, object.name+".ics")
		if err := t.Fixtures.PUT(ctx, path, "text/calendar; charset=utf-8", object.body); err != nil {
			return nil, err
		}
		fixture.Objects[object.name] = path
		fixture.UIDs[object.name] = object.uid
	}
	return fixture, nil
}

func strictCreateFilterEventFixture(ctx context.Context, t *harness.T) (*strictFilterMatrixFixture, error) {
	objects := []struct {
		name      string
		attendees []string
	}{
		{name: "partstat", attendees: []string{"ATTENDEE;partstat=ACCEPTED;CN=Alice:mailto:alice@example.test"}},
		{name: "no-partstat", attendees: []string{"ATTENDEE;CN=Bob:mailto:bob@example.test"}},
		{name: "mixed", attendees: []string{"ATTENDEE;PARTSTAT=DECLINED;CN=Carol:mailto:carol@example.test", "ATTENDEE;CN=Dan:mailto:dan@example.test"}},
		{name: "no-attendee"},
	}
	filterObjects := make([]strictFilterObject, 0, len(objects))
	for _, object := range objects {
		uid := fmt.Sprintf("strict-filter-%s-%x@caldavtest.local", object.name, t.Fixtures.RNG().Uint64())
		filterObjects = append(filterObjects, strictFilterObject{name: object.name, uid: uid, body: strictFilterEvent(uid, object.attendees)})
	}
	return strictCreateFilterFixture(ctx, t, "strict-filter-presence", "VEVENT", filterObjects)
}

func strictCreateFreeBusyFixture(ctx context.Context, t *harness.T) (*strictFilterMatrixFixture, error) {
	objects := []struct {
		name       string
		properties []string
	}{
		{name: "freebusy-inside", properties: []string{"FREEBUSY;FBTYPE=BUSY:20260602T100000Z/20260602T110000Z"}},
		{name: "freebusy-outside", properties: []string{"FREEBUSY;FBTYPE=BUSY:20260603T100000Z/20260603T110000Z"}},
		{name: "freebusy-list", properties: []string{"FREEBUSY;FBTYPE=BUSY:20260602T140000Z/20260602T150000Z,20260605T140000Z/20260605T150000Z"}},
		{name: "freebusy-mixed", properties: []string{
			"FREEBUSY;FBTYPE=BUSY-TENTATIVE:20260602T120000Z/20260602T130000Z",
			"FREEBUSY;FBTYPE=BUSY:20260604T120000Z/20260604T130000Z",
			"FREEBUSY;FBTYPE=BUSY:20260602T080000Z/20260602T090000Z",
			"FREEBUSY;FBTYPE=BUSY:20260602T170000Z/20260602T180000Z",
		}},
		{name: "freebusy-boundary", properties: []string{
			"FREEBUSY;FBTYPE=BUSY:20260602T080000Z/20260602T090000Z",
			"FREEBUSY;FBTYPE=BUSY:20260602T170000Z/20260602T180000Z",
		}},
	}
	filterObjects := make([]strictFilterObject, 0, len(objects))
	for _, object := range objects {
		uid := fmt.Sprintf("strict-freebusy-%s-%x@caldavtest.local", object.name, t.Fixtures.RNG().Uint64())
		filterObjects = append(filterObjects, strictFilterObject{name: object.name, uid: uid, body: strictFilterFreeBusy(uid, object.properties)})
	}
	return strictCreateFilterFixture(ctx, t, "strict-filter-freebusy", "VFREEBUSY", filterObjects)
}

func strictFilterHrefPath(path string) string {
	return "/" + strings.TrimLeft(path, "/")
}

func strictFilterObjectPaths(fixture *strictFilterMatrixFixture, names ...string) []string {
	paths := make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, strictFilterHrefPath(fixture.Objects[name]))
	}
	return paths
}

func strictSuccessfulCalendarData(response *strictXMLNode) []string {
	var values []string
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
		code, err := dav.StatusCode(status)
		if err != nil || code < 200 || code >= 300 {
			continue
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, data := range strictXMLChildren(prop, caldavNamespace, "calendar-data") {
			values = append(values, strictXMLText(data))
		}
	}
	return values
}

func strictFreeBusyPeriods(data string) []strictFreeBusyPeriod {
	var periods []strictFreeBusyPeriod
	for _, property := range strictICalProperties([]byte(data), "FREEBUSY") {
		if property.Component != "VFREEBUSY" {
			continue
		}
		for _, value := range strings.Split(property.Value, ",") {
			periods = append(periods, strictFreeBusyPeriod{Value: strings.TrimSpace(value), FBType: property.Parameters["FBTYPE"]})
		}
	}
	sort.Slice(periods, func(i, j int) bool { return periods[i].Value < periods[j].Value })
	return periods
}

func strictExpectFreeBusyData(t *harness.T, label string, response *strictXMLNode, uid string, want strictFreeBusyPeriod) {
	data := strictSuccessfulCalendarData(response)
	if len(data) != 1 {
		t.Errorf("%s: successful calendar-data values = %d, want 1", label, len(data))
		return
	}
	var uids []string
	for _, property := range strictICalProperties([]byte(data[0]), "UID") {
		if property.Component == "VFREEBUSY" {
			uids = append(uids, property.Value)
		}
	}
	if len(uids) != 1 || uids[0] != uid {
		t.Errorf("%s: VFREEBUSY UID values = %q, want %q", label, uids, uid)
	}
	periods := strictFreeBusyPeriods(data[0])
	if len(periods) != 1 || periods[0] != want {
		t.Errorf("%s: FREEBUSY periods = %+v, want exactly %+v", label, periods, want)
	}
}

func strictRunFilterMatrix(ctx context.Context, t *harness.T) error {
	events, err := strictCreateFilterEventFixture(ctx, t)
	if err != nil {
		return err
	}
	for _, query := range []struct {
		label      string
		propFilter string
		want       []string
	}{
		{label: "parameter exists", propFilter: `<C:prop-filter name="ATTENDEE"><C:param-filter name="PARTSTAT"/></C:prop-filter>`, want: []string{"partstat", "mixed"}},
		{label: "parameter absent per property", propFilter: `<C:prop-filter name="attendee"><C:param-filter name="partstat"><C:is-not-defined/></C:param-filter></C:prop-filter>`, want: []string{"no-partstat", "mixed"}},
		{label: "property exists", propFilter: `<C:prop-filter name="ATTENDEE"/>`, want: []string{"partstat", "no-partstat", "mixed"}},
		{label: "property absent", propFilter: `<C:prop-filter name="ATTENDEE"><C:is-not-defined/></C:prop-filter>`, want: []string{"no-attendee"}},
	} {
		filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT">` + query.propFilter + `</C:comp-filter></C:comp-filter>`
		if _, err := strictCalendarQueryResponses(ctx, t, events.Calendar, query.label, dav.CalendarQueryBody(filter), strictFilterObjectPaths(events, query.want...)); err != nil {
			return err
		}
	}
	freeBusy, err := strictCreateFreeBusyFixture(ctx, t)
	if err != nil {
		if errors.Is(err, fixtures.ErrUnsupported) {
			t.Notef("VFREEBUSY variant skipped: %v", err)
			return nil
		}
		return err
	}
	const start = "20260602T090000Z"
	const end = "20260602T170000Z"
	body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:limit-freebusy-set start="` + start + `" end="` + end + `"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VFREEBUSY"><C:time-range start="` + start + `" end="` + end + `"/></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
	responses, err := strictCalendarQueryResponses(ctx, t, freeBusy.Calendar, "limit-freebusy-set", body, strictFilterObjectPaths(freeBusy, "freebusy-inside", "freebusy-mixed", "freebusy-list"))
	if err != nil {
		return err
	}
	for _, expected := range []struct {
		name   string
		period strictFreeBusyPeriod
	}{
		{name: "freebusy-inside", period: strictFreeBusyPeriod{Value: "20260602T100000Z/20260602T110000Z", FBType: "BUSY"}},
		{name: "freebusy-mixed", period: strictFreeBusyPeriod{Value: "20260602T120000Z/20260602T130000Z", FBType: "BUSY-TENTATIVE"}},
		{name: "freebusy-list", period: strictFreeBusyPeriod{Value: "20260602T140000Z/20260602T150000Z", FBType: "BUSY"}},
	} {
		path := strictHrefPath(strictFilterHrefPath(freeBusy.Objects[expected.name]))
		response := responses[path]
		if response == nil {
			t.Errorf("limit-freebusy-set: missing response for %s", expected.name)
			continue
		}
		strictExpectFreeBusyData(t, "limit-freebusy-set "+expected.name, response, freeBusy.UIDs[expected.name], expected.period)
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
			{
				ID: "19d.9-filter-presence-freebusy", Group: "strict-filters", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunFilterMatrix,
			},
			strictOptionalFilterCase(),
			strictTimeRangeComponentMatrixCase(),
			strictOpenEndedTimeRangeCase(),
			strictMalformedRangeCase(),
		},
	})
}
