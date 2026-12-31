package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictBoundaryFixture struct {
	name    string
	version string
	body    []byte
}

func strictBoundaryFixtureNames(version string) []string {
	if version == "3.0" {
		return []string{"minimal", "cardinality", "structured", "temporal-date", "temporal-date-time", "extensions"}
	}
	return []string{"minimal", "cardinality", "structured", "temporal-complete", "temporal-reduced", "temporal-truncated", "temporal-text", "extensions"}
}

func strictBoundaryProperties(name, version string) []string {
	properties := []string{"FN:Alice Example"}
	if version == "3.0" || name != "minimal" && name != "extensions" {
		properties = append(properties, "N:Example;Alice;;;")
	}
	if name == "cardinality" {
		if version == "3.0" {
			properties = []string{"FN;LANGUAGE=en:Alice Example", "N;LANGUAGE=en:Example;Alice;;;"}
		} else {
			properties = []string{
				"FN;ALTID=name;LANGUAGE=en:Alice Example",
				"FN;ALTID=name;LANGUAGE=fr:Alice Exemple",
				"N;ALTID=name;LANGUAGE=ja:Example;Alice;;;",
				"N;ALTID=name;LANGUAGE=en;SORT-AS=\"Example,Alice\":Example;Alice;;;",
			}
		}
	}
	switch name {
	case "cardinality":
		properties = append(properties,
			"NICKNAME:Ally,Alice",
			"NICKNAME:Al",
			"CATEGORIES:INTERNET,IETF,INDUSTRY",
			"CATEGORIES:TRAVEL AGENT",
		)
		if version == "3.0" {
			properties = append(properties,
				"TEL;TYPE=WORK,VOICE:+1-555-0100",
				"TEL;TYPE=HOME,FAX:+1-555-0101",
				"EMAIL;TYPE=WORK,INTERNET:alice@example.com",
				"EMAIL;TYPE=HOME,INTERNET:al@example.com",
				"TITLE;LANGUAGE=en:Director\\, Research",
				"TITLE;LANGUAGE=fr:Directeur\\, Recherche",
				"NOTE;LANGUAGE=en:First line\\nSecond line",
			)
		} else {
			properties = append(properties,
				"TEL;TYPE=work,home,x-local;PREF=1;PID=1.1;VALUE=uri:tel:+1-555-0100",
				"TEL;TYPE=home;PREF=100;VALUE=uri:tel:+1-555-0101",
				"EMAIL;TYPE=work,internet;PREF=1;PID=2.1:alice@example.com",
				"EMAIL;TYPE=home;PREF=100:al@example.com",
				"TITLE;ALTID=title;LANGUAGE=en:Director",
				"TITLE;ALTID=title;LANGUAGE=fr:Directeur",
				"LANG;TYPE=work;PREF=1:en-US",
				"LANG;TYPE=home;PREF=100:fr-CA",
				"LANG;VALUE=language-tag:zh-Hant-TW",
				"NOTE;LANGUAGE=de-CH-1901:Grüße",
				"NOTE;LANGUAGE=x-private:Private",
				"CLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b",
				"CLIENTPIDMAP:2;urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5",
			)
		}
	case "structured":
		if version == "3.0" {
			properties = append(properties,
				"ADR;TYPE=WORK;LANGUAGE=en:;;123 Main St\\, Suite;Any Town;CA;91921-1234;U.S.A.",
				"ADR;TYPE=HOME:PO Box;Suite 2;Second St;Other Town;NY;10001;USA",
				"LABEL:123 Main St\\nAny Town\\, Suite",
			)
		} else {
			properties = append(properties,
				"ADR;TYPE=work;LANGUAGE=en;LABEL=\"123 Main St\\nAny Town, Suite\";PREF=1:;;123 Main St,Suite;Any Town;CA;91921-1234;U.S.A.",
				"ADR;TYPE=home;PREF=100:PO Box;Suite 2;Second St;Other Town;NY;10001;USA",
				"GENDER:;it's complicated",
			)
		}
		properties = append(properties, "ORG:ABC\\, Inc.;North American Division;Marketing")
	case "temporal-date":
		properties = append(properties, "BDAY:1996-04-15", "REV:1995-10-31T22:27:10Z")
	case "temporal-date-time":
		properties = append(properties, "BDAY;VALUE=date-time:1987-09-27T08:30:00-06:00", "REV;VALUE=date:1997-11-15")
	case "temporal-complete":
		properties = append(properties, "BDAY:19960415", "ANNIVERSARY:--0415", "REV:19951031T222710Z")
	case "temporal-reduced":
		properties = append(properties, "BDAY;CALSCALE=gregorian:1985-04", "ANNIVERSARY:T102200-0800", "REV:19961022T140000-05")
	case "temporal-truncated":
		properties = append(properties, "BDAY:---12", "ANNIVERSARY:--1022T1400", "REV:19961022T140000-0500")
	case "temporal-text":
		properties = append(properties, "BDAY;VALUE=text;LANGUAGE=en:circa 1800", "ANNIVERSARY;VALUE=text;LANGUAGE=fr:vers 1900", "REV:19961022T140000")
	case "extensions":
		if version == "3.0" {
			properties = append(properties,
				"MAILER:Example Mailer",
				"CLASS:PUBLIC",
				"SORT-STRING:Example",
				"URL:https://example.com/a,b;c:d",
				"GEO:0.0;0",
				"GEO:37.386013;-122.082932",
				"TZ:-06:00",
				"X-CALDAVTEST-TEXT;X-CALDAVTEST-PARAM=CaseSensitive:Value\\, Escaped\\; Text",
			)
		} else {
			properties = append(properties,
				"KIND:individual",
				"FBURL:https://example.com/freebusy",
				"CALADRURI:https://example.com/calendar/alice",
				"CALURI:https://example.com/calendar",
				"URL:https://example.com/a,b;c:d",
				"GEO:geo:37.386013,-122.082932",
				"TZ;VALUE=utc-offset:-0500",
				"LOGO;MEDIATYPE=image/png:https://example.com/logo.png",
				"X-CALDAVTEST-BOOLEAN;VALUE=boolean:True",
				"X-CALDAVTEST-INTEGER;VALUE=integer:+0010",
				"X-CALDAVTEST-FLOAT;VALUE=float:-0.0",
				"X-CALDAVTEST-TEXT;X-CALDAVTEST-PARAM=CaseSensitive:Value\\, Escaped; Text",
			)
		}
	}
	return properties
}

func strictBoundaryFixtures(version string, uid func(string) string) []strictBoundaryFixture {
	prefix := "v" + strings.ReplaceAll(version, ".", "") + "-"
	var fixtures []strictBoundaryFixture
	for _, name := range strictBoundaryFixtureNames(version) {
		fullName := prefix + name
		lines := []string{"BEGIN:VCARD", "VERSION:" + version, "UID:urn:uuid:" + uid(fullName)}
		lines = append(lines, strictBoundaryProperties(name, version)...)
		lines = append(lines, "END:VCARD")
		var folded []string
		for _, line := range lines {
			folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
		}
		fixtures = append(fixtures, strictBoundaryFixture{name: fullName, version: version, body: []byte(strings.Join(folded, "\r\n") + "\r\n")})
	}
	return fixtures
}

func strictBoundaryPut(ctx context.Context, t *harness.T, path, version string, body []byte) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=" + version})
}

func strictRunCardBoundaries(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-carddav-boundaries"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-carddav-boundaries"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book boundary fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book boundary MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	uid := func(name string) string {
		return fmt.Sprintf("%016x%016x", t.Fixtures.RNG().Uint64(), t.Fixtures.RNG().Uint64())
	}
	for _, version := range versions {
		for _, fixture := range strictBoundaryFixtures(version, uid) {
			label := "19e.14 " + fixture.name
			path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
			resp, err := strictBoundaryPut(ctx, t, path, version, fixture.body)
			if err != nil {
				return err
			}
			if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
				return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
			}
			stored, err := strictPayloadCardGET(ctx, t, path, version)
			if err != nil {
				return err
			}
			if !strictExpectStatus(t, label+" GET", stored, 200) {
				return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
			}
			strictBoundaryCompare(t, label+" semantic GET", fixture.body, stored.Body, version)
			strictPayloadAuditCardOutput(t, label+" output", version, stored.Body)
		}
	}
	return nil
}

func registerStrictCardBoundaries(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-boundaries",
		Cases: []harness.Case{
			{
				ID: "19e.14-carddav-valid-boundaries", Group: "strict-carddav-boundaries", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardBoundaries,
			},
		},
	})
}
