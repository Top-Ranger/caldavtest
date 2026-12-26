package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictJCalValueFixture struct {
	name               string
	label              string
	calendarProperties []string
	component          string
	start              string
	organizer          string
	timezone           bool
	properties         []string
	components         []string
	source             func(string) []byte
}

func strictJCalValueLabel(fixture strictJCalValueFixture) string {
	if fixture.label != "" {
		return fixture.label
	}
	return "19e.19b"
}

func strictJCalValueFixtures() []strictJCalValueFixture {
	return []strictJCalValueFixture{
		{name: "binary", properties: []string{"ATTACH;FMTTYPE=application/octet-stream;ENCODING=BASE64;VALUE=BINARY:SGVsbG8sIHdvcmxkIQ=="}},
		{name: "boolean", properties: []string{"X-CALDAVTEST-BOOLEAN;VALUE=BOOLEAN:TRUE"}},
		{name: "cal-address-default", properties: []string{"ATTENDEE;VALUE=CAL-ADDRESS:mailto:attendee@example.test"}},
		{name: "date", start: "DTSTART;VALUE=DATE:20260202"},
		{name: "date-time-local", start: "DTSTART;TZID=Caldavtest-JCal-Zone:20260202T090000", timezone: true},
		{name: "date-time-floating", start: "DTSTART:20260202T090000"},
		{name: "duration", properties: []string{"DURATION:P1DT2H3M4S"}},
		{name: "float", properties: []string{"X-CALDAVTEST-FLOAT;VALUE=FLOAT:1.2500"}},
		{name: "integer", properties: []string{"X-CALDAVTEST-INTEGER;VALUE=INTEGER:+0010"}},
		{name: "period-date-time", properties: []string{"X-CALDAVTEST-PERIOD;VALUE=PERIOD:20260202T090000Z/20260202T100000Z"}},
		{name: "period-duration", properties: []string{"X-CALDAVTEST-PERIOD;VALUE=PERIOD:20260202T090000Z/PT1H"}},
		{name: "recur-until-date", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"RRULE:FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=1,15,-1;UNTIL=20261001"}},
		{name: "recur-singleton", properties: []string{"RRULE:FREQ=WEEKLY;COUNT=5;BYDAY=MO;BYSETPOS=1"}},
		{name: "text-escapes", properties: []string{`SUMMARY:Hello\, world\;\nSecond line\\path`}},
		{name: "time-utc", properties: []string{"X-CALDAVTEST-TIME;VALUE=TIME:123000Z"}},
		{name: "time-local", timezone: true, properties: []string{"X-CALDAVTEST-TIME;VALUE=TIME;TZID=Caldavtest-JCal-Zone:123000"}},
		{name: "uri-default", properties: []string{"URL;VALUE=URI:https://example.test/a,b;c:d"}},
		{name: "utc-offset", properties: []string{"X-CALDAVTEST-OFFSET;VALUE=UTC-OFFSET:+1245"}},
	}
}

func strictJCalValueTimezone() []string {
	return []string{
		"BEGIN:VTIMEZONE",
		"TZID:Caldavtest-JCal-Zone",
		"LAST-MODIFIED:20260101T000000Z",
		"BEGIN:STANDARD",
		"DTSTART:19701101T020000",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"TZNAME:EST",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"END:STANDARD",
		"BEGIN:DAYLIGHT",
		"DTSTART:19700308T020000",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"TZNAME:EDT",
		"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU",
		"END:DAYLIGHT",
		"END:VTIMEZONE",
	}
}

func strictJCalValueFoldSource(lines []string) []byte {
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictJCalValueSource(uid string, fixture strictJCalValueFixture) []byte {
	if fixture.source != nil {
		return fixture.source(uid)
	}
	start := fixture.start
	if start == "" {
		start = "DTSTART;VALUE=DATE-TIME:20260202T090000Z"
	}
	component := fixture.component
	if component == "" {
		component = "VEVENT"
	}
	organizer := fixture.organizer
	if organizer == "" {
		organizer = "ORGANIZER;VALUE=CAL-ADDRESS:mailto:organizer@example.test"
	}
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//EN",
	}
	lines = append(lines, fixture.calendarProperties...)
	if fixture.timezone {
		lines = append(lines, strictJCalValueTimezone()...)
	}
	lines = append(lines,
		"BEGIN:"+component,
		"UID:"+uid,
		"DTSTAMP:20260101T000000Z",
		organizer,
		start,
	)
	lines = append(lines, fixture.properties...)
	lines = append(lines, fixture.components...)
	lines = append(lines, "END:"+component, "END:VCALENDAR")
	return strictJCalValueFoldSource(lines)
}

func strictJCalValueVerify(t *harness.T, label string, body []byte, expected strictJCalStructuredComponent) bool {
	actual, err := strictJCalStructuredDecode(body)
	if err != nil {
		t.Errorf("%s: invalid jCal: %v", label, err)
		return false
	}
	equal, err := strictJCalValueEqual(expected, actual)
	if err != nil {
		t.Errorf("%s: invalid jCal semantics: %v", label, err)
		return false
	}
	if !equal {
		t.Errorf("%s: jCal property, parameter, type, value, or structure differs from the source", label)
		return false
	}
	return true
}

func strictJCalValueGET(ctx context.Context, t *harness.T, path string, fixture strictJCalValueFixture, expected strictJCalStructuredComponent) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictJCalStructuredMediaType})
	if err != nil {
		return err
	}
	label := strictJCalValueLabel(fixture) + " " + fixture.name + " jCal GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", fixture.name, resp.Status)
	}
	valid := strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), strictJCalStructuredMediaType)
	if !strictJCalValueVerify(t, label, resp.Body, expected) {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s changed the source value semantics", fixture.name)
	}
	return nil
}

func strictJCalValueSourceGET(ctx context.Context, t *harness.T, path string, fixture strictJCalValueFixture, expected strictJCalStructuredComponent) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": "text/calendar"})
	if err != nil {
		return err
	}
	label := strictJCalValueLabel(fixture) + " " + fixture.name + " source preservation"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s source GET returned HTTP %d", fixture.name, resp.Status)
	}
	valid := strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), "text/calendar")
	actual, err := strictJCalValuePlainComponent(resp.Body)
	if err != nil {
		t.Errorf("%s: invalid returned iCalendar: %v", label, err)
		valid = false
	} else {
		equal, err := strictJCalValueEqual(expected, actual)
		if err != nil {
			t.Errorf("%s: invalid returned iCalendar semantics: %v", label, err)
			valid = false
		} else if !equal {
			t.Errorf("%s: source iCalendar changed semantically", label)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s source iCalendar changed semantically", fixture.name)
	}
	return nil
}

func strictJCalValueRunFixture(ctx context.Context, t *harness.T, calendar string, fixture strictJCalValueFixture) error {
	uid := fmt.Sprintf("strict-jcal-value-%s-%x@caldavtest.local", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, fixture.name+".ics")
	source := strictJCalValueSource(uid, fixture)
	expected, err := strictJCalValuePlainComponent(source)
	if err != nil {
		return fmt.Errorf("invalid %s source fixture: %w", fixture.name, err)
	}
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	label := strictJCalValueLabel(fixture) + " " + fixture.name + " source PUT"
	strictNoteStatus(t, label, created)
	if created.Status != 200 && created.Status != 201 && created.Status != 204 {
		t.Errorf("%s: HTTP %d, want 200, 201, or 204", label, created.Status)
		return fmt.Errorf("%s source fixture was not stored", fixture.name)
	}
	if err := strictJCalValueGET(ctx, t, path, fixture, expected); err != nil {
		return err
	}
	return strictJCalValueSourceGET(ctx, t, path, fixture, expected)
}

func strictJCalValueRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-values"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-values", "VEVENT"); err != nil {
		return err
	}
	media, err := strictCalendarMediaTypes(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !strictCalendarMediaSupported(media, "text/calendar", "2.0") {
		return fmt.Errorf("fixture calendar does not advertise text/calendar 2.0 storage: %w", fixtures.ErrUnsupported)
	}
	if !strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "2.0") {
		return fmt.Errorf("fixture calendar does not advertise application/calendar+json 2.0: %w", fixtures.ErrUnsupported)
	}
	for _, fixture := range strictJCalValueFixtures() {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalValues(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-values",
		Cases: []harness.Case{
			{
				ID: "19e.19b-jcal-value-conversion", Group: "strict-jcal-values", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalValueRun,
			},
		},
	})
}
