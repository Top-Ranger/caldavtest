package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

func TestStrictBoundaryFixturesParse(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		fixtures := strictBoundaryFixtures(version, func(name string) string { return "3df403f4-5924-4bb7-b077-3c711d9eb34b" })
		want := 6
		if version == "4.0" {
			want = 8
		}
		if len(fixtures) != want {
			t.Errorf("vCard %s fixture count = %d, want %d", version, len(fixtures), want)
		}
		for _, fixture := range fixtures {
			document, err := strictBoundaryParseDocument(fixture.body, version)
			if err != nil {
				t.Errorf("%s: %v", fixture.name, err)
				continue
			}
			if len(document.properties) == 0 {
				t.Errorf("%s has no properties", fixture.name)
			}
		}
	}
}

func TestStrictBoundaryBinaryPhotoAndTextUID(t *testing.T) {
	photo := []byte("BEGIN:VCARD\r\nVERSION:3.0\r\nUID:photo@caldavtest.local\r\nFN:Photo User\r\nN:User;Photo;;;\r\nPHOTO;ENCODING=b;TYPE=PNG:cGhvdG8=\r\nEND:VCARD\r\n")
	if !strictBoundaryCompare(&harness.T{}, "test", photo, photo, "3.0") {
		t.Error("binary vCard 3 PHOTO was rejected")
	}
	mutated := []byte(strings.Replace(string(photo), "cGhvdG8=", "cGhvdG8h", 1))
	if strictBoundaryCompare(&harness.T{}, "test", photo, mutated, "3.0") {
		t.Error("mutated binary PHOTO was accepted")
	}
	card := testdata.MustGet("vcard/valid/vcard40.vcf")
	if !strictBoundaryCompare(&harness.T{}, "test", card, card, "4.0") {
		t.Error("text UID vCard 4 fixture was rejected")
	}
	withoutText := []byte(strings.Replace(string(card), "UID;VALUE=text:", "UID:", 1))
	if _, err := strictBoundaryParseDocument(withoutText, "4.0"); err == nil {
		t.Error("vCard 4 URI UID accepted a relative URI")
	}
}

func TestStrictBoundaryStoredSemanticComparison(t *testing.T) {
	expected := []byte("BEGIN:VCARD\r\nVERSION:3.0\r\nUID:urn:caldavtest:boundary\r\nFN:Alice Example\r\nN:Example;Alice;;;\r\nURL:https://example.com/a\\,b\\;c\r\nEND:VCARD\r\n")
	compare := func(actual []byte) bool {
		return strictBoundaryCompare(&harness.T{}, "test", expected, actual, "3.0")
	}
	uriNormalized := []byte(strings.Replace(string(expected), `URL:https://example.com/a\,b\;c`, "URL:https://example.com/a,b;c", 1))
	if !compare(uriNormalized) {
		t.Error("equivalent escaped URI was rejected")
	}
	withRevision := []byte(strings.Replace(string(expected), "END:VCARD", "REV:20260101T000000,5Z\r\nEND:VCARD", 1))
	escapedRevision := []byte(strings.Replace(string(withRevision), "REV:20260101T000000,5Z", `REV:20260101T000000\,5Z`, 1))
	if !strictBoundaryCompare(&harness.T{}, "test", withRevision, escapedRevision, "3.0") {
		t.Error("equivalent escaped REV fraction was rejected")
	}
	addedMetadata := []byte(strings.Replace(string(expected), "END:VCARD", "REV:20260101T000000Z\r\nPRODID:-//server//EN\r\nEND:VCARD", 1))
	if !compare(addedMetadata) {
		t.Error("single added REV and PRODID were rejected")
	}
	for _, actual := range [][]byte{
		[]byte(strings.Replace(string(expected), "END:VCARD", "PRODID:-//one//EN\r\nPRODID:-//two//EN\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(expected), "END:VCARD", "REV:20260101T000000Z\r\nREV:20260102T000000Z\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(expected), "FN:Alice Example\r\n", "", 1)),
		[]byte(strings.Replace(string(expected), "FN:Alice Example", "FN:Changed", 1)),
		[]byte(strings.Replace(string(expected), "END:VCARD", "TEL:+1-555-0100\r\nEND:VCARD", 1)),
	} {
		if compare(actual) {
			t.Errorf("invalid stored vCard was accepted: %q", actual)
		}
	}
	xmlNormalized := []byte(strings.ReplaceAll(string(expected), "\r\n", "\n"))
	if compare(xmlNormalized) {
		t.Error("direct comparison accepted bare-LF storage")
	}
	if !strictBoundaryCompareXML(&harness.T{}, "test", expected, xmlNormalized, "3.0") {
		t.Error("XML-normalized REPORT data was rejected")
	}
}

func TestStrictBoundaryV3TrailingStructuredFields(t *testing.T) {
	card := func(n, adr string) []byte {
		lines := []string{"BEGIN:VCARD", "VERSION:3.0", "UID:urn:caldavtest:structured", "FN:Alice Example", "N:" + n}
		if adr != "" {
			lines = append(lines, "ADR:"+adr)
		}
		lines = append(lines, "END:VCARD")
		return []byte(strings.Join(lines, "\r\n") + "\r\n")
	}
	for _, test := range []struct {
		name     string
		expected []byte
		actual   []byte
		want     bool
	}{
		{name: "short N equals trailing empty N", expected: card("Example;Alice;;;", ""), actual: card("Example;Alice", ""), want: true},
		{name: "short ADR equals trailing empty ADR", expected: card("Example;Alice;;;", ";;Street;Town;Region;12345"), actual: card("Example;Alice", ";;Street;Town;Region;12345;"), want: true},
		{name: "interior empty field remains significant", expected: card("Example;Alice;;;", ""), actual: card("Example;;Alice;;", ""), want: false},
		{name: "nonempty added ADR field remains significant", expected: card("Example;Alice;;;", ";;Street;Town;Region;12345"), actual: card("Example;Alice;;;", ";;Street;Town;Region;12345;Country"), want: false},
		{name: "excess N fields remain invalid", expected: card("Example;Alice;;;", ""), actual: card("Example;Alice;;;Extra", ""), want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := strictBoundaryCompare(&harness.T{}, "test", test.expected, test.actual, "3.0"); got != test.want {
				t.Fatalf("comparison = %t, want %t", got, test.want)
			}
		})
	}
	if _, err := strictBoundaryParseDocument(card("Too;Few;;", ""), "4.0"); err == nil {
		t.Fatal("vCard 4 short N was accepted")
	}
}
