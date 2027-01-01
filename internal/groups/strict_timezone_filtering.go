package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictRFCNewYorkTimezone = "BEGIN:VTIMEZONE\r\n" +
	"TZID:America/New_York\r\n" +
	"LAST-MODIFIED:20050809T050000Z\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:19670430T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=4;BYDAY=-1SU;UNTIL=19730429T070000Z\r\n" +
	"TZOFFSETFROM:-0500\r\n" +
	"TZOFFSETTO:-0400\r\n" +
	"TZNAME:EDT\r\n" +
	"END:DAYLIGHT\r\n" +
	"BEGIN:STANDARD\r\n" +
	"DTSTART:19671029T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU;UNTIL=20061029T060000Z\r\n" +
	"TZOFFSETFROM:-0400\r\n" +
	"TZOFFSETTO:-0500\r\n" +
	"TZNAME:EST\r\n" +
	"END:STANDARD\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:19740106T020000\r\n" +
	"RDATE:19750223T020000\r\n" +
	"TZOFFSETFROM:-0500\r\n" +
	"TZOFFSETTO:-0400\r\n" +
	"TZNAME:EDT\r\n" +
	"END:DAYLIGHT\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:19760425T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=4;BYDAY=-1SU;UNTIL=19860427T070000Z\r\n" +
	"TZOFFSETFROM:-0500\r\n" +
	"TZOFFSETTO:-0400\r\n" +
	"TZNAME:EDT\r\n" +
	"END:DAYLIGHT\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:19870405T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=4;BYDAY=1SU;UNTIL=20060402T070000Z\r\n" +
	"TZOFFSETFROM:-0500\r\n" +
	"TZOFFSETTO:-0400\r\n" +
	"TZNAME:EDT\r\n" +
	"END:DAYLIGHT\r\n" +
	"BEGIN:DAYLIGHT\r\n" +
	"DTSTART:20070311T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\n" +
	"TZOFFSETFROM:-0500\r\n" +
	"TZOFFSETTO:-0400\r\n" +
	"TZNAME:EDT\r\n" +
	"END:DAYLIGHT\r\n" +
	"BEGIN:STANDARD\r\n" +
	"DTSTART:20071104T020000\r\n" +
	"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\n" +
	"TZOFFSETFROM:-0400\r\n" +
	"TZOFFSETTO:-0500\r\n" +
	"TZNAME:EST\r\n" +
	"END:STANDARD\r\n" +
	"END:VTIMEZONE\r\n"

type strictTemporalFixtureObject struct {
	name       string
	zoned      bool
	properties []string
}

type strictTemporalQuery struct {
	label    string
	start    string
	end      string
	fallback bool
	want     []string
}

func strictTemporalCalendar(components ...string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	for _, component := range components {
		for _, line := range ical.Unfold(component) {
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	lines = append(lines, "END:VCALENDAR")
	var body strings.Builder
	for _, line := range lines {
		body.WriteString(ical.Fold(line))
		body.WriteString("\r\n")
	}
	return []byte(body.String())
}

func strictTemporalTimezoneDocument() string {
	return string(strictTemporalCalendar(strictRFCNewYorkTimezone))
}

func strictTemporalEvent(uid string, zoned bool, properties ...string) []byte {
	lines := []string{"BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20070101T000000Z"}
	lines = append(lines, properties...)
	lines = append(lines, "END:VEVENT")
	event := strings.Join(lines, "\r\n") + "\r\n"
	if zoned {
		return strictTemporalCalendar(strictRFCNewYorkTimezone, event)
	}
	return strictTemporalCalendar(event)
}

func strictCreateTemporalFixture(ctx context.Context, t *harness.T, suffix string, objects []strictTemporalFixtureObject) (*strictFilterMatrixFixture, error) {
	filterObjects := make([]strictFilterObject, 0, len(objects))
	for _, object := range objects {
		uid := fmt.Sprintf("strict-temporal-%s-%x@caldavtest.local", object.name, t.Fixtures.RNG().Uint64())
		filterObjects = append(filterObjects, strictFilterObject{
			name: object.name,
			uid:  uid,
			body: strictTemporalEvent(uid, object.zoned, object.properties...),
		})
	}
	return strictCreateFilterFixture(ctx, t, suffix, "VEVENT", filterObjects)
}

func strictTemporalReportBody(start, end, timezoneElement string) []byte {
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="` + start + `" end="` + end + `"/></C:comp-filter></C:comp-filter>`
	return []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter>` + filter + `</C:filter>` + timezoneElement + `</C:calendar-query>`)
}

func strictTemporalQueryBody(start, end, timezone string) []byte {
	element := ""
	if timezone != "" {
		element = `<C:timezone>` + xmlEsc(timezone) + `</C:timezone>`
	}
	return strictTemporalReportBody(start, end, element)
}

func strictRunTemporalQueries(ctx context.Context, t *harness.T, fixture *strictFilterMatrixFixture, timezone string, queries []strictTemporalQuery) error {
	for _, query := range queries {
		requestTimezone := ""
		if query.fallback {
			requestTimezone = timezone
		}
		body := strictTemporalQueryBody(query.start, query.end, requestTimezone)
		if _, err := strictCalendarQueryResponses(ctx, t, fixture.Calendar, query.label, body, strictFilterObjectPaths(fixture, query.want...)); err != nil {
			return err
		}
	}
	return nil
}

func strictRunTemporalGapFold(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-gap-fold", []strictTemporalFixtureObject{
		{name: "gap", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20070311T023000"}},
		{name: "gap-utc", properties: []string{"DTSTART:20070311T073000Z"}},
		{name: "fold", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20071104T013000"}},
		{name: "fold-utc", properties: []string{"DTSTART:20071104T053000Z"}},
	})
	if err != nil {
		return err
	}
	return strictRunTemporalQueries(ctx, t, fixture, "", []strictTemporalQuery{
		{label: "gap uses offset before transition", start: "20070311T073000Z", end: "20070311T073100Z", want: []string{"gap", "gap-utc"}},
		{label: "gap does not use offset after transition", start: "20070311T063000Z", end: "20070311T063100Z"},
		{label: "fold selects first occurrence", start: "20071104T053000Z", end: "20071104T053100Z", want: []string{"fold", "fold-utc"}},
		{label: "fold does not select second occurrence", start: "20071104T063000Z", end: "20071104T063100Z"},
	})
}

func strictRunTemporalDateSpan(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-date-span", []strictTemporalFixtureObject{
		{name: "spring", properties: []string{"DTSTART;VALUE=DATE:20070311"}},
		{name: "spring-explicit", properties: []string{"DTSTART;VALUE=DATE:20070311", "DTEND;VALUE=DATE:20070312"}},
		{name: "autumn", properties: []string{"DTSTART;VALUE=DATE:20071104"}},
		{name: "autumn-explicit", properties: []string{"DTSTART;VALUE=DATE:20071104", "DTEND;VALUE=DATE:20071105"}},
	})
	if err != nil {
		return err
	}
	return strictRunTemporalQueries(ctx, t, fixture, strictTemporalTimezoneDocument(), []strictTemporalQuery{
		{label: "spring DATE starts at local midnight", start: "20070311T050000Z", end: "20070311T060000Z", fallback: true, want: []string{"spring", "spring-explicit"}},
		{label: "spring DATE range end is exclusive", start: "20070311T040000Z", end: "20070311T050000Z", fallback: true},
		{label: "spring DATE ends before fixed 24 hours", start: "20070312T030000Z", end: "20070312T040000Z", fallback: true, want: []string{"spring", "spring-explicit"}},
		{label: "spring DATE excludes fixed 24 hour end", start: "20070312T040000Z", end: "20070312T050000Z", fallback: true},
		{label: "autumn DATE extends beyond fixed 24 hours", start: "20071105T040000Z", end: "20071105T043000Z", fallback: true, want: []string{"autumn", "autumn-explicit"}},
		{label: "autumn DATE excludes local next midnight", start: "20071105T050000Z", end: "20071105T060000Z", fallback: true},
	})
}

func strictRunTemporalRecurrence(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-recurrence", []strictTemporalFixtureObject{
		{name: "wall-clock", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20070309T090000", "RRULE:FREQ=DAILY;COUNT=3"}},
		{name: "gap-count", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20070310T023000", "RRULE:FREQ=DAILY;COUNT=3"}},
	})
	if err != nil {
		return err
	}
	return strictRunTemporalQueries(ctx, t, fixture, "", []strictTemporalQuery{
		{label: "daily recurrence before DST", start: "20070309T140000Z", end: "20070309T150000Z", want: []string{"wall-clock"}},
		{label: "daily recurrence on transition eve", start: "20070310T140000Z", end: "20070310T150000Z", want: []string{"wall-clock"}},
		{label: "daily recurrence retains local hour", start: "20070311T130000Z", end: "20070311T140000Z", want: []string{"wall-clock"}},
		{label: "daily recurrence does not retain UTC hour", start: "20070311T140000Z", end: "20070311T150000Z"},
		{label: "nonexistent recurrence first instance", start: "20070310T073000Z", end: "20070310T080000Z", want: []string{"gap-count"}},
		{label: "nonexistent recurrence is omitted", start: "20070311T063000Z", end: "20070311T083000Z"},
		{label: "nonexistent recurrence second valid instance", start: "20070312T063000Z", end: "20070312T073000Z", want: []string{"gap-count"}},
		{label: "nonexistent recurrence does not consume COUNT", start: "20070313T063000Z", end: "20070313T073000Z", want: []string{"gap-count"}},
		{label: "nonexistent recurrence stops after COUNT", start: "20070314T063000Z", end: "20070314T073000Z"},
	})
}

func strictRunTemporalDuration(ctx context.Context, t *harness.T) error {
	nominal, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-nominal-duration", []strictTemporalFixtureObject{
		{name: "nominal-spring", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20070310T090000", "DURATION:P1D"}},
		{name: "nominal-autumn", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20071103T090000", "DURATION:P1D"}},
	})
	if err != nil {
		return err
	}
	if err := strictRunTemporalQueries(ctx, t, nominal, "", []strictTemporalQuery{
		{label: "nominal spring day before local end", start: "20070311T120000Z", end: "20070311T130000Z", want: []string{"nominal-spring"}},
		{label: "nominal spring day is not fixed 24 hours", start: "20070311T130000Z", end: "20070311T140000Z"},
		{label: "nominal autumn day exceeds fixed 24 hours", start: "20071104T130000Z", end: "20071104T140000Z", want: []string{"nominal-autumn"}},
		{label: "nominal autumn day ends at local next day", start: "20071104T140000Z", end: "20071104T150000Z"},
	}); err != nil {
		return err
	}
	exact, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-exact-duration", []strictTemporalFixtureObject{
		{name: "exact-recurrence", zoned: true, properties: []string{"DTSTART;TZID=America/New_York:20070310T013000", "DTEND;TZID=America/New_York:20070310T033000", "RRULE:FREQ=DAILY;COUNT=2"}},
	})
	if err != nil {
		return err
	}
	return strictRunTemporalQueries(ctx, t, exact, "", []strictTemporalQuery{
		{label: "exact recurrence initial duration", start: "20070310T073000Z", end: "20070310T083000Z", want: []string{"exact-recurrence"}},
		{label: "exact recurrence retains exact duration", start: "20070311T073000Z", end: "20070311T083000Z", want: []string{"exact-recurrence"}},
		{label: "exact recurrence excludes effective end", start: "20070311T083000Z", end: "20070311T093000Z"},
		{label: "exact recurrence stops after COUNT", start: "20070312T063000Z", end: "20070312T073000Z"},
	})
}

func strictRunTemporalInvalidTimezone(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateTemporalFixture(ctx, t, "strict-timezone-invalid-query", []strictTemporalFixtureObject{
		{name: "control", properties: []string{"DTSTART:20070311T120000Z", "DTEND:20070311T130000Z"}},
	})
	if err != nil {
		return err
	}
	const start = "20070311T120000Z"
	const end = "20070311T130000Z"
	if _, err := strictCalendarQueryResponses(ctx, t, fixture.Calendar, "valid query timezone control", strictTemporalQueryBody(start, end, strictTemporalTimezoneDocument()), strictFilterObjectPaths(fixture, "control")); err != nil {
		return err
	}
	withoutZone := strictTemporalCalendar()
	withTwoZones := strictTemporalCalendar(strictRFCNewYorkTimezone, strictRFCNewYorkTimezone)
	malformedZone := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VTIMEZONE\r\nTZID:America/New_York\r\nEND:VCALENDAR\r\n"
	for _, probe := range []struct {
		name  string
		value string
	}{
		{name: "empty", value: ""},
		{name: "not iCalendar", value: "not an iCalendar object"},
		{name: "missing VTIMEZONE", value: string(withoutZone)},
		{name: "multiple VTIMEZONE components", value: string(withTwoZones)},
		{name: "malformed VTIMEZONE", value: malformedZone},
	} {
		label := "invalid query timezone " + probe.name
		element := `<C:timezone>` + xmlEsc(probe.value) + `</C:timezone>`
		response, err := t.Fixtures.Request(ctx, "REPORT", fixture.Calendar, strictTemporalReportBody(start, end, element), map[string]string{"Depth": "1"})
		if err != nil {
			return err
		}
		strictExpectErrorIn(t, label, response, caldavNamespace, "valid-calendar-data", http.StatusForbidden, http.StatusConflict)
		strictExpectNoReportResponses(t, label, response.Body)
	}
	return nil
}

func registerStrictTimezoneFiltering(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-timezone-filtering",
		Cases: []harness.Case{
			{
				ID: "19d.35-timezone-dst-gap-fold", Group: "strict-timezone-filtering", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalGapFold,
			},
			{
				ID: "19d.35a-timezone-dst-date-span", Group: "strict-timezone-filtering", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalDateSpan,
			},
			{
				ID: "19d.35b-timezone-dst-recurrence", Group: "strict-timezone-filtering", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalRecurrence,
			},
			{
				ID: "19d.35c-timezone-dst-duration", Group: "strict-timezone-filtering", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalDuration,
			},
			{
				ID: "19d.35d-invalid-query-timezone", Group: "strict-timezone-filtering", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalInvalidTimezone,
			},
		},
	})
}
