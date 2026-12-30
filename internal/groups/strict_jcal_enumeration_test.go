package groups

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

type strictJCalEnumerationReferenceFixture struct {
	component  string
	properties []string
}

func strictJCalEnumerationReferenceAttendee(partstat, address string) string {
	return `["attendee",{"partstat":"` + partstat + `"},"cal-address","mailto:` + address + `"]`
}

var strictJCalEnumerationReferenceFixtures = map[string]strictJCalEnumerationReferenceFixture{
	"vtodo-status-needs-action": {component: "VTODO", properties: []string{
		`["status",{},"text","NEEDS-ACTION"]`,
		`["percent-complete",{},"integer",0]`,
		`["priority",{},"integer",9]`,
		strictJCalEnumerationReferenceAttendee("NEEDS-ACTION", "todo-needs-action@example.test"),
	}},
	"vtodo-status-in-process": {component: "VTODO", properties: []string{
		`["status",{},"text","IN-PROCESS"]`,
		`["percent-complete",{},"integer",50]`,
		strictJCalEnumerationReferenceAttendee("IN-PROCESS", "todo-in-process@example.test"),
	}},
	"vtodo-status-completed": {component: "VTODO", properties: []string{
		`["status",{},"text","COMPLETED"]`,
		`["completed",{},"date-time","2026-02-02T12:00:00Z"]`,
		`["percent-complete",{},"integer",100]`,
		strictJCalEnumerationReferenceAttendee("COMPLETED", "todo-completed@example.test"),
	}},
	"vtodo-status-cancelled": {component: "VTODO", properties: []string{`["status",{},"text","CANCELLED"]`}},
	"vtodo-attendee-common": {component: "VTODO", properties: []string{
		strictJCalEnumerationReferenceAttendee("NEEDS-ACTION", "todo-common-needs@example.test"),
		strictJCalEnumerationReferenceAttendee("ACCEPTED", "todo-common-accepted@example.test"),
		strictJCalEnumerationReferenceAttendee("DECLINED", "todo-common-declined@example.test"),
		strictJCalEnumerationReferenceAttendee("TENTATIVE", "todo-common-tentative@example.test"),
		strictJCalEnumerationReferenceAttendee("DELEGATED", "todo-common-delegated@example.test"),
		strictJCalEnumerationReferenceAttendee("X-CALDAVTEST-PARTSTAT", "todo-x-name@example.test"),
		strictJCalEnumerationReferenceAttendee("CALDAVTEST-PARTSTAT", "todo-iana-token@example.test"),
	}},
	"vjournal-status-draft": {component: "VJOURNAL", properties: []string{
		`["status",{},"text","DRAFT"]`,
		strictJCalEnumerationReferenceAttendee("NEEDS-ACTION", "journal-needs-action@example.test"),
		strictJCalEnumerationReferenceAttendee("ACCEPTED", "journal-accepted@example.test"),
		strictJCalEnumerationReferenceAttendee("DECLINED", "journal-declined@example.test"),
		strictJCalEnumerationReferenceAttendee("X-CALDAVTEST-PARTSTAT", "journal-x-name@example.test"),
		strictJCalEnumerationReferenceAttendee("CALDAVTEST-PARTSTAT", "journal-iana-token@example.test"),
	}},
	"vjournal-status-cancelled": {component: "VJOURNAL", properties: []string{`["status",{},"text","CANCELLED"]`}},
	"vfreebusy-free": {component: "VFREEBUSY", properties: []string{
		`["dtend",{},"date-time","2026-02-02T10:00:00Z"]`,
		`["freebusy",{"fbtype":"FREE"},"period",["2026-02-02T09:00:00Z","2026-02-02T09:30:00Z"]]`,
		`["freebusy",{"fbtype":"X-CALDAVTEST-FBTYPE"},"period",["2026-02-02T09:30:00Z","PT15M"]]`,
		`["freebusy",{"fbtype":"CALDAVTEST-FBTYPE"},"period",["2026-02-02T09:45:00Z","2026-02-02T10:00:00Z"]]`,
	}},
}

func strictJCalEnumerationReferenceDocument(uid, name string) []byte {
	fixture := strictJCalEnumerationReferenceFixtures[name]
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		[]any{"dtstart", map[string]any{}, "date-time", "2026-02-02T09:00:00Z"},
	}
	for _, encoded := range fixture.properties {
		properties = append(properties, strictJCalPropertyReferenceArray(encoded))
	}
	root := []any{
		"vcalendar",
		[]any{
			[]any{"version", map[string]any{}, "text", "2.0"},
			[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
		},
		[]any{[]any{strings.ToLower(fixture.component), properties, []any{}}},
	}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalEnumerationFixture(t *testing.T, name string) strictJCalValueFixture {
	t.Helper()
	for _, fixture := range strictJCalEnumerationFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictJCalValueFixture{}
}

func TestStrictJCalEnumerationReference(t *testing.T) {
	fixtures := strictJCalEnumerationFixtures()
	if len(fixtures) != 8 || len(strictJCalEnumerationReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 8", len(fixtures), len(strictJCalEnumerationReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19i" {
				t.Errorf("label = %q, want 19e.19i", fixture.label)
			}
			uid := "strict-jcal-enumeration-" + fixture.name + "@example.test"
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
			referenceBody := strictJCalEnumerationReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalPropertyReferenceMain(reference)
			referenceFixture := strictJCalEnumerationReferenceFixtures[fixture.name]
			if main.Name != strings.ToLower(fixture.component) || len(main.Properties) != 4+len(referenceFixture.properties) || len(main.Components) != 0 {
				t.Errorf("reference main structure = %s/%d/%d", main.Name, len(main.Properties), len(main.Components))
			}
			normalized := strictJCalPropertyReferenceDecode(t, strictJCalPropertyReferenceNormalize(referenceBody))
			equal, err = strictJCalValueEqual(reference, normalized)
			if err != nil || !equal {
				t.Errorf("normalized jCal changed semantics: equal=%t err=%v", equal, err)
			}
			normalizedPlain, err := strictJCalValuePlainComponent(strictJCalPropertyReferenceNormalizePlain(source, fixture.name))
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

func strictJCalEnumerationParameterStrings(value any) []string {
	switch typed := value.(type) {
	case string:
		return []string{typed}
	case []any:
		var values []string
		for _, element := range typed {
			if text, ok := element.(string); ok {
				values = append(values, text)
			}
		}
		return values
	default:
		return nil
	}
}

func TestStrictJCalEnumerationCoverage(t *testing.T) {
	fixtures := append([]strictJCalValueFixture{}, strictJCalPropertyFixtures()...)
	fixtures = append(fixtures, strictJCalComponentFixtures()...)
	fixtures = append(fixtures, strictJCalEnumerationFixtures()...)
	actual := map[string]map[string]bool{}
	add := func(component, property, value string) {
		key := component + " " + property
		if actual[key] == nil {
			actual[key] = map[string]bool{}
		}
		actual[key][value] = true
	}
	for _, fixture := range fixtures {
		root, err := strictJCalValuePlainComponent(strictJCalValueSource("coverage@example.test", fixture))
		if err != nil {
			t.Fatalf("%s: %v", fixture.name, err)
		}
		for _, component := range root.Components {
			for _, property := range component.Properties {
				switch property.Name {
				case "status":
					for _, value := range property.Values {
						add(component.Name, "STATUS", fmt.Sprint(value))
					}
				case "attendee":
					for _, value := range strictJCalEnumerationParameterStrings(property.Parameters["partstat"]) {
						add(component.Name, "PARTSTAT", value)
					}
				case "freebusy":
					for _, value := range strictJCalEnumerationParameterStrings(property.Parameters["fbtype"]) {
						add(component.Name, "FBTYPE", value)
					}
				case "percent-complete", "priority":
					for _, value := range property.Values {
						add(component.Name, strings.ToUpper(property.Name), fmt.Sprint(value))
					}
				}
			}
		}
	}
	required := map[string][]string{
		"vtodo STATUS":           {"NEEDS-ACTION", "IN-PROCESS", "COMPLETED", "CANCELLED"},
		"vtodo PARTSTAT":         {"NEEDS-ACTION", "ACCEPTED", "DECLINED", "TENTATIVE", "DELEGATED", "COMPLETED", "IN-PROCESS", "X-CALDAVTEST-PARTSTAT", "CALDAVTEST-PARTSTAT"},
		"vtodo PERCENT-COMPLETE": {"0", "100"},
		"vtodo PRIORITY":         {"9"},
		"vjournal STATUS":        {"DRAFT", "FINAL", "CANCELLED"},
		"vjournal PARTSTAT":      {"NEEDS-ACTION", "ACCEPTED", "DECLINED", "X-CALDAVTEST-PARTSTAT", "CALDAVTEST-PARTSTAT"},
		"vfreebusy FBTYPE":       {"FREE", "BUSY", "BUSY-UNAVAILABLE", "BUSY-TENTATIVE", "X-CALDAVTEST-FBTYPE", "CALDAVTEST-FBTYPE"},
	}
	for key, values := range required {
		for _, value := range values {
			if !actual[key][value] {
				t.Errorf("missing %s value %s; actual %v", key, value, actual[key])
			}
		}
	}
}

func TestStrictJCalEnumerationReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "VTODO needs action", fixture: "vtodo-status-needs-action", old: `"text","NEEDS-ACTION"`, new: `"text","IN-PROCESS"`},
		{name: "VTODO in process PARTSTAT", fixture: "vtodo-status-in-process", old: `"partstat":"IN-PROCESS"`, new: `"partstat":"NEEDS-ACTION"`},
		{name: "VTODO percent complete", fixture: "vtodo-status-completed", old: `"percent-complete",{},"integer",100`, new: `"percent-complete",{},"integer",99`},
		{name: "VTODO cancelled", fixture: "vtodo-status-cancelled", old: `"text","CANCELLED"`, new: `"text","IN-PROCESS"`},
		{name: "VTODO common PARTSTAT", fixture: "vtodo-attendee-common", old: `"partstat":"ACCEPTED"`, new: `"partstat":"DECLINED"`},
		{name: "VJOURNAL draft", fixture: "vjournal-status-draft", old: `"text","DRAFT"`, new: `"text","FINAL"`},
		{name: "VJOURNAL cancelled", fixture: "vjournal-status-cancelled", old: `"text","CANCELLED"`, new: `"text","DRAFT"`},
		{name: "VFREEBUSY FREE", fixture: "vfreebusy-free", old: `"fbtype":"FREE"`, new: `"fbtype":"BUSY"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-enumeration-mutation@example.test"
			body := string(strictJCalEnumerationReferenceDocument(uid, test.fixture))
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

func TestStrictJCalEnumerationPlainMutations(t *testing.T) {
	uid := "strict-jcal-enumeration-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "VTODO completed PARTSTAT", fixture: "vtodo-status-completed", old: "PARTSTAT=COMPLETED", new: "PARTSTAT=IN-PROCESS"},
		{name: "VTODO priority", fixture: "vtodo-status-needs-action", old: "PRIORITY:9", new: "PRIORITY:0"},
		{name: "VTODO completed timestamp", fixture: "vtodo-status-completed", old: "COMPLETED:20260202T120000Z", new: "COMPLETED:20260202T120001Z"},
		{name: "VJOURNAL PARTSTAT", fixture: "vjournal-status-draft", old: "PARTSTAT=ACCEPTED", new: "PARTSTAT=DECLINED"},
		{name: "VFREEBUSY FREE", fixture: "vfreebusy-free", old: "FBTYPE=FREE", new: "FBTYPE=BUSY"},
		{name: "VFREEBUSY extension", fixture: "vfreebusy-free", old: "FBTYPE=X-CALDAVTEST-FBTYPE", new: "FBTYPE=CALDAVTEST-FBTYPE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := strictJCalEnumerationFixture(t, test.fixture)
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

func TestStrictJCalEnumerationRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictJCalEnumeration(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-jcal-enumeration" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != "19e.19i-jcal-component-enumerations" || testCase.Group != "strict-jcal-enumeration" || testCase.Kind != harness.Positive {
		t.Errorf("registered case = %+v", testCase)
	}
}
