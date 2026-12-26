package groups

import (
	"bytes"
	"context"
	"encoding/base64"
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

type strictJCalValueReferenceFixture struct {
	start      string
	timezone   bool
	properties []string
}

var strictJCalValueReferenceFixtures = map[string]strictJCalValueReferenceFixture{
	"binary":              {properties: []string{`["attach",{"fmttype":"application/octet-stream"},"binary","SGVsbG8sIHdvcmxkIQ=="]`}},
	"boolean":             {properties: []string{`["x-caldavtest-boolean",{},"boolean",true]`}},
	"cal-address-default": {properties: []string{`["attendee",{},"cal-address","mailto:attendee@example.test"]`}},
	"date":                {start: `["dtstart",{},"date","2026-02-02"]`},
	"date-time-local":     {start: `["dtstart",{"tzid":"Caldavtest-JCal-Zone"},"date-time","2026-02-02T09:00:00"]`, timezone: true},
	"date-time-floating":  {start: `["dtstart",{},"date-time","2026-02-02T09:00:00"]`},
	"duration":            {properties: []string{`["duration",{},"duration","P1DT2H3M4S"]`}},
	"float":               {properties: []string{`["x-caldavtest-float",{},"float",1.2500e0]`}},
	"integer":             {properties: []string{`["x-caldavtest-integer",{},"integer",1e1]`}},
	"period-date-time":    {properties: []string{`["x-caldavtest-period",{},"period",["2026-02-02T09:00:00Z","2026-02-02T10:00:00Z"]]`}},
	"period-duration":     {properties: []string{`["x-caldavtest-period",{},"period",["2026-02-02T09:00:00Z","PT1H"]]`}},
	"recur-until-date": {
		start:      `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{`["rrule",{},"recur",{"freq":"MONTHLY","interval":2.0,"bymonthday":[-1,15,1],"until":"2026-10-01"}]`},
	},
	"recur-singleton": {properties: []string{`["rrule",{},"recur",{"freq":"WEEKLY","count":5.0,"byday":["MO"],"bysetpos":[1]}]`}},
	"text-escapes":    {properties: []string{`["summary",{},"text","Hello, world;\nSecond line\\path"]`}},
	"time-utc":        {properties: []string{`["x-caldavtest-time",{},"time","12:30:00Z"]`}},
	"time-local":      {timezone: true, properties: []string{`["x-caldavtest-time",{"tzid":"Caldavtest-JCal-Zone"},"time","12:30:00"]`}},
	"uri-default":     {properties: []string{`["url",{},"uri","https://example.test/a,b;c:d"]`}},
	"utc-offset":      {properties: []string{`["x-caldavtest-offset",{},"utc-offset","+12:45"]`}},
}

func strictJCalValueReferenceProperty(encoded string) []any {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()
	var property []any
	if err := decoder.Decode(&property); err != nil {
		panic(err)
	}
	return property
}

func strictJCalValueReferenceTimezone() []any {
	standard := []any{"standard", []any{
		[]any{"dtstart", map[string]any{}, "date-time", "1970-11-01T02:00:00"},
		[]any{"tzoffsetfrom", map[string]any{}, "utc-offset", "-04:00"},
		[]any{"tzoffsetto", map[string]any{}, "utc-offset", "-05:00"},
		[]any{"tzname", map[string]any{}, "text", "EST"},
		[]any{"rrule", map[string]any{}, "recur", map[string]any{"freq": "YEARLY", "bymonth": []any{json.Number("11")}, "byday": []any{"1SU"}}},
	}, []any{}}
	daylight := []any{"daylight", []any{
		[]any{"dtstart", map[string]any{}, "date-time", "1970-03-08T02:00:00"},
		[]any{"tzoffsetfrom", map[string]any{}, "utc-offset", "-05:00"},
		[]any{"tzoffsetto", map[string]any{}, "utc-offset", "-04:00"},
		[]any{"tzname", map[string]any{}, "text", "EDT"},
		[]any{"rrule", map[string]any{}, "recur", map[string]any{"freq": "YEARLY", "bymonth": []any{json.Number("3")}, "byday": []any{"2SU"}}},
	}, []any{}}
	return []any{"vtimezone", []any{
		[]any{"tzid", map[string]any{}, "text", "Caldavtest-JCal-Zone"},
		[]any{"last-modified", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
	}, []any{standard, daylight}}
}

func strictJCalValueReferenceDocument(uid, name string) []byte {
	fixture := strictJCalValueReferenceFixtures[name]
	start := fixture.start
	if start == "" {
		start = `["dtstart",{},"date-time","2026-02-02T09:00:00Z"]`
	}
	rootProperties := []any{
		[]any{"version", map[string]any{}, "text", "2.0"},
		[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
	}
	eventProperties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		strictJCalValueReferenceProperty(start),
	}
	for _, encoded := range fixture.properties {
		eventProperties = append(eventProperties, strictJCalValueReferenceProperty(encoded))
	}
	components := []any{}
	if fixture.timezone {
		components = append(components, strictJCalValueReferenceTimezone())
	}
	components = append(components, []any{"vevent", eventProperties, []any{}})
	root := []any{"vcalendar", rootProperties, components}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalValueReferenceNormalize(body []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	root := raw.([]any)
	strictJCalReferenceReverse(root[1].([]any))
	components := root[2].([]any)
	strictJCalReferenceReverse(components)
	for _, component := range components {
		strictJCalReferenceReorderComponent(component)
	}
	normalized, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic(err)
	}
	return normalized
}

func strictJCalValueReferenceNormalizePlain(body []byte, name string) []byte {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	transformed := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := string(raw)
		upper := strings.ToUpper(line)
		if !strings.HasPrefix(upper, "BEGIN:") && !strings.HasPrefix(upper, "END:") {
			line = strings.ReplaceAll(line, ";VALUE=DATE-TIME", "")
			line = strings.ReplaceAll(line, ";VALUE=CAL-ADDRESS", "")
			line = strings.ReplaceAll(line, ";VALUE=URI", "")
			if strings.HasPrefix(upper, "UID:") {
				line = "UID;VALUE=TEXT" + strings.TrimPrefix(line, "UID")
			}
			if strings.HasPrefix(upper, "DTSTAMP:") {
				line = "DTSTAMP;VALUE=DATE-TIME" + strings.TrimPrefix(line, "DTSTAMP")
			}
			if name == "duration" && strings.HasPrefix(upper, "DURATION:") {
				line = "DURATION;VALUE=DURATION" + strings.TrimPrefix(line, "DURATION")
			}
			if (name == "date-time-local" || name == "date-time-floating") && strings.HasPrefix(upper, "DTSTART:") {
				line = "DTSTART;VALUE=DATE-TIME" + strings.TrimPrefix(line, "DTSTART")
			}
			if (name == "recur-until-date" || name == "recur-singleton") && strings.HasPrefix(upper, "RRULE:") {
				line = "RRULE;VALUE=RECUR" + strings.TrimPrefix(line, "RRULE")
			}
			switch name {
			case "float":
				line = strings.Replace(line, "1.2500", "+001.2500", 1)
			case "integer":
				line = strings.Replace(line, "+0010", "00010", 1)
			case "recur-until-date":
				line = strings.Replace(line, "INTERVAL=2", "INTERVAL=02", 1)
				line = strings.Replace(line, "BYMONTHDAY=1,15,-1", "BYMONTHDAY=01,15,-01", 1)
			case "recur-singleton":
				line = strings.Replace(line, "COUNT=5", "COUNT=05", 1)
				line = strings.Replace(line, "BYSETPOS=1", "BYSETPOS=01", 1)
			case "text-escapes":
				line = strings.Replace(line, `\nSecond`, `\NSecond`, 1)
			}
			parts := strictICalSplitUnquoted(line, ':')
			nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
			nameAndParameters[0] = strings.ToLower(nameAndParameters[0])
			for left, right := 1, len(nameAndParameters)-1; left < right; left, right = left+1, right-1 {
				nameAndParameters[left], nameAndParameters[right] = nameAndParameters[right], nameAndParameters[left]
			}
			for index := 1; index < len(nameAndParameters); index++ {
				parameterName, value, found := strings.Cut(nameAndParameters[index], "=")
				if found {
					nameAndParameters[index] = strings.ToLower(parameterName) + "=" + value
				}
			}
			line = strings.Join(nameAndParameters, ";") + ":" + strings.Join(parts[1:], ":")
		}
		transformed = append(transformed, line)
	}
	for index, line := range transformed {
		if strings.EqualFold(line, "BEGIN:VEVENT") {
			end := index + 1
			for end < len(transformed) && !strings.EqualFold(transformed[end], "END:VEVENT") {
				end++
			}
			for left, right := index+1, end-1; left < right; left, right = left+1, right-1 {
				transformed[left], transformed[right] = transformed[right], transformed[left]
			}
			break
		}
	}
	var folded []string
	for _, line := range transformed {
		folded = append(folded, strictPayloadFoldLine(line, 55, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictJCalValueReferenceUID(body []byte) string {
	for _, property := range strictICalProperties(body, "UID") {
		if property.Component == "VEVENT" {
			return property.Value
		}
	}
	return ""
}

func strictJCalValueReferenceExpected(t *testing.T, uid string, fixture strictJCalValueFixture) strictJCalStructuredComponent {
	t.Helper()
	expected, err := strictJCalValuePlainComponent(strictJCalValueSource(uid, fixture))
	if err != nil {
		t.Fatalf("invalid %s source: %v", fixture.name, err)
	}
	return expected
}

func strictJCalValueReferenceDecode(t *testing.T, body []byte) strictJCalStructuredComponent {
	t.Helper()
	component, err := strictJCalStructuredDecode(body)
	if err != nil {
		t.Fatal(err)
	}
	return component
}

func TestStrictJCalValueSourceBoundaries(t *testing.T) {
	fixtures := append([]strictJCalValueFixture{}, strictJCalValueFixtures()...)
	fixtures = append(fixtures, strictJCalPropertyFixtures()...)
	fixtures = append(fixtures, strictJCalParameterFixtures()...)
	fixtures = append(fixtures, strictJCalComponentFixtures()...)
	fixtures = append(fixtures, strictJCalRecurrenceFixtures()...)
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "strict-jcal-boundary-0123456789abcdef0123456789abcdef@example.test"
			source := strictJCalValueSource(uid, fixture)
			if !bytes.HasSuffix(source, []byte("\r\n")) {
				t.Error("source lacks final CRLF")
			}
			for _, line := range bytes.Split(source, []byte("\r\n")) {
				if len(line) > 75 {
					t.Errorf("physical line has %d octets, want at most 75", len(line))
				}
				if bytes.Contains(line, []byte("\n")) {
					t.Error("source contains a bare LF")
				}
			}
			lines, err := strictPayloadLogicalLines(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range lines {
				if strings.Contains(string(raw), "TZID=") && !fixture.timezone {
					t.Errorf("TZID reference lacks a timezone fixture: %s", raw)
				}
			}
			zones := bytes.Count(source, []byte("BEGIN:VTIMEZONE"))
			if fixture.timezone && zones != 1 || !fixture.timezone && zones != 0 {
				t.Errorf("VTIMEZONE count = %d, timezone = %t", zones, fixture.timezone)
			}
		})
	}
}

func TestStrictJCalValueReference(t *testing.T) {
	fixtures := strictJCalValueFixtures()
	if len(fixtures) != 18 || len(strictJCalValueReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 18", len(fixtures), len(strictJCalValueReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "strict-jcal-value-" + fixture.name + "@example.test"
			expected := strictJCalValueReferenceExpected(t, uid, fixture)
			referenceBody := strictJCalValueReferenceDocument(uid, fixture.name)
			reference := strictJCalValueReferenceDecode(t, referenceBody)
			wantComponents := 1
			if fixture.timezone {
				wantComponents++
			}
			if len(reference.Properties) != 2 || len(reference.Components) != wantComponents {
				t.Fatalf("reference root structure = %+v", reference)
			}
			var event strictJCalStructuredComponent
			for _, component := range reference.Components {
				if component.Name == "vevent" {
					event = component
				}
			}
			wantProperties := 4 + len(strictJCalValueReferenceFixtures[fixture.name].properties)
			if event.Name != "vevent" || len(event.Properties) != wantProperties || len(event.Components) != 0 {
				t.Errorf("reference VEVENT structure = %+v, want %d properties", event, wantProperties)
			}
			if fixture.timezone {
				zone := reference.Components[0]
				if zone.Name != "vtimezone" || len(zone.Properties) != 2 || len(zone.Components) != 2 || zone.Components[0].Name != "standard" || zone.Components[1].Name != "daylight" {
					t.Errorf("reference VTIMEZONE structure = %+v", zone)
				}
			}
			equal, err := strictJCalValueEqual(expected, reference)
			if err != nil || !equal {
				t.Errorf("independent reference differs from production semantics: equal=%t err=%v", equal, err)
			}
			normalized := strictJCalValueReferenceDecode(t, strictJCalValueReferenceNormalize(referenceBody))
			equal, err = strictJCalValueEqual(expected, normalized)
			if err != nil || !equal {
				t.Errorf("normalized reference changed semantics: equal=%t err=%v", equal, err)
			}
			source := strictJCalValueSource(uid, fixture)
			normalizedPlain := strictJCalValueReferenceNormalizePlain(source, fixture.name)
			if bytes.Equal(source, normalizedPlain) {
				t.Error("plain normalization was a no-op")
			}
			actualPlain, err := strictJCalValuePlainComponent(normalizedPlain)
			if err != nil {
				t.Fatalf("normalized plain source is invalid: %v", err)
			}
			equal, err = strictJCalValueEqual(expected, actualPlain)
			if err != nil || !equal {
				t.Errorf("normalized plain source changed semantics: equal=%t err=%v", equal, err)
			}
			switch fixture.name {
			case "binary":
				property := strictJCalStructuredProperties(event, "attach")[0]
				if _, exists := property.Parameters["encoding"]; exists {
					t.Error("jCal BINARY leaked ENCODING")
				}
				decoded, err := base64.StdEncoding.DecodeString(property.Values[0].(string))
				if err != nil || string(decoded) != "Hello, world!" {
					t.Errorf("BINARY decoded value = %q, err=%v", decoded, err)
				}
			case "boolean":
				property := strictJCalStructuredProperties(event, "x-caldavtest-boolean")[0]
				if value, ok := property.Values[0].(bool); !ok || !value {
					t.Errorf("BOOLEAN value = %v, want JSON true", property.Values[0])
				}
			case "integer":
				property := strictJCalStructuredProperties(event, "x-caldavtest-integer")[0]
				if number, ok := property.Values[0].(json.Number); !ok || number.String() != "1e1" {
					t.Errorf("integer reference lexical form = %v, want 1e1", property.Values[0])
				}
			case "period-date-time":
				property := strictJCalStructuredProperties(event, "x-caldavtest-period")[0]
				period := property.Values[0].([]any)
				if period[0] != "2026-02-02T09:00:00Z" || period[1] != "2026-02-02T10:00:00Z" {
					t.Errorf("PERIOD order = %v", period)
				}
			case "recur-singleton":
				property := strictJCalStructuredProperties(event, "rrule")[0]
				rule := property.Values[0].(map[string]any)
				if _, ok := rule["byday"].([]any); !ok {
					t.Errorf("RECUR byday singleton = %T, want array", rule["byday"])
				}
				if _, ok := rule["bysetpos"].([]any); !ok {
					t.Errorf("RECUR bysetpos singleton = %T, want array", rule["bysetpos"])
				}
			case "text-escapes":
				property := strictJCalStructuredProperties(event, "summary")[0]
				if property.Values[0] != "Hello, world;\nSecond line\\path" {
					t.Errorf("TEXT decoded value = %q", property.Values[0])
				}
			}
		})
	}
}

func TestStrictJCalValueReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		fixture string
		old     string
		new     string
	}{
		{fixture: "binary", old: "SGVsbG8sIHdvcmxkIQ==", new: "%%%"},
		{fixture: "boolean", old: `"boolean",true`, new: `"boolean","true"`},
		{fixture: "date", old: "2026-02-02", new: "2026-02"},
		{fixture: "date-time-local", old: "2026-02-02T09:00:00", new: "2026-02-02T09:00"},
		{fixture: "date-time-local", old: "Caldavtest-JCal-Zone", new: "Other-Zone"},
		{fixture: "duration", old: "P1DT2H3M4S", new: "P1DT"},
		{fixture: "duration", old: "P1DT2H3M4S", new: "-P1DT2H3M4S"},
		{fixture: "duration", old: "P1DT2H3M4S", new: "P0D"},
		{fixture: "float", old: "1.2500e0", new: `"1.2500e0"`},
		{fixture: "integer", old: "1e1", new: "1.5"},
		{fixture: "period-date-time", old: `["2026-02-02T09:00:00Z","2026-02-02T10:00:00Z"]`, new: `"2026-02-02T09:00:00Z/2026-02-02T10:00:00Z"`},
		{fixture: "period-date-time", old: "2026-02-02T10:00:00Z", new: "2026-02-02T09:00:00Z"},
		{fixture: "recur-singleton", old: `"byday":["MO"]`, new: `"BYDAY":["MO"]`},
		{fixture: "text-escapes", old: `"text","Hello, world;`, new: `"text",7,`},
		{fixture: "time-utc", old: "12:30:00Z", new: "12:30Z"},
		{fixture: "utc-offset", old: "+12:45", new: "+1245"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			uid := "strict-jcal-value-mutation@example.test"
			fixture := strictJCalValueFixture{name: test.fixture}
			for _, candidate := range strictJCalValueFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			expected := strictJCalValueReferenceExpected(t, uid, fixture)
			reference := string(strictJCalValueReferenceDocument(uid, test.fixture))
			mutated := strings.Replace(reference, test.old, test.new, 1)
			if mutated == reference {
				t.Fatal("mutation vector was a no-op")
			}
			actual, err := strictJCalStructuredDecode([]byte(mutated))
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(expected, actual)
				if semanticErr == nil && equal {
					t.Fatal("semantic mutation was accepted")
				}
			}
		})
	}
}

func TestStrictJCalValuePlainMutations(t *testing.T) {
	uid := "strict-jcal-value-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "binary encoding removed", fixture: "binary", old: ";ENCODING=BASE64", new: ""},
		{name: "integer exponent", fixture: "integer", old: "VALUE=INTEGER:+0010", new: "VALUE=INTEGER:1e1"},
		{name: "integer type changed", fixture: "integer", old: "VALUE=INTEGER", new: "VALUE=FLOAT"},
		{name: "date type changed", fixture: "date", old: "VALUE=DATE", new: "VALUE=DATE-TIME"},
		{name: "duration negative", fixture: "duration", old: "DURATION:P1DT2H3M4S", new: "DURATION:-P1DT2H3M4S"},
		{name: "duration zero", fixture: "duration", old: "DURATION:P1DT2H3M4S", new: "DURATION:P0D"},
		{name: "text value changed", fixture: "text-escapes", old: "Hello", new: "Changed"},
		{name: "text unescaped comma", fixture: "text-escapes", old: `Hello\,`, new: "Hello,"},
		{name: "text unescaped semicolon", fixture: "text-escapes", old: `world\;`, new: "world;"},
		{name: "unknown typed as text", fixture: "boolean", old: "VALUE=BOOLEAN:TRUE", new: "VALUE=TEXT:TRUE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalValueFixture
			for _, candidate := range strictJCalValueFixtures() {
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

type strictJCalValueFakeObject struct {
	body    []byte
	fixture string
}

type strictJCalValueFake struct {
	mu             sync.Mutex
	calendars      map[string]bool
	objects        map[string]strictJCalValueFakeObject
	fault          string
	faultFixture   string
	normalize      bool
	textAdvertised bool
	jcalAdvertised bool
	puts           int
	gets           int
}

func newStrictJCalValueFake() *strictJCalValueFake {
	return &strictJCalValueFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalValueFakeObject{},
		textAdvertised: true, jcalAdvertised: true,
	}
}

func (f *strictJCalValueFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalValueReferenceMutate(body []byte, fault string) []byte {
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
	event := strictJCalReferenceEvent(root)
	switch fault {
	case "wrong-type":
		property := strictJCalReferenceProperty(event, "x-caldavtest-boolean")
		property[3] = "true"
	case "temporal-mutation":
		property := strictJCalReferenceProperty(event, "dtstart")
		property[3] = "2026-02-02T10:00:00"
	case "numeric-mutation":
		property := strictJCalReferenceProperty(event, "x-caldavtest-integer")
		property[3] = json.Number("1e2")
	case "structured-mutation":
		property := strictJCalReferenceProperty(event, "x-caldavtest-period")
		property[3] = []any{"2026-02-02T10:00:00Z", "2026-02-02T09:00:00Z"}
	case "recur-mutation":
		property := strictJCalReferenceProperty(event, "rrule")
		property[3].(map[string]any)["byday"] = []any{"TU"}
	case "timezone-loss":
		components := root[2].([]any)
		filtered := components[:0]
		for _, rawComponent := range components {
			if rawComponent.([]any)[0] != "vtimezone" {
				filtered = append(filtered, rawComponent)
			}
		}
		root[2] = filtered
	case "value-leak":
		property := strictJCalReferenceProperty(event, "url")
		property[1].(map[string]any)["value"] = "URI"
	case "uppercase-type":
		property := strictJCalReferenceProperty(event, "dtstart")
		property[2] = "DATE"
	case "property-loss":
		properties := event[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			property := rawProperty.([]any)
			if property[0] != "duration" {
				filtered = append(filtered, rawProperty)
			}
		}
		event[1] = filtered
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalValueFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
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
		f.objects[path] = strictJCalValueFakeObject{body: append([]byte(nil), body...), fixture: name}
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
			payload := strictJCalValueReferenceDocument(strictJCalValueReferenceUID(object.body), object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalValueReferenceMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalValueReferenceNormalize(payload)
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
		body := object.body
		if f.normalize {
			body = strictJCalValueReferenceNormalizePlain(body, object.fixture)
		}
		if object.fixture == f.faultFixture {
			switch f.fault {
			case "source-mutation":
				body = []byte(strings.Replace(string(body), "Hello", "Changed", 1))
			case "source-type":
				body = []byte(strings.Replace(string(body), "VALUE=INTEGER", "VALUE=FLOAT", 1))
			case "source-encoding":
				body = []byte(strings.Replace(string(body), ";ENCODING=BASE64", "", 1))
			}
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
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

func runStrictJCalValueFakeCase(t *testing.T, setup func(*strictJCalValueFake)) (*strictJCalValueFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalValueFake()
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
	registerStrictJCalValues(runner)
	runner.RunSelected(context.Background(), []string{"19e.19b-jcal-value-conversion"})
	return fake, results.Snapshot()
}

func TestStrictJCalValueEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalValueFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 18, wantGets: 36},
		{name: "normalized", setup: func(fake *strictJCalValueFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 18, wantGets: 36},
		{name: "text calendar not advertised", setup: func(fake *strictJCalValueFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0"},
		{name: "jCal not advertised", setup: func(fake *strictJCalValueFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0"},
		{name: "source rejected", setup: func(fake *strictJCalValueFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "binary"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictJCalValueFake) {
			fake.fault = "get-status"
			fake.faultFixture = "binary"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "GET media", setup: func(fake *strictJCalValueFake) {
			fake.fault = "get-media"
			fake.faultFixture = "binary"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "malformed JSON", setup: func(fake *strictJCalValueFake) {
			fake.fault = "malformed"
			fake.faultFixture = "boolean"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 2, wantGets: 3},
		{name: "wrong boolean type", setup: func(fake *strictJCalValueFake) {
			fake.fault = "wrong-type"
			fake.faultFixture = "boolean"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 2, wantGets: 3},
		{name: "temporal mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "temporal-mutation"
			fake.faultFixture = "date-time-local"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 5, wantGets: 9},
		{name: "timezone loss", setup: func(fake *strictJCalValueFake) {
			fake.fault = "timezone-loss"
			fake.faultFixture = "date-time-local"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 5, wantGets: 9},
		{name: "numeric mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "numeric-mutation"
			fake.faultFixture = "integer"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 9, wantGets: 17},
		{name: "structured mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "structured-mutation"
			fake.faultFixture = "period-date-time"
		}, want: harness.StatusFail, wantDetail: "PERIOD start", wantPuts: 10, wantGets: 19},
		{name: "recur mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "recur-mutation"
			fake.faultFixture = "recur-singleton"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 13, wantGets: 25},
		{name: "VALUE leak", setup: func(fake *strictJCalValueFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "uri-default"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 17, wantGets: 33},
		{name: "uppercase type", setup: func(fake *strictJCalValueFake) {
			fake.fault = "uppercase-type"
			fake.faultFixture = "date"
		}, want: harness.StatusFail, wantDetail: "invalid value type", wantPuts: 4, wantGets: 7},
		{name: "property loss", setup: func(fake *strictJCalValueFake) {
			fake.fault = "property-loss"
			fake.faultFixture = "duration"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 7, wantGets: 13},
		{name: "source mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "text-escapes"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 14, wantGets: 28},
		{name: "source type mutation", setup: func(fake *strictJCalValueFake) {
			fake.fault = "source-type"
			fake.faultFixture = "integer"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 9, wantGets: 18},
		{name: "source encoding removed", setup: func(fake *strictJCalValueFake) {
			fake.fault = "source-encoding"
			fake.faultFixture = "binary"
		}, want: harness.StatusFail, wantDetail: "invalid returned iCalendar", wantPuts: 1, wantGets: 2},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalValueFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal value result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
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
