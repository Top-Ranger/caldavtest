package groups

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
)

var strictJCalOrdinalReferenceDays = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

func strictJCalOrdinalReferenceProfile(name string) (string, string) {
	if strings.HasPrefix(name, "yearly-byday-positive-") {
		return strings.ToUpper(strings.TrimPrefix(name, "yearly-byday-positive-")), "+"
	}
	return strings.ToUpper(strings.TrimPrefix(name, "yearly-byday-negative-")), "-"
}

func strictJCalOrdinalReferenceForms(day, sign string) []any {
	forms := make([]any, 0, 51)
	for ordinal := 2; ordinal <= 52; ordinal++ {
		forms = append(forms, fmt.Sprintf("%s%d%s", sign, ordinal, day))
	}
	return forms
}

func strictJCalOrdinalReferenceStart(day, sign string) time.Time {
	index := 0
	for candidate, value := range strictJCalOrdinalReferenceDays {
		if value == day {
			index = candidate
		}
	}
	if sign == "+" {
		januaryFirst := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
		first := januaryFirst.AddDate(0, 0, (index-int(januaryFirst.Weekday())+7)%7)
		return first.AddDate(0, 0, 7)
	}
	decemberLast := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	last := decemberLast.AddDate(0, 0, -((int(decemberLast.Weekday()) - index + 7) % 7))
	return last.AddDate(0, 0, -7)
}

func strictJCalOrdinalReferenceDocument(uid, name string) []byte {
	day, sign := strictJCalOrdinalReferenceProfile(name)
	start := strictJCalOrdinalReferenceStart(day, sign)
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		[]any{"dtstart", map[string]any{}, "date-time", start.Format("2006-01-02T15:04:05Z")},
		[]any{"rrule", map[string]any{}, "recur", map[string]any{
			"freq": "YEARLY", "byday": strictJCalOrdinalReferenceForms(day, sign), "count": json.Number("1"),
		}},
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

func strictJCalOrdinalFixture(t *testing.T, name string) strictJCalValueFixture {
	t.Helper()
	for _, fixture := range strictJCalOrdinalFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictJCalValueFixture{}
}

func TestStrictJCalOrdinalReference(t *testing.T) {
	fixtures := strictJCalOrdinalFixtures()
	if len(fixtures) != 14 {
		t.Fatalf("fixture count = %d, want 14", len(fixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19k" {
				t.Errorf("label = %q, want 19e.19k", fixture.label)
			}
			uid := "strict-jcal-ordinal-" + fixture.name + "@example.test"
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
			referenceBody := strictJCalOrdinalReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalPropertyReferenceMain(reference)
			if main.Name != "vevent" || len(main.Properties) != 5 || len(main.Components) != 0 {
				t.Errorf("reference main structure = %s/%d/%d", main.Name, len(main.Properties), len(main.Components))
			}
			rrule := strictJCalStructuredProperties(main, "rrule")[0]
			rule := rrule.Values[0].(map[string]any)
			if values := rule["byday"].([]any); len(values) != 51 {
				t.Errorf("BYDAY count = %d, want 51", len(values))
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

func TestStrictJCalOrdinalStartAlignment(t *testing.T) {
	for _, fixture := range strictJCalOrdinalFixtures() {
		day, sign := strictJCalOrdinalReferenceProfile(fixture.name)
		want := strictJCalOrdinalReferenceStart(day, sign).Format("20060102T090000Z")
		if fixture.start != "DTSTART:"+want {
			t.Errorf("%s DTSTART = %q, want %q", fixture.name, fixture.start, want)
		}
	}
}

func TestStrictJCalOrdinalCompleteCoverage(t *testing.T) {
	fixtures := append([]strictJCalValueFixture{}, strictJCalWeekdayFixtures()...)
	fixtures = append(fixtures, strictJCalOrdinalFixtures()...)
	actual := map[string]bool{}
	for _, fixture := range fixtures {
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
	for _, day := range strictJCalOrdinalReferenceDays {
		for _, form := range strictJCalWeekdayReferenceForms(false) {
			required["weekly/"+day+"/"+form.(string)] = true
			required["yearly-week/"+day+"/"+form.(string)] = true
		}
		for ordinal := 1; ordinal <= 53; ordinal++ {
			for _, sign := range []string{"+", "-"} {
				required[fmt.Sprintf("ordinal//%s%d%s", sign, ordinal, day)] = true
			}
		}
	}
	if len(actual) != 840 || len(required) != 840 {
		t.Errorf("coverage counts = %d/%d, want 840/840", len(actual), len(required))
	}
	for key := range required {
		if !actual[key] {
			t.Errorf("missing coverage %s", key)
		}
	}
}

func TestStrictJCalOrdinalReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "positive intermediate", fixture: "yearly-byday-positive-tu", old: `"+27TU"`, new: `"+28TU"`},
		{name: "positive lower", fixture: "yearly-byday-positive-mo", old: `"+2MO"`, new: `"+3MO"`},
		{name: "positive upper", fixture: "yearly-byday-positive-fr", old: `"+52FR"`, new: `"+51FR"`},
		{name: "negative intermediate", fixture: "yearly-byday-negative-fr", old: `"-42FR"`, new: `"-41FR"`},
		{name: "negative lower", fixture: "yearly-byday-negative-su", old: `"-2SU"`, new: `"-3SU"`},
		{name: "negative upper", fixture: "yearly-byday-negative-sa", old: `"-52SA"`, new: `"-51SA"`},
		{name: "COUNT", fixture: "yearly-byday-positive-su", old: `"count":1`, new: `"count":2`},
		{name: "FREQUENCY", fixture: "yearly-byday-positive-su", old: `"freq":"YEARLY"`, new: `"freq":"MONTHLY"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-ordinal-mutation@example.test"
			body := string(strictJCalOrdinalReferenceDocument(uid, test.fixture))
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

func TestStrictJCalOrdinalPlainMutations(t *testing.T) {
	uid := "strict-jcal-ordinal-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "positive intermediate", fixture: "yearly-byday-positive-tu", old: "+27TU", new: "+28TU"},
		{name: "positive lower", fixture: "yearly-byday-positive-mo", old: "+2MO", new: "+3MO"},
		{name: "negative intermediate", fixture: "yearly-byday-negative-fr", old: "-42FR", new: "-41FR"},
		{name: "negative upper", fixture: "yearly-byday-negative-sa", old: "-52SA", new: "-51SA"},
		{name: "COUNT", fixture: "yearly-byday-positive-su", old: "COUNT=1", new: "COUNT=2"},
		{name: "FREQUENCY", fixture: "yearly-byday-positive-su", old: "FREQ=YEARLY", new: "FREQ=MONTHLY"},
		{name: "ordinal removed", fixture: "yearly-byday-positive-we", old: "+27WE,", new: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := strictJCalOrdinalFixture(t, test.fixture)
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

func TestStrictJCalOrdinalRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictJCalOrdinals(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-jcal-ordinals" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != "19e.19k-jcal-recurrence-ordinals" || testCase.Group != "strict-jcal-ordinals" || testCase.Kind != harness.Positive {
		t.Errorf("registered case = %+v", testCase)
	}
}
