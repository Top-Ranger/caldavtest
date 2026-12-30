package groups

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
)

var strictJCalWeekdayReferenceDays = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
var strictJCalWeekdayReferencePrefixes = []string{"+1", "+53", "-1", "-53"}

func strictJCalWeekdayReferenceForms(ordinal bool) []any {
	var forms []any
	for _, day := range strictJCalWeekdayReferenceDays {
		if !ordinal {
			forms = append(forms, day)
			continue
		}
		for _, prefix := range strictJCalWeekdayReferencePrefixes {
			forms = append(forms, prefix+day)
		}
	}
	return forms
}

func strictJCalWeekdayReferenceRule(name string) map[string]any {
	if strings.HasPrefix(name, "weekly-wkst-") {
		return map[string]any{
			"freq": "WEEKLY", "interval": json.Number("2"),
			"wkst":  strings.ToUpper(strings.TrimPrefix(name, "weekly-wkst-")),
			"byday": strictJCalWeekdayReferenceForms(false), "count": json.Number("2"),
		}
	}
	if strings.HasPrefix(name, "yearly-week-wkst-") {
		return map[string]any{
			"freq": "YEARLY", "byweekno": json.Number("1"),
			"wkst":  strings.ToUpper(strings.TrimPrefix(name, "yearly-week-wkst-")),
			"byday": strictJCalWeekdayReferenceForms(false), "count": json.Number("1"),
		}
	}
	return map[string]any{"freq": "YEARLY", "byday": strictJCalWeekdayReferenceForms(true), "count": json.Number("1")}
}

func strictJCalWeekdayReferenceDocument(uid, name string) []byte {
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		[]any{"dtstart", map[string]any{}, "date-time", "2026-01-04T09:00:00Z"},
		[]any{"rrule", map[string]any{}, "recur", strictJCalWeekdayReferenceRule(name)},
	}
	root := []any{
		"vcalendar",
		[]any{
			[]any{"version", map[string]any{}, "text", "2.0"},
			[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
		},
		[]any{[]any{"vevent", properties, []any{}}},
	}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalWeekdayReferenceNormalize(body []byte) []byte {
	normalized := strictJCalPropertyReferenceNormalize(body)
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	rrule := strictJCalPropertyReferenceProperty(main, "rrule")
	values := rrule[3].(map[string]any)["byday"].([]any)
	for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
		values[left], values[right] = values[right], values[left]
	}
	result, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic(err)
	}
	return result
}

func strictJCalWeekdayReferenceNormalizePlain(body []byte) []byte {
	normalized := strictJCalPropertyReferenceNormalizePlain(body, "weekday")
	lines, err := strictPayloadLogicalLines(normalized)
	if err != nil {
		panic(err)
	}
	transformed := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := string(raw)
		parts := strictICalSplitUnquoted(line, ':')
		name := strings.ToUpper(strictICalSplitUnquoted(parts[0], ';')[0])
		if name == "RRULE" {
			line = strictJCalPropertyReferenceReorderRecur(line)
		}
		transformed = append(transformed, line)
	}
	var folded []string
	for _, line := range transformed {
		folded = append(folded, strictPayloadFoldLine(line, 55, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictJCalWeekdayFixture(t *testing.T, name string) strictJCalValueFixture {
	t.Helper()
	for _, fixture := range strictJCalWeekdayFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictJCalValueFixture{}
}

func TestStrictJCalWeekdayReference(t *testing.T) {
	fixtures := strictJCalWeekdayFixtures()
	if len(fixtures) != 15 {
		t.Fatalf("fixture count = %d, want 15", len(fixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19j" {
				t.Errorf("label = %q, want 19e.19j", fixture.label)
			}
			uid := "strict-jcal-weekday-" + fixture.name + "@example.test"
			source := strictJCalValueSource(uid, fixture)
			if bytes.Contains(source, []byte("METHOD:")) {
				t.Error("stored fixture contains METHOD")
			}
			for _, line := range bytes.Split(source, []byte("\r\n")) {
				if len(line) > 75 {
					t.Errorf("physical line has %d octets, want at most 75", len(line))
				}
			}
			plain, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			referenceBody := strictJCalWeekdayReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalPropertyReferenceMain(reference)
			if main.Name != "vevent" || len(main.Properties) != 5 || len(main.Components) != 0 {
				t.Errorf("reference main structure = %s/%d/%d", main.Name, len(main.Properties), len(main.Components))
			}
			start := strictJCalStructuredProperties(main, "dtstart")[0]
			if start.Values[0] != "2026-01-04T09:00:00Z" {
				t.Errorf("DTSTART = %v", start.Values[0])
			}
			rrule := strictJCalStructuredProperties(main, "rrule")[0]
			rule := rrule.Values[0].(map[string]any)
			byday := rule["byday"].([]any)
			wantByDay := 7
			if fixture.name == "yearly-byday-ordinal-boundaries" {
				wantByDay = 28
			}
			if len(byday) != wantByDay {
				t.Errorf("BYDAY count = %d, want %d", len(byday), wantByDay)
			}
			normalized := strictJCalPropertyReferenceDecode(t, strictJCalWeekdayReferenceNormalize(referenceBody))
			equal, err = strictJCalValueEqual(reference, normalized)
			if err != nil || !equal {
				t.Errorf("normalized jCal changed semantics: equal=%t err=%v", equal, err)
			}
			normalizedPlain, err := strictJCalValuePlainComponent(strictJCalWeekdayReferenceNormalizePlain(source))
			if err != nil {
				t.Fatalf("normalized plain source is invalid: %v", err)
			}
			equal, err = strictJCalValueEqual(reference, normalizedPlain)
			if err != nil || !equal {
				t.Errorf("normalized plain source changed semantics: equal=%t err=%v", equal, err)
			}
		})
	}
}

func strictJCalWeekdayStrings(value any) []string {
	if text, ok := value.(string); ok {
		return []string{text}
	}
	values, _ := value.([]any)
	var result []string
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func TestStrictJCalWeekdayCoverage(t *testing.T) {
	actual := map[string]bool{}
	for _, fixture := range strictJCalWeekdayFixtures() {
		root, err := strictJCalValuePlainComponent(strictJCalValueSource("coverage@example.test", fixture))
		if err != nil {
			t.Fatalf("%s: %v", fixture.name, err)
		}
		main := strictJCalPropertyReferenceMain(root)
		rule := strictJCalStructuredProperties(main, "rrule")[0].Values[0].(map[string]any)
		profile := "ordinal"
		if strings.HasPrefix(fixture.name, "weekly-wkst-") {
			profile = "weekly"
		} else if strings.HasPrefix(fixture.name, "yearly-week-wkst-") {
			profile = "yearly-week"
		}
		wkst := ""
		if value, exists := rule["wkst"]; exists {
			wkst = value.(string)
		}
		for _, form := range strictJCalWeekdayStrings(rule["byday"]) {
			actual[profile+"/"+wkst+"/"+form] = true
		}
	}
	required := map[string]bool{}
	for _, day := range strictJCalWeekdayReferenceDays {
		for _, form := range strictJCalWeekdayReferenceForms(false) {
			required["weekly/"+day+"/"+form.(string)] = true
			required["yearly-week/"+day+"/"+form.(string)] = true
		}
		for _, prefix := range strictJCalWeekdayReferencePrefixes {
			required["ordinal//"+prefix+day] = true
		}
	}
	if len(actual) != 126 || len(required) != 126 {
		t.Errorf("coverage counts = %d/%d, want 126/126", len(actual), len(required))
	}
	for key := range required {
		if !actual[key] {
			t.Errorf("missing coverage %s", key)
		}
	}
}

func TestStrictJCalWeekdayStartAlignment(t *testing.T) {
	start := time.Date(2026, 1, 4, 9, 0, 0, 0, time.UTC)
	januaryFirst := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for index, day := range strictJCalWeekdayReferenceDays {
		offset := (int(januaryFirst.Weekday()) - index + 7) % 7
		weekOne := januaryFirst.AddDate(0, 0, -offset)
		if 7-offset < 4 {
			weekOne = weekOne.AddDate(0, 0, 7)
		}
		if start.Before(weekOne) || !start.Before(weekOne.AddDate(0, 0, 7)) {
			t.Errorf("DTSTART %s is outside week one for WKST=%s: %s", start, day, weekOne)
		}
	}
}

func TestStrictJCalWeekdayReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "weekly WKST", fixture: "weekly-wkst-mo", old: `"wkst":"MO"`, new: `"wkst":"TU"`},
		{name: "weekly BYDAY", fixture: "weekly-wkst-mo", old: `"TU"`, new: `"WE"`},
		{name: "weekly INTERVAL", fixture: "weekly-wkst-mo", old: `"interval":2`, new: `"interval":3`},
		{name: "weekly COUNT", fixture: "weekly-wkst-mo", old: `"count":2`, new: `"count":3`},
		{name: "yearly BYWEEKNO", fixture: "yearly-week-wkst-fr", old: `"byweekno":1`, new: `"byweekno":2`},
		{name: "yearly WKST", fixture: "yearly-week-wkst-fr", old: `"wkst":"FR"`, new: `"wkst":"SA"`},
		{name: "positive ordinal boundary", fixture: "yearly-byday-ordinal-boundaries", old: `"+53SU"`, new: `"+52SU"`},
		{name: "negative ordinal boundary", fixture: "yearly-byday-ordinal-boundaries", old: `"-53SA"`, new: `"-52SA"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-weekday-mutation@example.test"
			body := string(strictJCalWeekdayReferenceDocument(uid, test.fixture))
			mutated := strings.Replace(body, test.old, test.new, 1)
			if mutated == body {
				t.Fatal("mutation vector was a no-op")
			}
			reference := strictJCalPropertyReferenceDecode(t, []byte(body))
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

func TestStrictJCalWeekdayPlainMutations(t *testing.T) {
	uid := "strict-jcal-weekday-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "WKST", fixture: "weekly-wkst-mo", old: "WKST=MO", new: "WKST=TU"},
		{name: "BYDAY", fixture: "weekly-wkst-mo", old: "TU,", new: ""},
		{name: "INTERVAL", fixture: "weekly-wkst-mo", old: "INTERVAL=2", new: "INTERVAL=3"},
		{name: "COUNT", fixture: "weekly-wkst-su", old: "COUNT=2", new: "COUNT=3"},
		{name: "BYWEEKNO", fixture: "yearly-week-wkst-fr", old: "BYWEEKNO=1", new: "BYWEEKNO=2"},
		{name: "positive ordinal", fixture: "yearly-byday-ordinal-boundaries", old: "+53SU", new: "+52SU"},
		{name: "negative ordinal", fixture: "yearly-byday-ordinal-boundaries", old: "-53SA", new: "-52SA"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := strictJCalWeekdayFixture(t, test.fixture)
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

func TestStrictJCalWeekdayRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictJCalWeekdays(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-jcal-weekdays" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != "19e.19j-jcal-recurrence-weekdays" || testCase.Group != "strict-jcal-weekdays" || testCase.Kind != harness.Positive {
		t.Errorf("registered case = %+v", testCase)
	}
}
