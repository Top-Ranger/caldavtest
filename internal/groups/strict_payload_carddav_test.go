package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPayloadCardFake struct {
	*strictNonstandardCardFake
	transform     func([]byte) []byte
	variation     string
	splitReject   bool
	splitStatus   int
	storeRejected bool
	reportFault   string
}

type strictPayloadCardReferenceFilter struct {
	name  string
	match string
}

func strictPayloadReferenceCardUnescape(value, version string, compound bool) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\r' || value[i] == '\n' || value[i] == ',' || value[i] == ';' && (compound || version == "3.0") {
			return "", fmt.Errorf("unescaped control or delimiter %q", value[i])
		}
		if value[i] == ';' {
			decoded.WriteByte(';')
			continue
		}
		if value[i] != '\\' {
			decoded.WriteByte(value[i])
			continue
		}
		i++
		if i >= len(value) {
			return "", fmt.Errorf("trailing backslash")
		}
		switch value[i] {
		case '\\', ';', ',':
			decoded.WriteByte(value[i])
		case 'n', 'N':
			decoded.WriteByte('\n')
		default:
			return "", fmt.Errorf("invalid escape \\%c", value[i])
		}
	}
	return decoded.String(), nil
}

func strictPayloadReferenceCardN(value, version string) ([]string, error) {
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
	if len(encoded) != 5 {
		return nil, fmt.Errorf("N field count = %d", len(encoded))
	}
	fields := make([]string, 5)
	for i, field := range encoded {
		decoded, err := strictPayloadReferenceCardUnescape(field, version, true)
		if err != nil {
			return nil, err
		}
		fields[i] = decoded
	}
	return fields, nil
}

func strictPayloadReferenceCardBinary(property strictExtensionContentProperty, version string) ([]byte, error) {
	value := property.Value
	if version == "3.0" {
		if !strings.EqualFold(property.Parameters["ENCODING"], "b") || !strings.EqualFold(property.Parameters["TYPE"], "PNG") {
			return nil, fmt.Errorf("wrong vCard 3 PHOTO parameters")
		}
	} else {
		const prefix = "data:image/png;base64,"
		if len(value) < len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
			return nil, fmt.Errorf("wrong vCard 4 PHOTO URI")
		}
		value = value[len(prefix):]
	}
	return base64.StdEncoding.DecodeString(value)
}

func strictPayloadReferenceCardVerify(t *testing.T, fixture strictPayloadCardFixture) {
	t.Helper()
	properties := strictExtensionContentProperties(fixture.body)
	if len(properties) != 5 {
		t.Errorf("%s reference property count = %d, want 5", fixture.name, len(properties))
	}
	lines := ical.Unfold(string(fixture.body))
	if len(lines) < 3 || !strings.HasPrefix(strings.ToUpper(lines[1]), "VERSION:") {
		t.Errorf("%s VERSION is not second", fixture.name)
	}
	uids := strictPayloadReferenceNamed(fixture.body, "VCARD", "UID")
	if len(uids) != 1 || uids[0].Value != fixture.uid {
		t.Errorf("%s reference UID = %+v", fixture.name, uids)
	}
	fns := strictPayloadReferenceNamed(fixture.body, "VCARD", "FN")
	if len(fns) != 1 {
		t.Errorf("%s reference FN count = %d", fixture.name, len(fns))
	} else if fn, err := strictPayloadReferenceCardUnescape(fns[0].Value, fixture.version, false); err != nil || fn != fixture.fn {
		t.Errorf("%s reference FN = %q, err = %v", fixture.name, fn, err)
	}
	ns := strictPayloadReferenceNamed(fixture.body, "VCARD", "N")
	if len(ns) != 1 {
		t.Errorf("%s reference N count = %d", fixture.name, len(ns))
	} else if fields, err := strictPayloadReferenceCardN(ns[0].Value, fixture.version); err != nil || strings.Join(fields, "|") != strings.Join(fixture.fields, "|") {
		t.Errorf("%s reference N = %v, err = %v", fixture.name, fields, err)
	}
	photos := strictPayloadReferenceNamed(fixture.body, "VCARD", "PHOTO")
	if len(photos) != 1 {
		t.Errorf("%s reference PHOTO count = %d", fixture.name, len(photos))
	} else if photo, err := strictPayloadReferenceCardBinary(photos[0], fixture.version); err != nil || !bytes.Equal(photo, fixture.photo) || !bytes.HasPrefix(photo, []byte("\x89PNG\r\n\x1a\n")) {
		t.Errorf("%s reference PHOTO decoding failed, err = %v", fixture.name, err)
	}
}

func strictPayloadReferenceCardJoin(lines []string) []byte {
	return []byte(strings.Join(lines, "\r\n"))
}

func strictPayloadReferenceCardUnfolded(body []byte) []byte {
	return strictPayloadReferenceCardJoin(ical.Unfold(string(body)))
}

func strictPayloadReferenceCardFoldLine(line string, contiguous bool) []string {
	if !contiguous {
		if index := strings.Index(line, "🙂"); index >= 0 {
			lines := []string{line[:index+1]}
			line = line[index+1:]
			for len(line) > 0 {
				width := 23
				if width > len(line) {
					width = len(line)
				}
				lines = append(lines, " "+line[:width])
				line = line[width:]
			}
			return lines
		}
	}
	var lines []string
	for len(line) > 0 {
		width := 74
		if len(lines) == 0 {
			width = 75
		}
		if width > len(line) {
			width = len(line)
		}
		if contiguous && width < len(line) {
			for width > 0 && !utf8.RuneStart(line[width]) {
				width--
			}
		}
		chunk := line[:width]
		if len(lines) > 0 {
			chunk = " " + chunk
		}
		lines = append(lines, chunk)
		line = line[width:]
	}
	return lines
}

func strictPayloadReferenceCardNormalize(body []byte, variation string) []byte {
	if variation == "raw" {
		return body
	}
	lines := ical.Unfold(string(body))
	trailing := ""
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		trailing = lines[len(lines)-1]
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 4 {
		return body
	}
	middle := append([]string(nil), lines[2:len(lines)-1]...)
	if variation == "reordered" {
		for left, right := 0, len(middle)-1; left < right; left, right = left+1, right-1 {
			middle[left], middle[right] = middle[right], middle[left]
		}
		for i, line := range middle {
			if colon := strings.Index(line, ":"); colon >= 0 {
				middle[i] = strings.ToLower(line[:colon]) + line[colon:]
			}
		}
	}
	ordered := []string{lines[0], lines[1]}
	ordered = append(ordered, middle...)
	ordered = append(ordered, lines[len(lines)-1])
	if trailing != "" {
		ordered = append(ordered, trailing)
	}
	if variation == "unfolded" {
		return strictPayloadReferenceCardJoin(ordered)
	}
	var folded []string
	for _, line := range ordered {
		if line == "" {
			folded = append(folded, line)
			continue
		}
		folded = append(folded, strictPayloadReferenceCardFoldLine(line, variation != "split")...)
	}
	result := strictPayloadReferenceCardJoin(folded)
	if variation == "empty" {
		result = bytes.Replace(result, []byte("\r\n"), []byte("\r\n \r\n"), 1)
	}
	return result
}

func strictPayloadReferenceCardFN(body []byte, mutation string) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		if !strings.HasPrefix(strings.ToUpper(line), "FN:") {
			continue
		}
		switch mutation {
		case "change":
			lines[i] = "FN:Changed " + line[len("FN:"):]
		case "unescaped":
			lines[i] = strings.Replace(line, `\,`, `,`, 1)
		case "invalid-utf8":
			index := strings.Index(line, "🙂")
			if index >= 0 {
				lines[i] = line[:index] + string([]byte{0xff}) + line[index+len("🙂"):]
			}
		}
	}
	return strictPayloadReferenceCardJoin(lines)
}

func strictPayloadReferenceCardNMutation(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		if strings.HasPrefix(strings.ToUpper(line), "N:") {
			lines[i] = "N:Changed" + line[len("N:"):]
			break
		}
	}
	return strictPayloadReferenceCardJoin(lines)
}

func strictPayloadReferenceCardBinaryMutation(body []byte, mutation string) []byte {
	lines := ical.Unfold(string(body))
	version := strictFakeCardVersion(body)
	for i, line := range lines {
		if !strings.HasPrefix(strings.ToUpper(line), "PHOTO") {
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		prefix := parts[0]
		value := strings.Join(parts[1:], ":")
		base64Prefix := ""
		if version == "4.0" {
			const dataPrefix = "data:image/png;base64,"
			if strings.HasPrefix(value, dataPrefix) {
				base64Prefix = dataPrefix
				value = strings.TrimPrefix(value, dataPrefix)
			}
		}
		switch mutation {
		case "change":
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err == nil && len(decoded) > 0 {
				decoded[0] ^= 0xff
				value = base64.StdEncoding.EncodeToString(decoded)
			}
		case "invalid":
			value = "%%%"
		case "parameters":
			if version == "3.0" {
				prefix = strings.Replace(prefix, "ENCODING=b", "ENCODING=BASE64", 1)
			} else {
				prefix = "PHOTO;VALUE=BINARY"
			}
		}
		lines[i] = prefix + ":" + base64Prefix + value
	}
	return strictPayloadReferenceCardJoin(lines)
}

func strictPayloadReferenceCardHasSplit(body []byte) bool {
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if !utf8.Valid(line) {
			return true
		}
	}
	return false
}

func strictPayloadReferenceCardMatches(body []byte, filters []strictPayloadCardReferenceFilter, rawText bool) bool {
	if len(filters) == 0 {
		return false
	}
	version := strictFakeCardVersion(body)
	for _, filter := range filters {
		properties := strictPayloadReferenceNamed(body, "VCARD", filter.name)
		if len(properties) != 1 {
			return false
		}
		value := properties[0].Value
		if filter.name == "FN" && !rawText {
			decoded, err := strictPayloadReferenceCardUnescape(value, version, false)
			if err != nil {
				return false
			}
			value = decoded
		}
		if !strings.Contains(value, filter.match) {
			return false
		}
	}
	return true
}

func (f *strictPayloadCardFake) serveGET(w http.ResponseWriter, r *http.Request, path string) {
	if r.Header.Get("Accept") != "" {
		f.gets++
	}
	body, ok := f.objects[path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	version := strictFakeCardVersion(body)
	requested := "3.0"
	if accept := r.Header.Get("Accept"); accept != "" {
		_, parameters, err := mime.ParseMediaType(accept)
		if err == nil && parameters["version"] != "" {
			requested = parameters["version"]
		}
	}
	if requested != version {
		w.WriteHeader(403)
		return
	}
	if f.transform != nil {
		body = f.transform(body)
	}
	body = strictPayloadReferenceCardNormalize(body, f.variation)
	w.Header().Set("Content-Type", "text/vcard; version="+version)
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func (f *strictPayloadCardFake) serveReport(w http.ResponseWriter, r *http.Request, path string) {
	if !f.addressbooks[path] {
		w.WriteHeader(404)
		return
	}
	f.reports++
	if r.Header.Get("Depth") != "1" {
		f.depthErrors++
	}
	payload, _ := io.ReadAll(r.Body)
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var filters []strictPayloadCardReferenceFilter
	for _, property := range strictXMLDescendants(root, carddavNamespace, "prop-filter") {
		match := strictXMLDescendant(property, carddavNamespace, "text-match")
		if match == nil || !strings.EqualFold(strictXMLAttr(match, "", "collation"), "i;unicode-casemap") {
			w.WriteHeader(400)
			return
		}
		filters = append(filters, strictPayloadCardReferenceFilter{name: strings.ToUpper(strictXMLAttr(property, "", "name")), match: strictXMLText(match)})
	}
	var paths []string
	for objectPath := range f.objects {
		if strings.HasPrefix(objectPath, path+"/") {
			paths = append(paths, objectPath)
		}
	}
	sort.Strings(paths)
	var responses strings.Builder
	for _, objectPath := range paths {
		body := f.objects[objectPath]
		if f.reportFault == "drop-split" && strictPayloadReferenceCardHasSplit(body) {
			continue
		}
		if !strictPayloadReferenceCardMatches(body, filters, f.reportFault == "raw-text") {
			continue
		}
		version := strictFakeCardVersion(body)
		normalized := strictPayloadReferenceCardNormalize(body, "proper")
		_, _ = fmt.Fprintf(&responses, `<D:response><D:href> %s </D:href><D:propstat><D:prop><C:address-data content-type="text/vcard" version="%s">%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(objectPath), version, xmlEsc(string(normalized)))
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">%s</D:multistatus>`, responses.String())
}

func (f *strictPayloadCardFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "PUT":
		if f.splitReject {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if strictPayloadReferenceCardHasSplit(body) {
				f.puts++
				if f.storeRejected {
					f.objects[path] = append([]byte(nil), body...)
				}
				status := f.splitStatus
				if status == 0 {
					status = 403
				}
				w.WriteHeader(status)
				return
			}
		}
		f.strictNonstandardCardFake.ServeHTTP(w, r)
	case "GET":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.serveGET(w, r, path)
	case "REPORT":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.serveReport(w, r, path)
	default:
		f.strictNonstandardCardFake.ServeHTTP(w, r)
	}
}

func TestStrictPayloadCardFixtureReference(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		uid := "urn:caldavtest:payload:same-" + version
		proper := strictPayloadNewCardFixture("proper", version, uid, false)
		strictPayloadReferenceCardVerify(t, proper)
		for _, line := range bytes.Split(proper.body, []byte("\r\n")) {
			if len(line) > 75 || !utf8.Valid(line) {
				t.Errorf("vCard %s proper physical line length/UTF-8 = %d/%v", version, len(line), utf8.Valid(line))
			}
		}
		if version == "4.0" {
			split := strictPayloadNewCardFixture("split", version, uid, true)
			strictPayloadReferenceCardVerify(t, split)
			if !bytes.Equal(strictPayloadReferenceCardUnfolded(proper.body), strictPayloadReferenceCardUnfolded(split.body)) {
				t.Error("vCard 4 proper and split fixtures differ after unfolding")
			}
			if !strictPayloadReferenceCardHasSplit(split.body) {
				t.Error("vCard 4 split fixture has no UTF-8-splitting physical line")
			}
		}
		fixtures := strictPayloadCardFixtures(version, func(name string) string { return "urn:caldavtest:payload:" + name })
		want := 1
		if version == "4.0" {
			want = 2
		}
		if len(fixtures) != want {
			t.Errorf("vCard %s fixture count = %d, want %d", version, len(fixtures), want)
		}
		for _, fixture := range fixtures {
			strictPayloadReferenceCardVerify(t, fixture)
			if _, err := strictPayloadParseCardProperties(fixture.body); err != nil {
				t.Errorf("%s production parser: %v", fixture.name, err)
			}
		}
	}
}

func TestStrictPayloadCardOutputClassification(t *testing.T) {
	fixture := strictPayloadNewCardFixture("output", "4.0", "urn:caldavtest:payload:output", false)
	unicodeLine := []byte("FN:" + strings.Repeat("é", 40) + "\r\n")
	if longLines, _, _ := strictPayloadCardOutputIssues(unicodeLine, "3.0"); longLines != 0 {
		t.Error("vCard 3 characters were incorrectly counted as octets")
	}
	if longLines, _, _ := strictPayloadCardOutputIssues(unicodeLine, "4.0"); longLines == 0 {
		t.Error("vCard 4 octets were incorrectly counted as characters")
	}
	if longLines, _, _ := strictPayloadCardOutputIssues(strictPayloadReferenceCardNormalize(fixture.body, "unfolded"), "4.0"); longLines == 0 {
		t.Error("unfolded vCard output was not classified as overlong")
	}
	if _, invalid, _ := strictPayloadCardOutputIssues(strictPayloadReferenceCardNormalize(fixture.body, "split"), "4.0"); invalid == 0 {
		t.Error("byte-folded vCard output was not classified as UTF-8 splitting")
	}
	if _, _, empty := strictPayloadCardOutputIssues(strictPayloadReferenceCardNormalize(fixture.body, "empty"), "4.0"); empty == 0 {
		t.Error("empty vCard continuation was not classified")
	}
	if _, err := strictPayloadParseCardProperties(strictPayloadReferenceCardFN(fixture.body, "invalid-utf8")); err == nil {
		t.Error("invalid logical vCard UTF-8 was accepted")
	}
	if _, err := strictPayloadCardUnescape(`bad\:colon`, "4.0", false); err == nil {
		t.Error("escaped vCard COLON was accepted")
	}
}

func TestStrictPayloadCardXMLLineNormalization(t *testing.T) {
	fixture := strictPayloadNewCardFixture("xml-lf", "4.0", "urn:caldavtest:payload:xml-lf", false)
	xmlNormalized := []byte(strings.ReplaceAll(string(fixture.body), "\r\n", "\n"))
	if strictPayloadCardVerify(&harness.T{}, "test", xmlNormalized, fixture) {
		t.Error("direct GET parser accepted bare-LF vCard data")
	}
	if !strictPayloadCardVerifyXML(&harness.T{}, "test", xmlNormalized, fixture) {
		t.Error("XML-normalized REPORT vCard data was rejected")
	}
	mutated := bytes.Replace(xmlNormalized, []byte("UID:"+fixture.uid), []byte("UID:urn:caldavtest:payload:changed"), 1)
	if strictPayloadCardVerifyXML(&harness.T{}, "test", mutated, fixture) {
		t.Error("XML normalization hid a changed UID")
	}
}

func runStrictPayloadCardFakeCase(t *testing.T, setups ...func(*strictPayloadCardFake)) (*strictPayloadCardFake, []harness.Result) {
	t.Helper()
	fake := &strictPayloadCardFake{strictNonstandardCardFake: newStrictNonstandardCardFake()}
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictPayloadCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"19e.12b-carddav-payload-semantics"})
	return fake, results.Snapshot()
}

func TestStrictPayloadCardEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictPayloadCardFake)
		want        harness.Status
		wantPuts    int
		wantGets    int
		wantReports int
		wantDetails []string
	}{
		{name: "both versions with split input restored", want: harness.StatusPass, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"split input accepted and restored"}},
		{name: "vCard 3 only default advertisement", setup: func(fake *strictPayloadCardFake) {
			fake.propertyPresent = false
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, wantPuts: 1, wantGets: 1, wantReports: 2},
		{name: "vCard 4 only advertisement", setup: func(fake *strictPayloadCardFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, wantPuts: 2, wantGets: 2, wantReports: 4, wantDetails: []string{"split input accepted and restored"}},
		{name: "split input rejection is adaptive SHOULD note", setup: func(fake *strictPayloadCardFake) {
			fake.splitReject = true
		}, want: harness.StatusPass, wantPuts: 3, wantGets: 3, wantReports: 4, wantDetails: []string{"split input rejected with HTTP 403"}},
		{name: "reordered lowercase output", setup: func(fake *strictPayloadCardFake) {
			fake.variation = "reordered"
		}, want: harness.StatusPass, wantPuts: 3, wantGets: 3, wantReports: 6},
		{name: "overlong output is SHOULD note", setup: func(fake *strictPayloadCardFake) {
			fake.variation = "unfolded"
		}, want: harness.StatusPass, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"longer than 75 octets"}},
		{name: "raw split vCard 4 output fails MUST", setup: func(fake *strictPayloadCardFake) {
			fake.variation = "raw"
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"split or invalidate UTF-8"}},
		{name: "empty vCard 4 continuation fails MUST", setup: func(fake *strictPayloadCardFake) {
			fake.variation = "empty"
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"empty folded lines"}},
		{name: "proper storage rejection fails", setup: func(fake *strictPayloadCardFake) {
			fake.fault = "reject-storage"
		}, want: harness.StatusFail, wantPuts: 1, wantDetails: []string{"folded-v30 PUT returned HTTP 403"}},
		{name: "FN mutation fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardFN(body, "change") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"FN semantic value changed"}},
		{name: "structured N mutation fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = strictPayloadReferenceCardNMutation
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"N structured fields changed"}},
		{name: "unescaped FN delimiter fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardFN(body, "unescaped") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"invalid returned FN escaping"}},
		{name: "binary mutation fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardBinaryMutation(body, "change") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"decoded PHOTO binary changed"}},
		{name: "invalid binary base64 fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardBinaryMutation(body, "invalid") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"base64"}},
		{name: "wrong version binary parameters fail", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardBinaryMutation(body, "parameters") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"vCard 3 PHOTO requires", "vCard 4 PHOTO must use a URI value"}},
		{name: "invalid logical UTF-8 fails", setup: func(fake *strictPayloadCardFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceCardFN(body, "invalid-utf8") }
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 6, wantDetails: []string{"logical content line is not valid UTF-8"}},
		{name: "opaque split REPORT matching fails", setup: func(fake *strictPayloadCardFake) {
			fake.reportFault = "drop-split"
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 5, wantDetails: []string{"split-utf8-v40 unicode REPORT"}},
		{name: "raw escaped FN REPORT matching fails", setup: func(fake *strictPayloadCardFake) {
			fake.reportFault = "raw-text"
		}, want: harness.StatusFail, wantPuts: 1, wantGets: 1, wantReports: 2, wantDetails: []string{"folded-v30 escaped REPORT"}},
		{name: "stored split rejection fails", setup: func(fake *strictPayloadCardFake) {
			fake.splitReject = true
			fake.storeRejected = true
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 3, wantReports: 4, wantDetails: []string{"split-utf8-v40 rejected GET returned HTTP 200"}},
		{name: "split rejection server error fails", setup: func(fake *strictPayloadCardFake) {
			fake.splitReject = true
			fake.splitStatus = 500
		}, want: harness.StatusFail, wantPuts: 3, wantGets: 2, wantReports: 4, wantDetails: []string{"want 2xx or adaptive 4xx"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictPayloadCardFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictPayloadCardFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("payload CardDAV result = %+v, want %s", items, profile.want)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("result detail %q does not contain %q", items[0].Detail, detail)
				}
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.reports != profile.wantReports {
				t.Errorf("PUT/GET/REPORT = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, profile.wantPuts, profile.wantGets, profile.wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("payload CardDAV fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}

func TestStrictPayloadCardReportBodyRequiresAllFilters(t *testing.T) {
	body := strictPayloadCardReportBody(strictPayloadCardFixture{version: "4.0", uid: "card-1"}, "Example")
	if !bytes.Contains(body, []byte(`<C:filter test="allof">`)) {
		t.Fatalf("REPORT filter does not require every property filter: %s", body)
	}
}
