package groups

import (
	"reflect"
	"strings"
	"testing"
)

func TestStrictPrivateEventsRestrictedAllowlistReference(t *testing.T) {
	properties := func(names ...string) map[string]bool {
		result := map[string]bool{}
		for _, name := range names {
			result[name] = true
		}
		return result
	}
	want := map[string]map[string]bool{
		"VCALENDAR": properties("PRODID", "VERSION", "CALSCALE", "X-CALENDARSERVER-ACCESS"),
		"VEVENT":    properties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "TRANSP", "DTSTART", "DTEND", "DURATION", "RRULE", "RDATE", "EXDATE", "SUMMARY", "LOCATION"),
		"VTODO":     properties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "COMPLETED", "DUE", "DURATION", "RRULE", "RDATE", "EXDATE", "SUMMARY", "LOCATION"),
		"VJOURNAL":  properties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "RRULE", "RDATE", "EXDATE", "SUMMARY"),
		"VFREEBUSY": properties("UID", "DTSTAMP", "DTSTART", "DTEND", "DURATION", "FREEBUSY"),
		"VTIMEZONE": nil,
		"STANDARD":  nil,
		"DAYLIGHT":  nil,
	}
	if !reflect.DeepEqual(strictPrivateEventsRestrictedAllowlist, want) {
		t.Errorf("RESTRICTED allowlist = %#v, want %#v", strictPrivateEventsRestrictedAllowlist, want)
	}
}

func TestStrictPrivateEventsRestrictedFilterReferences(t *testing.T) {
	commonProperties := map[string]map[string]bool{
		"VCALENDAR": strictPrivateEventsConfidentialProperties("VERSION", "PRODID", "CALSCALE", "X-CALENDARSERVER-ACCESS"),
		"VTIMEZONE": strictPrivateEventsConfidentialProperties("TZID", "X-TIMEZONE-MARKER"),
		"DAYLIGHT":  strictPrivateEventsConfidentialProperties("DTSTART", "RRULE", "TZOFFSETFROM", "TZOFFSETTO", "TZNAME", "X-DAYLIGHT-MARKER"),
		"STANDARD":  strictPrivateEventsConfidentialProperties("DTSTART", "RRULE", "TZOFFSETFROM", "TZOFFSETTO", "TZNAME", "X-STANDARD-MARKER"),
	}
	componentProperties := map[string]map[string]bool{
		"VEVENT":    strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "TRANSP", "DTSTART", "DTEND", "DURATION", "RRULE", "RDATE", "EXDATE", "SUMMARY", "LOCATION"),
		"VTODO":     strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "COMPLETED", "DUE", "DURATION", "RRULE", "RDATE", "EXDATE", "SUMMARY", "LOCATION"),
		"VJOURNAL":  strictPrivateEventsConfidentialProperties("UID", "RECURRENCE-ID", "SEQUENCE", "DTSTAMP", "STATUS", "DTSTART", "RRULE", "RDATE", "EXDATE", "SUMMARY"),
		"VFREEBUSY": strictPrivateEventsConfidentialProperties("UID", "DTSTAMP", "DTSTART", "DTEND", "FREEBUSY"),
	}
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		t.Run(component, func(t *testing.T) {
			original := strictPrivateEventsRestrictedDocument(component, "reference@caldavtest.local", "reference-secret")
			if err := strictPrivateEventsCheckAccess(original, "RESTRICTED"); err != nil {
				t.Fatalf("owner access property: %v", err)
			}
			filtered, err := strictPrivateEventsRestrictedFiltered(original)
			if err != nil {
				t.Fatal(err)
			}
			if err := strictPrivateEventsRestrictedValidateFiltered(filtered, true); err != nil {
				t.Fatalf("filtered reference is invalid: %v", err)
			}
			root, err := strictPrivateEventsParse(filtered)
			if err != nil {
				t.Fatal(err)
			}
			actualProperties := map[string]map[string]bool{}
			actualCounts := map[string]int{}
			var walk func(*strictPrivateEventsComponent)
			walk = func(current *strictPrivateEventsComponent) {
				actualCounts[current.name]++
				set := actualProperties[current.name]
				if set == nil {
					set = map[string]bool{}
					actualProperties[current.name] = set
				}
				for _, line := range current.properties {
					name, _, _, ok := strictPrivateEventsProperty(line)
					if ok {
						set[name] = true
					}
				}
				for _, child := range current.children {
					walk(child)
				}
			}
			walk(root)
			wantProperties := map[string]map[string]bool{component: componentProperties[component]}
			for name, set := range commonProperties {
				wantProperties[name] = set
			}
			if !reflect.DeepEqual(actualProperties, wantProperties) {
				t.Errorf("filtered properties = %#v, want %#v", actualProperties, wantProperties)
			}
			wantCounts := map[string]int{"VCALENDAR": 1, "VTIMEZONE": 1, "DAYLIGHT": 1, "STANDARD": 1, component: 1}
			if component != "VFREEBUSY" {
				wantCounts[component] = 2
			}
			if !reflect.DeepEqual(actualCounts, wantCounts) {
				t.Errorf("filtered component counts = %#v, want %#v", actualCounts, wantCounts)
			}
			text := string(filtered)
			for _, forbidden := range []string{"METHOD:", "X-ROOT-MARKER:", "DESCRIPTION:", "ATTENDEE", "BEGIN:VALARM", "X-OWNER-MARKER:", "reference-secret"} {
				if strings.Contains(text, forbidden) {
					t.Errorf("filtered reference contains %q", forbidden)
				}
			}
			switch component {
			case "VEVENT", "VTODO":
				if !strings.Contains(text, "SUMMARY;LANGUAGE=en:"+strictPrivateEventsRestrictedSummary(component)) || !strings.Contains(text, "LOCATION;LANGUAGE=en:"+strictPrivateEventsRestrictedLocation(component)) {
					t.Errorf("filtered reference lost allowed SUMMARY or LOCATION")
				}
				if !strings.Contains(text, "DTSTART;TZID=America/New_York") || !strings.Contains(text, "STATUS;LANGUAGE=en") {
					t.Errorf("filtered reference lost allowed property parameters")
				}
			case "VJOURNAL":
				if !strings.Contains(text, "SUMMARY;LANGUAGE=en:"+strictPrivateEventsRestrictedSummary(component)) || strings.Contains(text, "LOCATION:") {
					t.Errorf("VJOURNAL filtering did not preserve SUMMARY only")
				}
			case "VFREEBUSY":
				if strings.Contains(text, "SUMMARY:") || strings.Contains(text, "LOCATION:") || strings.Contains(text, "COMMENT:") || strings.Contains(text, "CONTACT:") {
					t.Errorf("VFREEBUSY filtering retained forbidden properties")
				}
			}
		})
	}
}

func TestStrictPrivateEventsRestrictedValidatorRejectsLeaks(t *testing.T) {
	for _, test := range []struct {
		name      string
		component string
		needle    string
		insertion string
		want      string
	}{
		{name: "VCALENDAR METHOD", component: "VEVENT", needle: "VERSION:2.0", insertion: "VERSION:2.0\r\nMETHOD:PUBLISH", want: "non-allowlisted property METHOD"},
		{name: "VEVENT DESCRIPTION", component: "VEVENT", needle: "END:VEVENT", insertion: "DESCRIPTION:leak\r\nEND:VEVENT", want: "non-allowlisted property DESCRIPTION"},
		{name: "VTODO DESCRIPTION", component: "VTODO", needle: "END:VTODO", insertion: "DESCRIPTION:leak\r\nEND:VTODO", want: "non-allowlisted property DESCRIPTION"},
		{name: "VJOURNAL LOCATION", component: "VJOURNAL", needle: "END:VJOURNAL", insertion: "LOCATION:leak\r\nEND:VJOURNAL", want: "non-allowlisted property LOCATION"},
		{name: "VFREEBUSY SUMMARY", component: "VFREEBUSY", needle: "END:VFREEBUSY", insertion: "SUMMARY:leak\r\nEND:VFREEBUSY", want: "non-allowlisted property SUMMARY"},
		{name: "VFREEBUSY LOCATION", component: "VFREEBUSY", needle: "END:VFREEBUSY", insertion: "LOCATION:leak\r\nEND:VFREEBUSY", want: "non-allowlisted property LOCATION"},
		{name: "VALARM", component: "VEVENT", needle: "END:VEVENT", insertion: "BEGIN:VALARM\r\nACTION:DISPLAY\r\nEND:VALARM\r\nEND:VEVENT", want: "not an allowed component"},
	} {
		t.Run(test.name, func(t *testing.T) {
			original := strictPrivateEventsRestrictedDocument(test.component, "reference@caldavtest.local", "reference-secret")
			filtered, err := strictPrivateEventsRestrictedFiltered(original)
			if err != nil {
				t.Fatal(err)
			}
			mutated := strings.Replace(string(filtered), test.needle, test.insertion, 1)
			if mutated == string(filtered) {
				t.Fatalf("mutation target %q not found", test.needle)
			}
			err = strictPrivateEventsRestrictedValidateFiltered([]byte(mutated), false)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("validation error = %v, want substring %q", err, test.want)
			}
		})
	}
}
