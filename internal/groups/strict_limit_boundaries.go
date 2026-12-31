package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	strictLimitSizeFixtureCap      = 1 << 20
	strictLimitInstanceFixtureCap  = 1000
	strictLimitAttendeeFixtureCap  = 32
	strictLimitDateLayout          = "20060102T150405Z"
	strictLimitPaddingPropertyName = "X-CALDAVTEST-PAD:"
)

var strictLimitPropertyNames = []string{
	"max-resource-size",
	"min-date-time",
	"max-date-time",
	"max-instances",
	"max-attendees-per-instance",
}

type strictCalendarLimitState struct {
	Calendar string
	Values   map[string]string
	Numbers  map[string]int
	Dates    map[string]time.Time
}

func strictLimitDateValue(value string) (time.Time, error) {
	return time.Parse(strictLimitDateLayout, strings.TrimSpace(value))
}

func strictLimitFormatDate(value time.Time) string {
	return value.UTC().Format(strictLimitDateLayout)
}

func strictReadOptionalCalendarLimits(ctx context.Context, t *harness.T, calendar string) (*strictCalendarLimitState, error) {
	state := &strictCalendarLimitState{
		Calendar: calendar,
		Values:   map[string]string{},
		Numbers:  map[string]int{},
		Dates:    map[string]time.Time{},
	}
	for _, name := range strictLimitPropertyNames {
		value, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client, calendar, caldavNamespace, name)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		value = strings.TrimSpace(value)
		state.Values[name] = value
		switch name {
		case "min-date-time", "max-date-time":
			parsed, err := strictLimitDateValue(value)
			if err != nil {
				t.Errorf("%s value %q is not a UTC iCalendar DATE-TIME: %v", name, value, err)
				return nil, fmt.Errorf("invalid %s", name)
			}
			state.Dates[name] = parsed
		default:
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed <= 0 {
				t.Errorf("%s value %q is not a positive integer", name, value)
				return nil, fmt.Errorf("invalid %s", name)
			}
			state.Numbers[name] = parsed
		}
	}
	if min, ok := state.Dates["min-date-time"]; ok {
		if max, exists := state.Dates["max-date-time"]; exists && min.After(max) {
			t.Errorf("advertised min-date-time %s is after max-date-time %s", min, max)
			return nil, fmt.Errorf("invalid advertised date range")
		}
	}
	return state, nil
}

func strictReadCalendarLimits(ctx context.Context, t *harness.T, calendar string) (*strictCalendarLimitState, error) {
	state, err := strictReadOptionalCalendarLimits(ctx, t, calendar)
	if err != nil {
		return nil, err
	}
	if len(state.Values) == 0 {
		return nil, fmt.Errorf("calendar does not advertise any collection limits: %w", fixtures.ErrUnsupported)
	}
	return state, nil
}

func strictLimitNumberVariant(t *harness.T, state *strictCalendarLimitState, name string, cap int) (int, bool) {
	value, present := state.Numbers[name]
	if !present {
		t.Notef("%s variant skipped because the calendar does not advertise %s", name, name)
		return 0, false
	}
	if value > cap {
		t.Notef("%s variant skipped because advertised value %d exceeds safe fixture cap %d", name, value, cap)
		return 0, false
	}
	return value, true
}

func strictLimitDateVariant(t *harness.T, state *strictCalendarLimitState, name string) (time.Time, bool) {
	value, present := state.Dates[name]
	if !present {
		t.Notef("%s variant skipped because the calendar does not advertise %s", name, name)
		return time.Time{}, false
	}
	return value, true
}

func strictLimitSamePropertyValue(name string, state *strictCalendarLimitState, got string) bool {
	if name == "min-date-time" || name == "max-date-time" {
		parsed, err := strictLimitDateValue(got)
		return err == nil && parsed.Equal(state.Dates[name])
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(got))
	return err == nil && parsed == state.Numbers[name]
}

func strictLimitProtectProperty(ctx context.Context, t *harness.T, state *strictCalendarLimitState, name string) error {
	value := state.Values[name]
	label := "protected " + name + " PROPPATCH"
	property := `<C:` + name + ` xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(value) + `</C:` + name + `>`
	resp, err := t.Fixtures.Request(ctx, "PROPPATCH", state.Calendar, dav.PropPatchSetBody(property), nil)
	if err != nil {
		return err
	}
	response := strictProtectedPropupdateResponse(t, label, state.Calendar, resp)
	if response != nil {
		strictExpectFailedPropstat(t, label, response, caldavNamespace, name, 403)
		strictExpectNo200Propstats(t, label, response)
	}
	if len(resp.Body) > 0 {
		strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
	}
	got, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client, state.Calendar, caldavNamespace, name)
	if err != nil {
		return err
	}
	if !present || !strictLimitSamePropertyValue(name, state, got) {
		t.Errorf("%s changed value from %q to %q, present=%v", label, value, got, present)
	}
	return nil
}

func strictLimitAllpropNotes(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	path := strictReportPath(state.Calendar)
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path,
		Body: dav.PropfindBody(true), Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return err
	}
	if resp.Status != 207 {
		return fmt.Errorf("limit allprop PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return fmt.Errorf("limit allprop response omitted %s", path)
	}
	for _, name := range strictLimitPropertyNames {
		if _, present := state.Values[name]; present && strictXMLProperty(response, caldavNamespace, name, 200) != nil {
			t.Notef("SHOULD NOT: allprop included protected %s", name)
		}
	}
	return nil
}

func strictLimitDocument(uid string, dtstamp, start time.Time, end *time.Time, recurrence string, attendees int) []byte {
	var body strings.Builder
	body.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\n")
	body.WriteString("DTSTAMP:" + strictLimitFormatDate(dtstamp) + "\r\nDTSTART:" + strictLimitFormatDate(start) + "\r\n")
	if end != nil {
		body.WriteString("DTEND:" + strictLimitFormatDate(*end) + "\r\n")
	}
	if recurrence != "" {
		body.WriteString("RRULE:" + recurrence + "\r\n")
	}
	for i := 0; i < attendees; i++ {
		body.WriteString(fmt.Sprintf("ATTENDEE;CN=Attendee %d:mailto:attendee-%d@example.test\r\n", i, i))
	}
	body.WriteString("SUMMARY:Collection limit boundary\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	return []byte(body.String())
}

func strictLimitPadDocument(body []byte, target int) ([]byte, error) {
	if len(body) == target {
		return body, nil
	}
	if len(body) > target {
		return nil, fmt.Errorf("base document size %d exceeds target %d", len(body), target)
	}
	remaining := target - len(body)
	minimumContent := len(strictLimitPaddingPropertyName) + 1
	minimumTotal := minimumContent + 2
	var padding strings.Builder
	for remaining > 0 {
		if remaining < minimumTotal {
			return nil, fmt.Errorf("remaining size %d cannot hold a valid padding property", remaining)
		}
		contentLength := 75
		if remaining-2 < contentLength {
			contentLength = remaining - 2
		}
		leftover := remaining - (contentLength + 2)
		if leftover > 0 && leftover < minimumTotal {
			contentLength = remaining - 2 - minimumTotal
		}
		if contentLength < minimumContent || contentLength > 75 {
			return nil, fmt.Errorf("cannot build padding line of %d content octets", contentLength)
		}
		padding.WriteString(strictLimitPaddingPropertyName)
		padding.WriteString(strings.Repeat("x", contentLength-len(strictLimitPaddingPropertyName)))
		padding.WriteString("\r\n")
		remaining -= contentLength + 2
	}
	marker := "END:VEVENT\r\n"
	index := strings.Index(string(body), marker)
	if index < 0 {
		return nil, fmt.Errorf("document has no VEVENT end")
	}
	result := make([]byte, 0, target)
	result = append(result, body[:index]...)
	result = append(result, padding.String()...)
	result = append(result, body[index:]...)
	if len(result) != target {
		return nil, fmt.Errorf("padded document size = %d, want %d", len(result), target)
	}
	return result, nil
}

func strictLimitSafeStart(state *strictCalendarLimitState) time.Time {
	if start, present := state.Dates["min-date-time"]; present {
		return start
	}
	if max, present := state.Dates["max-date-time"]; present {
		return max.Add(-time.Hour)
	}
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

func strictLimitHasConflictOnlyRange(state *strictCalendarLimitState) bool {
	min, hasMin := state.Dates["min-date-time"]
	max, hasMax := state.Dates["max-date-time"]
	return hasMin && hasMax && min.Equal(max)
}

func strictLimitSafeDocument(state *strictCalendarLimitState, uid string, attendees int) ([]byte, bool) {
	if strictLimitHasConflictOnlyRange(state) {
		return nil, false
	}
	start := strictLimitSafeStart(state)
	if start.Year() < 1 || start.Year() > 9999 {
		return nil, false
	}
	var end *time.Time
	candidate := start.Add(time.Second)
	if max, present := state.Dates["max-date-time"]; !present || candidate.Before(max) {
		end = &candidate
	}
	return strictLimitDocument(uid, start, start, end, "", attendees), true
}

func strictLimitFitsSize(t *harness.T, state *strictCalendarLimitState, label string, body []byte) bool {
	if limit, present := state.Numbers["max-resource-size"]; present && len(body) > limit {
		t.Notef("%s skipped because fixture size %d exceeds advertised max-resource-size %d", label, len(body), limit)
		return false
	}
	return true
}

func strictLimitHasUID(body []byte, uid string) bool {
	for _, property := range strictICalProperties(body, "UID") {
		if strings.EqualFold(property.Component, "VEVENT") && property.Value == uid {
			return true
		}
	}
	return false
}

func strictLimitPut(ctx context.Context, t *harness.T, state *strictCalendarLimitState, name, uid string, body []byte) error {
	path := fixtures.JoinPath(state.Calendar, name+".ics")
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name, resp, 201) {
		return fmt.Errorf("%s returned HTTP %d", name, resp.Status)
	}
	stored, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name+" stored GET", stored, 200) {
		return fmt.Errorf("%s stored GET returned HTTP %d", name, stored.Status)
	}
	if !strictLimitHasUID(stored.Body, uid) {
		t.Errorf("%s: stored object does not preserve UID %s", name, uid)
	}
	return nil
}

func strictLimitReportExpansion(ctx context.Context, t *harness.T, state *strictCalendarLimitState, name, uid string, start, end time.Time) error {
	path := fixtures.JoinPath(state.Calendar, name+".ics")
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="UID"><C:text-match>` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
	body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:expand start="` + strictLimitFormatDate(start) + `" end="` + strictLimitFormatDate(end) + `"/></C:calendar-data></D:prop><C:filter>` + filter + `</C:filter></C:calendar-query>`)
	label := name + " expansion report"
	responses, err := strictCalendarQueryResponses(ctx, t, state.Calendar, label, body, []string{"/" + strings.TrimPrefix(path, "/")})
	if err != nil {
		return err
	}
	response := responses[strictHrefPath("/"+strings.TrimPrefix(path, "/"))]
	if response == nil {
		t.Errorf("%s: target response %s is missing", label, path)
		return nil
	}
	data := strictXMLProperty(response, caldavNamespace, "calendar-data", 200)
	if data == nil {
		t.Notef("%s: calendar-data omitted; out-of-range expansion omission is permitted", label)
		return nil
	}
	properties := strictICalProperties([]byte(strictXMLText(data)), "UID")
	if len(properties) == 0 {
		t.Notef("%s: all out-of-range expanded instances were omitted", label)
		return nil
	}
	for _, property := range properties {
		if property.Value != uid {
			t.Errorf("%s: expanded data contains UID %q, want only %q", label, property.Value, uid)
		}
	}
	return nil
}

func strictLimitRunSize(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	limit, ok := strictLimitNumberVariant(t, state, "max-resource-size", strictLimitSizeFixtureCap)
	if !ok {
		return nil
	}
	uid := fmt.Sprintf("strict-limit-size-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	base, ok := strictLimitSafeDocument(state, uid, 0)
	if !ok {
		t.Notef("max-resource-size variant skipped because min-date-time equals max-date-time")
		return nil
	}
	body, err := strictLimitPadDocument(base, limit)
	if err != nil {
		t.Notef("max-resource-size exact boundary skipped: %v", err)
		return nil
	}
	return strictLimitPut(ctx, t, state, "exact-resource-size", uid, body)
}

func strictLimitRunMinInclusive(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	min, ok := strictLimitDateVariant(t, state, "min-date-time")
	if !ok {
		return nil
	}
	if strictLimitHasConflictOnlyRange(state) {
		t.Notef("min-date-time inclusive variant skipped because it is also the contradictory max-date-time boundary")
		return nil
	}
	uid := fmt.Sprintf("strict-limit-min-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	var end *time.Time
	candidate := min.Add(time.Second)
	if max, present := state.Dates["max-date-time"]; !present || candidate.Before(max) {
		end = &candidate
	}
	body := strictLimitDocument(uid, min, min, end, "", 0)
	if !strictLimitFitsSize(t, state, "min-date-time inclusive variant", body) {
		return nil
	}
	return strictLimitPut(ctx, t, state, "inclusive-min-date", uid, body)
}

func strictLimitRunMaxExact(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	max, ok := strictLimitDateVariant(t, state, "max-date-time")
	if !ok {
		return nil
	}
	uid := fmt.Sprintf("strict-limit-max-exact-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictLimitDocument(uid, max, max, nil, "", 0)
	if !strictLimitFitsSize(t, state, "max-date-time exact boundary", body) {
		return nil
	}
	path := fixtures.JoinPath(state.Calendar, "exact-max-date.ics")
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	switch {
	case resp.Status == 201:
		t.Notef("max-date-time exact boundary accepted under the inclusive wording in RFC 4791 section 5.2.7")
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, "accepted exact max-date-time GET", stored, 200) {
			return nil
		}
		if !strictLimitHasUID(stored.Body, uid) {
			t.Errorf("accepted exact max-date-time object does not preserve UID %s", uid)
		}
	case resp.Status == 403 || resp.Status == 409:
		strictExpectErrorIn(t, "max-date-time exact boundary rejection", resp, caldavNamespace, "max-date-time", 403, 409)
		t.Notef("max-date-time exact boundary rejected under the less-than wording in RFC 4791 section 5.3.2.1; specification conflict recorded")
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if stored.Status != 404 {
			t.Errorf("rejected exact max-date-time target GET returned HTTP %d, want 404", stored.Status)
		}
	default:
		t.Errorf("max-date-time exact boundary returned HTTP %d, want 201 or 403/409 with max-date-time because the RFC wording conflicts", resp.Status)
	}
	return nil
}

func strictLimitRunInstances(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	limit, ok := strictLimitNumberVariant(t, state, "max-instances", strictLimitInstanceFixtureCap)
	if !ok {
		return nil
	}
	if strictLimitHasConflictOnlyRange(state) {
		t.Notef("max-instances variant skipped because min-date-time equals max-date-time")
		return nil
	}
	start := strictLimitSafeStart(state)
	if _, present := state.Dates["min-date-time"]; !present {
		if max, exists := state.Dates["max-date-time"]; exists {
			start = max.Add(-time.Duration(limit) * time.Second)
		}
	}
	if start.Year() < 1 || start.Year() > 9999 {
		t.Notef("max-instances exact boundary skipped because the fixture start is outside the iCalendar range")
		return nil
	}
	if max, present := state.Dates["max-date-time"]; present && start.Add(time.Duration(limit)*time.Second).After(max) {
		t.Notef("max-instances exact boundary skipped because %d one-second instances do not fit the advertised date range", limit)
		return nil
	}
	uid := fmt.Sprintf("strict-limit-instances-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictLimitDocument(uid, start, start, nil, fmt.Sprintf("FREQ=SECONDLY;COUNT=%d", limit), 0)
	if !strictLimitFitsSize(t, state, "max-instances exact boundary", body) {
		return nil
	}
	return strictLimitPut(ctx, t, state, "exact-max-instances", uid, body)
}

func strictLimitRunAttendees(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	limit, ok := strictLimitNumberVariant(t, state, "max-attendees-per-instance", strictLimitAttendeeFixtureCap)
	if !ok {
		return nil
	}
	uid := fmt.Sprintf("strict-limit-attendees-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body, ok := strictLimitSafeDocument(state, uid, limit)
	if !ok {
		t.Notef("max-attendees-per-instance variant skipped because min-date-time equals max-date-time")
		return nil
	}
	if !strictLimitFitsSize(t, state, "max-attendees-per-instance exact boundary", body) {
		return nil
	}
	return strictLimitPut(ctx, t, state, "exact-max-attendees", uid, body)
}

func strictLimitRecurringCountAllowed(t *harness.T, state *strictCalendarLimitState, label string) bool {
	if limit, present := state.Numbers["max-instances"]; present && limit < 2 {
		t.Notef("%s skipped because max-instances=%d cannot hold the two-instance recurrence control", label, limit)
		return false
	}
	return true
}

func strictLimitRunRecurringBeforeMin(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	min, ok := strictLimitDateVariant(t, state, "min-date-time")
	if !ok || !strictLimitRecurringCountAllowed(t, state, "unoverridden recurrence before min-date-time") {
		return nil
	}
	if strictLimitHasConflictOnlyRange(state) {
		t.Notef("unoverridden recurrence before min-date-time skipped because the second instance would equal max-date-time")
		return nil
	}
	start := min.Add(-time.Second)
	if start.Year() < 1 {
		t.Notef("unoverridden recurrence before min-date-time skipped because the prior second is outside the iCalendar range")
		return nil
	}
	uid := fmt.Sprintf("strict-limit-before-min-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictLimitDocument(uid, min, start, nil, "FREQ=SECONDLY;COUNT=2", 0)
	if !strictLimitFitsSize(t, state, "unoverridden recurrence before min-date-time", body) {
		return nil
	}
	if err := strictLimitPut(ctx, t, state, "unoverridden-before-min", uid, body); err != nil {
		return err
	}
	end := min.Add(time.Second)
	if max, present := state.Dates["max-date-time"]; present && max.After(min) {
		end = max
	}
	return strictLimitReportExpansion(ctx, t, state, "unoverridden-before-min", uid, min, end)
}

func strictLimitRunRecurringAfterMax(ctx context.Context, t *harness.T, state *strictCalendarLimitState) error {
	max, ok := strictLimitDateVariant(t, state, "max-date-time")
	if !ok || !strictLimitRecurringCountAllowed(t, state, "unoverridden recurrence after max-date-time") {
		return nil
	}
	dtstamp := max.Add(-time.Second)
	if min, present := state.Dates["min-date-time"]; present && dtstamp.Before(min) {
		t.Notef("unoverridden recurrence after max-date-time skipped because no non-boundary DTSTAMP fits the advertised range")
		return nil
	}
	start := max.Add(time.Second)
	if start.Year() > 9999 {
		t.Notef("unoverridden recurrence after max-date-time skipped because the next second is outside the iCalendar range")
		return nil
	}
	uid := fmt.Sprintf("strict-limit-after-max-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictLimitDocument(uid, dtstamp, start, nil, "FREQ=SECONDLY;COUNT=2", 0)
	if !strictLimitFitsSize(t, state, "unoverridden recurrence after max-date-time", body) {
		return nil
	}
	if err := strictLimitPut(ctx, t, state, "unoverridden-after-max", uid, body); err != nil {
		return err
	}
	reportStart := max.Add(-time.Second)
	if min, present := state.Dates["min-date-time"]; present && min.Before(max) {
		reportStart = min
	}
	return strictLimitReportExpansion(ctx, t, state, "unoverridden-after-max", uid, reportStart, max)
}

func registerStrictLimitBoundaries(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-limit-boundaries",
		Cases: []harness.Case{
			{
				ID: "19d.28-collection-limit-boundaries", Group: "strict-limit-boundaries", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "collection-limit-boundaries")
					if err != nil {
						return err
					}
					state, err := strictReadCalendarLimits(ctx, t, calendar)
					if err != nil {
						return err
					}
					for _, name := range strictLimitPropertyNames {
						if _, present := state.Values[name]; present {
							if err := strictLimitProtectProperty(ctx, t, state, name); err != nil {
								return err
							}
						}
					}
					if err := strictLimitAllpropNotes(ctx, t, state); err != nil {
						return err
					}
					for _, run := range []func(context.Context, *harness.T, *strictCalendarLimitState) error{
						strictLimitRunSize,
						strictLimitRunMinInclusive,
						strictLimitRunMaxExact,
						strictLimitRunInstances,
						strictLimitRunAttendees,
						strictLimitRunRecurringBeforeMin,
						strictLimitRunRecurringAfterMax,
					} {
						if err := run(ctx, t, state); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
