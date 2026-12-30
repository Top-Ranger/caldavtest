package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictCardAdditionalStored struct {
	Format strictCardDataFormat
	UID    string
	Path   string
	Body   []byte
}

type strictCardAdditionalFakeRequest struct {
	Method      string
	Path        string
	Body        string
	ContentType string
	Accept      string
	Depth       string
}

type strictCardAdditionalFake struct {
	mu              sync.Mutex
	formats         []strictCardDataFormat
	propertyPresent bool
	omitDefault     bool
	fault           string
	addressbooks    map[string]bool
	objects         map[string]strictCardAdditionalStored
	counters        map[string]int
	requests        []strictCardAdditionalFakeRequest
	depthErrors     int
}

func strictCardAdditionalFormats() []strictCardDataFormat {
	return []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}, {MediaType: "text/vcard", Version: "4.0"}, {MediaType: strictXCardConversionMediaType, Version: "4.0"}}
}

func newStrictCardAdditionalFake(formats []strictCardDataFormat, fault string) *strictCardAdditionalFake {
	return &strictCardAdditionalFake{formats: formats, propertyPresent: true, fault: fault, addressbooks: map[string]bool{}, objects: map[string]strictCardAdditionalStored{}, counters: map[string]int{}}
}

func (f *strictCardAdditionalFake) format(contentType, attributeVersion string) (strictCardDataFormat, bool) {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		return strictCardDataFormat{}, false
	}
	version := attributeVersion
	if version == "" {
		version = parameters["version"]
	}
	if version == "" {
		version = "3.0"
	}
	mediaType = strings.ToLower(mediaType)
	for _, format := range f.formats {
		if format.MediaType == mediaType && format.Version == version {
			return format, true
		}
	}
	return strictCardDataFormat{MediaType: mediaType, Version: version}, false
}

func (f *strictCardAdditionalFake) writeSupported(w http.ResponseWriter, path string) {
	code := 200
	if !f.propertyPresent {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if code == 200 {
		for _, format := range f.formats {
			_, _ = fmt.Fprintf(w, `<C:address-data-type content-type="%s" version="%s"/>`, format.MediaType, format.Version)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictCardAdditionalFake) precondition() string {
	if f.fault == "wrong-refusal" {
		return "supported-address-data"
	}
	return "supported-address-data-conversion"
}

func (f *strictCardAdditionalFake) writeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:%s/></D:error>`, precondition)
}

func (f *strictCardAdditionalFake) refused(source, target strictCardDataFormat, report bool) bool {
	if strictCardDataFormatKey(source.MediaType, source.Version) == strictCardDataFormatKey(target.MediaType, target.Version) {
		if report {
			return f.fault == "same-report-refusal"
		}
		return f.fault == "same-get-refusal"
	}
	return f.fault == "refuse-cross" || f.fault == "wrong-refusal"
}

func (f *strictCardAdditionalFake) convert(stored strictCardAdditionalStored, target strictCardDataFormat, report bool) []byte {
	if f.fault == "silent-fallback" {
		return stored.Body
	}
	body := strictCardAdditionalXCardBody(stored.UID)
	if strictCardAdditionalText(target) {
		body = strictCardConversionBody(target.Version, stored.UID)
	}
	dropProperty := f.fault == "drop-property" || f.fault == "text-drop-property" && strictCardAdditionalText(target) && !report
	if dropProperty {
		if target.MediaType == strictXCardConversionMediaType {
			text := string(body)
			start := strings.Index(text, "<email>")
			end := strings.Index(text, "</email>")
			if start >= 0 && end >= start {
				body = []byte(text[:start] + text[end+len("</email>"):])
			}
		} else {
			lines := strings.Split(string(body), "\r\n")
			kept := lines[:0]
			for _, line := range lines {
				if !strings.HasPrefix(strings.ToUpper(line), "X-CALDAVTEST-CONVERSION") {
					kept = append(kept, line)
				}
			}
			body = []byte(strings.Join(kept, "\r\n"))
		}
	}
	if f.fault == "change-value" || f.fault == "report-change-value" && report {
		body = []byte(strings.Replace(string(body), "Conversion Alias", "Changed Alias", 1))
	}
	return body
}

func (f *strictCardAdditionalFake) serveGET(w http.ResponseWriter, r *http.Request, path string) {
	stored, ok := f.objects[path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	target, advertised := f.format(r.Header.Get("Accept"), "")
	if r.Header.Get("Accept") == "" {
		target, advertised = f.format("text/vcard", "3.0")
	}
	if !advertised {
		f.writeError(w, 403, "supported-address-data")
		return
	}
	if f.refused(stored.Format, target, false) {
		f.writeError(w, 403, f.precondition())
		return
	}
	metadata := target
	if f.fault == "metadata" {
		metadata = stored.Format
	}
	contentType := strictCardAdditionalContentType(metadata)
	if f.omitDefault && strictCardAdditionalText(metadata) && metadata.Version == "3.0" {
		contentType = "text/vcard"
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(200)
	_, _ = w.Write(f.convert(stored, target, false))
}

func (f *strictCardAdditionalFake) reportTarget(root *strictXMLNode, collection string) (strictCardAdditionalStored, strictCardDataFormat, bool, bool) {
	data := strictXMLDescendant(root, carddavNamespace, "address-data")
	if data == nil {
		return strictCardAdditionalStored{}, strictCardDataFormat{}, false, false
	}
	target, advertised := f.format(strictXMLAttr(data, "", "content-type"), strictXMLAttr(data, "", "version"))
	if !advertised {
		return strictCardAdditionalStored{}, target, false, false
	}
	if root.Name.Local == "addressbook-multiget" {
		hrefs := strictXMLChildren(root, davNamespace, "href")
		if len(hrefs) != 1 {
			return strictCardAdditionalStored{}, target, true, false
		}
		path := strictPrincipalMatchPath(strictHrefPath(strictXMLText(hrefs[0])))
		stored, ok := f.objects[path]
		return stored, target, true, ok
	}
	match := strictXMLDescendant(root, carddavNamespace, "text-match")
	if match == nil {
		return strictCardAdditionalStored{}, target, true, false
	}
	uid := strictXMLText(match)
	for path, stored := range f.objects {
		if strings.HasPrefix(path, collection+"/") && stored.UID == uid {
			return stored, target, true, true
		}
	}
	return strictCardAdditionalStored{}, target, true, false
}

func (f *strictCardAdditionalFake) writeReportResponse(w http.ResponseWriter, stored strictCardAdditionalStored, target strictCardDataFormat) {
	href := stored.Path
	if f.fault == "cross-origin-report" || f.fault == "cross-origin-same-report" && strictCardDataFormatKey(stored.Format.MediaType, stored.Format.Version) == strictCardDataFormatKey(target.MediaType, target.Version) {
		href = "http://other.test" + href
	}
	_, _ = fmt.Fprint(w, `<D:response><D:href>`+xmlEsc(href)+`</D:href><D:propstat><D:prop>`)
	contentType := target.MediaType
	if f.fault == "metadata" {
		contentType = stored.Format.MediaType
	}
	if f.omitDefault && strictCardAdditionalText(target) && target.Version == "3.0" {
		_, _ = fmt.Fprint(w, `<C:address-data>`+xmlEsc(string(f.convert(stored, target, true)))+`</C:address-data>`)
	} else {
		version := target.Version
		if f.fault == "metadata" {
			version = stored.Format.Version
		}
		_, _ = fmt.Fprint(w, `<C:address-data content-type="`+xmlEsc(contentType)+`" version="`+xmlEsc(version)+`">`+xmlEsc(string(f.convert(stored, target, true)))+`</C:address-data>`)
	}
	_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func (f *strictCardAdditionalFake) serveREPORT(w http.ResponseWriter, r *http.Request, path string) {
	payload, _ := io.ReadAll(r.Body)
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if root.Name.Local == "addressbook-query" && r.Header.Get("Depth") != "1" || root.Name.Local == "addressbook-multiget" && r.Header.Get("Depth") != "0" {
		f.depthErrors++
	}
	stored, target, advertised, found := f.reportTarget(root, path)
	if !advertised {
		f.writeError(w, 403, "supported-address-data")
		return
	}
	if !found {
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	if f.refused(stored.Format, target, true) {
		if root.Name.Local == "addressbook-query" {
			f.writeError(w, 403, f.precondition())
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>`+xmlEsc(stored.Path)+`</D:href><D:status>HTTP/1.1 415 Unsupported Media Type</D:status><D:error><C:`+f.precondition()+`/></D:error></D:response></D:multistatus>`)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	if f.fault != "report-missing" {
		f.writeReportResponse(w, stored, target)
		if f.fault == "report-duplicate" {
			f.writeReportResponse(w, stored, target)
		}
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func strictCardAdditionalFakeUID(format strictCardDataFormat, body []byte) string {
	if strictCardAdditionalText(format) {
		properties := strictExtensionProperties(body, "VCARD", "UID")
		if len(properties) == 1 {
			return properties[0].Value
		}
		return ""
	}
	root, err := strictParseXML(body)
	if err != nil {
		return ""
	}
	uid := strictXMLDescendant(root, strictCardXCardNamespace, "uid")
	uri := strictXMLFirst(uid, strictCardXCardNamespace, "uri")
	return strings.TrimSpace(strictXMLText(uri))
}

func (f *strictCardAdditionalFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictPrincipalMatchPath(r.URL.Path)
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	f.counters["total"]++
	f.counters[r.Method]++
	f.requests = append(f.requests, strictCardAdditionalFakeRequest{Method: r.Method, Path: path, Body: string(body), ContentType: r.Header.Get("Content-Type"), Accept: r.Header.Get("Accept"), Depth: r.Header.Get("Depth")})
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		if strings.Contains(string(body), "supported-address-data") {
			f.writeSupported(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		parent := path[:strings.LastIndex(path, "/")]
		if !f.addressbooks[parent] {
			w.WriteHeader(404)
			return
		}
		format, advertised := f.format(r.Header.Get("Content-Type"), "")
		if !advertised {
			f.writeError(w, 403, "supported-address-data")
			return
		}
		if f.fault == "reject-storage" || f.fault == "reject-xcard-storage" && format.MediaType == strictXCardConversionMediaType {
			w.WriteHeader(403)
			return
		}
		valid := strictCardAdditionalText(format) && strictTestConversionVersion(body) == format.Version || format.MediaType == strictXCardConversionMediaType && strictTestConversionXCardValid(body)
		if !valid {
			f.writeError(w, 403, "valid-address-data")
			return
		}
		f.objects[path] = strictCardAdditionalStored{Format: format, UID: strictCardAdditionalFakeUID(format, body), Path: path, Body: append([]byte(nil), body...)}
		w.WriteHeader(201)
	case "GET":
		f.serveGET(w, r, path)
	case "REPORT":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		f.serveREPORT(w, r, path)
	case "DELETE":
		if f.fault == "cleanup-teardown" && f.addressbooks[path] {
			w.WriteHeader(403)
			return
		}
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

func runStrictCardAdditionalFakeCase(t *testing.T, formats []strictCardDataFormat, fault string, setup ...func(*strictCardAdditionalFake)) (*strictCardAdditionalFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardAdditionalFake(formats, fault)
	for _, apply := range setup {
		apply(fake)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true, AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"}}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictCardAdditionalFormats(runner)
	runner.RunSelected(context.Background(), []string{strictCardAdditionalCaseID})
	return fake, results.Snapshot()
}

func strictCardAdditionalFakeCounters(fake *strictCardAdditionalFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counters := map[string]int{}
	for method, count := range fake.counters {
		counters[method] = count
	}
	return counters
}

func strictCardAdditionalFakeClean(t *testing.T, fake *strictCardAdditionalFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
		t.Errorf("additional format fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
	}
	if fake.depthErrors != 0 {
		t.Errorf("REPORT depth errors = %d", fake.depthErrors)
	}
}

func TestStrictCardAdditionalReferences(t *testing.T) {
	uid := "urn:caldavtest:additional:reference"
	for _, format := range strictCardAdditionalFormats() {
		body := strictCardAdditionalXCardBody(uid)
		if strictCardAdditionalText(format) {
			body = strictCardConversionBody(format.Version, uid)
		}
		if !strictCardAdditionalVerify(&harness.T{}, format.MediaType+" reference", body, format, uid) {
			t.Errorf("%s equivalent fixture failed comparison", strictCardAdditionalKey(format))
		}
		for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
			wire := strictCardAdditionalReportBody(report, format, "addressbooks/test/object.xml", uid)
			if _, err := strictParseXML(wire); err != nil {
				t.Errorf("%s %s REPORT body is malformed: %v: %s", strictCardAdditionalKey(format), report, err, wire)
			}
		}
	}
	if strictCardAdditionalVerifyXCard(&harness.T{}, "missing email", []byte(strings.Replace(string(strictCardAdditionalXCardBody(uid)), "conversion@example.com", "changed@example.com", 1)), uid) {
		t.Error("xCard mutation passed")
	}
	if strictCardAdditionalVerifyText(&harness.T{}, "changed FN", strictCardConversionBody("4.0", uid), strictCardDataFormat{MediaType: "text/vcard", Version: "4.0"}, "different-uid") {
		t.Error("plain vCard mutation passed")
	}
	textFormat := strictCardDataFormat{MediaType: "text/vcard", Version: "4.0"}
	changedText := []byte(strings.Replace(string(strictCardConversionBody("4.0", uid)), "Conversion Alias", "Changed Alias", 1))
	if strictCardAdditionalVerifyText(&harness.T{}, "changed text value", changedText, textFormat, uid) {
		t.Error("plain vCard value mutation passed")
	}
	lines := strings.Split(string(strictCardConversionBody("4.0", uid)), "\r\n")
	kept := lines[:0]
	for _, line := range lines {
		if !strings.HasPrefix(strings.ToUpper(line), "X-CALDAVTEST-CONVERSION") {
			kept = append(kept, line)
		}
	}
	if strictCardAdditionalVerifyText(&harness.T{}, "dropped text property", []byte(strings.Join(kept, "\r\n")), textFormat, uid) {
		t.Error("plain vCard property mutation passed")
	}
	xcard := string(strictCardAdditionalXCardBody(uid))
	start := strings.Index(xcard, "<email>")
	end := strings.Index(xcard, "</email>")
	if start < 0 || end < start || strictCardAdditionalVerifyXCard(&harness.T{}, "dropped xCard property", []byte(xcard[:start]+xcard[end+len("</email>"):]), uid) {
		t.Error("xCard property mutation passed")
	}
	if strictCardAdditionalSource("addressbooks/test", strictCardDataFormat{MediaType: "application/x-vendor", Version: "1"}, uid) != nil {
		t.Error("unknown vendor format received an invented fixture")
	}
}

func TestStrictCardAdditionalHREFs(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	response := &client.Response{URL: &url.URL{Scheme: "http", Host: "example.test", Path: "/addressbooks/ab"}}
	for _, test := range []struct {
		raw  string
		want string
	}{
		{raw: "object.vcf", want: "/addressbooks/ab/object.vcf"},
		{raw: "/addressbooks/ab/object.vcf", want: "/addressbooks/ab/object.vcf"},
		{raw: "http://example.test/addressbooks/ab/object.vcf", want: "/addressbooks/ab/object.vcf"},
	} {
		got, err := strictCardAdditionalResolveHREF(cl, response, test.raw)
		if err != nil || got != test.want {
			t.Errorf("href %q resolved to %q, %v; want %q", test.raw, got, err, test.want)
		}
	}
	if _, err := strictCardAdditionalResolveHREF(cl, response, "http://other.test/object.vcf"); !errors.Is(err, fixtures.ErrUnsupported) {
		t.Fatalf("cross-origin href error = %v", err)
	}
}

func TestStrictCardAdditionalRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictCardAdditionalFormats(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictCardAdditionalCaseID {
				continue
			}
			found++
			if registered.Kind != harness.Positive || registered.Group != "strict-carddav-additional-formats" || registered.Run == nil || registered.RequiresFunc == nil {
				t.Fatalf("unexpected registration %+v", registered)
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered cases = %d, want one", found)
	}
}

func TestStrictCardAdditionalCompliant(t *testing.T) {
	fake, items := runStrictCardAdditionalFakeCase(t, strictCardAdditionalFormats(), "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		fake.mu.Lock()
		requests := append([]strictCardAdditionalFakeRequest(nil), fake.requests...)
		fake.mu.Unlock()
		for _, request := range requests {
			t.Logf("request %s %s: %s", request.Method, request.Path, request.Body)
		}
		t.Fatalf("compliant result = %+v", items)
	}
	strictCardAdditionalFakeClean(t, fake)
	t.Logf("compliant counters: %v", strictCardAdditionalFakeCounters(fake))
	t.Logf("compliant detail: %s", items[0].Detail)
}

func TestStrictCardAdditionalRequirementGates(t *testing.T) {
	for _, probe := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "addressbook not advertised", features: &discovery.Features{}},
		{name: "addressbook home unavailable", features: &discovery.Features{DAVTokens: map[string]bool{"addressbook": true}}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake := newStrictCardAdditionalFake(strictCardAdditionalFormats(), "")
			server := httptest.NewServer(fake)
			defer server.Close()
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			results := &harness.Results{}
			runner := harness.New(harness.Options{Client: cl, Features: probe.features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
			registerStrictCardAdditionalFormats(runner)
			runner.RunSelected(context.Background(), []string{strictCardAdditionalCaseID})
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != harness.StatusSkip {
				t.Fatalf("requirement gate result = %+v, want one SKIP", items)
			}
			fake.mu.Lock()
			requests := len(fake.requests)
			fake.mu.Unlock()
			if requests != 0 {
				t.Errorf("requirement gate sent %d requests, want zero", requests)
			}
		})
	}
}
