package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictXCardPropertyFixture struct {
	name     string
	property string
	expected string
}

func strictXCardPropertyFixtures() []strictXCardPropertyFixture {
	return []strictXCardPropertyFixture{
		{name: "source-altid", property: "SOURCE;ALTID=source;PREF=1:https://example.test/source.vcf", expected: `<source><parameters><altid><text>source</text></altid><pref><integer>1</integer></pref></parameters><uri>https://example.test/source.vcf</uri></source>`},
		{name: "kind", property: "KIND:individual", expected: `<kind><text>individual</text></kind>`},
		{name: "nickname-language", property: "NICKNAME;LANGUAGE=en:Johnny,John", expected: `<nickname><parameters><language><language-tag>en</language-tag></language></parameters><text>Johnny</text><text>John</text></nickname>`},
		{name: "note-language", property: "NOTE;LANGUAGE=en;ALTID=note:First line\\nSecond line", expected: "<note><parameters><language><language-tag>en</language-tag></language><altid><text>note</text></altid></parameters><text>First line\nSecond line</text></note>"},
		{name: "title-language", property: "TITLE;LANGUAGE=fr:Directeur", expected: `<title><parameters><language><language-tag>fr</language-tag></language></parameters><text>Directeur</text></title>`},
		{name: "role-altid", property: "ROLE;ALTID=role:Researcher", expected: `<role><parameters><altid><text>role</text></altid></parameters><text>Researcher</text></role>`},
		{name: "logo", property: "LOGO;MEDIATYPE=image/png:https://example.test/logo.png", expected: `<logo><parameters><mediatype><text>image/png</text></mediatype></parameters><uri>https://example.test/logo.png</uri></logo>`},
		{name: "member", property: "KIND:group\r\nMEMBER;PREF=1:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b", expected: `<kind><text>group</text></kind><member><parameters><pref><integer>1</integer></pref></parameters><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></member>`},
		{name: "impp", property: "IMPP;TYPE=work:xmpp:contact@example.test", expected: `<impp><parameters><type><text>work</text></type></parameters><uri>xmpp:contact@example.test</uri></impp>`},
		{name: "sound", property: "SOUND;VALUE=uri;MEDIATYPE=audio/basic:https://example.test/sound.au", expected: `<sound><parameters><mediatype><text>audio/basic</text></mediatype></parameters><uri>https://example.test/sound.au</uri></sound>`},
		{name: "url", property: "URL:https://example.test/a,b;c:d", expected: `<url><uri>https://example.test/a,b;c:d</uri></url>`},
		{name: "fburl", property: "FBURL:https://example.test/freebusy", expected: `<fburl><uri>https://example.test/freebusy</uri></fburl>`},
		{name: "caladruri", property: "CALADRURI:https://example.test/calendar/alice", expected: `<caladruri><uri>https://example.test/calendar/alice</uri></caladruri>`},
		{name: "caluri", property: "CALURI:https://example.test/calendar", expected: `<caluri><uri>https://example.test/calendar</uri></caluri>`},
		{name: "geo", property: "GEO:geo:37.386013,-122.082932", expected: `<geo><uri>geo:37.386013,-122.082932</uri></geo>`},
		{name: "prodid", property: "PRODID:-//caldavtest//EN", expected: `<prodid><text>-//caldavtest//EN</text></prodid>`},
		{name: "adr-geo-tz", property: "ADR;GEO=\"geo:37.386013,-122.082932\";TZ=America/New_York:;;1 Main St;Town;CA;12345;USA", expected: `<adr><parameters><geo><uri>geo:37.386013,-122.082932</uri></geo><tz><text>America/New_York</text></tz></parameters><pobox></pobox><ext></ext><street>1 Main St</street><locality>Town</locality><region>CA</region><code>12345</code><country>USA</country></adr>`},
	}
}

func strictXCardPropertySource(uid string, fixture strictXCardPropertyFixture) []byte {
	lines := []string{"BEGIN:VCARD", "VERSION:4.0", "UID:" + uid, "FN:Property Contact", fixture.property, "END:VCARD"}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictXCardPropertyExpected(uid string, fixture strictXCardPropertyFixture) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard><uid><uri>` + xmlEsc(uid) + `</uri></uid><fn><text>Property Contact</text></fn>` + fixture.expected + `</vcard></vcards>`)
}

func strictXCardPropertyVerify(t *harness.T, label string, body []byte, uid string, fixture strictXCardPropertyFixture) bool {
	actual, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML(strictXCardPropertyExpected(uid, fixture))
	if err != nil {
		t.Errorf("%s: malformed reference xCard: %v", label, err)
		return false
	}
	if strictXCardValueCanonical(actual) != strictXCardValueCanonical(expected) {
		t.Errorf("%s: xCard property, parameter, or value differs from the source semantics", label)
		return false
	}
	return true
}

func strictXCardPropertyGET(ctx context.Context, t *harness.T, path, uid string, fixture strictXCardPropertyFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictXCardConversionMediaType})
	if err != nil {
		return err
	}
	label := "19e.21c " + fixture.name + " xCard GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", fixture.name, resp.Status)
	}
	if !strictXCardConversionExpectMediaType(t, label, resp.Headers.Get("Content-Type")) {
		return fmt.Errorf("%s returned the wrong media type", fixture.name)
	}
	if !strictXCardPropertyVerify(t, label, resp.Body, uid, fixture) {
		return fmt.Errorf("%s changed the source property semantics", fixture.name)
	}
	return nil
}

func strictXCardPropertySourceGET(ctx context.Context, t *harness.T, path string, source []byte, fixture strictXCardPropertyFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21c " + fixture.name + " source preservation"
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

func strictXCardPropertyRunFixture(ctx context.Context, t *harness.T, addressbook string, fixture strictXCardPropertyFixture) error {
	uid := fmt.Sprintf("urn:caldavtest:xcard-property:%s:%x", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	source := strictXCardPropertySource(uid, fixture)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21c " + fixture.name + " source PUT"
	strictNoteStatus(t, label, created)
	if created.Status < 200 || created.Status >= 300 {
		t.Errorf("%s: HTTP %d, want 2xx", label, created.Status)
		return fmt.Errorf("%s source fixture was not stored", fixture.name)
	}
	if err := strictXCardPropertyGET(ctx, t, path, uid, fixture); err != nil {
		return err
	}
	return strictXCardPropertySourceGET(ctx, t, path, source, fixture)
}

func strictXCardPropertyRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-properties")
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
	for _, fixture := range strictXCardPropertyFixtures() {
		if err := strictXCardPropertyRunFixture(ctx, t, addressbook, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictXCardProperties(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-properties",
		Cases: []harness.Case{
			{
				ID: "19e.21c-xcard-standard-properties", Group: "strict-xcard-properties", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardPropertyRun,
			},
		},
	})
}
