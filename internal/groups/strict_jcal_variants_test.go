package groups

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

type strictJCalVariantReferenceFixture struct {
	properties []string
	components []string
}

var strictJCalVariantReferenceFixtures = map[string]strictJCalVariantReferenceFixture{
	"attendee-group":    {properties: []string{`["attendee",{"cutype":"GROUP","partstat":"DECLINED","role":"OPT-PARTICIPANT","rsvp":"FALSE"},"cal-address","mailto:group@example.test"]`}},
	"attendee-resource": {properties: []string{`["attendee",{"cutype":"RESOURCE","partstat":"TENTATIVE","role":"NON-PARTICIPANT"},"cal-address","mailto:resource@example.test"]`}},
	"attendee-room":     {properties: []string{`["attendee",{"cutype":"ROOM","partstat":"NEEDS-ACTION","role":"CHAIR"},"cal-address","mailto:room@example.test"]`}},
	"attendee-unknown":  {properties: []string{`["attendee",{"cutype":"UNKNOWN","partstat":"DELEGATED","role":"REQ-PARTICIPANT"},"cal-address","mailto:unknown@example.test"]`}},
	"attendee-extension-tokens": {properties: []string{
		`["attendee",{"cutype":"X-CALDAVTEST-CUTYPE","partstat":"CALDAVTEST-PARTSTAT","role":"X-CALDAVTEST-ROLE"},"cal-address","mailto:x-name@example.test"]`,
		`["attendee",{"cutype":"CALDAVTEST-CUTYPE","partstat":"X-CALDAVTEST-PARTSTAT","role":"CALDAVTEST-ROLE"},"cal-address","mailto:iana-token@example.test"]`,
	}},
	"event-status-tentative": {properties: []string{`["status",{},"text","TENTATIVE"]`, `["class",{},"text","PUBLIC"]`, `["transp",{},"text","OPAQUE"]`}},
	"event-status-cancelled": {properties: []string{`["status",{},"text","CANCELLED"]`}},
	"related-child":          {properties: []string{`["related-to",{"reltype":"CHILD"},"text","strict-jcal-child@example.test"]`}},
	"action-x-name":          {components: []string{`["valarm",[["action",{},"text","X-CALDAVTEST-ACTION"],["trigger",{},"duration","-PT15M"],["description",{},"text","Extension action"]],[]]`}},
	"action-iana-token":      {components: []string{`["valarm",[["action",{},"text","CALDAVTEST-ACTION"],["trigger",{},"duration","-PT15M"],["description",{},"text","Registered action"]],[]]`}},
	"scalar-boundaries": {properties: []string{
		`["x-caldavtest-boolean",{},"boolean",false]`,
		`["x-caldavtest-integer",{},"integer",0]`,
		`["x-caldavtest-float",{},"float",-0.125]`,
		`["priority",{},"integer",0]`,
		`["sequence",{},"integer",0]`,
	}},
	"utc-offset-seconds": {properties: []string{`["x-caldavtest-offset",{},"utc-offset","-05:30:15"]`}},
	"procedure-alarm":    {components: []string{`["valarm",[["action",{},"text","PROCEDURE"],["trigger",{},"duration","-PT15M"],["attach",{"fmttype":"text/plain"},"uri","https://example.test/procedure.txt"],["description",{},"text","Procedure reminder"]],[]]`}},
}

func strictJCalVariantReferenceDocument(uid, name string) []byte {
	fixture := strictJCalVariantReferenceFixtures[name]
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		[]any{"dtstart", map[string]any{}, "date-time", "2026-02-02T09:00:00Z"},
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
		[]any{[]any{"vevent", properties, components}},
	}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalVariantFixture(t *testing.T, name string) strictJCalValueFixture {
	t.Helper()
	for _, fixture := range strictJCalVariantFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictJCalValueFixture{}
}

func TestStrictJCalVariantReference(t *testing.T) {
	fixtures := strictJCalVariantFixtures()
	if len(fixtures) != 13 || len(strictJCalVariantReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 13", len(fixtures), len(strictJCalVariantReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19h" {
				t.Errorf("label = %q, want 19e.19h", fixture.label)
			}
			uid := "strict-jcal-variant-" + fixture.name + "@example.test"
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
			referenceBody := strictJCalVariantReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalPropertyReferenceMain(reference)
			referenceFixture := strictJCalVariantReferenceFixtures[fixture.name]
			if main.Name != "vevent" || len(main.Properties) != 4+len(referenceFixture.properties) || len(main.Components) != len(referenceFixture.components) {
				t.Errorf("reference main structure = %s/%d/%d", main.Name, len(main.Properties), len(main.Components))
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
			case "attendee-group":
				attendee := strictJCalStructuredProperties(main, "attendee")[0]
				if attendee.Parameters["cutype"] != "GROUP" || attendee.Parameters["partstat"] != "DECLINED" || attendee.Parameters["role"] != "OPT-PARTICIPANT" || attendee.Parameters["rsvp"] != "FALSE" {
					t.Errorf("ATTENDEE parameters = %v", attendee.Parameters)
				}
			case "attendee-extension-tokens":
				attendees := strictJCalStructuredProperties(main, "attendee")
				if len(attendees) != 2 || attendees[0].Parameters["cutype"] != "X-CALDAVTEST-CUTYPE" || attendees[1].Parameters["partstat"] != "X-CALDAVTEST-PARTSTAT" {
					t.Errorf("extension ATTENDEE values = %+v", attendees)
				}
			case "scalar-boundaries":
				boolean := strictJCalStructuredProperties(main, "x-caldavtest-boolean")[0]
				integer := strictJCalStructuredProperties(main, "x-caldavtest-integer")[0]
				float := strictJCalStructuredProperties(main, "x-caldavtest-float")[0]
				if value, ok := boolean.Values[0].(bool); !ok || value {
					t.Errorf("BOOLEAN = %v, want JSON false", boolean.Values[0])
				}
				if number, ok := integer.Values[0].(json.Number); !ok || number.String() != "0" {
					t.Errorf("INTEGER = %v, want JSON zero", integer.Values[0])
				}
				if number, ok := float.Values[0].(json.Number); !ok || number.String() != "-0.125" {
					t.Errorf("FLOAT = %v, want -0.125", float.Values[0])
				}
			case "utc-offset-seconds":
				offset := strictJCalStructuredProperties(main, "x-caldavtest-offset")[0]
				if offset.Values[0] != "-05:30:15" {
					t.Errorf("UTC-OFFSET = %v", offset.Values[0])
				}
			case "procedure-alarm":
				if len(main.Components) != 1 || main.Components[0].Name != "valarm" {
					t.Fatalf("PROCEDURE components = %+v", main.Components)
				}
				alarm := main.Components[0]
				action := strictJCalStructuredProperties(alarm, "action")[0]
				attach := strictJCalStructuredProperties(alarm, "attach")[0]
				if action.Values[0] != "PROCEDURE" || attach.Type != "uri" || attach.Parameters["fmttype"] != "text/plain" {
					t.Errorf("PROCEDURE alarm = %+v", alarm)
				}
			}
		})
	}
}

func TestStrictJCalVariantReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "group CUTYPE", fixture: "attendee-group", old: `"cutype":"GROUP"`, new: `"cutype":"INDIVIDUAL"`},
		{name: "resource PARTSTAT", fixture: "attendee-resource", old: `"partstat":"TENTATIVE"`, new: `"partstat":"ACCEPTED"`},
		{name: "room ROLE", fixture: "attendee-room", old: `"role":"CHAIR"`, new: `"role":"OPT-PARTICIPANT"`},
		{name: "unknown CUTYPE", fixture: "attendee-unknown", old: `"cutype":"UNKNOWN"`, new: `"cutype":"GROUP"`},
		{name: "extension token", fixture: "attendee-extension-tokens", old: `"partstat":"CALDAVTEST-PARTSTAT"`, new: `"partstat":"ACCEPTED"`},
		{name: "tentative STATUS", fixture: "event-status-tentative", old: `"text","TENTATIVE"`, new: `"text","CONFIRMED"`},
		{name: "cancelled STATUS", fixture: "event-status-cancelled", old: `"text","CANCELLED"`, new: `"text","TENTATIVE"`},
		{name: "child RELTYPE", fixture: "related-child", old: `"reltype":"CHILD"`, new: `"reltype":"PARENT"`},
		{name: "x-name ACTION", fixture: "action-x-name", old: `"text","X-CALDAVTEST-ACTION"`, new: `"text","DISPLAY"`},
		{name: "iana ACTION", fixture: "action-iana-token", old: `"text","CALDAVTEST-ACTION"`, new: `"text","DISPLAY"`},
		{name: "false BOOLEAN", fixture: "scalar-boundaries", old: `"boolean",false`, new: `"boolean",true`},
		{name: "offset seconds", fixture: "utc-offset-seconds", old: `"-05:30:15"`, new: `"+05:30:15"`},
		{name: "PROCEDURE ATTACH", fixture: "procedure-alarm", old: "https://example.test/procedure.txt", new: "https://example.test/changed.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-variant-mutation@example.test"
			body := string(strictJCalVariantReferenceDocument(uid, test.fixture))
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

func TestStrictJCalVariantPlainMutations(t *testing.T) {
	uid := "strict-jcal-variant-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "RSVP false", fixture: "attendee-group", old: "RSVP=FALSE", new: "RSVP=TRUE"},
		{name: "STATUS value", fixture: "event-status-tentative", old: "STATUS:TENTATIVE", new: "STATUS:CONFIRMED"},
		{name: "PRIORITY boundary", fixture: "scalar-boundaries", old: "PRIORITY:0", new: "PRIORITY:1"},
		{name: "BOOLEAN false", fixture: "scalar-boundaries", old: "VALUE=BOOLEAN:FALSE", new: "VALUE=BOOLEAN:TRUE"},
		{name: "offset seconds removed", fixture: "utc-offset-seconds", old: "-053015", new: "-0530"},
		{name: "PROCEDURE action", fixture: "procedure-alarm", old: "ACTION:PROCEDURE", new: "ACTION:DISPLAY"},
		{name: "PROCEDURE attachment removed", fixture: "procedure-alarm", old: "ATTACH;FMTTYPE=text/plain:https://example.test/procedure.txt\r\n", new: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := strictJCalVariantFixture(t, test.fixture)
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

func TestStrictJCalVariantRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictJCalVariants(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-jcal-variants" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != "19e.19h-jcal-enumeration-variants" || testCase.Group != "strict-jcal-variants" || testCase.Kind != harness.Positive {
		t.Errorf("registered case = %+v", testCase)
	}
}
