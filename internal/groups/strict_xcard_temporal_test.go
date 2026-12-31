package groups

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

type strictXCardTemporalReferenceCell struct {
	element   string
	plain     string
	xml       string
	corrected bool
	original  bool
}

var strictXCardTemporalOriginalPatterns = map[string]*regexp.Regexp{
	"date":       regexp.MustCompile(`^(\d{8}|\d{4}-\d\d|--\d\d(\d\d)?|---\d\d)$`),
	"time":       regexp.MustCompile(`^(\d\d(\d\d(\d\d)?)?|-\d\d(\d\d?)|--\d\d)(Z|[+-]\d\d(\d\d)?)?$`),
	"date-time":  regexp.MustCompile(`^(\d{8}|--\d{4}|---\d\d)T\d\d(\d\d(\d\d)?)?(Z|[+-]\d\d(\d\d)?)?$`),
	"timestamp":  regexp.MustCompile(`^\d{8}T\d{6}(Z|[+-]\d\d(\d\d)?)?$`),
	"utc-offset": regexp.MustCompile(`^[+-]\d\d(\d\d)?$`),
}

func strictXCardTemporalOriginalSchemaValid(element, value string) bool {
	pattern := strictXCardTemporalOriginalPatterns[element]
	return pattern != nil && pattern.MatchString(value)
}

func strictXCardTemporalReferenceCells() []strictXCardTemporalReferenceCell {
	var cells []strictXCardTemporalReferenceCell
	for _, cell := range []strictXCardTemporalReferenceCell{
		{element: "date", plain: "19850412", xml: "19850412", corrected: true, original: true},
		{element: "date", plain: "1985", xml: "1985", corrected: false, original: false},
		{element: "date", plain: "1985-04", xml: "1985-04", corrected: true, original: true},
		{element: "date", plain: "--04", xml: "--04", corrected: true, original: true},
		{element: "date", plain: "--0412", xml: "--0412", corrected: true, original: true},
		{element: "date", plain: "---12", xml: "---12", corrected: true, original: true},
	} {
		cells = append(cells, cell)
	}
	zones := []string{"", "Z", "+05", "-0530"}
	for _, base := range []strictXCardTemporalReferenceCell{
		{element: "time", plain: "T12", xml: "12", corrected: true, original: true},
		{element: "time", plain: "T1234", xml: "1234", corrected: true, original: true},
		{element: "time", plain: "T123456", xml: "123456", corrected: true, original: true},
		{element: "time", plain: "T-22", xml: "-22", corrected: true, original: false},
		{element: "time", plain: "T-2259", xml: "-2259", corrected: true, original: true},
		{element: "time", plain: "T--59", xml: "--59", corrected: true, original: true},
	} {
		for _, zone := range zones {
			cell := base
			cell.plain += zone
			cell.xml += zone
			cells = append(cells, cell)
		}
	}
	for _, date := range []string{"19870927", "--1022", "---22"} {
		for _, time := range []string{"12", "1234", "123456"} {
			for _, zone := range zones {
				value := date + "T" + time + zone
				cells = append(cells, strictXCardTemporalReferenceCell{element: "date-time", plain: value, xml: value, corrected: true, original: true})
			}
		}
	}
	for _, zone := range zones {
		value := "19961022T140000" + zone
		cells = append(cells, strictXCardTemporalReferenceCell{element: "timestamp", plain: value, xml: value, corrected: true, original: true})
	}
	for _, value := range []string{"+05", "+0530", "-05", "-0530"} {
		cells = append(cells, strictXCardTemporalReferenceCell{element: "utc-offset", plain: value, xml: value, corrected: true, original: true})
	}
	return cells
}

func TestStrictXCardTemporalReferenceMatrix(t *testing.T) {
	cells := strictXCardTemporalReferenceCells()
	if len(cells) != 74 {
		t.Fatalf("reference cell count = %d, want 74", len(cells))
	}
	correctedMismatches := 0
	originalMismatches := 0
	seen := map[string]bool{}
	for _, cell := range cells {
		key := cell.element + "\x00" + cell.plain + "\x00" + cell.xml
		if seen[key] {
			t.Errorf("duplicate reference cell %q", key)
		}
		seen[key] = true
		t.Run(cell.element+"/"+cell.plain, func(t *testing.T) {
			if got := strictXCardTemporalSchemaValid(cell.element, cell.xml); got != cell.corrected {
				t.Errorf("corrected schema validity = %v, want %v for %q", got, cell.corrected, cell.xml)
			}
			if got := strictXCardTemporalOriginalSchemaValid(cell.element, cell.xml); got != cell.original {
				t.Errorf("original schema validity = %v, want %v for %q", got, cell.original, cell.xml)
			}
		})
		if !cell.original {
			originalMismatches++
		}
		if !cell.corrected {
			correctedMismatches++
		}
	}
	if correctedMismatches != 1 || originalMismatches != 5 {
		t.Errorf("corrected/original mismatches = %d/%d, want 1/5", correctedMismatches, originalMismatches)
	}
	for _, zone := range []string{"", "Z", "+05", "-0530"} {
		value := "-225" + zone
		if strictXCardTemporalSchemaValid("time", value) {
			t.Errorf("corrected schema accepted invalid truncated minute %q", value)
		}
		if !strictXCardTemporalOriginalSchemaValid("time", value) {
			t.Errorf("original schema false-positive vector %q did not exercise erratum 4247", value)
		}
	}
	for _, cell := range []strictXCardTemporalReferenceCell{
		{element: "date", xml: "1985-4"},
		{element: "date", xml: "--04-12"},
		{element: "time", xml: "T12"},
		{element: "time", xml: "-2"},
		{element: "date-time", xml: "1985T12"},
		{element: "timestamp", xml: "19961022T1400Z"},
		{element: "utc-offset", xml: "0500"},
	} {
		if strictXCardTemporalSchemaValid(cell.element, cell.xml) || strictXCardTemporalOriginalSchemaValid(cell.element, cell.xml) {
			t.Errorf("invalid mutation %s %q was accepted", cell.element, cell.xml)
		}
	}
}

var strictXCardTemporalReferenceFixtures = map[string]string{
	"control-date":              `<bday><date>19960415</date></bday>`,
	"control-time-erratum":      `<anniversary><time>-22</time></anniversary>`,
	"mismatch-bday-year":        `<bday><date>1985</date></bday>`,
	"mismatch-anniversary-year": `<anniversary><date>1987</date></anniversary>`,
}

func strictXCardTemporalReferenceDocument(uid, name string) []byte {
	return []byte(`<vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` + strictXCardTemporalReferenceFixtures[name] + `<fn><text>Value Contact</text></fn><uid><uri>` + xmlEsc(uid) + `</uri></uid></vcard></vcards>`)
}

func strictXCardTemporalTestFixture(t *testing.T, name string) strictXCardTemporalFixture {
	t.Helper()
	for _, fixture := range strictXCardTemporalFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictXCardTemporalFixture{}
}

func TestStrictXCardTemporalFixtureReferences(t *testing.T) {
	fixtures := strictXCardTemporalFixtures()
	if len(fixtures) != 4 || len(strictXCardTemporalReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 4/4", len(fixtures), len(strictXCardTemporalReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-temporal:" + fixture.name + ":reference"
			source := strictXCardTemporalSource(uid, fixture)
			document, err := strictBoundaryParseDocument(source, "4.0")
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			if len(document.properties) != 4 {
				t.Errorf("source property count = %d, want 4", len(document.properties))
			}
			reference := strictXCardTemporalReferenceDocument(uid, fixture.name)
			referenceRoot, err := strictParseXML(reference)
			if err != nil {
				t.Fatal(err)
			}
			expectedRoot, err := strictParseXML(strictXCardTemporalExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(referenceRoot) != strictXCardValueCanonical(expectedRoot) {
				t.Error("independent reference differs from production expectation")
			}
			card := strictXMLFirst(referenceRoot, strictCardXCardNamespace, "vcard")
			property := strictXMLFirst(card, strictCardXCardNamespace, strictXCardTemporalPropertyName(fixture))
			value := strictXMLFirst(property, strictCardXCardNamespace, fixture.element)
			got := strictXCardTemporalSchemaValid(fixture.element, strictXMLText(value))
			if got == fixture.mismatch {
				t.Errorf("schema validity = %v, mismatch = %v", got, fixture.mismatch)
			}
		})
	}
}

func TestStrictXCardTemporalReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		fixture string
		old     string
		new     string
	}{
		{fixture: "control-date", old: "19960415", new: "19960416"},
		{fixture: "control-time-erratum", old: "-22", new: "-23"},
		{fixture: "mismatch-bday-year", old: `<date>1985</date>`, new: `<text>1985</text>`},
		{fixture: "mismatch-anniversary-year", old: "1987", new: "1988"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-temporal:mutation"
			fixture := strictXCardTemporalTestFixture(t, test.fixture)
			expectedRoot, err := strictParseXML(strictXCardTemporalExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			reference := string(strictXCardTemporalReferenceDocument(uid, test.fixture))
			mutated := strings.Replace(reference, test.old, test.new, 1)
			if mutated == reference {
				t.Fatal("mutation vector was a no-op")
			}
			mutatedRoot, err := strictParseXML([]byte(mutated))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) == strictXCardValueCanonical(mutatedRoot) {
				t.Fatal("semantic mutation was accepted")
			}
		})
	}
}

func TestStrictXCardTemporalTruncatedMinuteParser(t *testing.T) {
	for _, test := range []struct {
		value  string
		minute string
		second string
	}{
		{value: "-22", minute: "22"},
		{value: "-22Z", minute: "22"},
		{value: "-2259", minute: "22", second: "59"},
		{value: "-2259-0530", minute: "22", second: "59"},
	} {
		t.Run(test.value, func(t *testing.T) {
			parsed, err := strictBoundaryParseV4Time(test.value)
			if err != nil {
				t.Fatalf("production parser rejected valid truncated time: %v", err)
			}
			if parsed.minute != test.minute || parsed.second != test.second {
				t.Errorf("parsed minute/second = %q/%q, want %q/%q", parsed.minute, parsed.second, test.minute, test.second)
			}
			if err := strictBoundaryReferenceTimeValue(test.value); err != nil {
				t.Errorf("independent parser rejected valid truncated time: %v", err)
			}
		})
	}
	for _, value := range []string{"-2", "-225", "-60", "-2261"} {
		t.Run("invalid"+value, func(t *testing.T) {
			if _, err := strictBoundaryParseV4Time(value); err == nil {
				t.Error("production parser accepted invalid truncated time")
			}
			if err := strictBoundaryReferenceTimeValue(value); err == nil {
				t.Error("independent parser accepted invalid truncated time")
			}
		})
	}
}

func TestStrictXCardTemporalRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictXCardTemporal(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-xcard-temporal" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != strictXCardTemporalCaseID || testCase.Group != "strict-xcard-temporal" || testCase.Kind != harness.Positive {
		t.Errorf("registered case = %+v", testCase)
	}
	if got := fmt.Sprintf("%s/%s", testCase.Group, testCase.ID); got != "strict-xcard-temporal/19e.21e-xcard-temporal-schema-conflict" {
		t.Errorf("registered identity = %q", got)
	}
}
