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
	"reflect"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictMalformedCardReferenceText(value, version string, compound bool) error {
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\r', '\n', ',':
			return fmt.Errorf("unescaped control or comma")
		case ';':
			if compound || version == "3.0" {
				return fmt.Errorf("unescaped semicolon")
			}
		case '\\':
			i++
			if i >= len(value) {
				return fmt.Errorf("trailing backslash")
			}
			switch value[i] {
			case '\\', ';', ',', 'n', 'N':
			default:
				return fmt.Errorf("invalid escape")
			}
		}
	}
	return nil
}

func strictMalformedCardReferenceSplit(value string, separator byte) []string {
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

func strictMalformedCardReferenceN(value, version string) error {
	fields := strictMalformedCardReferenceSplit(value, ';')
	if version == "4.0" && len(fields) != 5 || version == "3.0" && len(fields) > 5 {
		return fmt.Errorf("N field count = %d", len(fields))
	}
	for _, field := range fields {
		for _, item := range strictMalformedCardReferenceSplit(field, ',') {
			if err := strictMalformedCardReferenceText(item, version, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func strictMalformedCardReferenceLogical(body []byte, version string) ([][]byte, string) {
	if len(body) > 0 && (body[0] == ' ' || body[0] == '\t') {
		return nil, "fold/orphan"
	}
	for i, value := range body {
		if value == '\n' && (i == 0 || body[i-1] != '\r') {
			return nil, "line/endings"
		}
	}
	physical := bytes.Split(body, []byte("\r\n"))
	for i, line := range physical {
		if i == 0 && len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			return nil, "fold/orphan"
		}
		if version == "4.0" && len(line) == 1 && (line[0] == ' ' || line[0] == '\t') {
			return nil, "fold/empty"
		}
	}
	var logical [][]byte
	for i, line := range physical {
		if i == len(physical)-1 && len(line) == 0 {
			continue
		}
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			if len(logical) == 0 {
				return nil, "fold/orphan"
			}
			logical[len(logical)-1] = append(logical[len(logical)-1], line[1:]...)
			continue
		}
		if len(line) == 0 {
			return nil, "structure"
		}
		logical = append(logical, append([]byte(nil), line...))
	}
	return logical, ""
}

func strictMalformedCardReference(body []byte, version string) []string {
	logical, category := strictMalformedCardReferenceLogical(body, version)
	if category != "" {
		return []string{category}
	}
	for _, line := range logical {
		if !utf8.Valid(line) {
			return []string{"utf8/logical"}
		}
	}
	if len(logical) < 4 || !strings.EqualFold(strings.TrimSpace(string(logical[0])), "BEGIN:VCARD") || !strings.EqualFold(strings.TrimSpace(string(logical[len(logical)-1])), "END:VCARD") {
		return []string{"structure"}
	}
	if version == "4.0" && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(logical[1]))), "VERSION:") {
		return []string{"structure"}
	}
	properties := map[string][]string{}
	for _, raw := range logical[1 : len(logical)-1] {
		line := string(raw)
		colon := strings.Index(line, ":")
		if colon <= 0 {
			return []string{"structure"}
		}
		name := line[:colon]
		if semicolon := strings.Index(name, ";"); semicolon >= 0 {
			name = name[:semicolon]
		}
		name = strings.ToUpper(strings.TrimSpace(name))
		if name == "" {
			return []string{"structure"}
		}
		properties[name] = append(properties[name], line[colon+1:])
	}
	if len(properties) != 5 {
		return []string{"structure"}
	}
	for _, name := range []string{"VERSION", "UID", "FN", "N", "PHOTO"} {
		if len(properties[name]) != 1 {
			return []string{"structure"}
		}
	}
	if properties["VERSION"][0] != version {
		return []string{"structure"}
	}
	if err := strictMalformedCardReferenceText(properties["FN"][0], version, false); err != nil {
		return []string{"text/escape"}
	}
	if err := strictMalformedCardReferenceN(properties["N"][0], version); err != nil {
		return []string{"structure/delimiter"}
	}
	binary := properties["PHOTO"][0]
	if version == "4.0" {
		const prefix = "data:image/png;base64,"
		if !strings.HasPrefix(binary, prefix) {
			return []string{"binary"}
		}
		binary = strings.TrimPrefix(binary, prefix)
	}
	if _, err := base64.StdEncoding.DecodeString(binary); err != nil {
		return []string{"binary"}
	}
	return nil
}

func strictMalformedCardReferencePrecondition(body []byte, version string) string {
	if len(strictMalformedCardReference(body, version)) != 0 {
		return "valid-address-data"
	}
	return ""
}

func strictMalformedCardReferenceAccept(category string) func([]byte, string) string {
	return func(body []byte, version string) string {
		for _, violation := range strictMalformedCardReference(body, version) {
			if violation != category {
				return "valid-address-data"
			}
		}
		return ""
	}
}

func strictMalformedCardReferencePhysicalSplit(body []byte) bool {
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if !utf8.Valid(line) {
			return true
		}
	}
	return false
}

func strictMalformedCardReferenceFold(line string) []string {
	var lines []string
	for len(line) > 0 {
		width := 74
		if len(lines) == 0 {
			width = 75
		}
		if width > len(line) {
			width = len(line)
		}
		if width < len(line) {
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

func strictMalformedCardReferenceNormalize(body []byte, version string) []byte {
	logical, category := strictMalformedCardReferenceLogical(body, version)
	if category != "" {
		return body
	}
	lines := make([]string, len(logical))
	for i, line := range logical {
		lines[i] = string(line)
	}
	start := 2
	if version == "3.0" {
		start = 1
	}
	for left, right := start, len(lines)-2; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	for i := start; i < len(lines)-1; i++ {
		if colon := strings.Index(lines[i], ":"); colon >= 0 {
			lines[i] = strings.ToLower(lines[i][:colon]) + lines[i][colon:]
		}
	}
	var physical []string
	for _, line := range lines {
		physical = append(physical, strictMalformedCardReferenceFold(line)...)
	}
	return []byte(strings.Join(physical, "\r\n") + "\r\n")
}

func TestStrictMalformedCardProbeReference(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		uid := func(name string) string { return "urn:caldavtest:malformed:" + version + ":" + name }
		proper := strictMalformedCardBaseline("proper", version, uid("proper"))
		if violations := strictMalformedCardReference(proper.body, version); len(violations) != 0 {
			t.Errorf("vCard %s proper violations = %v", version, violations)
		}
		if !bytes.Contains(proper.body, []byte("Given,Second")) {
			t.Errorf("vCard %s proper fixture has no structured list comma", version)
		}
		if version == "3.0" && !bytes.Contains(proper.body, []byte(`Summary\; West`)) {
			t.Error("vCard 3 proper fixture does not escape FN semicolon")
		}
		if version == "4.0" && !bytes.Contains(proper.body, []byte("Summary; West")) {
			t.Error("vCard 4 proper fixture does not exercise an unescaped FN semicolon")
		}
		for _, line := range bytes.Split(proper.body, []byte("\r\n")) {
			if len(line) > 75 || !utf8.Valid(line) {
				t.Errorf("vCard %s proper physical line length/UTF-8 = %d/%v", version, len(line), utf8.Valid(line))
			}
		}
		probes := strictMalformedCardProbes(version, uid)
		if len(probes) != 15 {
			t.Errorf("vCard %s probe count = %d, want 15", version, len(probes))
		}
		seen := map[string]bool{}
		for _, probe := range probes {
			if seen[probe.fixture.name] {
				t.Errorf("duplicate probe %q", probe.fixture.name)
			}
			seen[probe.fixture.name] = true
			if bytes.Equal(probe.body, probe.fixture.body) {
				t.Errorf("%s invalid body equals baseline", probe.fixture.name)
			}
			if violations := strictMalformedCardReference(probe.body, version); len(violations) != 1 || violations[0] != probe.category {
				t.Errorf("%s violations = %v, want %q", probe.fixture.name, violations, probe.category)
			}
			if violations := strictMalformedCardReference(probe.fixture.body, version); len(violations) != 0 {
				t.Errorf("%s baseline violations = %v", probe.fixture.name, violations)
			}
		}
		if version == "4.0" {
			split := strictMalformedCardSplitFixture(proper)
			if violations := strictMalformedCardReference(split.body, version); len(violations) != 0 {
				t.Errorf("restorable split violations = %v", violations)
			}
			if !strictMalformedCardReferencePhysicalSplit(split.body) {
				t.Error("restorable split has no physical UTF-8 split")
			}
			properLogical, properCategory := strictMalformedCardReferenceLogical(proper.body, version)
			splitLogical, splitCategory := strictMalformedCardReferenceLogical(split.body, version)
			if properCategory != "" || splitCategory != "" || !reflect.DeepEqual(properLogical, splitLogical) {
				t.Errorf("split unfolding differs: categories %q/%q", properCategory, splitCategory)
			}
		}
	}
}

func TestStrictMalformedCardStructuredValues(t *testing.T) {
	value := `Family\;West;Given,Second;完成;;`
	want := [][]string{{"Family;West"}, {"Given", "Second"}, {"完成"}, {""}, {""}}
	for _, version := range []string{"3.0", "4.0"} {
		fields, err := strictMalformedCardNValues(value, version)
		if err != nil || !reflect.DeepEqual(fields, want) {
			t.Errorf("vCard %s N fields = %v, err = %v", version, fields, err)
		}
		if err := strictMalformedCardReferenceN(value, version); err != nil {
			t.Errorf("vCard %s reference N: %v", version, err)
		}
	}
	if err := strictMalformedCardReferenceText(`Bad;Semicolon`, "4.0", false); err != nil {
		t.Errorf("vCard 4 non-compound semicolon rejected: %v", err)
	}
	if err := strictMalformedCardReferenceText(`Bad;Semicolon`, "3.0", false); err == nil {
		t.Error("vCard 3 unescaped FN semicolon accepted")
	}
}

func TestStrictMalformedCardNFieldCountRespectsVersion(t *testing.T) {
	if err := strictMalformedCardReferenceN("Too;Few;;", "3.0"); err != nil {
		t.Errorf("vCard 3 four-field N rejected: %v", err)
	}
	if err := strictMalformedCardReferenceN("A;B;C;D;E;F", "3.0"); err == nil {
		t.Error("vCard 3 six-field N accepted")
	}
	if err := strictMalformedCardReferenceN("Too;Few;;", "4.0"); err == nil {
		t.Error("vCard 4 four-field N accepted")
	}
	for _, version := range []string{"3.0", "4.0"} {
		uid := func(name string) string { return name }
		for _, probe := range strictMalformedCardProbes(version, uid) {
			if !strings.HasSuffix(probe.fixture.name, "n-field-count") {
				continue
			}
			want := "N:Too;Few;;"
			if version == "3.0" {
				want = "N:A;B;C;D;E;F"
			}
			if !bytes.Contains(probe.body, []byte(want+"\r\n")) {
				t.Errorf("vCard %s N field probe does not contain %q", version, want)
			}
		}
	}
}

type strictMalformedCardFake struct {
	mu                sync.Mutex
	addressbooks      map[string]bool
	objects           map[string][]byte
	versions          map[string]bool
	propertyPresent   bool
	validate          func([]byte, string) string
	errorStatus       int
	errorPrecondition string
	omitPrecondition  bool
	acceptInvalid     bool
	storeInvalid      bool
	mutateOverwrite   bool
	normalize         bool
	rejectSplit       bool
	splitStatus       int
	storeRejected     bool
	puts              int
	gets              int
}

func newStrictMalformedCardFake() *strictMalformedCardFake {
	return &strictMalformedCardFake{
		addressbooks: map[string]bool{}, objects: map[string][]byte{},
		versions: map[string]bool{"3.0": true, "4.0": true}, propertyPresent: true,
		validate: strictMalformedCardReferencePrecondition, errorPrecondition: "valid-address-data",
	}
}

func strictMalformedCardFakeVersion(body []byte) string {
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if strings.HasPrefix(string(line), "VERSION:") {
			return strings.TrimSpace(string(line[len("VERSION:"):]))
		}
	}
	return ""
}

func (f *strictMalformedCardFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
	code := 200
	if !f.propertyPresent {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if code == 200 {
		for _, version := range []string{"3.0", "4.0"} {
			if f.versions[version] {
				_, _ = fmt.Fprintf(w, `<C:address-data-type content-type="text/vcard" version="%s"/>`, version)
			}
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictMalformedCardFake) writeError(w http.ResponseWriter, status int, precondition string) {
	if status == 0 {
		status = 403
	}
	if f.errorPrecondition != "" {
		precondition = f.errorPrecondition
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.omitPrecondition {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><C:%s xmlns:C="urn:ietf:params:xml:ns:carddav"/></D:error>`, precondition)
}

func (f *strictMalformedCardFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "supported-address-data") {
			f.writeSupportedAddressData(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		slash := strings.LastIndex(path, "/")
		if slash < 0 || !f.addressbooks[path[:slash]] {
			w.WriteHeader(404)
			return
		}
		contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		version := parameters["version"]
		if version == "" {
			version = "3.0"
		}
		if err != nil || !strings.EqualFold(contentType, "text/vcard") || !f.versions[version] {
			w.WriteHeader(415)
			return
		}
		body, _ := io.ReadAll(r.Body)
		precondition := f.validate(body, version)
		rejected := precondition != ""
		if f.acceptInvalid && rejected {
			rejected = false
			precondition = ""
		}
		restorableSplit := strictMalformedCardReferencePhysicalSplit(body) && len(strictMalformedCardReference(body, version)) == 0
		status := f.errorStatus
		if restorableSplit && f.rejectSplit {
			rejected = true
			status = f.splitStatus
			precondition = f.errorPrecondition
		}
		if rejected {
			if f.mutateOverwrite {
				if current, ok := f.objects[path]; ok {
					f.objects[path] = bytes.Replace(current, []byte("FN:Valid"), []byte("FN:Changed"), 1)
				}
			}
			if f.storeInvalid || restorableSplit && f.storeRejected {
				f.objects[path] = append([]byte(nil), body...)
			}
			f.writeError(w, status, precondition)
			return
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(201)
	case "GET":
		accept := r.Header.Get("Accept")
		if accept != "" {
			f.gets++
		}
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		version := strictMalformedCardFakeVersion(body)
		if version == "" {
			version = "3.0"
		}
		if accept != "" {
			_, parameters, err := mime.ParseMediaType(accept)
			if err == nil && parameters["version"] != "" {
				version = parameters["version"]
			}
		}
		if f.normalize || strictMalformedCardReferencePhysicalSplit(body) && len(strictMalformedCardReference(body, version)) == 0 {
			body = strictMalformedCardReferenceNormalize(body, version)
		}
		w.Header().Set("Content-Type", "text/vcard; version="+version)
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "DELETE":
		delete(f.objects, path)
		delete(f.addressbooks, path)
		prefix := path + "/"
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, prefix) {
				delete(f.objects, objectPath)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictMalformedCardFakeCase(t *testing.T, setups ...func(*strictMalformedCardFake)) (*strictMalformedCardFake, []harness.Result) {
	t.Helper()
	fake := newStrictMalformedCardFake()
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
	registerStrictMalformedCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"19e.13b-carddav-malformed-payload"})
	return fake, results.Snapshot()
}

func TestStrictMalformedCardEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictMalformedCardFake)
		want       harness.Status
		wantPuts   int
		wantGets   int
		wantDetail string
	}{
		{name: "compliant 403", want: harness.StatusPass, wantPuts: 93, wantGets: 63, wantDetail: "split input accepted and restored"},
		{name: "compliant 422 and actual status", setup: func(fake *strictMalformedCardFake) {
			fake.errorStatus = 422
		}, want: harness.StatusPass, wantPuts: 93, wantGets: 63, wantDetail: "HTTP 422"},
		{name: "reordered unfolded responses", setup: func(fake *strictMalformedCardFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 93, wantGets: 63},
		{name: "vCard 3 only", setup: func(fake *strictMalformedCardFake) {
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, wantPuts: 46, wantGets: 31},
		{name: "vCard 4 only", setup: func(fake *strictMalformedCardFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, wantPuts: 47, wantGets: 32},
		{name: "absent advertisement defaults to vCard 3", setup: func(fake *strictMalformedCardFake) {
			fake.propertyPresent = false
		}, want: harness.StatusPass, wantPuts: 46, wantGets: 31},
		{name: "split rejection remains adaptive", setup: func(fake *strictMalformedCardFake) {
			fake.rejectSplit = true
		}, want: harness.StatusPass, wantPuts: 93, wantGets: 63, wantDetail: "split input rejected with HTTP 403"},
		{name: "accepted invalid writes fail", setup: func(fake *strictMalformedCardFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "target GET returned HTTP 200"},
		{name: "stored invalid writes fail", setup: func(fake *strictMalformedCardFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "target GET returned HTTP 200"},
		{name: "semantic overwrite mutation fails", setup: func(fake *strictMalformedCardFake) {
			fake.mutateOverwrite = true
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "FN semantic value changed"},
		{name: "wrong precondition fails", setup: func(fake *strictMalformedCardFake) {
			fake.errorPrecondition = "supported-address-data"
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "valid-address-data"},
		{name: "missing precondition fails", setup: func(fake *strictMalformedCardFake) {
			fake.omitPrecondition = true
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "missing direct child"},
		{name: "wrong status fails", setup: func(fake *strictMalformedCardFake) {
			fake.errorStatus = 200
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "want a 4xx/5xx rejection"},
		{name: "valid control rejection fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = func([]byte, string) string { return "valid-address-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control v30-proper"},
		{name: "selective orphan acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("fold/orphan")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-orphan-space"},
		{name: "selective empty fold acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("fold/empty")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v40-empty-fold"},
		{name: "selective logical UTF-8 acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("utf8/logical")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-utf8-standalone"},
		{name: "selective TEXT acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("text/escape")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-escape-trailing"},
		{name: "selective vCard 3 semicolon acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = func(body []byte, version string) string {
				if version == "3.0" && bytes.Contains(body, []byte("Summary; West")) {
					return ""
				}
				return strictMalformedCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-escape-semicolon"},
		{name: "selective structured delimiter acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("structure/delimiter")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-n-field-count"},
		{name: "selective binary acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("binary")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-binary-alphabet"},
		{name: "selective bare LF acceptance fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = strictMalformedCardReferenceAccept("line/endings")
		}, want: harness.StatusFail, wantPuts: 93, wantGets: 63, wantDetail: "v30-bare-lf"},
		{name: "overbroad continuation rejection fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = func(body []byte, version string) string {
				for _, line := range bytes.Split(body, []byte("\r\n")) {
					if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
						return "valid-address-data"
					}
				}
				return strictMalformedCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control v30-proper"},
		{name: "overbroad structured list rejection fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = func(body []byte, version string) string {
				if bytes.Contains(body, []byte("Given,Second")) {
					return "valid-address-data"
				}
				return strictMalformedCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control v30-proper"},
		{name: "overbroad vCard 4 semicolon rejection fails", setup: func(fake *strictMalformedCardFake) {
			fake.validate = func(body []byte, version string) string {
				if version == "4.0" && bytes.Contains(body, []byte("Summary; West")) {
					return "valid-address-data"
				}
				return strictMalformedCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 47, wantGets: 31, wantDetail: "valid control v40-proper"},
		{name: "stored split rejection fails", setup: func(fake *strictMalformedCardFake) {
			fake.rejectSplit = true
			fake.storeRejected = true
		}, want: harness.StatusFail, wantPuts: 48, wantGets: 33, wantDetail: "rejected GET returned HTTP 200"},
		{name: "split rejection server error fails", setup: func(fake *strictMalformedCardFake) {
			fake.rejectSplit = true
			fake.splitStatus = 500
		}, want: harness.StatusFail, wantPuts: 48, wantGets: 32, wantDetail: "want 2xx or adaptive 4xx"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictMalformedCardFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictMalformedCardFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("malformed CardDAV result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("malformed CardDAV fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
