package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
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

type strictPayloadCalendarFake struct {
	*strictCalendarDataFake
	transform   func([]byte) []byte
	reports     int
	reportFault string
}

type strictPayloadReferenceFilter struct {
	name  string
	match string
}

func strictPayloadReferenceNamed(body []byte, component, name string) []strictExtensionContentProperty {
	var selected []strictExtensionContentProperty
	for _, property := range strictExtensionContentProperties(body) {
		if len(property.Components) > 0 && property.Components[len(property.Components)-1] == component && property.Name == name {
			selected = append(selected, property)
		}
	}
	return selected
}

func strictPayloadReferenceUnescape(value string) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\r' || value[i] == '\n' || value[i] == ',' || value[i] == ';' {
			return "", fmt.Errorf("unescaped control or delimiter %q", value[i])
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

func strictPayloadReferenceVerify(t *testing.T, fixture strictPayloadCalendarFixture) {
	t.Helper()
	properties := strictExtensionContentProperties(fixture.body)
	if len(properties) != 8 {
		t.Errorf("%s reference property count = %d, want 8", fixture.name, len(properties))
	}
	uids := strictPayloadReferenceNamed(fixture.body, "VEVENT", "UID")
	if len(uids) != 1 || uids[0].Value != fixture.uid {
		t.Errorf("%s reference UID = %+v", fixture.name, uids)
	}
	summaries := strictPayloadReferenceNamed(fixture.body, "VEVENT", "SUMMARY")
	if len(summaries) != 1 {
		t.Errorf("%s reference SUMMARY count = %d", fixture.name, len(summaries))
	} else {
		if !strings.Contains(summaries[0].Value, `\,`) || !strings.Contains(summaries[0].Value, `\;`) || !strings.Contains(summaries[0].Value, `\\`) || !strings.Contains(summaries[0].Value, `\n`) {
			t.Errorf("%s reference SUMMARY does not exercise all TEXT escapes: %q", fixture.name, summaries[0].Value)
		}
		decoded, err := strictPayloadReferenceUnescape(summaries[0].Value)
		if err != nil {
			t.Errorf("%s reference SUMMARY: %v", fixture.name, err)
		} else if decoded != fixture.summary {
			t.Errorf("%s reference SUMMARY semantic mismatch", fixture.name)
		} else if !strings.Contains(decoded, "Σ") || !strings.Contains(decoded, "完成") || !strings.Contains(decoded, "🙂") {
			t.Errorf("%s reference SUMMARY lacks two-, three-, or four-octet characters", fixture.name)
		}
	}
	attachments := strictPayloadReferenceNamed(fixture.body, "VEVENT", "ATTACH")
	if len(attachments) != 1 {
		t.Errorf("%s reference ATTACH count = %d", fixture.name, len(attachments))
	} else {
		decoded, err := base64.StdEncoding.DecodeString(attachments[0].Value)
		if err != nil {
			t.Errorf("%s reference ATTACH: %v", fixture.name, err)
		} else if !bytes.Equal(decoded, fixture.binary) {
			t.Errorf("%s reference decoded binary mismatch", fixture.name)
		}
	}
}

func strictPayloadReferenceJoin(lines []string) []byte {
	return []byte(strings.Join(lines, "\r\n"))
}

func strictPayloadReferenceUnfolded(body []byte) []byte {
	return strictPayloadReferenceJoin(ical.Unfold(string(body)))
}

func strictPayloadReferenceFoldBytes(body []byte) []byte {
	var output []string
	for _, line := range ical.Unfold(string(body)) {
		if line == "" {
			output = append(output, line)
			continue
		}
		chunks := 0
		for len(line) > 0 {
			width := 24
			if width > len(line) {
				width = len(line)
			}
			chunk := line[:width]
			if chunks > 0 {
				chunk = " " + chunk
			}
			output = append(output, chunk)
			chunks++
			line = line[width:]
		}
	}
	return strictPayloadReferenceJoin(output)
}

func strictPayloadReferenceSummary(body []byte, mutation string) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		if !strings.HasPrefix(strings.ToUpper(line), "SUMMARY:") {
			continue
		}
		switch mutation {
		case "change":
			lines[i] = "SUMMARY:Changed " + line[len("SUMMARY:"):]
		case "unescaped":
			lines[i] = strings.Replace(line, `\,`, `,`, 1)
		case "lower":
			lines[i] = "summary" + line[len("SUMMARY"):]
		}
	}
	return strictPayloadReferenceJoin(lines)
}

func strictPayloadReferenceBinary(body []byte, mutation string) []byte {
	lines := ical.Unfold(string(body))
	var output []string
	for _, line := range lines {
		if !strings.HasPrefix(strings.ToUpper(line), "ATTACH;") {
			if mutation != "drop" || !strings.HasPrefix(strings.ToUpper(line), "ATTACH") {
				output = append(output, line)
			}
			continue
		}
		if mutation == "drop" {
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		value := strings.Join(parts[1:], ":")
		switch mutation {
		case "change":
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err == nil && len(decoded) > 0 {
				decoded[0] ^= 0xff
				value = base64.StdEncoding.EncodeToString(decoded)
			}
		case "invalid":
			value = "%%%"
		case "lower":
			parts[0] = strings.ToLower(parts[0])
		}
		output = append(output, parts[0]+":"+value)
	}
	return strictPayloadReferenceJoin(output)
}

func strictPayloadReferenceLowercase(body []byte) []byte {
	body = strictPayloadReferenceSummary(body, "lower")
	return strictPayloadReferenceBinary(body, "lower")
}

func strictPayloadReferenceInvalidUTF8(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		index := strings.Index(line, "🙂")
		if index >= 0 {
			lines[i] = line[:index] + string([]byte{0xff}) + line[index+len("🙂"):]
			break
		}
	}
	return strictPayloadReferenceJoin(lines)
}

func strictPayloadReferenceRejectSplit(body []byte) string {
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if !utf8.Valid(line) {
			return "valid-calendar-data"
		}
	}
	return ""
}

func strictPayloadReferenceMatches(body []byte, filters []strictPayloadReferenceFilter, rawText bool) bool {
	if len(filters) == 0 {
		return false
	}
	for _, filter := range filters {
		properties := strictPayloadReferenceNamed(body, "VEVENT", filter.name)
		if len(properties) != 1 {
			return false
		}
		value := properties[0].Value
		if filter.name == "SUMMARY" && !rawText {
			decoded, err := strictPayloadReferenceUnescape(value)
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

func (f *strictPayloadCalendarFake) serveReport(w http.ResponseWriter, r *http.Request, path string) {
	if f.calendars[path] == nil {
		w.WriteHeader(404)
		return
	}
	f.reports++
	payload, _ := io.ReadAll(r.Body)
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var filters []strictPayloadReferenceFilter
	for _, property := range strictXMLDescendants(root, caldavNamespace, "prop-filter") {
		match := strictXMLDescendant(property, caldavNamespace, "text-match")
		if match == nil || !strings.EqualFold(strictXMLAttr(match, "", "collation"), "i;octet") {
			w.WriteHeader(400)
			return
		}
		filters = append(filters, strictPayloadReferenceFilter{name: strings.ToUpper(strictXMLAttr(property, "", "name")), match: strictXMLText(match)})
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
		if f.reportFault == "drop-split-match" && strictPayloadReferenceRejectSplit(body) != "" {
			continue
		}
		if !strictPayloadReferenceMatches(body, filters, f.reportFault == "raw-text") {
			continue
		}
		normalized := strictPayloadReferenceUnfolded(body)
		_, _ = fmt.Fprintf(&responses, `<D:response><D:href> %s </D:href><D:propstat><D:prop><C:calendar-data>%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(objectPath), xmlEsc(string(normalized)))
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">%s</D:multistatus>`, responses.String())
}

func (f *strictPayloadCalendarFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method == "REPORT" {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.serveReport(w, r, path)
		return
	}
	if r.Method != "GET" || f.transform == nil {
		f.strictCalendarDataFake.ServeHTTP(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	body, ok := f.objects[path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	body = f.transform(body)
	if f.responseVariations {
		serialized := strictFakeCalendarSerialize(strictFakeCalendarParse(body), true)
		body = []byte(strictFakeCalendarFold(strings.TrimSuffix(serialized, "\r\n")))
	}
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func TestStrictPayloadCalendarFixtureReference(t *testing.T) {
	uid := "urn:caldavtest:payload:same"
	proper := strictPayloadNewCalendarFixture("proper", uid, false)
	split := strictPayloadNewCalendarFixture("split", uid, true)
	strictPayloadReferenceVerify(t, proper)
	strictPayloadReferenceVerify(t, split)
	if !bytes.Equal(strictPayloadReferenceUnfolded(proper.body), strictPayloadReferenceUnfolded(split.body)) {
		t.Fatal("proper and UTF-8-split fixtures differ after unfolding")
	}
	for _, line := range bytes.Split(proper.body, []byte("\r\n")) {
		if len(line) > 75 || !utf8.Valid(line) {
			t.Errorf("proper physical line length/UTF-8 = %d/%v", len(line), utf8.Valid(line))
		}
	}
	if longLines, invalid := strictPayloadCalendarOutputIssues(proper.body); longLines != 0 || invalid != 0 {
		t.Errorf("proper output issues = %d long, %d invalid UTF-8", longLines, invalid)
	}
	if longLines, invalid := strictPayloadCalendarOutputIssues(split.body); longLines != 0 || invalid == 0 {
		t.Errorf("split output issues = %d long, %d invalid UTF-8, want no long lines and an invalid fold", longLines, invalid)
	}
	fixtures := strictPayloadCalendarFixtures(func(name string) string { return "urn:caldavtest:payload:" + name })
	if len(fixtures) != 2 || fixtures[0].name != "folded-semantic" || fixtures[1].name != "split-utf8" {
		t.Fatalf("calendar fixtures = %+v", fixtures)
	}
	for _, fixture := range fixtures {
		strictPayloadReferenceVerify(t, fixture)
		if _, err := strictPayloadParseProperties(fixture.body); err != nil {
			t.Errorf("%s production parser: %v", fixture.name, err)
		}
	}
}

func TestStrictPayloadCalendarOutputClassification(t *testing.T) {
	fixture := strictPayloadNewCalendarFixture("output", "urn:caldavtest:payload:output", false)
	if longLines, _ := strictPayloadCalendarOutputIssues(strictPayloadReferenceUnfolded(fixture.body)); longLines == 0 {
		t.Error("unfolded output was not classified as overlong")
	}
	if _, invalid := strictPayloadCalendarOutputIssues(strictPayloadReferenceFoldBytes(fixture.body)); invalid == 0 {
		t.Error("byte-folded output was not classified as UTF-8 splitting")
	}
	if _, err := strictPayloadParseProperties(strictPayloadReferenceInvalidUTF8(fixture.body)); err == nil {
		t.Error("invalid logical UTF-8 was accepted")
	}
	if _, err := strictPayloadUnescapeText(`bad\:colon`); err == nil {
		t.Error("escaped COLON was accepted")
	}
	if _, err := strictPayloadUnescapeText(`bad\qescape`); err == nil {
		t.Error("unknown TEXT escape was accepted")
	}
}

func TestStrictPayloadCalendarXMLLineNormalization(t *testing.T) {
	fixture := strictPayloadNewCalendarFixture("xml-lf", "xml-lf@caldavtest.local", false)
	xmlNormalized := []byte(strings.ReplaceAll(string(fixture.body), "\r\n", "\n"))
	if strictPayloadVerifyCalendar(&harness.T{}, "test", xmlNormalized, fixture) {
		t.Error("direct GET parser accepted bare-LF calendar data")
	}
	if !strictPayloadVerifyCalendarXML(&harness.T{}, "test", xmlNormalized, fixture) {
		t.Error("XML-normalized REPORT calendar data was rejected")
	}
	mutated := bytes.Replace(xmlNormalized, []byte("DTSTART:20260601T100000Z"), []byte("DTSTART:20260601T110000Z"), 1)
	if strictPayloadVerifyCalendarXML(&harness.T{}, "test", mutated, fixture) {
		t.Error("XML normalization hid a changed DTSTART")
	}
}

func runStrictPayloadCalendarFakeCase(t *testing.T, setups ...func(*strictPayloadCalendarFake)) (*strictPayloadCalendarFake, []harness.Result) {
	t.Helper()
	fake := &strictPayloadCalendarFake{strictCalendarDataFake: newStrictCalendarDataFake()}
	fake.componentMode = "absent"
	fake.validate = func([]byte) string { return "" }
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
		DAVTokens: map[string]bool{"calendar-access": true}, Allow: map[string]bool{"MKCALENDAR": true},
		HasCalendar: true, CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictPayloadCalendar(runner)
	runner.RunSelected(context.Background(), []string{"19e.12a-calendar-payload-semantics"})
	return fake, results.Snapshot()
}

func TestStrictPayloadCalendarEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictPayloadCalendarFake)
		want        harness.Status
		wantPuts    int
		wantReports int
		wantDetails []string
	}{
		{name: "compliant raw storage with SHOULD note", want: harness.StatusPass, wantPuts: 2, wantReports: 6, wantDetails: []string{"split or invalid UTF-8"}},
		{name: "folded reordered and lowercase output", setup: func(fake *strictPayloadCalendarFake) {
			fake.responseVariations = true
			fake.transform = strictPayloadReferenceLowercase
		}, want: harness.StatusPass, wantPuts: 2, wantReports: 6, wantDetails: []string{"split or invalid UTF-8"}},
		{name: "overlong output is SHOULD note", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = strictPayloadReferenceUnfolded
		}, want: harness.StatusPass, wantPuts: 2, wantReports: 6, wantDetails: []string{"longer than 75 octets"}},
		{name: "UTF-8 splitting output is SHOULD note", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = strictPayloadReferenceFoldBytes
		}, want: harness.StatusPass, wantPuts: 2, wantReports: 6, wantDetails: []string{"split or invalid UTF-8"}},
		{name: "split UTF-8 input rejection fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.validate = strictPayloadReferenceRejectSplit
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 3, wantDetails: []string{"split-utf8 PUT returned HTTP 403"}},
		{name: "initial valid input rejection fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetails: []string{"folded-semantic PUT returned HTTP 403"}},
		{name: "opaque split UTF-8 REPORT matching fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.reportFault = "drop-split-match"
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 4, wantDetails: []string{"split-utf8 unicode REPORT"}},
		{name: "raw escaped TEXT REPORT matching fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.reportFault = "raw-text"
		}, want: harness.StatusFail, wantPuts: 1, wantReports: 2, wantDetails: []string{"folded-semantic escaped-delimiters REPORT"}},
		{name: "text mutation fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceSummary(body, "change") }
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"SUMMARY semantic value changed"}},
		{name: "unescaped delimiter output fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceSummary(body, "unescaped") }
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"invalid returned SUMMARY escaping"}},
		{name: "binary mutation fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceBinary(body, "change") }
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"decoded ATTACH binary changed"}},
		{name: "invalid base64 output fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceBinary(body, "invalid") }
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"invalid ATTACH base64"}},
		{name: "dropped binary property fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = func(body []byte) []byte { return strictPayloadReferenceBinary(body, "drop") }
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"ATTACH count = 0"}},
		{name: "invalid logical UTF-8 fails", setup: func(fake *strictPayloadCalendarFake) {
			fake.transform = strictPayloadReferenceInvalidUTF8
		}, want: harness.StatusFail, wantPuts: 2, wantReports: 6, wantDetails: []string{"logical content line is not valid UTF-8"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictPayloadCalendarFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictPayloadCalendarFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("payload calendar result = %+v, want %s", items, profile.want)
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
			if fake.puts != profile.wantPuts {
				t.Errorf("PUTs = %d, want %d", fake.puts, profile.wantPuts)
			}
			if fake.reports != profile.wantReports {
				t.Errorf("REPORTs = %d, want %d", fake.reports, profile.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("payload calendar fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
