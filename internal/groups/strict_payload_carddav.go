package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictPayloadCardPhotoB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

type strictPayloadCardFixture struct {
	name    string
	version string
	uid     string
	fn      string
	fields  []string
	photo   []byte
	body    []byte
	split   bool
}

func strictPayloadCardFN() string {
	return "Contact Σ🙂, Room; West\\Path\nSecond line: café 完成 🚀 — " + strings.Repeat("vCard semantic text ", 6)
}

func strictPayloadCardNFields() []string {
	return []string{"Family;Σ,🙂", "Given\\Name", "完成", "", ""}
}

func strictPayloadCardPhoto() []byte {
	photo, err := base64.StdEncoding.DecodeString(strictPayloadCardPhotoB64)
	if err != nil {
		panic(err)
	}
	return photo
}

func strictPayloadNewCardFixture(name, version, uid string, split bool) strictPayloadCardFixture {
	fn := strictPayloadCardFN()
	fields := strictPayloadCardNFields()
	photo := strictPayloadCardPhoto()
	photoLine := "PHOTO;ENCODING=b;TYPE=PNG:" + strictPayloadCardPhotoB64
	if version == "4.0" {
		photoLine = "PHOTO:data:image/png;base64," + strictPayloadCardPhotoB64
	}
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:" + version,
		"UID:" + uid,
		"FN:" + strictPayloadEscapeText(fn),
		"N:" + strictPayloadEscapeText(fields[0]) + ";" + strictPayloadEscapeText(fields[1]) + ";" + strictPayloadEscapeText(fields[2]) + ";" + fields[3] + ";" + fields[4],
		photoLine,
		"END:VCARD",
	}
	var folded []string
	for _, line := range lines {
		if split && version == "4.0" && strings.HasPrefix(line, "FN:") {
			first := strings.Index(line, "🙂") + 1
			folded = append(folded, strictPayloadFoldLine(line, first, false)...)
			continue
		}
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return strictPayloadCardFixture{name: name, version: version, uid: uid, fn: fn, fields: fields, photo: photo, body: []byte(strings.Join(folded, "\r\n") + "\r\n"), split: split}
}

func strictPayloadCardFixtures(version string, uid func(string) string) []strictPayloadCardFixture {
	suffix := strings.ReplaceAll(version, ".", "")
	fixtures := []strictPayloadCardFixture{strictPayloadNewCardFixture("folded-v"+suffix, version, uid("folded-v"+suffix), false)}
	if version == "4.0" {
		fixtures = append(fixtures, strictPayloadNewCardFixture("split-utf8-v40", version, uid("split-utf8-v40"), true))
	}
	return fixtures
}

func strictPayloadParseCardPropertiesMode(body []byte, xmlNormalized bool) ([]strictPayloadProperty, error) {
	lines, err := strictPayloadLogicalLinesMode(body, xmlNormalized)
	if err != nil {
		return nil, err
	}
	if len(lines) < 4 || !strings.EqualFold(strings.TrimSpace(string(lines[0])), "BEGIN:VCARD") || !strings.EqualFold(strings.TrimSpace(string(lines[len(lines)-1])), "END:VCARD") {
		return nil, fmt.Errorf("invalid VCARD structure")
	}
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(lines[1]))), "VERSION:") {
		return nil, fmt.Errorf("VERSION is not immediately after BEGIN:VCARD")
	}
	var properties []strictPayloadProperty
	for _, raw := range lines[1 : len(lines)-1] {
		if !utf8.Valid(raw) {
			return nil, fmt.Errorf("logical content line is not valid UTF-8")
		}
		line := string(raw)
		upper := strings.ToUpper(strings.TrimSpace(line))
		if strings.HasPrefix(upper, "BEGIN:") || strings.HasPrefix(upper, "END:") {
			return nil, fmt.Errorf("unexpected component boundary in VCARD")
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			return nil, fmt.Errorf("malformed content line %q", line)
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		property := strictPayloadProperty{component: "VCARD", name: strings.ToUpper(strings.TrimSpace(nameAndParameters[0])), value: strings.Join(parts[1:], ":"), parameters: map[string]string{}}
		for _, parameter := range nameAndParameters[1:] {
			name, value, found := strings.Cut(parameter, "=")
			if !found {
				return nil, fmt.Errorf("malformed parameter on %s", property.name)
			}
			property.parameters[strings.ToUpper(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(value), `"`)
		}
		properties = append(properties, property)
	}
	return properties, nil
}

func strictPayloadParseCardProperties(body []byte) ([]strictPayloadProperty, error) {
	return strictPayloadParseCardPropertiesMode(body, false)
}

func strictPayloadParseCardPropertiesXML(body []byte) ([]strictPayloadProperty, error) {
	return strictPayloadParseCardPropertiesMode(body, true)
}

func strictPayloadCardUnescape(value, version string, compound bool) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			if i+1 >= len(value) {
				return "", fmt.Errorf("trailing backslash in text value")
			}
			i++
			switch value[i] {
			case '\\', ';', ',':
				decoded.WriteByte(value[i])
			case 'n', 'N':
				decoded.WriteByte('\n')
			default:
				return "", fmt.Errorf("invalid text escape \\%c", value[i])
			}
		case ',':
			return "", fmt.Errorf("unescaped comma in single text value")
		case ';':
			if compound || version == "3.0" {
				return "", fmt.Errorf("unescaped semicolon in text value")
			}
			decoded.WriteByte(';')
		case '\r', '\n':
			return "", fmt.Errorf("literal newline in text value")
		default:
			decoded.WriteByte(value[i])
		}
	}
	return decoded.String(), nil
}

func strictPayloadCardNValues(value, version string) ([]string, error) {
	var encoded []string
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == ';' {
			encoded = append(encoded, value[start:i])
			start = i + 1
		}
	}
	encoded = append(encoded, value[start:])
	if version == "4.0" {
		if len(encoded) != 5 {
			return nil, fmt.Errorf("N field count = %d, want 5", len(encoded))
		}
	} else if len(encoded) > 5 {
		return nil, fmt.Errorf("N field count = %d, want at most 5", len(encoded))
	}
	fields := make([]string, len(encoded))
	for i, field := range encoded {
		decoded, err := strictPayloadCardUnescape(field, version, true)
		if err != nil {
			return nil, err
		}
		fields[i] = decoded
	}
	return fields, nil
}

func strictPayloadCardBinary(property strictPayloadProperty, version string) ([]byte, error) {
	if version == "3.0" {
		if !strings.EqualFold(property.parameters["ENCODING"], "b") || !strings.EqualFold(property.parameters["TYPE"], "PNG") {
			return nil, fmt.Errorf("vCard 3 PHOTO requires ENCODING=b and TYPE=PNG")
		}
		decoded, err := base64.StdEncoding.DecodeString(property.value)
		if err != nil {
			return nil, fmt.Errorf("invalid vCard 3 PHOTO base64: %w", err)
		}
		return decoded, nil
	}
	if property.parameters["ENCODING"] != "" || property.parameters["VALUE"] != "" && !strings.EqualFold(property.parameters["VALUE"], "uri") {
		return nil, fmt.Errorf("vCard 4 PHOTO must use a URI value")
	}
	const prefix = "data:image/png;base64,"
	if len(property.value) < len(prefix) || !strings.EqualFold(property.value[:len(prefix)], prefix) {
		return nil, fmt.Errorf("vCard 4 PHOTO is not an inline PNG data URI")
	}
	decoded, err := base64.StdEncoding.DecodeString(property.value[len(prefix):])
	if err != nil {
		return nil, fmt.Errorf("invalid vCard 4 PHOTO data URI base64: %w", err)
	}
	return decoded, nil
}

func strictPayloadCardVerifyMode(t *harness.T, label string, body []byte, fixture strictPayloadCardFixture, xmlNormalized bool) bool {
	properties, err := strictPayloadParseCardPropertiesMode(body, xmlNormalized)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	valid := true
	if len(properties) != 5 {
		t.Errorf("%s: semantic property count = %d, want 5", label, len(properties))
		valid = false
	}
	for _, expected := range []struct {
		name  string
		value string
	}{
		{name: "VERSION", value: fixture.version},
		{name: "UID", value: fixture.uid},
	} {
		selected := strictPayloadNamed(properties, "VCARD", expected.name)
		if len(selected) != 1 || selected[0].value != expected.value {
			t.Errorf("%s: %s = %+v, want exactly %q", label, expected.name, selected, expected.value)
			valid = false
		}
	}
	fns := strictPayloadNamed(properties, "VCARD", "FN")
	if len(fns) != 1 {
		t.Errorf("%s: FN count = %d, want 1", label, len(fns))
		valid = false
	} else if fn, err := strictPayloadCardUnescape(fns[0].value, fixture.version, false); err != nil {
		t.Errorf("%s: invalid returned FN escaping: %v", label, err)
		valid = false
	} else if fn != fixture.fn {
		t.Errorf("%s: FN semantic value changed", label)
		valid = false
	}
	ns := strictPayloadNamed(properties, "VCARD", "N")
	if len(ns) != 1 {
		t.Errorf("%s: N count = %d, want 1", label, len(ns))
		valid = false
	} else if fields, err := strictPayloadCardNValues(ns[0].value, fixture.version); err != nil {
		t.Errorf("%s: invalid returned N value: %v", label, err)
		valid = false
	} else if strings.Join(fields, "|") != strings.Join(fixture.fields, "|") {
		t.Errorf("%s: N structured fields changed: %v", label, fields)
		valid = false
	}
	photos := strictPayloadNamed(properties, "VCARD", "PHOTO")
	if len(photos) != 1 {
		t.Errorf("%s: PHOTO count = %d, want 1", label, len(photos))
		valid = false
	} else if photo, err := strictPayloadCardBinary(photos[0], fixture.version); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	} else if !bytes.Equal(photo, fixture.photo) {
		t.Errorf("%s: decoded PHOTO binary changed", label)
		valid = false
	}
	return valid
}

func strictPayloadCardVerify(t *harness.T, label string, body []byte, fixture strictPayloadCardFixture) bool {
	return strictPayloadCardVerifyMode(t, label, body, fixture, false)
}

func strictPayloadCardVerifyXML(t *harness.T, label string, body []byte, fixture strictPayloadCardFixture) bool {
	return strictPayloadCardVerifyMode(t, label, body, fixture, true)
}

func strictPayloadCardOutputIssues(body []byte, version string) (int, int, int) {
	longLines := 0
	invalidUTF8 := 0
	emptyFolds := 0
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if len(line) == 0 {
			continue
		}
		length := len(line)
		if version == "3.0" && utf8.Valid(line) {
			length = utf8.RuneCount(line)
		}
		if length > 75 {
			longLines++
		}
		if !utf8.Valid(line) {
			invalidUTF8++
		}
		if len(line) == 1 && (line[0] == ' ' || line[0] == '\t') {
			emptyFolds++
		}
	}
	return longLines, invalidUTF8, emptyFolds
}

func strictPayloadAuditCardOutput(t *harness.T, label, version string, body []byte) bool {
	longLines, invalidUTF8, emptyFolds := strictPayloadCardOutputIssues(body, version)
	valid := true
	if longLines != 0 {
		unit := "octets"
		if version == "3.0" {
			unit = "characters"
		}
		t.Notef("SHOULD: %s returned %d physical lines longer than 75 %s", label, longLines, unit)
	}
	if version == "4.0" && invalidUTF8 != 0 {
		t.Errorf("MUST: %s returned %d physical lines that split or invalidate UTF-8", label, invalidUTF8)
		valid = false
	}
	if version == "4.0" && emptyFolds != 0 {
		t.Errorf("MUST: %s returned %d empty folded lines", label, emptyFolds)
		valid = false
	}
	return valid
}

func strictPayloadCardPut(ctx context.Context, t *harness.T, path string, fixture strictPayloadCardFixture) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, fixture.body, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=" + fixture.version})
}

func strictPayloadCardGET(ctx context.Context, t *harness.T, path, version string) (*client.Response, error) {
	return t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": "text/vcard; version=" + version})
}

type strictPayloadCardQuery struct {
	name  string
	match string
}

func strictPayloadCardQueries() []strictPayloadCardQuery {
	return []strictPayloadCardQuery{
		{name: "unicode", match: "café 完成 🚀"},
		{name: "escaped", match: "Contact Σ🙂, Room; West\\Path\nSecond line"},
	}
}

func strictPayloadCardQueryXML(value string) string {
	escaped := xmlEsc(value)
	escaped = strings.ReplaceAll(escaped, "\r", "&#13;")
	return strings.ReplaceAll(escaped, "\n", "&#10;")
}

func strictPayloadCardReportBody(fixture strictPayloadCardFixture, match string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><C:address-data content-type="text/vcard" version="` + fixture.version + `"/></D:prop><C:filter test="allof"><C:prop-filter name="UID"><C:text-match collation="i;unicode-casemap">` + strictPayloadCardQueryXML(fixture.uid) + `</C:text-match></C:prop-filter><C:prop-filter name="FN"><C:text-match collation="i;unicode-casemap">` + strictPayloadCardQueryXML(match) + `</C:text-match></C:prop-filter></C:filter></C:addressbook-query>`)
}

func strictPayloadCardVerifyReports(ctx context.Context, t *harness.T, addressbook, path string, fixture strictPayloadCardFixture) (bool, error) {
	valid := true
	for _, query := range strictPayloadCardQueries() {
		label := "19e.12b " + fixture.name + " " + query.name + " REPORT"
		body, err := strictExtensionReport(ctx, t, addressbook, strictPayloadCardReportBody(fixture, query.match), path, carddavNamespace, strictExtensionAddressDataLocal, "1", label)
		if err != nil {
			return false, err
		}
		if !strictPayloadCardVerifyXML(t, label+" semantic data", body, fixture) {
			valid = false
		}
	}
	return valid, nil
}

func strictPayloadCardRoundtrip(ctx context.Context, t *harness.T, addressbook string, fixture strictPayloadCardFixture) error {
	label := "19e.12b " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictPayloadCardPut(ctx, t, path, fixture)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	strictPayloadCardVerify(t, label+" semantic GET", stored.Body, fixture)
	strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body)
	_, err = strictPayloadCardVerifyReports(ctx, t, addressbook, path, fixture)
	return err
}

func strictPayloadCardSplitRoundtrip(ctx context.Context, t *harness.T, addressbook string, fixture strictPayloadCardFixture) error {
	label := "19e.12b " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictPayloadCardPut(ctx, t, path, fixture)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", resp)
	if resp.Status >= 400 && resp.Status < 500 {
		stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" rejected GET", stored, 404) {
			return fmt.Errorf("%s rejected GET returned HTTP %d", label, stored.Status)
		}
		t.Notef("SHOULD: vCard 4 split input rejected with HTTP %d instead of being restored", resp.Status)
		return nil
	}
	if resp.Status < 200 || resp.Status >= 300 {
		t.Errorf("%s: PUT returned HTTP %d, want 2xx or adaptive 4xx", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
	stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	valid := strictPayloadCardVerify(t, label+" semantic GET", stored.Body, fixture)
	if !strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body) {
		valid = false
	}
	reportsValid, err := strictPayloadCardVerifyReports(ctx, t, addressbook, path, fixture)
	if err != nil {
		return err
	}
	if valid && reportsValid {
		t.Notef("%s: vCard 4 split input accepted and restored; contiguous output verified", label)
	}
	return nil
}

func strictRunPayloadCardDAV(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-payload-carddav"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-payload-carddav"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book payload fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book payload MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	uid := func(name string) string {
		return fmt.Sprintf("urn:caldavtest:payload:%s:%x", name, t.Fixtures.RNG().Uint64())
	}
	for _, version := range versions {
		for _, fixture := range strictPayloadCardFixtures(version, uid) {
			if fixture.split {
				if err := strictPayloadCardSplitRoundtrip(ctx, t, addressbook, fixture); err != nil {
					return err
				}
				continue
			}
			if err := strictPayloadCardRoundtrip(ctx, t, addressbook, fixture); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictPayloadCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-payload-carddav",
		Cases: []harness.Case{
			{
				ID: "19e.12b-carddav-payload-semantics", Group: "strict-payload-carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunPayloadCardDAV,
			},
		},
	})
}
