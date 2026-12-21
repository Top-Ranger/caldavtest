package groups

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictJCalInputReferenceSource(name, uid string) []byte {
	var lines []string
	switch name {
	case "event-recurrence-set":
		lines = []string{
			"BEGIN:VCALENDAR",
			"VERSION:2.0",
			"PRODID:-//caldavtest//EN",
			"CALSCALE:GREGORIAN",
			"BEGIN:VTIMEZONE",
			"TZID:Caldavtest-Input-Zone",
			"LAST-MODIFIED:20260101T000000Z",
			"TZURL:https://example.test/timezones/input.ics",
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
			"TZNAME;LANGUAGE=en:EDT",
			"RDATE:20260308T020000,20270314T020000",
			"END:DAYLIGHT",
			"END:VTIMEZONE",
			"BEGIN:VEVENT",
			"UID:" + uid,
			"DTSTAMP:20260101T000000Z",
			`ORGANIZER;CN=Organizer;SENT-BY="mailto:assistant@example.test":mailto:organizer@example.test`,
			"DTSTART;TZID=Caldavtest-Input-Zone:20260202T090000",
			"DTEND;TZID=Caldavtest-Input-Zone:20260202T100000",
			"RRULE:FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=MO,WE",
			`SUMMARY:Aggregate\, input\nSecond line\\path`,
			"GEO:37.386013;-122.082932",
			"REQUEST-STATUS:2.0;Success",
			`ATTENDEE;DELEGATED-TO="mailto:jdoe@example.test","mailto:jqpublic@example.test";PARTSTAT=ACCEPTED;RSVP=TRUE;X-INPUT-META=Metadata:mailto:attendee@example.test`,
			"CATEGORIES:Meetings,Work",
			"ATTACH;FMTTYPE=application/octet-stream;ENCODING=BASE64;VALUE=BINARY:AAEC/w==",
			`X-COFFEE-DATA;X-INPUT-META=Metadata:Stenophylla;Guinea\,Africa`,
			"X-INPUT-DEADLINE;VALUE=DATE-TIME:20110512T120000Z",
			"X-INPUT-ENABLED;VALUE=BOOLEAN:TRUE",
			"X-INPUT-COUNT;VALUE=INTEGER:+0010",
			"X-INPUT-RATIO;VALUE=FLOAT:1.2500",
			"X-INPUT-PERIOD;VALUE=PERIOD:20260202T090000Z/PT1H",
			"X-INPUT-TIME;VALUE=TIME:123000Z",
			"X-INPUT-OFFSET;VALUE=UTC-OFFSET:+1245",
			"X-INPUT-URI;VALUE=URI:https://example.test/a,b;c:d",
			"BEGIN:VALARM",
			"ACTION:DISPLAY",
			"TRIGGER:-PT15M",
			"DESCRIPTION:Reminder",
			"DURATION:PT5M",
			"REPEAT:2",
			"END:VALARM",
			"END:VEVENT",
			"BEGIN:VEVENT",
			"UID:" + uid,
			"DTSTAMP:20260102T000000Z",
			"RECURRENCE-ID;TZID=Caldavtest-Input-Zone:20260204T090000",
			"DTSTART;TZID=Caldavtest-Input-Zone:20260204T110000",
			"DTEND;TZID=Caldavtest-Input-Zone:20260204T120000",
			"SUMMARY:Moved instance",
			"STATUS:CONFIRMED",
			"SEQUENCE:1",
			"END:VEVENT",
			"END:VCALENDAR",
		}
	case "todo-aggregate":
		lines = []string{
			"BEGIN:VCALENDAR",
			"VERSION:2.0",
			"PRODID:-//caldavtest//EN",
			"BEGIN:VTODO",
			"UID:" + uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART:20260202T090000Z",
			"DUE:20260203T090000Z",
			"SUMMARY:Aggregate task",
			`DESCRIPTION:Task\, details\nSecond line`,
			"STATUS:NEEDS-ACTION",
			"PERCENT-COMPLETE:0",
			"PRIORITY:0",
			"SEQUENCE:0",
			"CATEGORIES:Home,Later",
			"RESOURCES:Projector,Room",
			"ORGANIZER:mailto:organizer@example.test",
			"ATTENDEE;ROLE=REQ-PARTICIPANT;PARTSTAT=NEEDS-ACTION:mailto:attendee@example.test",
			"ATTACH;FMTTYPE=text/plain:https://example.test/task.txt",
			"X-INPUT-DISABLED;VALUE=BOOLEAN:FALSE",
			`X-INPUT-RAW:raw;value\,unchanged`,
			"BEGIN:VALARM",
			"ACTION:AUDIO",
			"TRIGGER:PT5M",
			"ATTACH;FMTTYPE=audio/basic;ENCODING=BASE64;VALUE=BINARY:UENDVQ==",
			"DURATION:PT10M",
			"REPEAT:1",
			"END:VALARM",
			"END:VTODO",
			"END:VCALENDAR",
		}
	case "journal-date-list":
		lines = []string{
			"BEGIN:VCALENDAR",
			"VERSION:2.0",
			"PRODID:-//caldavtest//EN",
			"BEGIN:VJOURNAL",
			"UID:" + uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART;VALUE=DATE:20260202",
			"SUMMARY:Aggregate journal",
			`DESCRIPTION:Journal\, details`,
			"CLASS:PRIVATE",
			"STATUS:FINAL",
			"CATEGORIES:Notes,Work",
			"RRULE:FREQ=DAILY;COUNT=3",
			"RDATE;VALUE=DATE:20260204,20260205",
			"EXDATE;VALUE=DATE:20260203",
			"COMMENT:First",
			"COMMENT:Second",
			`CONTACT;ALTREP="https://example.test/journal.vcf":Editor`,
			"RELATED-TO;RELTYPE=PARENT:strict-jcal-parent@example.test",
			"URL:https://example.test/journal",
			"ATTACH;FMTTYPE=text/plain:https://example.test/journal.txt",
			"SEQUENCE:2",
			"CREATED:20260101T000000Z",
			"LAST-MODIFIED:20260102T000000Z",
			"END:VJOURNAL",
			"END:VCALENDAR",
		}
	case "freebusy-periods":
		lines = []string{
			"BEGIN:VCALENDAR",
			"VERSION:2.0",
			"PRODID:-//caldavtest//EN",
			"BEGIN:VFREEBUSY",
			"UID:" + uid,
			"DTSTAMP:20260101T000000Z",
			"DTSTART:20260202T090000Z",
			"DTEND:20260202T170000Z",
			"ORGANIZER:mailto:organizer@example.test",
			"FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T090000Z/20260202T093000Z,20260202T093000Z/PT15M",
			"FREEBUSY;FBTYPE=BUSY-TENTATIVE:20260202T100000Z/20260202T104500Z",
			`CONTACT;ALTREP="https://example.test/helpdesk.vcf":Helpdesk`,
			"URL:https://example.test/freebusy",
			"COMMENT:Published busy time",
			"END:VFREEBUSY",
			"END:VCALENDAR",
		}
	default:
		panic("unknown jCal input reference " + name)
	}
	return strictJCalValueFoldSource(lines)
}

func strictJCalInputReferenceNormalizeJSON(body []byte) []byte {
	normalized := strictJCalPropertyReferenceNormalize(body)
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	var walk func(any)
	walk = func(raw any) {
		component := raw.([]any)
		for _, rawProperty := range component[1].([]any) {
			property := rawProperty.([]any)
			switch property[0] {
			case "attendee":
				parameters := property[1].(map[string]any)
				if delegated, ok := parameters["delegated-to"].([]any); ok {
					for left, right := 0, len(delegated)-1; left < right; left, right = left+1, right-1 {
						delegated[left], delegated[right] = delegated[right], delegated[left]
					}
				}
				if partstat, ok := parameters["partstat"].([]any); ok && len(partstat) == 1 {
					parameters["partstat"] = partstat[0]
				}
			case "x-input-count":
				property[3] = json.Number("10.0")
			case "x-input-ratio":
				property[3] = json.Number("1.2500")
			case "rrule":
				rule := property[3].(map[string]any)
				if byday, ok := rule["byday"].([]any); ok {
					for left, right := 0, len(byday)-1; left < right; left, right = left+1, right-1 {
						byday[left], byday[right] = byday[right], byday[left]
					}
				}
				if bymonth, ok := rule["bymonth"].(json.Number); ok {
					rule["bymonth"] = []any{bymonth}
				}
			}
		}
		for _, child := range component[2].([]any) {
			walk(child)
		}
	}
	walk(raw)
	result, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		panic(err)
	}
	return result
}

func strictJCalInputReferenceNormalizePlain(body []byte, name string) []byte {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	logical := make([]string, 0, len(lines))
	for _, line := range lines {
		logical = append(logical, string(line))
	}
	replacements := [][2]string{}
	switch name {
	case "event-recurrence-set":
		replacements = [][2]string{
			{"CATEGORIES:Meetings,Work", "CATEGORIES:Work,Meetings"},
			{"RRULE:FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=MO,WE", "RRULE:FREQ=WEEKLY;BYDAY=WE,MO;COUNT=4;INTERVAL=2"},
			{"RDATE:20260308T020000,20270314T020000", "RDATE:20270314T020000,20260308T020000"},
			{"X-INPUT-COUNT;VALUE=INTEGER:+0010", "X-INPUT-COUNT;VALUE=INTEGER:10"},
			{"DTSTART;TZID=Caldavtest-Input-Zone", "DTSTART;VALUE=DATE-TIME;TZID=Caldavtest-Input-Zone"},
		}
	case "todo-aggregate":
		replacements = [][2]string{
			{"CATEGORIES:Home,Later", "CATEGORIES:Later,Home"},
			{"RESOURCES:Projector,Room", "RESOURCES:Room,Projector"},
			{"PERCENT-COMPLETE:0", "PERCENT-COMPLETE:+0"},
		}
	case "journal-date-list":
		replacements = [][2]string{
			{"CATEGORIES:Notes,Work", "CATEGORIES:Work,Notes"},
			{"RDATE;VALUE=DATE:20260204,20260205", "RDATE;VALUE=DATE:20260205,20260204"},
			{"DTSTAMP:20260101T000000Z", "DTSTAMP;VALUE=DATE-TIME:20260101T000000Z"},
		}
	case "freebusy-periods":
		replacements = [][2]string{
			{"FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T090000Z/20260202T093000Z,20260202T093000Z/PT15M", "FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T093000Z/PT15M,20260202T090000Z/20260202T093000Z"},
			{"DTSTART:20260202T090000Z", "DTSTART;VALUE=DATE-TIME:20260202T090000Z"},
		}
	}
	for _, replacement := range replacements {
		found := false
		for index, line := range logical {
			if strings.Contains(line, replacement[0]) {
				found = true
				logical[index] = strings.ReplaceAll(line, replacement[0], replacement[1])
			}
		}
		if !found {
			panic("jCal input plain normalization was a no-op: " + name + " " + replacement[0])
		}
	}
	for index := 0; index+1 < len(logical); index++ {
		first := strings.ToUpper(strings.TrimSpace(logical[index]))
		second := strings.ToUpper(strings.TrimSpace(logical[index+1]))
		if strings.HasPrefix(first, "BEGIN:") || strings.HasPrefix(first, "END:") || strings.HasPrefix(second, "BEGIN:") || strings.HasPrefix(second, "END:") {
			continue
		}
		logical[index], logical[index+1] = logical[index+1], logical[index]
	}
	var folded []string
	for _, line := range logical {
		folded = append(folded, strictPayloadFoldLine(line, 55, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func TestStrictJCalInputReferences(t *testing.T) {
	fixtures := strictJCalInputFixtures()
	if len(fixtures) != 4 {
		t.Fatalf("fixture count = %d, want 4", len(fixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "strict-jcal-input-reference-" + fixture.name + "@example.test"
			body, expected, err := strictJCalInputExpected(fixture, uid)
			if err != nil {
				t.Fatal(err)
			}
			reference, err := strictJCalValuePlainComponent(strictJCalInputReferenceSource(fixture.name, uid))
			if err != nil {
				t.Fatalf("invalid independent iCalendar reference: %v", err)
			}
			equal, err := strictJCalValueEqual(expected, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs: equal=%t err=%v", equal, err)
			}
			if fixture.name == "event-recurrence-set" {
				events := strictJCalStructuredComponents(expected, "vevent")
				if len(events) != 2 || len(strictJCalStructuredComponents(expected, "vtimezone")) != 1 {
					t.Fatalf("recurrence-set component counts = %d VEVENT/%d VTIMEZONE", len(events), len(strictJCalStructuredComponents(expected, "vtimezone")))
				}
				recurrenceID := strictJCalStructuredProperties(events[1], "recurrence-id")
				validInstances := map[string]bool{
					"2026-02-02T09:00:00": true,
					"2026-02-04T09:00:00": true,
					"2026-02-16T09:00:00": true,
					"2026-02-18T09:00:00": true,
				}
				value, ok := "", false
				if len(recurrenceID) == 1 && len(recurrenceID[0].Values) == 1 {
					value, ok = recurrenceID[0].Values[0].(string)
				}
				if !ok || !validInstances[value] {
					t.Errorf("override RECURRENCE-ID is outside the hardcoded recurrence set: %+v", recurrenceID)
				}
			}
			normalizedBody := strictJCalInputReferenceNormalizeJSON(body)
			if bytes.Equal(body, normalizedBody) {
				t.Error("jCal normalization was a no-op")
			}
			normalized, err := strictJCalStructuredDecode(normalizedBody)
			if err != nil {
				t.Fatal(err)
			}
			equal, err = strictJCalValueEqual(expected, normalized)
			if err != nil || !equal {
				t.Errorf("normalized jCal changed semantics: equal=%t err=%v", equal, err)
			}
			source := strictJCalInputReferenceSource(fixture.name, uid)
			normalizedSource := strictJCalInputReferenceNormalizePlain(source, fixture.name)
			if bytes.Equal(source, normalizedSource) {
				t.Error("iCalendar normalization was a no-op")
			}
			normalizedReference, err := strictJCalValuePlainComponent(normalizedSource)
			if err != nil {
				t.Fatalf("invalid normalized iCalendar reference: %v", err)
			}
			equal, err = strictJCalValueEqual(expected, normalizedReference)
			if err != nil || !equal {
				t.Errorf("normalized iCalendar changed semantics: equal=%t err=%v", equal, err)
			}
			lines, err := strictPayloadLogicalLines(normalizedSource)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range lines {
				upper := strings.ToUpper(string(line))
				if strings.HasPrefix(upper, "RRULE:") && !strings.HasPrefix(upper, "RRULE:FREQ=") {
					t.Errorf("FREQ is not first: %s", line)
				}
				if strings.HasPrefix(upper, "METHOD:") {
					t.Errorf("stored object contains METHOD: %s", line)
				}
			}
		})
	}
}

func strictJCalInputReferenceComponents(raw any, name string) [][]any {
	component := raw.([]any)
	var matches [][]any
	if component[0] == name {
		matches = append(matches, component)
	}
	for _, child := range component[2].([]any) {
		matches = append(matches, strictJCalInputReferenceComponents(child, name)...)
	}
	return matches
}

func strictJCalInputReferenceProperty(component []any, name string, occurrence int) []any {
	seen := 0
	for _, rawProperty := range component[1].([]any) {
		property := rawProperty.([]any)
		if property[0] != name {
			continue
		}
		if seen == occurrence {
			return property
		}
		seen++
	}
	return nil
}

func strictJCalInputReferenceRemoveProperty(component []any, name string) {
	properties := component[1].([]any)
	filtered := properties[:0]
	for _, rawProperty := range properties {
		if rawProperty.([]any)[0] != name {
			filtered = append(filtered, rawProperty)
		}
	}
	component[1] = filtered
}

func strictJCalInputReferenceRemoveComponent(root []any, name string) {
	components := root[2].([]any)
	filtered := components[:0]
	for _, rawComponent := range components {
		if rawComponent.([]any)[0] != name {
			filtered = append(filtered, rawComponent)
		}
	}
	root[2] = filtered
}

func TestStrictJCalInputReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		mutate  func([]any)
	}{
		{name: "summary", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "summary", 0)[3] = "Changed"
		}},
		{name: "GEO longitude", fixture: "event-recurrence-set", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "geo", 0)
			property[3].([]any)[1] = json.Number("122.082932")
		}},
		{name: "REQUEST-STATUS arity", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "request-status", 0)[3] = []any{"2.0"}
		}},
		{name: "categories loss", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceRemoveProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "categories")
		}},
		{name: "delegated-to loss", fixture: "event-recurrence-set", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "attendee", 0)
			property[1].(map[string]any)["delegated-to"] = []any{"mailto:jdoe@example.test"}
		}},
		{name: "binary value", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "attach", 0)[3] = "AAEC/wA="
		}},
		{name: "unknown type", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "x-coffee-data", 0)[2] = "text"
		}},
		{name: "typed extension type", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "x-input-deadline", 0)[2] = "unknown"
		}},
		{name: "boolean type", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "x-input-enabled", 0)[3] = "TRUE"
		}},
		{name: "recurrence frequency", fixture: "event-recurrence-set", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "rrule", 0)
			property[3].(map[string]any)["freq"] = "DAILY"
		}},
		{name: "override UID", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[1], "uid", 0)[3] = "different@example.test"
		}},
		{name: "alarm loss", fixture: "event-recurrence-set", mutate: func(root []any) {
			master := strictJCalInputReferenceComponents(root, "vevent")[0]
			master[2] = []any{}
		}},
		{name: "timezone loss", fixture: "event-recurrence-set", mutate: func(root []any) {
			strictJCalInputReferenceRemoveComponent(root, "vtimezone")
		}},
		{name: "VALUE leak", fixture: "event-recurrence-set", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vevent")[0], "dtstart", 0)
			property[1].(map[string]any)["value"] = "DATE-TIME"
		}},
		{name: "unknown raw value", fixture: "todo-aggregate", mutate: func(root []any) {
			strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vtodo")[0], "x-input-raw", 0)[3] = "raw;value,unchanged"
		}},
		{name: "RDATE loss", fixture: "journal-date-list", mutate: func(root []any) {
			component := strictJCalInputReferenceComponents(root, "vjournal")[0]
			properties := component[1].([]any)
			for index, rawProperty := range properties {
				property := rawProperty.([]any)
				if property[0] == "rdate" {
					properties[index] = property[:4]
				}
			}
		}},
		{name: "FREEBUSY chronology", fixture: "freebusy-periods", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vfreebusy")[0], "freebusy", 0)
			property[3].([]any)[1] = "2026-02-02T09:00:00Z"
		}},
		{name: "FREEBUSY type", fixture: "freebusy-periods", mutate: func(root []any) {
			property := strictJCalInputReferenceProperty(strictJCalInputReferenceComponents(root, "vfreebusy")[0], "freebusy", 0)
			property[1].(map[string]any)["fbtype"] = "BUSY"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalInputFixture
			for _, candidate := range strictJCalInputFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			uid := "strict-jcal-input-mutation@example.test"
			body, expected, err := strictJCalInputExpected(fixture, uid)
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.UseNumber()
			var root []any
			if err := decoder.Decode(&root); err != nil {
				t.Fatal(err)
			}
			test.mutate(root)
			mutated, err := json.Marshal(root)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Equal(body, mutated) {
				t.Fatal("mutation was a no-op")
			}
			actual, err := strictJCalStructuredDecode(mutated)
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(expected, actual)
				if semanticErr == nil && equal {
					t.Fatal("semantic mutation was accepted")
				}
			}
		})
	}
}

func TestStrictJCalInputPlainMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "TEXT delimiter", fixture: "event-recurrence-set", old: `SUMMARY:Aggregate\, input\nSecond line\\path`, new: `SUMMARY:Aggregate, input\nSecond line\\path`},
		{name: "GEO value", fixture: "event-recurrence-set", old: "GEO:37.386013;-122.082932", new: "GEO:37.386013;122.082932"},
		{name: "REQUEST-STATUS arity", fixture: "event-recurrence-set", old: "REQUEST-STATUS:2.0;Success", new: "REQUEST-STATUS:2.0"},
		{name: "delegated-to loss", fixture: "event-recurrence-set", old: `DELEGATED-TO="mailto:jdoe@example.test","mailto:jqpublic@example.test"`, new: `DELEGATED-TO="mailto:jdoe@example.test"`},
		{name: "binary value", fixture: "event-recurrence-set", old: "AAEC/w==", new: "AAEC/wA="},
		{name: "reserved unknown VALUE", fixture: "event-recurrence-set", old: "X-COFFEE-DATA;X-INPUT-META=Metadata:", new: "X-COFFEE-DATA;VALUE=UNKNOWN;X-INPUT-META=Metadata:"},
		{name: "typed extension VALUE loss", fixture: "event-recurrence-set", old: "X-INPUT-DEADLINE;VALUE=DATE-TIME:", new: "X-INPUT-DEADLINE:"},
		{name: "typed extension wrong VALUE", fixture: "event-recurrence-set", old: "X-INPUT-DEADLINE;VALUE=DATE-TIME:", new: "X-INPUT-DEADLINE;VALUE=TEXT:"},
		{name: "non-binary base64", fixture: "event-recurrence-set", old: "X-INPUT-RATIO;VALUE=FLOAT:1.2500", new: "X-INPUT-RATIO;VALUE=FLOAT;ENCODING=BASE64:MS4yNQ=="},
		{name: "override summary", fixture: "event-recurrence-set", old: "SUMMARY:Moved instance", new: "SUMMARY:Changed instance"},
		{name: "alarm action", fixture: "event-recurrence-set", old: "ACTION:DISPLAY", new: "ACTION:AUDIO"},
		{name: "METHOD leak", fixture: "event-recurrence-set", old: "PRODID:-//caldavtest//EN", new: "PRODID:-//caldavtest//EN\r\nMETHOD:PUBLISH"},
		{name: "duplicate VALUE", fixture: "event-recurrence-set", old: "DTSTART;TZID=Caldavtest-Input-Zone", new: "DTSTART;VALUE=DATE-TIME;VALUE=DATE-TIME;TZID=Caldavtest-Input-Zone"},
		{name: "unknown raw type", fixture: "todo-aggregate", old: `X-INPUT-RAW:raw;value\,unchanged`, new: `X-INPUT-RAW;VALUE=TEXT:raw;value\,unchanged`},
		{name: "RDATE loss", fixture: "journal-date-list", old: "RDATE;VALUE=DATE:20260204,20260205", new: "RDATE;VALUE=DATE:20260204"},
		{name: "FREEBUSY chronology", fixture: "freebusy-periods", old: "20260202T090000Z/20260202T093000Z", new: "20260202T090000Z/20260202T090000Z"},
		{name: "FREEBUSY type", fixture: "freebusy-periods", old: "FBTYPE=BUSY-UNAVAILABLE", new: "FBTYPE=BUSY"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalInputFixture
			for _, candidate := range strictJCalInputFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			uid := "strict-jcal-input-plain-mutation@example.test"
			_, expected, err := strictJCalInputExpected(fixture, uid)
			if err != nil {
				t.Fatal(err)
			}
			lines, err := strictPayloadLogicalLines(strictJCalInputReferenceSource(fixture.name, uid))
			if err != nil {
				t.Fatal(err)
			}
			logical := make([]string, 0, len(lines))
			for _, line := range lines {
				logical = append(logical, string(line))
			}
			body := strings.Join(logical, "\r\n") + "\r\n"
			mutated := strings.Replace(body, test.old, test.new, 1)
			if mutated == body {
				t.Fatal("plain mutation was a no-op")
			}
			actual, err := strictJCalValuePlainComponent([]byte(mutated))
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(expected, actual)
				if semanticErr == nil && equal {
					t.Fatal("plain semantic mutation was accepted")
				}
			}
		})
	}
}

func strictJCalInputFakeUID(body []byte) string {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root []any
	if err := decoder.Decode(&root); err != nil {
		return ""
	}
	for _, name := range []string{"vevent", "vtodo", "vjournal", "vfreebusy"} {
		components := strictJCalInputReferenceComponents(root, name)
		if len(components) == 0 {
			continue
		}
		property := strictJCalInputReferenceProperty(components[0], "uid", 0)
		if property == nil || len(property) < 4 {
			return ""
		}
		uid, _ := property[3].(string)
		return uid
	}
	return ""
}

type strictJCalInputFakeObject struct {
	body    []byte
	source  []byte
	fixture string
}

type strictJCalInputFake struct {
	mu                sync.Mutex
	calendars         map[string]string
	objects           map[string]strictJCalInputFakeObject
	unsupported       map[string]bool
	hidden            map[string]bool
	componentsPresent bool
	inputAdvertised   bool
	textAdvertised    bool
	normalize         bool
	fault             string
	faultFixture      string
	puts              int
	gets              int
	reports           int
}

func newStrictJCalInputFake() *strictJCalInputFake {
	return &strictJCalInputFake{
		calendars: map[string]string{}, objects: map[string]strictJCalInputFakeObject{},
		unsupported: map[string]bool{}, hidden: map[string]bool{},
		componentsPresent: true, inputAdvertised: true, textAdvertised: true,
	}
}

func strictJCalInputFakeComponent(path string) string {
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if strings.Contains(path, "strict-jcal-input-"+strings.ToLower(component)) {
			return component
		}
	}
	return "VEVENT"
}

func (f *strictJCalInputFake) writeSupportedComponents(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := 404
	if f.componentsPresent {
		status = 200
	}
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if f.componentsPresent {
		component := f.calendars[path]
		if f.hidden[component] {
			component = "VEVENT"
			if f.calendars[path] == "VEVENT" {
				component = "VTODO"
			}
		}
		_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, component)
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, status)
}

func (f *strictJCalInputFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="text/calendar" version="2.0"/>`)
	}
	if f.inputAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="2.0"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func strictJCalInputFakeMutateJSON(body []byte, fault string) []byte {
	if fault == "malformed-jcal" {
		return []byte(`["vcalendar",`)
	}
	if fault != "jcal-mutation" && fault != "jcal-value-leak" {
		return body
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root []any
	if err := decoder.Decode(&root); err != nil {
		panic(err)
	}
	for _, name := range []string{"vevent", "vtodo", "vjournal", "vfreebusy"} {
		components := strictJCalInputReferenceComponents(root, name)
		if len(components) == 0 {
			continue
		}
		if fault == "jcal-value-leak" {
			property := strictJCalInputReferenceProperty(components[0], "dtstart", 0)
			property[1].(map[string]any)["value"] = "DATE-TIME"
		} else {
			property := strictJCalInputReferenceProperty(components[0], "summary", 0)
			if property == nil {
				property = strictJCalInputReferenceProperty(components[0], "comment", 0)
			}
			property[3] = "Changed"
		}
		break
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return mutated
}

func strictJCalInputFakeMutatePlain(body []byte, fixture, fault string) []byte {
	if fault != "source-mutation" && fault != "source-value-leak" && fault != "source-type-loss" && fault != "source-rdate-loss" && fault != "source-period-mutation" {
		return body
	}
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	logical := make([]string, 0, len(lines))
	for _, line := range lines {
		logical = append(logical, string(line))
	}
	text := strings.Join(logical, "\r\n") + "\r\n"
	mutated := text
	switch fault {
	case "source-mutation":
		if fixture == "freebusy-periods" {
			mutated = strings.Replace(text, "Published busy time", "Changed busy time", 1)
		} else {
			mutated = strings.Replace(text, "Aggregate", "Changed", 1)
		}
	case "source-value-leak":
		switch fixture {
		case "event-recurrence-set":
			mutated = strings.Replace(text, "X-COFFEE-DATA;", "X-COFFEE-DATA;VALUE=UNKNOWN;", 1)
		case "todo-aggregate":
			mutated = strings.Replace(text, "X-INPUT-RAW:", "X-INPUT-RAW;VALUE=UNKNOWN:", 1)
		default:
			mutated = strings.Replace(text, "DTSTART:", "DTSTART;VALUE=DATE-TIME;VALUE=DATE-TIME:", 1)
		}
	case "source-type-loss":
		mutated = strings.Replace(text, "X-INPUT-DEADLINE;VALUE=DATE-TIME:", "X-INPUT-DEADLINE:", 1)
	case "source-rdate-loss":
		mutated = strings.Replace(text, "RDATE;VALUE=DATE:20260204,20260205", "RDATE;VALUE=DATE:20260204", 1)
	case "source-period-mutation":
		mutated = strings.Replace(text, "20260202T090000Z/20260202T093000Z", "20260202T090000Z/20260202T094500Z", 1)
	}
	if mutated == text {
		panic("jCal input fake plain mutation was a no-op: " + fault)
	}
	lines, err = strictPayloadLogicalLines([]byte(mutated))
	if err != nil {
		panic(err)
	}
	logical = logical[:0]
	for _, line := range lines {
		logical = append(logical, string(line))
	}
	return strictJCalValueFoldSource(logical)
}

func (f *strictJCalInputFake) payload(object strictJCalInputFakeObject, format, fault string) []byte {
	payload := object.source
	if format == strictJCalStructuredMediaType {
		payload = object.body
	}
	if object.fixture == f.faultFixture {
		if format == strictJCalStructuredMediaType {
			payload = strictJCalInputFakeMutateJSON(payload, fault)
		} else {
			payload = strictJCalInputFakeMutatePlain(payload, object.fixture, fault)
		}
	}
	if f.normalize {
		if format == strictJCalStructuredMediaType {
			payload = strictJCalInputReferenceNormalizeJSON(payload)
		} else {
			payload = strictJCalInputReferenceNormalizePlain(payload, object.fixture)
		}
	}
	return payload
}

func (f *strictJCalInputFake) reportObject(calendar string, body []byte) (string, strictJCalInputFakeObject, bool) {
	multiget := strings.Contains(string(body), "calendar-multiget")
	for path, object := range f.objects {
		if !strings.HasPrefix(path, calendar+"/") {
			continue
		}
		if !multiget || strings.Contains(string(body), strings.TrimPrefix(path, "/")) {
			return path, object, true
		}
	}
	return "", strictJCalInputFakeObject{}, false
}

func (f *strictJCalInputFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		component := strictJCalInputFakeComponent(path)
		if f.unsupported[component] {
			w.WriteHeader(403)
			return
		}
		f.calendars[path] = component
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".json")
		if f.fault == "put-reject" && name == f.faultFixture {
			w.WriteHeader(403)
			return
		}
		uid := strictJCalInputFakeUID(body)
		f.objects[path] = strictJCalInputFakeObject{
			body: append([]byte(nil), body...), source: strictJCalInputReferenceSource(name, uid), fixture: name,
		}
		w.WriteHeader(201)
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		format := "text/calendar"
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			format = strictJCalStructuredMediaType
		}
		if object.fixture == f.faultFixture && (f.fault == "get-status" && format == strictJCalStructuredMediaType || f.fault == "source-status" && format == "text/calendar") {
			w.WriteHeader(400)
			return
		}
		contentType := format
		if object.fixture == f.faultFixture && (f.fault == "get-media" && format == strictJCalStructuredMediaType || f.fault == "source-media" && format == "text/calendar") {
			contentType = "application/octet-stream"
		}
		payload := f.payload(object, format, f.fault)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(200)
		_, _ = w.Write(payload)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		_, exists := f.calendars[path]
		if exists && strings.Contains(string(body), "supported-calendar-component-set") {
			f.writeSupportedComponents(w, path)
			return
		}
		if exists && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "REPORT":
		body, _ := io.ReadAll(r.Body)
		objectPath, object, exists := f.reportObject(path, body)
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.reports++
		if object.fixture == f.faultFixture && f.fault == "report-status" {
			w.WriteHeader(400)
			return
		}
		format := "text/calendar"
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			format = strictJCalStructuredMediaType
		}
		payloadFault := ""
		if strings.HasPrefix(f.fault, "report-") {
			payloadFault = strings.TrimPrefix(f.fault, "report-")
		}
		payload := f.payload(object, format, payloadFault)
		contentType := format
		if object.fixture == f.faultFixture && f.fault == "report-media" {
			contentType = "application/octet-stream"
		}
		version := "2.0"
		if object.fixture == f.faultFixture && f.fault == "report-version" {
			version = "9.9"
		}
		href := objectPath
		if object.fixture == f.faultFixture && f.fault == "report-href" {
			href = "/wrong"
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		writeResponse := func(responseHref string) {
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:calendar-data content-type="%s" version="%s">%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(responseHref), contentType, version, xmlEsc(string(payload)))
		}
		writeResponse(href)
		if object.fixture == f.faultFixture && f.fault == "report-extra" {
			writeResponse("/leak")
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "DELETE":
		if _, exists := f.calendars[path]; exists {
			delete(f.calendars, path)
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, path+"/") {
					delete(f.objects, candidate)
				}
			}
			w.WriteHeader(204)
			return
		}
		if _, exists := f.objects[path]; exists {
			delete(f.objects, path)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
	default:
		w.WriteHeader(405)
	}
}

func runStrictJCalInputFakeCase(t *testing.T, setup func(*strictJCalInputFake)) (*strictJCalInputFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalInputFake()
	if setup != nil {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true, SupportsJCal: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictJCalInput(runner)
	runner.RunSelected(context.Background(), []string{"19e.19g-jcal-input-roundtrips"})
	return fake, results.Snapshot()
}

func TestStrictJCalInputEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictJCalInputFake)
		want        harness.Status
		wantDetail  string
		wantPuts    int
		wantGets    int
		wantReports int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 4, wantGets: 8, wantReports: 16},
		{name: "normalized", setup: func(fake *strictJCalInputFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 4, wantGets: 8, wantReports: 16},
		{name: "component property absent", setup: func(fake *strictJCalInputFake) {
			fake.componentsPresent = false
		}, want: harness.StatusPass, wantPuts: 4, wantGets: 8, wantReports: 16},
		{name: "iCalendar not advertised", setup: func(fake *strictJCalInputFake) {
			fake.textAdvertised = false
		}, want: harness.StatusPass, wantDetail: "iCalendar GET/REPORT variants skipped", wantPuts: 4, wantGets: 4, wantReports: 8},
		{name: "VTODO unsupported", setup: func(fake *strictJCalInputFake) {
			fake.unsupported["VTODO"] = true
		}, want: harness.StatusPass, wantDetail: "VTODO variants skipped", wantPuts: 3, wantGets: 6, wantReports: 12},
		{name: "VTODO hidden", setup: func(fake *strictJCalInputFake) {
			fake.hidden["VTODO"] = true
		}, want: harness.StatusPass, wantDetail: "VTODO variants skipped", wantPuts: 3, wantGets: 6, wantReports: 12},
		{name: "VJOURNAL unsupported", setup: func(fake *strictJCalInputFake) {
			fake.unsupported["VJOURNAL"] = true
		}, want: harness.StatusPass, wantDetail: "VJOURNAL variants skipped", wantPuts: 3, wantGets: 6, wantReports: 12},
		{name: "VFREEBUSY unsupported", setup: func(fake *strictJCalInputFake) {
			fake.unsupported["VFREEBUSY"] = true
		}, want: harness.StatusPass, wantDetail: "VFREEBUSY variants skipped", wantPuts: 3, wantGets: 6, wantReports: 12},
		{name: "VEVENT only", setup: func(fake *strictJCalInputFake) {
			fake.unsupported["VTODO"] = true
			fake.unsupported["VJOURNAL"] = true
			fake.unsupported["VFREEBUSY"] = true
		}, want: harness.StatusPass, wantPuts: 1, wantGets: 2, wantReports: 4},
		{name: "jCal input not advertised", setup: func(fake *strictJCalInputFake) {
			fake.inputAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "no jCal input fixtures supported"},
		{name: "valid PUT rejected", setup: func(fake *strictJCalInputFake) {
			fake.fault = "put-reject"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "fixture was not stored", wantPuts: 1},
		{name: "jCal GET status", setup: func(fake *strictJCalInputFake) {
			fake.fault = "get-status"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "jCal GET media", setup: func(fake *strictJCalInputFake) {
			fake.fault = "get-media"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "malformed jCal", setup: func(fake *strictJCalInputFake) {
			fake.fault = "malformed-jcal"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "invalid application/calendar+json payload", wantPuts: 1, wantGets: 1},
		{name: "jCal mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "jcal-mutation"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 1, wantGets: 1},
		{name: "jCal VALUE leak", setup: func(fake *strictJCalInputFake) {
			fake.fault = "jcal-value-leak"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 1, wantGets: 1},
		{name: "iCalendar GET status", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-status"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 2},
		{name: "iCalendar GET media", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-media"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 2},
		{name: "iCalendar mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 1, wantGets: 2},
		{name: "iCalendar unknown VALUE leak", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-value-leak"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "reserved VALUE=UNKNOWN", wantPuts: 1, wantGets: 2},
		{name: "iCalendar typed VALUE loss", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-type-loss"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 1, wantGets: 2},
		{name: "VTODO iCalendar mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "todo-aggregate"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 2, wantGets: 4, wantReports: 4},
		{name: "VJOURNAL RDATE loss", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-rdate-loss"
			fake.faultFixture = "journal-date-list"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 3, wantGets: 6, wantReports: 8},
		{name: "VFREEBUSY period mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "source-period-mutation"
			fake.faultFixture = "freebusy-periods"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 4, wantGets: 8, wantReports: 12},
		{name: "REPORT status", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-status"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT media", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-media"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT href", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-href"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "response href", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT extra response", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-extra"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "response count", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT version", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-version"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "version", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT jCal mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-jcal-mutation"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 1, wantGets: 2, wantReports: 1},
		{name: "REPORT iCalendar mutation", setup: func(fake *strictJCalInputFake) {
			fake.fault = "report-source-mutation"
			fake.faultFixture = "event-recurrence-set"
		}, want: harness.StatusFail, wantDetail: "conversion changed", wantPuts: 1, wantGets: 2, wantReports: 3},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalInputFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal input result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.reports != profile.wantReports {
				t.Errorf("PUT/GET/REPORT = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, profile.wantPuts, profile.wantGets, profile.wantReports)
			}
			for path := range fake.calendars {
				t.Errorf("calendar fixture leaked: %s", path)
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
