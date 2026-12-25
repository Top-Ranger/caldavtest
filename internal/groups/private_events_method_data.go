package groups

import (
	"fmt"
	"strings"

	"caldavtest/internal/harness"
)

func strictPrivateEventsMethodDocument(uid, access, secret string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//strict private events method matrix//EN",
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
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260102T090000",
		"DTEND;TZID=America/New_York:20260102T100000",
		"SEQUENCE:0",
		"STATUS;LANGUAGE=en:CONFIRMED",
		"TRANSP:OPAQUE",
		"SUMMARY;LANGUAGE=en:Method summary",
		"LOCATION:Method location",
		"DESCRIPTION:" + secret,
		"ATTENDEE;PARTSTAT=ACCEPTED:mailto:owner@example.test",
		"X-OWNER-MARKER:" + secret,
		"BEGIN:VALARM",
		"ACTION:DISPLAY",
		"TRIGGER:-PT15M",
		"DESCRIPTION:" + secret,
		"X-ALARM-MARKER:" + secret,
		"END:VALARM",
		"END:VEVENT",
		"END:VCALENDAR",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsMethodPropertyAllowed(access, component, property string) bool {
	if access == "RESTRICTED" && component == "VEVENT" && (property == "SUMMARY" || property == "LOCATION") {
		return true
	}
	return strictPrivateEventsConfidentialPropertyAllowed(component, property)
}

func strictPrivateEventsMethodFilterComponent(access string, component *strictPrivateEventsComponent) *strictPrivateEventsComponent {
	if !strictPrivateEventsConfidentialComponentAllowed(component.name) {
		return nil
	}
	result := &strictPrivateEventsComponent{name: component.name}
	for _, line := range component.properties {
		name, _, _, ok := strictPrivateEventsProperty(line)
		if ok && strictPrivateEventsMethodPropertyAllowed(access, component.name, name) {
			result.properties = append(result.properties, line)
		}
	}
	for _, child := range component.children {
		if filtered := strictPrivateEventsMethodFilterComponent(access, child); filtered != nil {
			result.children = append(result.children, filtered)
		}
	}
	return result
}

func strictPrivateEventsMethodFiltered(body []byte, access string) ([]byte, error) {
	root, err := strictPrivateEventsParse(body)
	if err != nil {
		return nil, err
	}
	filtered := strictPrivateEventsMethodFilterComponent(access, root)
	if filtered == nil {
		return nil, fmt.Errorf("VCALENDAR root was filtered")
	}
	return []byte(strictPrivateEventsConfidentialRenderComponent(filtered)), nil
}

func strictPrivateEventsMethodValidateFiltered(body []byte, access string, requireAccess bool) error {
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
			if !strictPrivateEventsMethodPropertyAllowed(access, component.name, name) {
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
		return strictPrivateEventsCheckAccess(body, access)
	}
	return nil
}

func strictPrivateEventsMethodCheckData(t *harness.T, label string, data []byte, object *strictPrivateEventsConfidentialObject) error {
	valid := true
	if err := strictPrivateEventsMethodValidateFiltered(data, object.access, true); err != nil {
		t.Errorf("%s returned data outside the %s method allowlist: %v", label, object.access, err)
		valid = false
	}
	want, err := strictPrivateEventsCanonical(object.filtered)
	if err != nil {
		return err
	}
	got, err := strictPrivateEventsCanonical(data)
	if err != nil {
		t.Errorf("%s returned invalid hierarchical data: %v", label, err)
		return err
	}
	if got != want {
		t.Errorf("%s returned hierarchical data differing from the expected %s fixture", label, object.access)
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
