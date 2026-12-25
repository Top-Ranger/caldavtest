package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateEventsComponent struct {
	name       string
	properties []string
	children   []*strictPrivateEventsComponent
}

func strictPrivateEventsRequired(f *discovery.Features) bool {
	return calRequired(f)
}

func strictPrivateEventsFailure(t *harness.T, format string, args ...any) error {
	t.Errorf(format, args...)
	return fmt.Errorf(format, args...)
}

func strictPrivateEventsProperty(line string) (string, string, string, bool) {
	colon := strings.Index(line, ":")
	if colon <= 0 {
		return "", "", "", false
	}
	left := line[:colon]
	name := strings.Split(left, ";")[0]
	return strings.ToUpper(name), left, line[colon+1:], true
}

func strictPrivateEventsNormalizeProperty(line string) string {
	name, left, value, ok := strictPrivateEventsProperty(line)
	if !ok {
		return line
	}
	parts := strings.Split(left, ";")
	parts[0] = name
	return strings.Join(parts, ";") + ":" + value
}

func strictPrivateEventsParse(body []byte) (*strictPrivateEventsComponent, error) {
	var root *strictPrivateEventsComponent
	stack := []*strictPrivateEventsComponent{}
	for _, line := range ical.Unfold(string(body)) {
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "BEGIN:") {
			name := strings.ToUpper(strings.TrimSpace(line[len("BEGIN:"):]))
			if name == "" {
				return nil, fmt.Errorf("empty component name")
			}
			component := &strictPrivateEventsComponent{name: name}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("multiple root components")
				}
				root = component
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, component)
			}
			stack = append(stack, component)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			name := strings.ToUpper(strings.TrimSpace(line[len("END:"):]))
			if len(stack) == 0 || stack[len(stack)-1].name != name {
				return nil, fmt.Errorf("mismatched END:%s", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) == 0 {
			return nil, fmt.Errorf("property outside a component")
		}
		component := stack[len(stack)-1]
		component.properties = append(component.properties, strictPrivateEventsNormalizeProperty(line))
	}
	if len(stack) != 0 {
		return nil, fmt.Errorf("unterminated component %s", stack[len(stack)-1].name)
	}
	if root == nil || root.name != "VCALENDAR" {
		return nil, fmt.Errorf("document root is not VCALENDAR")
	}
	return root, nil
}

func strictPrivateEventsCanonicalComponent(component *strictPrivateEventsComponent) string {
	properties := append([]string(nil), component.properties...)
	sort.Strings(properties)
	children := make([]string, 0, len(component.children))
	for _, child := range component.children {
		children = append(children, strictPrivateEventsCanonicalComponent(child))
	}
	sort.Strings(children)
	var builder strings.Builder
	builder.WriteString("BEGIN:")
	builder.WriteString(component.name)
	builder.WriteByte('\n')
	for _, property := range properties {
		builder.WriteString(property)
		builder.WriteByte('\n')
	}
	for _, child := range children {
		builder.WriteString(child)
		builder.WriteByte('\n')
	}
	builder.WriteString("END:")
	builder.WriteString(component.name)
	return builder.String()
}

func strictPrivateEventsCanonical(body []byte) (string, error) {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return "", err
	}
	return strictPrivateEventsCanonicalComponent(root), nil
}

func strictPrivateEventsCheckAccess(body []byte, want string) error {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return err
	}
	matches := []string{}
	for _, line := range root.properties {
		name, left, value, ok := strictPrivateEventsProperty(line)
		if ok && name == "X-CALENDARSERVER-ACCESS" {
			matches = append(matches, left+":"+value)
		}
	}
	if len(matches) != 1 {
		return fmt.Errorf("top-level X-CALENDARSERVER-ACCESS count = %d, want 1", len(matches))
	}
	name, left, value, ok := strictPrivateEventsProperty(matches[0])
	if !ok || name != "X-CALENDARSERVER-ACCESS" || value != want {
		return fmt.Errorf("top-level access value = %q, want %q", value, want)
	}
	parameter := false
	for _, part := range strings.Split(left, ";")[1:] {
		if strings.EqualFold(part, "X-FIXTURE=owner-roundtrip") {
			parameter = true
		}
	}
	if !parameter {
		return fmt.Errorf("top-level access property lost X-FIXTURE=owner-roundtrip")
	}
	return nil
}

func strictPrivateEventsDocument(uid, access string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//strict private events//EN",
		"CALSCALE:GREGORIAN",
		"X-CALENDARSERVER-ACCESS;X-FIXTURE=owner-roundtrip:" + access,
		"BEGIN:VTIMEZONE",
		"TZID:America/New_York",
		"BEGIN:DAYLIGHT",
		"DTSTART:20070311T020000",
		"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"TZNAME:EDT",
		"END:DAYLIGHT",
		"BEGIN:STANDARD",
		"DTSTART:20071104T020000",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"TZNAME:EST",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260102T090000",
		"DTEND;TZID=America/New_York:20260102T100000",
		"RRULE:FREQ=WEEKLY;COUNT=4",
		"SUMMARY:Private events owner round-trip " + access,
		"DESCRIPTION:Retain the complete owner description, recurrence, classification, and alarm hierarchy for " + access,
		"CLASS:PRIVATE",
		"X-OWNER-MARKER:keep-owner-data",
		"BEGIN:VALARM",
		"ACTION:DISPLAY",
		"TRIGGER:-PT15M",
		"DESCRIPTION:Retain this owner alarm",
		"X-ALARM-MARKER:keep-alarm-data",
		"END:VALARM",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:" + uid,
		"RECURRENCE-ID;TZID=America/New_York:20260109T090000",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260109T110000",
		"DTEND;TZID=America/New_York:20260109T120000",
		"SEQUENCE:1",
		"SUMMARY:Retained recurrence override " + access,
		"DESCRIPTION:Retain the override rather than flattening it into the master",
		"CLASS:CONFIDENTIAL",
		"X-OVERRIDE-MARKER:keep-override-data",
		"END:VEVENT",
		"END:VCALENDAR",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsOptions(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.Options(ctx, strings.TrimPrefix(path, "/"))
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" OPTIONS", response)
	if response.Status < 200 || response.Status >= 300 {
		return strictPrivateEventsFailure(t, "%s OPTIONS returned HTTP %d", label, response.Status)
	}
	if !strictHeaderToken(response.Headers, "DAV", "calendarserver-private-events") {
		return strictPrivateEventsFailure(t, "%s OPTIONS omitted DAV token calendarserver-private-events", label)
	}
	return nil
}

func strictPrivateEventsOwnerRead(ctx context.Context, t *harness.T, path string, expected []byte, access, label string) error {
	response, err := t.Fixtures.GET(ctx, strings.TrimPrefix(path, "/"))
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" owner GET", response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s owner GET returned HTTP %d", label, response.Status)
	}
	want, err := strictPrivateEventsCanonical(expected)
	if err != nil {
		return err
	}
	got, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s owner GET returned invalid hierarchical iCalendar data: %v", label, err)
	}
	if got != want {
		t.Errorf("%s owner GET changed hierarchical iCalendar data", label)
	}
	if err := strictPrivateEventsCheckAccess(response.Body, access); err != nil {
		t.Errorf("%s owner GET access property: %v", label, err)
	}
	if got != want {
		return fmt.Errorf("%s owner round-trip differs", label)
	}
	return nil
}

func strictPrivateEventsRun(ctx context.Context, t *harness.T) error {
	if err := strictPrivateEventsOptions(ctx, t, t.Feats.CalendarHome, "19j.1 calendar home"); err != nil {
		return err
	}
	calendar := mkCal(ctx, t, "strict-private-events-owner", "VEVENT")
	collection := "/" + calendar
	if err := strictPrivateEventsOptions(ctx, t, collection, "19j.1 owned collection"); err != nil {
		return err
	}
	objects := map[string][]byte{}
	for _, access := range []string{"PUBLIC", "PRIVATE", "CONFIDENTIAL", "RESTRICTED"} {
		path := calendar + "/" + strings.ToLower(access) + ".ics"
		absolute := "/" + path
		label := "19j.1 " + access
		if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
			return err
		}
		body := strictPrivateEventsDocument(t.Fixtures.Path("private-events-"+strings.ToLower(access))+"@caldavtest.local", access)
		t.Fixtures.Track(path)
		response, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return err
		}
		t.Notef("%s owner PUT returned HTTP %d", label, response.Status)
		if response.Status < 200 || response.Status >= 300 {
			return strictPrivateEventsFailure(t, "%s owner PUT returned HTTP %d", label, response.Status)
		}
		objects[absolute] = body
		if err := strictPrivateEventsOptions(ctx, t, absolute, label+" object"); err != nil {
			return err
		}
		if err := strictPrivateEventsOwnerRead(ctx, t, absolute, body, access, label); err != nil {
			return err
		}
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, collection)
	if err != nil {
		return err
	}
	if len(members) != len(objects) {
		t.Errorf("19j.1 collection membership count = %d, want %d", len(members), len(objects))
	}
	for href := range objects {
		if !members[href] {
			t.Errorf("19j.1 collection membership omitted %s", href)
		}
	}
	if len(members) != len(objects) {
		return fmt.Errorf("19j.1 collection membership differs")
	}
	for href := range objects {
		if !members[href] {
			return fmt.Errorf("19j.1 collection membership differs")
		}
	}
	t.Notef("19j.1 completed token discovery on the calendar home, owned collection, and %d objects with four full owner round-trips", len(objects))
	t.Notef("19j.1 uses the frozen 2010 private-events draft profile referencing draft-desruisseaux-caldav-sched-08; scheduling POST and non-owner filtering are outside this row")
	return nil
}

func registerPrivateEvents(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "private-events",
		Cases: []harness.Case{
			{
				ID: "19j.1-private-events-owner-access", Group: "private-events", Kind: harness.Positive,
				Requires: []string{"calendar-access", "calendarserver-private-events"}, RequiresFunc: strictPrivateEventsRequired,
				SkipDetail: "calendar access or calendarserver-private-events not advertised",
				Run:        strictPrivateEventsRun,
			},
			strictPrivateEventsPublicCase(),
			strictPrivateEventsInvalidCase(),
			strictPrivateEventsNonPublicCase(),
			strictPrivateEventsPrivateCase(),
			strictPrivateEventsConfidentialCase(),
			strictPrivateEventsMethodCase(),
			strictPrivateEventsRestrictedCase(),
			strictPrivateEventsTransitionCase(),
		},
	})
}
