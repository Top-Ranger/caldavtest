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

type strictJCalPropertyReferenceFixture struct {
	component  string
	start      string
	properties []string
	components []string
}

var strictJCalPropertyReferenceFixtures = map[string]strictJCalPropertyReferenceFixture{
	"geo":                  {properties: []string{`["geo",{},"float",[37.386013,-122.082932]]`}},
	"request-status-two":   {properties: []string{`["request-status",{},"text",["2.0","Success"]]`}},
	"request-status-three": {properties: []string{`["request-status",{},"text",["3.7","Invalid calendar user","ATTENDEE:mailto:attendee@example.test"]]`}},
	"categories":           {properties: []string{`["categories",{},"text","Meetings","Work, Lab"]`}},
	"resources":            {properties: []string{`["resources",{},"text","Room A","Projector, Hall"]`}},
	"exdate-list":          {properties: []string{`["exdate",{},"date-time","2026-02-02T09:00:00Z","2026-02-03T09:00:00Z"]`}},
	"rdate-date-list": {
		start:      `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{`["rdate",{},"date","2026-02-02","2026-02-03"]`},
	},
	"rdate-period-list": {properties: []string{`["rdate",{},"period",["2026-02-02T09:00:00Z","2026-02-02T10:00:00Z"],["2026-02-03T09:00:00Z","PT1H"]]`}},
	"attach-uri":        {properties: []string{`["attach",{},"uri","https://example.test/image.png"]`}},
	"trigger-absolute":  {components: []string{`["valarm",[["action",{},"text","DISPLAY"],["trigger",{},"date-time","2026-02-02T09:00:00Z"],["description",{},"text","Reminder"]],[]]`}},
	"trigger-negative":  {components: []string{`["valarm",[["action",{},"text","DISPLAY"],["trigger",{},"duration","-PT15M"],["description",{},"text","Reminder"]],[]]`}},
	"recurrence-id-date": {
		start:      `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{`["recurrence-id",{},"date","2026-02-02"]`},
	},
	"sequence-priority": {properties: []string{`["sequence",{},"integer",3.0]`, `["priority",{},"integer",5e0]`}},
	"repeated-comments": {properties: []string{`["comment",{},"text","First"]`, `["comment",{},"text","Second, floor"]`}},
	"vtodo-standard": {
		component: "vtodo",
		start:     `["due",{},"date","2026-02-03"]`,
		properties: []string{
			`["percent-complete",{},"integer",4.2e1]`,
			`["completed",{},"date-time","2026-02-02T12:00:00Z"]`,
			`["created",{},"date-time","2026-01-01T00:00:00Z"]`,
			`["last-modified",{},"date-time","2026-02-02T13:00:00Z"]`,
			`["status",{},"text","COMPLETED"]`,
		},
	},
}

func strictJCalPropertyReferenceArray(encoded string) []any {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()
	var array []any
	if err := decoder.Decode(&array); err != nil {
		panic(err)
	}
	return array
}

func strictJCalPropertyReferenceDocument(uid, name string) []byte {
	fixture := strictJCalPropertyReferenceFixtures[name]
	componentName := fixture.component
	if componentName == "" {
		componentName = "vevent"
	}
	start := fixture.start
	if start == "" {
		start = `["dtstart",{},"date-time","2026-02-02T09:00:00Z"]`
	}
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		strictJCalPropertyReferenceArray(start),
	}
	for _, encoded := range fixture.properties {
		properties = append(properties, strictJCalPropertyReferenceArray(encoded))
	}
	components := []any{}
	for _, encoded := range fixture.components {
		components = append(components, strictJCalPropertyReferenceArray(encoded))
	}
	root := []any{
		"vcalendar",
		[]any{
			[]any{"version", map[string]any{}, "text", "2.0"},
			[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
		},
		[]any{[]any{componentName, properties, components}},
	}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalPropertyReferenceNormalizeComponent(raw any) {
	component := raw.([]any)
	properties := component[1].([]any)
	for left, right := 0, len(properties)-1; left < right; left, right = left+1, right-1 {
		properties[left], properties[right] = properties[right], properties[left]
	}
	for _, rawProperty := range properties {
		property := rawProperty.([]any)
		switch property[0] {
		case "categories", "resources", "exdate", "rdate", "freebusy":
			values := property[3:]
			for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
				values[left], values[right] = values[right], values[left]
			}
		}
	}
	components := component[2].([]any)
	for left, right := 0, len(components)-1; left < right; left, right = left+1, right-1 {
		components[left], components[right] = components[right], components[left]
	}
	for _, child := range components {
		strictJCalPropertyReferenceNormalizeComponent(child)
	}
}

func strictJCalPropertyReferenceNormalize(body []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	strictJCalPropertyReferenceNormalizeComponent(raw)
	normalized, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		panic(err)
	}
	return normalized
}

func strictJCalPropertyReferenceDefaultType(name string) string {
	switch name {
	case "UID", "CALSCALE", "REQUEST-STATUS", "CATEGORIES", "RESOURCES", "ACTION", "DESCRIPTION", "COMMENT", "STATUS", "CONTACT", "LOCATION", "CLASS", "TRANSP", "RELATED-TO", "SUMMARY", "TZID", "TZNAME":
		return "TEXT"
	case "DTSTAMP", "DTSTART", "DTEND", "EXDATE", "RDATE", "COMPLETED", "CREATED", "LAST-MODIFIED", "RECURRENCE-ID":
		return "DATE-TIME"
	case "ORGANIZER", "ATTENDEE":
		return "CAL-ADDRESS"
	case "GEO":
		return "FLOAT"
	case "ATTACH", "URL", "TZURL":
		return "URI"
	case "FREEBUSY":
		return "PERIOD"
	case "RRULE":
		return "RECUR"
	case "TZOFFSETFROM", "TZOFFSETTO":
		return "UTC-OFFSET"
	case "TRIGGER":
		return "DURATION"
	case "SEQUENCE", "PRIORITY", "PERCENT-COMPLETE", "REPEAT":
		return "INTEGER"
	}
	return ""
}

func strictJCalPropertyReferenceReorderRecur(line string) string {
	left, value, found := strings.Cut(line, ":")
	if !found {
		return line
	}
	parts := strings.Split(value, ";")
	if len(parts) < 2 {
		return line
	}
	for index := 1; index < len(parts); index++ {
		name, list, found := strings.Cut(parts[index], "=")
		if !found || !strings.Contains(list, ",") {
			continue
		}
		values := strings.Split(list, ",")
		for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
			values[left], values[right] = values[right], values[left]
		}
		parts[index] = name + "=" + strings.Join(values, ",")
	}
	tail := parts[1:]
	for left, right := 0, len(tail)-1; left < right; left, right = left+1, right-1 {
		tail[left], tail[right] = tail[right], tail[left]
	}
	return left + ":" + strings.Join(append(parts[:1], tail...), ";")
}

func strictJCalPropertyReferenceNormalizeLine(line, fixture string) string {
	switch fixture {
	case "recur-secondly", "recur-minutely", "recur-hourly", "recur-weekly-interval", "recur-monthly-byday", "recur-yearly-byday", "recur-yearly-week", "recur-yearly-days":
		if strings.HasPrefix(line, "RRULE:") {
			line = strictJCalPropertyReferenceReorderRecur(line)
		}
	case "vjournal-date":
		if strings.HasPrefix(line, "CATEGORIES:") {
			line = "CATEGORIES:Work,Notes"
		}
	case "vjournal-recurrence":
		if strings.HasPrefix(line, "RDATE;") {
			line = "RDATE;VALUE=DATE:20260205,20260204"
		}
	case "vfreebusy-publish":
		if strings.HasPrefix(line, "FREEBUSY;") {
			line = "FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T093000Z/PT15M,20260202T090000Z/20260202T093000Z"
		}
	case "vtimezone-extended":
		if strings.HasPrefix(line, "RDATE:") {
			line = "RDATE:20270314T020000,20260308T020000"
		}
	case "attendee-parameters":
		line = strings.Replace(line, `DELEGATED-FROM="mailto:boss@example.test","mailto:manager@example.test"`, `DELEGATED-FROM="mailto:manager@example.test","mailto:boss@example.test"`, 1)
		line = strings.Replace(line, `DELEGATED-TO="mailto:assistant@example.test","mailto:team@example.test"`, `DELEGATED-TO="mailto:team@example.test","mailto:assistant@example.test"`, 1)
		line = strings.Replace(line, `MEMBER="mailto:team@example.test","mailto:project@example.test"`, `MEMBER="mailto:project@example.test","mailto:team@example.test"`, 1)
	case "geo":
		line = strings.Replace(line, "37.386013", "037.3860130", 1)
	case "categories":
		if strings.HasPrefix(line, "CATEGORIES:") {
			line = `CATEGORIES:Work\, Lab,Meetings`
		}
	case "resources":
		if strings.HasPrefix(line, "RESOURCES:") {
			line = `RESOURCES:Projector\, Hall,Room A`
		}
	case "exdate-list":
		if strings.HasPrefix(line, "EXDATE:") {
			line = "EXDATE:20260203T090000Z,20260202T090000Z"
		}
	case "rdate-date-list":
		if strings.HasPrefix(line, "RDATE;") {
			line = "RDATE;VALUE=DATE:20260203,20260202"
		}
	case "rdate-period-list":
		if strings.HasPrefix(line, "RDATE;") {
			line = "RDATE;VALUE=PERIOD:20260203T090000Z/PT1H,20260202T090000Z/20260202T100000Z"
		}
	case "sequence-priority":
		line = strings.Replace(line, "SEQUENCE:3", "SEQUENCE:+03", 1)
		line = strings.Replace(line, "PRIORITY:5", "PRIORITY:05", 1)
	case "vtodo-standard":
		line = strings.Replace(line, "PERCENT-COMPLETE:42", "PERCENT-COMPLETE:+042", 1)
	}
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "BEGIN:") || strings.HasPrefix(upper, "END:") {
		return line
	}
	parts := strictICalSplitUnquoted(line, ':')
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	name := strings.ToUpper(nameAndParameters[0])
	defaultType := strictJCalPropertyReferenceDefaultType(name)
	parameters := []string{}
	hadValue := false
	for _, parameter := range nameAndParameters[1:] {
		parameterName, value, _ := strings.Cut(parameter, "=")
		if strings.EqualFold(parameterName, "VALUE") {
			hadValue = true
			if defaultType != "" && strings.EqualFold(value, defaultType) {
				continue
			}
		}
		parameters = append(parameters, strings.ToLower(parameterName)+"="+value)
	}
	for left, right := 0, len(parameters)-1; left < right; left, right = left+1, right-1 {
		parameters[left], parameters[right] = parameters[right], parameters[left]
	}
	if !hadValue && defaultType != "" {
		parameters = append(parameters, "value="+strings.ToLower(defaultType))
	}
	line = strings.ToLower(nameAndParameters[0])
	if len(parameters) != 0 {
		line += ";" + strings.Join(parameters, ";")
	}
	return line + ":" + strings.Join(parts[1:], ":")
}

func strictJCalPropertyReferenceReversePlain(lines []string) []string {
	var walk func(int) ([]string, int)
	walk = func(begin int) ([]string, int) {
		endName := "END:" + strings.TrimPrefix(strings.ToUpper(lines[begin]), "BEGIN:")
		properties := [][]string{}
		components := [][]string{}
		for index := begin + 1; index < len(lines); {
			upper := strings.ToUpper(lines[index])
			if strings.HasPrefix(upper, "BEGIN:") {
				child, next := walk(index)
				components = append(components, child)
				index = next
				continue
			}
			if upper == endName {
				for left, right := 0, len(properties)-1; left < right; left, right = left+1, right-1 {
					properties[left], properties[right] = properties[right], properties[left]
				}
				result := []string{lines[begin]}
				for _, property := range properties {
					result = append(result, property...)
				}
				for _, component := range components {
					result = append(result, component...)
				}
				return append(result, lines[index]), index + 1
			}
			properties = append(properties, []string{lines[index]})
			index++
		}
		panic("unterminated plain reference component")
	}
	result, next := walk(0)
	if next != len(lines) {
		panic("trailing plain reference lines")
	}
	return result
}

func strictJCalPropertyReferenceNormalizePlain(body []byte, fixture string) []byte {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	transformed := make([]string, 0, len(lines))
	for _, raw := range lines {
		transformed = append(transformed, strictJCalPropertyReferenceNormalizeLine(string(raw), fixture))
	}
	transformed = strictJCalPropertyReferenceReversePlain(transformed)
	var folded []string
	for _, line := range transformed {
		folded = append(folded, strictPayloadFoldLine(line, 55, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictJCalPropertyReferenceCheckPlainOrder(t *testing.T, body []byte) {
	t.Helper()
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		t.Fatal(err)
	}
	seenComponent := []bool{}
	for _, raw := range lines {
		line := strings.ToUpper(string(raw))
		switch {
		case strings.HasPrefix(line, "BEGIN:"):
			if len(seenComponent) != 0 {
				seenComponent[len(seenComponent)-1] = true
			}
			seenComponent = append(seenComponent, false)
		case strings.HasPrefix(line, "END:"):
			seenComponent = seenComponent[:len(seenComponent)-1]
		case len(seenComponent) != 0 && seenComponent[len(seenComponent)-1]:
			t.Errorf("property follows a subcomponent: %s", raw)
		}
	}
}

func strictJCalPropertyReferenceDecode(t *testing.T, body []byte) strictJCalStructuredComponent {
	t.Helper()
	component, err := strictJCalStructuredDecode(body)
	if err != nil {
		t.Fatal(err)
	}
	return component
}

func strictJCalPropertyReferenceMain(component strictJCalStructuredComponent) strictJCalStructuredComponent {
	if len(component.Components) != 1 {
		panic("reference root does not have one main component")
	}
	return component.Components[0]
}

func TestStrictJCalPropertyReference(t *testing.T) {
	fixtures := strictJCalPropertyFixtures()
	if len(fixtures) != 15 || len(strictJCalPropertyReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 15", len(fixtures), len(strictJCalPropertyReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19c" {
				t.Errorf("label = %q, want 19e.19c", fixture.label)
			}
			uid := "strict-jcal-property-" + fixture.name + "@example.test"
			source := strictJCalValueSource(uid, fixture)
			plain, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			referenceBody := strictJCalPropertyReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalPropertyReferenceMain(reference)
			referenceFixture := strictJCalPropertyReferenceFixtures[fixture.name]
			wantComponent := referenceFixture.component
			if wantComponent == "" {
				wantComponent = "vevent"
			}
			wantProperties := 4 + len(referenceFixture.properties)
			if main.Name != wantComponent || len(main.Properties) != wantProperties || len(main.Components) != len(referenceFixture.components) {
				t.Errorf("reference main structure = %s/%d/%d, want %s/%d/%d", main.Name, len(main.Properties), len(main.Components), wantComponent, wantProperties, len(referenceFixture.components))
			}
			normalizedBody := strictJCalPropertyReferenceNormalize(referenceBody)
			if bytes.Equal(referenceBody, normalizedBody) {
				t.Error("jCal normalization was a no-op")
			}
			normalized := strictJCalPropertyReferenceDecode(t, normalizedBody)
			equal, err = strictJCalValueEqual(reference, normalized)
			if err != nil || !equal {
				t.Errorf("normalized jCal changed semantics: equal=%t err=%v", equal, err)
			}
			normalizedPlainBody := strictJCalPropertyReferenceNormalizePlain(source, fixture.name)
			strictJCalPropertyReferenceCheckPlainOrder(t, normalizedPlainBody)
			if bytes.Equal(source, normalizedPlainBody) {
				t.Error("plain normalization was a no-op")
			}
			normalizedPlain, err := strictJCalValuePlainComponent(normalizedPlainBody)
			if err != nil {
				t.Fatalf("normalized plain source is invalid: %v", err)
			}
			equal, err = strictJCalValueEqual(reference, normalizedPlain)
			if err != nil || !equal {
				t.Errorf("normalized plain source changed semantics: equal=%t err=%v", equal, err)
			}
			switch fixture.name {
			case "geo":
				property := strictJCalStructuredProperties(main, "geo")[0]
				coordinates := property.Values[0].([]any)
				if coordinates[0].(json.Number).String() != "37.386013" || coordinates[1].(json.Number).String() != "-122.082932" {
					t.Errorf("GEO coordinate order = %v", coordinates)
				}
			case "request-status-two":
				property := strictJCalStructuredProperties(main, "request-status")[0]
				fields := property.Values[0].([]any)
				if fields[0] != "2.0" || fields[1] != "Success" {
					t.Errorf("REQUEST-STATUS field order = %v", fields)
				}
			case "categories":
				property := strictJCalStructuredProperties(main, "categories")[0]
				if len(property.Values) != 2 || property.Values[0] != "Meetings" || property.Values[1] != "Work, Lab" {
					t.Errorf("CATEGORIES values = %v", property.Values)
				}
			case "rdate-period-list":
				property := strictJCalStructuredProperties(main, "rdate")[0]
				first := property.Values[0].([]any)
				if len(property.Values) != 2 || first[0] != "2026-02-02T09:00:00Z" || first[1] != "2026-02-02T10:00:00Z" {
					t.Errorf("RDATE PERIOD values = %v", property.Values)
				}
			case "trigger-absolute", "trigger-negative":
				if len(main.Components) != 1 || main.Components[0].Name != "valarm" || len(strictJCalStructuredProperties(main, "trigger")) != 0 {
					t.Errorf("TRIGGER is not nested exclusively in VALARM: %+v", main)
				}
			case "repeated-comments":
				if len(strictJCalStructuredProperties(main, "comment")) != 2 {
					t.Error("repeated COMMENT instances were lost")
				}
			case "vtodo-standard":
				status := strictJCalStructuredProperties(main, "status")
				if main.Name != "vtodo" || len(status) != 1 || status[0].Values[0] != "COMPLETED" {
					t.Errorf("VTODO STATUS = %+v", status)
				}
			}
		})
	}
}

func TestStrictJCalPropertyReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "GEO coordinate order", fixture: "geo", old: "[37.386013,-122.082932]", new: "[-122.082932,37.386013]"},
		{name: "GEO longitude", fixture: "geo", old: "-122.082932", new: "-122.082933"},
		{name: "singleton DTSTART values", fixture: "geo", old: `["dtstart",{},"date-time","2026-02-02T09:00:00Z"]`, new: `["dtstart",{},"date-time","2026-02-02T09:00:00Z","2026-02-03T09:00:00Z"]`},
		{name: "REQUEST-STATUS field order", fixture: "request-status-two", old: `["2.0","Success"]`, new: `["Success","2.0"]`},
		{name: "REQUEST-STATUS arity", fixture: "request-status-two", old: `["2.0","Success"]`, new: `["2.0"]`},
		{name: "CATEGORIES nested list", fixture: "categories", old: `"text","Meetings","Work, Lab"`, new: `"text",["Meetings","Work, Lab"]`},
		{name: "CATEGORIES value", fixture: "categories", old: "Meetings", new: "Changed"},
		{name: "EXDATE value", fixture: "exdate-list", old: "2026-02-03T09:00:00Z", new: "2026-02-04T09:00:00Z"},
		{name: "PERIOD endpoint order", fixture: "rdate-period-list", old: `["2026-02-02T09:00:00Z","2026-02-02T10:00:00Z"]`, new: `["2026-02-02T10:00:00Z","2026-02-02T09:00:00Z"]`},
		{name: "ATTACH URI", fixture: "attach-uri", old: "https://example.test/image.png", new: "https://example.test/changed.png"},
		{name: "absolute TRIGGER", fixture: "trigger-absolute", old: "2026-02-02T09:00:00Z", new: "2026-02-02T10:00:00Z"},
		{name: "negative TRIGGER sign", fixture: "trigger-negative", old: "-PT15M", new: "PT15M"},
		{name: "zero TRIGGER", fixture: "trigger-negative", old: "-PT15M", new: "PT0S"},
		{name: "RECURRENCE-ID type", fixture: "recurrence-id-date", old: `["recurrence-id",{},"date","2026-02-02"]`, new: `["recurrence-id",{},"date-time","2026-02-02T00:00:00"]`},
		{name: "SEQUENCE value", fixture: "sequence-priority", old: `["sequence",{},"integer",3.0]`, new: `["sequence",{},"integer",4.0]`},
		{name: "COMMENT value", fixture: "repeated-comments", old: "Second, floor", new: "Changed"},
		{name: "VTODO STATUS", fixture: "vtodo-standard", old: `["status",{},"text","COMPLETED"]`, new: `["status",{},"text","NEEDS-ACTION"]`},
		{name: "VTODO COMPLETED", fixture: "vtodo-standard", old: "2026-02-02T12:00:00Z", new: "2026-02-02T12:00:01Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-property-mutation@example.test"
			reference := strictJCalPropertyReferenceDecode(t, strictJCalPropertyReferenceDocument(uid, test.fixture))
			body := string(strictJCalPropertyReferenceDocument(uid, test.fixture))
			mutated := strings.Replace(body, test.old, test.new, 1)
			if mutated == body {
				t.Fatal("mutation vector was a no-op")
			}
			actual, err := strictJCalStructuredDecode([]byte(mutated))
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(reference, actual)
				if semanticErr == nil && equal {
					t.Fatal("semantic mutation was accepted")
				}
			}
		})
	}
}

func TestStrictJCalPropertyPlainMutations(t *testing.T) {
	uid := "strict-jcal-property-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "CATEGORIES escaped comma", fixture: "categories", old: `Work\, Lab`, new: "Work, Lab"},
		{name: "RDATE default type removed", fixture: "rdate-date-list", old: "RDATE;VALUE=DATE:", new: "RDATE:"},
		{name: "PERIOD zero duration", fixture: "rdate-period-list", old: "PT1H", new: "PT0H"},
		{name: "VALARM boundaries removed", fixture: "trigger-negative", old: "BEGIN:VALARM\r\n", new: ""},
		{name: "SEQUENCE type", fixture: "sequence-priority", old: "SEQUENCE:3", new: "SEQUENCE;VALUE=FLOAT:3"},
		{name: "COMMENT escaped comma", fixture: "repeated-comments", old: `Second\, floor`, new: "Second, floor"},
		{name: "VTODO STATUS removed", fixture: "vtodo-standard", old: "STATUS:COMPLETED\r\n", new: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalValueFixture
			for _, candidate := range strictJCalPropertyFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			source := strictJCalValueSource(uid, fixture)
			expected, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatal(err)
			}
			mutated := strings.Replace(string(source), test.old, test.new, 1)
			if mutated == string(source) {
				t.Fatal("plain mutation vector was a no-op")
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

type strictJCalPropertyFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalPropertyFake struct {
	mu                sync.Mutex
	calendars         map[string]bool
	calendarBody      []byte
	objects           map[string]strictJCalPropertyFakeObject
	fault             string
	faultFixture      string
	normalize         bool
	textAdvertised    bool
	jcalAdvertised    bool
	componentsPresent bool
	components        map[string]bool
	puts              int
	gets              int
}

func newStrictJCalPropertyFake() *strictJCalPropertyFake {
	return &strictJCalPropertyFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalPropertyFakeObject{}, components: map[string]bool{},
		textAdvertised: true, jcalAdvertised: true,
	}
}

func strictJCalPropertyReferenceUID(body []byte) string {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	for _, raw := range lines {
		line := string(raw)
		if strings.HasPrefix(strings.ToUpper(line), "UID:") {
			return line[len("UID:"):]
		}
	}
	return ""
}

func (f *strictJCalPropertyFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="text/calendar" version="2.0"/>`)
	}
	if f.jcalAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="2.0"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictJCalPropertyFake) writeSupportedCalendarComponents(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := 404
	if f.componentsPresent {
		status = 200
	}
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if f.componentsPresent {
		for _, name := range []string{"VEVENT", "VTODO"} {
			if f.components[name] {
				_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, name)
			}
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, status)
}

func strictJCalPropertyReferenceMainArray(root []any) []any {
	return root[2].([]any)[0].([]any)
}

func strictJCalPropertyReferenceProperty(component []any, name string) []any {
	for _, raw := range component[1].([]any) {
		property := raw.([]any)
		if property[0] == name {
			return property
		}
	}
	for _, raw := range component[2].([]any) {
		if property := strictJCalPropertyReferenceProperty(raw.([]any), name); property != nil {
			return property
		}
	}
	return nil
}

func strictJCalPropertyReferenceMutate(body []byte, fault string) []byte {
	if fault == "malformed" {
		return []byte(`["vcalendar",`)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return []byte(`["vcalendar",`)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	switch fault {
	case "wrong-type":
		strictJCalPropertyReferenceProperty(main, "geo")[2] = "text"
	case "structured-mutation":
		fields := strictJCalPropertyReferenceProperty(main, "request-status")[3].([]any)
		fields[0], fields[1] = fields[1], fields[0]
	case "list-mutation":
		strictJCalPropertyReferenceProperty(main, "categories")[3] = "Changed"
	case "period-mutation":
		period := strictJCalPropertyReferenceProperty(main, "rdate")[3].([]any)
		period[0], period[1] = period[1], period[0]
	case "nested-loss":
		main[2] = []any{}
	case "property-loss":
		properties := main[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			if rawProperty.([]any)[0] != "sequence" {
				filtered = append(filtered, rawProperty)
			}
		}
		main[1] = filtered
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "attach")[1].(map[string]any)["value"] = "URI"
	case "status-mutation":
		strictJCalPropertyReferenceProperty(main, "status")[3] = "NEEDS-ACTION"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalPropertyFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendarBody, _ = io.ReadAll(r.Body)
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
		if f.fault == "reject-source" && name == f.faultFixture {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = strictJCalPropertyFakeObject{body: append([]byte(nil), body...), uid: strictJCalPropertyReferenceUID(body), fixture: name}
		w.WriteHeader(201)
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			if f.fault == "get-status" && object.fixture == f.faultFixture {
				w.WriteHeader(400)
				return
			}
			payload := strictJCalPropertyReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalPropertyReferenceMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalPropertyReferenceNormalize(payload)
			}
			contentType := strictJCalStructuredMediaType
			if f.fault == "get-media" && object.fixture == f.faultFixture {
				contentType = "text/calendar"
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		if f.fault == "source-status" && object.fixture == f.faultFixture {
			w.WriteHeader(400)
			return
		}
		body := object.body
		if f.normalize {
			body = strictJCalPropertyReferenceNormalizePlain(body, object.fixture)
		}
		if object.fixture == f.faultFixture {
			switch f.fault {
			case "source-mutation":
				body = []byte(strings.Replace(string(body), "First", "Changed", 1))
			case "source-type":
				body = []byte(strings.Replace(string(body), "RDATE;VALUE=DATE:", "RDATE;VALUE=DATE-TIME:", 1))
			}
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		if f.calendars[path] && strings.Contains(string(body), "supported-calendar-component-set") {
			f.writeSupportedCalendarComponents(w, path)
			return
		}
		if f.calendars[path] && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
		if f.calendars[path] {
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

func runStrictJCalPropertyFakeCase(t *testing.T, setup func(*strictJCalPropertyFake)) (*strictJCalPropertyFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalPropertyFake()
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
	registerStrictJCalProperties(runner)
	runner.RunSelected(context.Background(), []string{"19e.19c-jcal-standard-properties"})
	return fake, results.Snapshot()
}

func TestStrictJCalPropertyEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalPropertyFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 15, wantGets: 30},
		{name: "components advertised", setup: func(fake *strictJCalPropertyFake) {
			fake.componentsPresent = true
			fake.components["VEVENT"] = true
			fake.components["VTODO"] = true
		}, want: harness.StatusPass, wantPuts: 15, wantGets: 30},
		{name: "normalized", setup: func(fake *strictJCalPropertyFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 15, wantGets: 30},
		{name: "VTODO not advertised", setup: func(fake *strictJCalPropertyFake) {
			fake.componentsPresent = true
			fake.components["VEVENT"] = true
		}, want: harness.StatusPass, wantPuts: 14, wantGets: 28},
		{name: "text calendar not advertised", setup: func(fake *strictJCalPropertyFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0"},
		{name: "jCal not advertised", setup: func(fake *strictJCalPropertyFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0"},
		{name: "source rejected", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "categories"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 4, wantGets: 6},
		{name: "GET status", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "get-status"
			fake.faultFixture = "resources"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 5, wantGets: 9},
		{name: "GET media", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "get-media"
			fake.faultFixture = "exdate-list"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 6, wantGets: 11},
		{name: "malformed JSON", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "malformed"
			fake.faultFixture = "rdate-date-list"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 7, wantGets: 13},
		{name: "wrong GEO type", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "wrong-type"
			fake.faultFixture = "geo"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 1, wantGets: 1},
		{name: "REQUEST-STATUS order mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "structured-mutation"
			fake.faultFixture = "request-status-two"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 2, wantGets: 3},
		{name: "list mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "list-mutation"
			fake.faultFixture = "categories"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 4, wantGets: 7},
		{name: "PERIOD order mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "period-mutation"
			fake.faultFixture = "rdate-period-list"
		}, want: harness.StatusFail, wantDetail: "PERIOD start", wantPuts: 8, wantGets: 15},
		{name: "VALUE leak", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "attach-uri"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 9, wantGets: 17},
		{name: "VALARM loss", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "nested-loss"
			fake.faultFixture = "trigger-absolute"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 10, wantGets: 19},
		{name: "property loss", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "property-loss"
			fake.faultFixture = "sequence-priority"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 13, wantGets: 25},
		{name: "source mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "repeated-comments"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 14, wantGets: 28},
		{name: "source type mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "source-type"
			fake.faultFixture = "rdate-date-list"
		}, want: harness.StatusFail, wantDetail: "invalid returned iCalendar", wantPuts: 7, wantGets: 14},
		{name: "VTODO STATUS mutation", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "status-mutation"
			fake.faultFixture = "vtodo-standard"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 15, wantGets: 29},
		{name: "source GET status", setup: func(fake *strictJCalPropertyFake) {
			fake.fault = "source-status"
			fake.faultFixture = "vtodo-standard"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 15, wantGets: 30},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalPropertyFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal property result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
			}
			if profile.name == "compliant" && (!strings.Contains(string(fake.calendarBody), `name="VEVENT"`) || !strings.Contains(string(fake.calendarBody), `name="VTODO"`)) {
				t.Errorf("MKCALENDAR components = %s", fake.calendarBody)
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
