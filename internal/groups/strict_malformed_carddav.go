package groups

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictMalformedCardFixture struct {
	name    string
	version string
	uid     string
	fn      string
	fields  [][]string
	photo   []byte
	body    []byte
	split   bool
}

type strictMalformedCardProbe struct {
	fixture  strictMalformedCardFixture
	category string
	body     []byte
}

func strictMalformedCardBaseline(name, version, uid string) strictMalformedCardFixture {
	fixture := strictMalformedCardFixture{
		name: name, version: version, uid: uid,
		fn:     "Valid Σ🙂, Summary; West\\Path\nSecond line",
		fields: [][]string{{"Family;West"}, {"Given", "Second"}, {"完成"}, {""}, {""}},
		photo:  strictPayloadCardPhoto(),
	}
	fixture.body = strictMalformedCardSerialize(fixture)
	return fixture
}

func strictMalformedCardSerialize(fixture strictMalformedCardFixture) []byte {
	fn := strictPayloadEscapeText(fixture.fn)
	if fixture.version == "4.0" {
		fn = strings.ReplaceAll(fn, `\;`, `;`)
	}
	var fields []string
	for _, field := range fixture.fields {
		values := make([]string, 0, len(field))
		for _, value := range field {
			values = append(values, strictPayloadEscapeText(value))
		}
		fields = append(fields, strings.Join(values, ","))
	}
	photoLine := "PHOTO;ENCODING=b;TYPE=PNG:" + strictPayloadCardPhotoB64
	if fixture.version == "4.0" {
		photoLine = "PHOTO:data:image/png;base64," + strictPayloadCardPhotoB64
	}
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:" + fixture.version,
		"UID:" + fixture.uid,
		"FN:" + fn,
		"N:" + strings.Join(fields, ";"),
		photoLine,
		"END:VCARD",
	}
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictMalformedCardSplitFixture(fixture strictMalformedCardFixture) strictMalformedCardFixture {
	lines, err := strictPayloadLogicalLines(fixture.body)
	if err != nil {
		panic(err)
	}
	var physical []string
	for _, raw := range lines {
		line := string(raw)
		if strings.HasPrefix(line, "FN:") {
			index := strings.Index(line, "🙂") + 1
			if index <= 0 {
				panic("split fixture has no multi-octet character")
			}
			physical = append(physical, line[:index], " "+line[index:])
			continue
		}
		physical = append(physical, strictPayloadFoldLine(line, 75, true)...)
	}
	fixture.body = []byte(strings.Join(physical, "\r\n") + "\r\n")
	fixture.split = true
	return fixture
}

func strictMalformedCardLine(body []byte, prefix string, mutate func(string) string) []byte {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	found := false
	var folded []string
	for _, raw := range lines {
		line := string(raw)
		if !found && strings.HasPrefix(strings.ToUpper(line), prefix) {
			line = mutate(line)
			found = true
		}
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	if !found {
		panic("malformed card mutation target not found: " + prefix)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictMalformedCardBinaryMutation(body []byte, version, payload string) []byte {
	return strictMalformedCardLine(body, "PHOTO", func(line string) string {
		colon := strings.Index(line, ":")
		if colon < 0 {
			panic("PHOTO has no value delimiter")
		}
		prefix := line[:colon+1]
		if version == "4.0" {
			const dataPrefix = "data:image/png;base64,"
			if !strings.HasPrefix(line[colon+1:], dataPrefix) {
				panic("vCard 4 PHOTO has no inline data prefix")
			}
			prefix += dataPrefix
		}
		return prefix + payload
	})
}

func strictMalformedCardProbes(version string, uid func(string) string) []strictMalformedCardProbe {
	mutations := []struct {
		name     string
		category string
		mutate   func([]byte, string) []byte
	}{
		{name: "orphan-space", category: "fold/orphan", mutate: func(body []byte, _ string) []byte {
			return append([]byte(" orphan\r\n"), body...)
		}},
		{name: "orphan-tab", category: "fold/orphan", mutate: func(body []byte, _ string) []byte {
			return append([]byte("\torchphan\r\n"), body...)
		}},
		{name: "bare-lf", category: "line/endings", mutate: func(body []byte, _ string) []byte {
			return bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		}},
		{name: "utf8-standalone", category: "utf8/logical", mutate: func(body []byte, _ string) []byte {
			return bytes.Replace(body, []byte("FN:Valid"), append([]byte("FN:Valid"), 0xff), 1)
		}},
		{name: "utf8-truncated", category: "utf8/logical", mutate: func(body []byte, _ string) []byte {
			return bytes.Replace(body, []byte("FN:Valid"), append([]byte("FN:Valid"), 0xe5, 0xae), 1)
		}},
		{name: "escape-trailing", category: "text/escape", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "FN:", func(string) string { return "FN:Trailing\\" })
		}},
		{name: "escape-unknown", category: "text/escape", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "FN:", func(string) string { return `FN:Bad\qEscape` })
		}},
		{name: "escape-colon", category: "text/escape", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "FN:", func(string) string { return `FN:Bad\:Colon` })
		}},
		{name: "escape-comma", category: "text/escape", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "FN:", func(string) string { return "FN:Unescaped,comma" })
		}},
		{name: "n-field-count", category: "structure/delimiter", mutate: func(body []byte, version string) []byte {
			return strictMalformedCardLine(body, "N:", func(string) string {
				if version == "3.0" {
					return "N:A;B;C;D;E;F"
				}
				return "N:Too;Few;;"
			})
		}},
		{name: "n-unescaped-semicolon", category: "structure/delimiter", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "N:", func(line string) string { return strings.Replace(line, `\;`, `;`, 1) })
		}},
		{name: "binary-alphabet", category: "binary", mutate: func(body []byte, version string) []byte {
			return strictMalformedCardBinaryMutation(body, version, "%%%")
		}},
		{name: "binary-padding", category: "binary", mutate: func(body []byte, version string) []byte {
			return strictMalformedCardBinaryMutation(body, version, "A===")
		}},
		{name: "binary-length", category: "binary", mutate: func(body []byte, version string) []byte {
			return strictMalformedCardBinaryMutation(body, version, "ABC")
		}},
	}
	if version == "3.0" {
		mutations = append(mutations, struct {
			name     string
			category string
			mutate   func([]byte, string) []byte
		}{name: "escape-semicolon", category: "text/escape", mutate: func(body []byte, _ string) []byte {
			return strictMalformedCardLine(body, "FN:", func(line string) string { return strings.Replace(line, `\;`, `;`, 1) })
		}})
	}
	if version == "4.0" {
		mutations = append(mutations, struct {
			name     string
			category string
			mutate   func([]byte, string) []byte
		}{name: "empty-fold", category: "fold/empty", mutate: func(body []byte, _ string) []byte {
			return bytes.Replace(body, []byte("\r\n"), []byte("\r\n \r\n"), 1)
		}})
	}
	prefix := "v" + strings.ReplaceAll(version, ".", "") + "-"
	probes := make([]strictMalformedCardProbe, 0, len(mutations))
	for _, mutation := range mutations {
		name := prefix + mutation.name
		fixture := strictMalformedCardBaseline(name, version, uid(name))
		probes = append(probes, strictMalformedCardProbe{fixture: fixture, category: mutation.category, body: mutation.mutate(fixture.body, version)})
	}
	return probes
}

func strictMalformedCardPut(ctx context.Context, t *harness.T, path, version string, body []byte) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=" + version})
}

func strictMalformedCardText(value, version string, compound bool) (string, error) {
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

func strictMalformedCardSplitEscaped(value string, separator byte) []string {
	var parts []string
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == separator {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	return append(parts, value[start:])
}

func strictMalformedCardNValues(value, version string) ([][]string, error) {
	encodedFields := strictMalformedCardSplitEscaped(value, ';')
	if version == "4.0" {
		if len(encodedFields) != 5 {
			return nil, fmt.Errorf("N field count = %d, want 5", len(encodedFields))
		}
	} else if len(encodedFields) > 5 {
		return nil, fmt.Errorf("N field count = %d, want at most 5", len(encodedFields))
	}
	fields := make([][]string, len(encodedFields))
	for i, field := range encodedFields {
		for _, encoded := range strictMalformedCardSplitEscaped(field, ',') {
			decoded, err := strictMalformedCardText(encoded, version, true)
			if err != nil {
				return nil, err
			}
			fields[i] = append(fields[i], decoded)
		}
	}
	return fields, nil
}

func strictMalformedCardVerify(t *harness.T, label string, body []byte, fixture strictMalformedCardFixture) bool {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	for _, raw := range lines {
		if !utf8.Valid(raw) {
			t.Errorf("%s: logical content line is not valid UTF-8", label)
			return false
		}
	}
	if len(lines) < 4 || !strings.EqualFold(strings.TrimSpace(string(lines[0])), "BEGIN:VCARD") || !strings.EqualFold(strings.TrimSpace(string(lines[len(lines)-1])), "END:VCARD") {
		t.Errorf("%s: invalid VCARD structure", label)
		return false
	}
	valid := true
	if fixture.version == "4.0" && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(lines[1]))), "VERSION:") {
		t.Errorf("%s: VERSION is not immediately after BEGIN:VCARD", label)
		valid = false
	}
	properties := strictExtensionContentProperties(body)
	if len(properties) != 5 {
		t.Errorf("%s: semantic property count = %d, want 5", label, len(properties))
		valid = false
	}
	if count := strictExtensionComponentCount(body, "VCARD"); count != 1 {
		t.Errorf("%s: VCARD count = %d, want 1", label, count)
		valid = false
	}
	for _, expected := range []struct {
		name  string
		value string
	}{
		{name: "VERSION", value: fixture.version},
		{name: "UID", value: fixture.uid},
	} {
		selected := strictExtensionProperties(body, "VCARD", expected.name)
		if len(selected) != 1 || selected[0].Value != expected.value {
			t.Errorf("%s: %s = %+v, want exactly %q", label, expected.name, selected, expected.value)
			valid = false
		}
	}
	fns := strictExtensionProperties(body, "VCARD", "FN")
	if len(fns) != 1 {
		t.Errorf("%s: FN count = %d, want 1", label, len(fns))
		valid = false
	} else if fn, err := strictMalformedCardText(fns[0].Value, fixture.version, false); err != nil {
		t.Errorf("%s: invalid returned FN escaping: %v", label, err)
		valid = false
	} else if fn != fixture.fn {
		t.Errorf("%s: FN semantic value changed", label)
		valid = false
	}
	ns := strictExtensionProperties(body, "VCARD", "N")
	if len(ns) != 1 {
		t.Errorf("%s: N count = %d, want 1", label, len(ns))
		valid = false
	} else if fields, err := strictMalformedCardNValues(ns[0].Value, fixture.version); err != nil {
		t.Errorf("%s: invalid returned N value: %v", label, err)
		valid = false
	} else if !reflect.DeepEqual(fields, fixture.fields) {
		t.Errorf("%s: N structured fields changed: %v", label, fields)
		valid = false
	}
	photos := strictExtensionProperties(body, "VCARD", "PHOTO")
	if len(photos) != 1 {
		t.Errorf("%s: PHOTO count = %d, want 1", label, len(photos))
		valid = false
	} else if photo, err := strictPayloadCardBinary(strictPayloadProperty{name: "PHOTO", value: photos[0].Value, parameters: photos[0].Parameters}, fixture.version); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	} else if !bytes.Equal(photo, fixture.photo) {
		t.Errorf("%s: decoded PHOTO binary changed", label)
		valid = false
	}
	return valid
}

func strictMalformedCardRejection(t *harness.T, label string, resp *client.Response) bool {
	strictNoteStatus(t, label, resp)
	valid := true
	if resp.Status < 400 || resp.Status >= 600 {
		t.Errorf("%s: HTTP %d, want a 4xx/5xx rejection", label, resp.Status)
		valid = false
	}
	if strictExpectPrecondition(t, label, resp.Body, carddavNamespace, "valid-address-data") == nil {
		valid = false
	}
	return valid
}

func strictMalformedCardRunProbe(ctx context.Context, t *harness.T, addressbook string, probe strictMalformedCardProbe) error {
	version := probe.fixture.version
	label := "19e.13b " + probe.fixture.name
	createPath := fixtures.JoinPath(addressbook, probe.fixture.name+"-create.vcf")
	resp, err := strictMalformedCardPut(ctx, t, createPath, version, probe.body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" create", resp)
	created, err := strictPayloadCardGET(ctx, t, createPath, version)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" create GET", created)
	if created.Status != 404 {
		t.Errorf("%s create: target GET returned HTTP %d, want 404", label, created.Status)
	}
	overwritePath := fixtures.JoinPath(addressbook, probe.fixture.name+"-overwrite.vcf")
	baseline, err := strictMalformedCardPut(ctx, t, overwritePath, version, probe.fixture.body)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" baseline PUT", baseline, 200, 201, 204) {
		return fmt.Errorf("%s baseline PUT returned HTTP %d", label, baseline.Status)
	}
	resp, err = strictMalformedCardPut(ctx, t, overwritePath, version, probe.body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" overwrite", resp)
	stored, err := strictPayloadCardGET(ctx, t, overwritePath, version)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" overwrite GET", stored)
	if stored.Status != 200 {
		t.Errorf("%s overwrite: source GET returned HTTP %d, want 200", label, stored.Status)
	} else {
		strictMalformedCardVerify(t, label+" preserved baseline", stored.Body, probe.fixture)
	}
	return nil
}

func strictMalformedCardControl(ctx context.Context, t *harness.T, addressbook string, fixture strictMalformedCardFixture) error {
	label := "19e.13b valid control " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictMalformedCardPut(ctx, t, path, fixture.version, fixture.body)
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
	strictMalformedCardVerify(t, label+" semantic GET", stored.Body, fixture)
	strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body)
	return nil
}

func strictMalformedCardSplitControl(ctx context.Context, t *harness.T, addressbook string, fixture strictMalformedCardFixture) error {
	label := "19e.13b adaptive control " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictMalformedCardPut(ctx, t, path, fixture.version, fixture.body)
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
	valid := strictMalformedCardVerify(t, label+" semantic GET", stored.Body, fixture)
	if !strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body) {
		valid = false
	}
	if valid {
		t.Notef("%s: vCard 4 split input accepted and restored", label)
	}
	return nil
}

func strictRunMalformedCardDAV(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-malformed-carddav"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-malformed-carddav"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book malformed-payload fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book malformed-payload MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	uid := func(name string) string {
		return fmt.Sprintf("urn:caldavtest:malformed:%s:%x", name, t.Fixtures.RNG().Uint64())
	}
	for _, version := range versions {
		prefix := "v" + strings.ReplaceAll(version, ".", "")
		proper := strictMalformedCardBaseline(prefix+"-proper", version, uid(prefix+"-proper"))
		if err := strictMalformedCardControl(ctx, t, addressbook, proper); err != nil {
			return err
		}
		if version == "4.0" {
			split := strictMalformedCardSplitFixture(strictMalformedCardBaseline(prefix+"-split", version, uid(prefix+"-split")))
			if err := strictMalformedCardSplitControl(ctx, t, addressbook, split); err != nil {
				return err
			}
		}
		for _, probe := range strictMalformedCardProbes(version, uid) {
			if err := strictMalformedCardRunProbe(ctx, t, addressbook, probe); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictMalformedCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-malformed-carddav",
		Cases: []harness.Case{
			{
				ID: "19e.13b-carddav-malformed-payload", Group: "strict-malformed-carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunMalformedCardDAV,
			},
		},
	})
}
