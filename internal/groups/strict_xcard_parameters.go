package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictXCardParameterFixture struct {
	name       string
	properties []string
	expected   string
}

func strictXCardParameterFixtures() []strictXCardParameterFixture {
	return []strictXCardParameterFixture{
		{
			name: "fn-altid",
			properties: []string{
				"FN;ALTID=name;LANGUAGE=en:Parameter Contact",
				"FN;ALTID=name;LANGUAGE=fr:Contact Paramètre",
			},
			expected: `<fn><parameters><altid><text>name</text></altid><language><language-tag>en</language-tag></language></parameters><text>Parameter Contact</text></fn><fn><parameters><altid><text>name</text></altid><language><language-tag>fr</language-tag></language></parameters><text>Contact Paramètre</text></fn>`,
		},
		{
			name: "n-altid",
			properties: []string{
				"N;ALTID=name;LANGUAGE=en:Contact;Structured;;;",
				"N;ALTID=name;LANGUAGE=fr:Contact;Structuré;;;",
			},
			expected: `<n><parameters><altid><text>name</text></altid><language><language-tag>en</language-tag></language></parameters><surname>Contact</surname><given>Structured</given><additional></additional><prefix></prefix><suffix></suffix></n><n><parameters><altid><text>name</text></altid><language><language-tag>fr</language-tag></language></parameters><surname>Contact</surname><given>Structuré</given><additional></additional><prefix></prefix><suffix></suffix></n>`,
		},
		{
			name:       "n-lists",
			properties: []string{"N;SORT-AS=Contact,Structured:Contact,Family;Structured,Paul;;Dr.,Prof.;Jr.,M.D."},
			expected:   `<n><parameters><sort-as><text>Contact</text><text>Structured</text></sort-as></parameters><surname>Contact</surname><surname>Family</surname><given>Structured</given><given>Paul</given><additional></additional><prefix>Dr.</prefix><prefix>Prof.</prefix><suffix>Jr.</suffix><suffix>M.D.</suffix></n>`,
		},
		{
			name: "email-pref",
			properties: []string{
				"EMAIL;TYPE=work;PREF=1:work@example.test",
				"EMAIL;TYPE=home;PREF=100:home@example.test",
			},
			expected: `<email><parameters><type><text>work</text></type><pref><integer>1</integer></pref></parameters><text>work@example.test</text></email><email><parameters><type><text>home</text></type><pref><integer>100</integer></pref></parameters><text>home@example.test</text></email>`,
		},
		{
			name: "pid-maps",
			properties: []string{
				"EMAIL;PID=1.1,2.1:contact@example.test",
				"CLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b",
				"CLIENTPIDMAP:2;urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5",
			},
			expected: `<email><parameters><pid><text>1.1</text><text>2.1</text></pid></parameters><text>contact@example.test</text></email><clientpidmap><sourceid>1</sourceid><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></clientpidmap><clientpidmap><sourceid>2</sourceid><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></clientpidmap>`,
		},
		{
			name: "group-multi",
			properties: []string{
				"item1.EMAIL;TYPE=work:contact@example.test",
				"item1.TITLE;LANGUAGE=en:Researcher",
			},
			expected: `<group name="item1"><email><parameters><type><text>work</text></type></parameters><text>contact@example.test</text></email><title><parameters><language><language-tag>en</language-tag></language></parameters><text>Researcher</text></title></group>`,
		},
		{name: "tz-default", properties: []string{"TZ;VALUE=text:America/New_York"}, expected: `<tz><text>America/New_York</text></tz>`},
		{name: "sound-default", properties: []string{"SOUND;VALUE=uri;MEDIATYPE=audio/basic:https://example.test/sound.au"}, expected: `<sound><parameters><mediatype><text>audio/basic</text></mediatype></parameters><uri>https://example.test/sound.au</uri></sound>`},
		{name: "photo-default", properties: []string{"PHOTO;VALUE=uri;MEDIATYPE=image/png:https://example.test/photo.png"}, expected: `<photo><parameters><mediatype><text>image/png</text></mediatype></parameters><uri>https://example.test/photo.png</uri></photo>`},
		{name: "tel-default", properties: []string{"TEL:+1-555-0100"}, expected: `<tel><text>+1-555-0100</text></tel>`},
		{name: "key-default", properties: []string{"KEY;VALUE=uri:https://example.test/key.pem"}, expected: `<key><uri>https://example.test/key.pem</uri></key>`},
		{name: "related-default", properties: []string{"RELATED;VALUE=uri:urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5"}, expected: `<related><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></related>`},
		{name: "bday-default", properties: []string{"BDAY;VALUE=date-and-or-time:19960415"}, expected: `<bday><date>19960415</date></bday>`},
		{name: "prodid-default", properties: []string{"PRODID;VALUE=text:-//caldavtest//EN"}, expected: `<prodid><text>-//caldavtest//EN</text></prodid>`},
	}
}

func strictXCardParameterSource(uid string, fixture strictXCardParameterFixture) []byte {
	lines := []string{"BEGIN:VCARD", "VERSION:4.0", "UID;VALUE=uri:" + uid, "FN;VALUE=text:Parameter Contact"}
	lines = append(lines, fixture.properties...)
	lines = append(lines, "END:VCARD")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictXCardParameterExpected(uid string, fixture strictXCardParameterFixture) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard><uid><uri>` + xmlEsc(uid) + `</uri></uid><fn><text>Parameter Contact</text></fn>` + fixture.expected + `</vcard></vcards>`)
}

func strictXCardParameterVerify(t *harness.T, label string, body []byte, uid string, fixture strictXCardParameterFixture) bool {
	actual, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML(strictXCardParameterExpected(uid, fixture))
	if err != nil {
		t.Errorf("%s: malformed reference xCard: %v", label, err)
		return false
	}
	if strictXCardValueCanonical(actual) != strictXCardValueCanonical(expected) {
		t.Errorf("%s: xCard property, parameter, cardinality, or value differs from the source semantics", label)
		return false
	}
	return true
}

func strictXCardParameterGET(ctx context.Context, t *harness.T, path, uid string, fixture strictXCardParameterFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictXCardConversionMediaType})
	if err != nil {
		return err
	}
	label := "19e.21d " + fixture.name + " xCard GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", fixture.name, resp.Status)
	}
	if !strictXCardConversionExpectMediaType(t, label, resp.Headers.Get("Content-Type")) {
		return fmt.Errorf("%s returned the wrong media type", fixture.name)
	}
	if !strictXCardParameterVerify(t, label, resp.Body, uid, fixture) {
		return fmt.Errorf("%s changed the source parameter semantics", fixture.name)
	}
	return nil
}

func strictXCardParameterSourceGET(ctx context.Context, t *harness.T, path string, source []byte, fixture strictXCardParameterFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21d " + fixture.name + " source preservation"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s source GET returned HTTP %d", fixture.name, resp.Status)
	}
	valid := strictCardConversionMediaType(t, label, resp.Headers.Get("Content-Type"), "4.0")
	if err := strictXCardConversionPlainEqual(source, resp.Body); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s source vCard changed semantically", fixture.name)
	}
	return nil
}

func strictXCardParameterRunFixture(ctx context.Context, t *harness.T, addressbook string, fixture strictXCardParameterFixture) error {
	uid := fmt.Sprintf("urn:caldavtest:xcard-parameter:%s:%x", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	source := strictXCardParameterSource(uid, fixture)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21d " + fixture.name + " source PUT"
	strictNoteStatus(t, label, created)
	if created.Status < 200 || created.Status >= 300 {
		t.Errorf("%s: HTTP %d, want 2xx", label, created.Status)
		return fmt.Errorf("%s source fixture was not stored", fixture.name)
	}
	if err := strictXCardParameterGET(ctx, t, path, uid, fixture); err != nil {
		return err
	}
	return strictXCardParameterSourceGET(ctx, t, path, source, fixture)
}

func strictXCardParameterRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-parameters")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	text4 := false
	xcard4 := false
	for _, format := range formats {
		if format.MediaType == "text/vcard" && format.Version == "4.0" {
			text4 = true
		}
		if format.MediaType == strictXCardConversionMediaType && format.Version == "4.0" {
			xcard4 = true
		}
	}
	if !text4 {
		return fmt.Errorf("address book does not advertise text/vCard 4.0 storage: %w", fixtures.ErrUnsupported)
	}
	if !xcard4 {
		return fmt.Errorf("address book does not advertise xCard 4.0: %w", fixtures.ErrUnsupported)
	}
	for _, fixture := range strictXCardParameterFixtures() {
		if err := strictXCardParameterRunFixture(ctx, t, addressbook, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictXCardParameters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-parameters",
		Cases: []harness.Case{
			{
				ID: "19e.21d-xcard-parameter-cardinality", Group: "strict-xcard-parameters", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardParameterRun,
			},
		},
	})
}
