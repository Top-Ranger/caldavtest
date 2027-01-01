package groups

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictCardConversionFake struct {
	mu                  sync.Mutex
	addressbooks        map[string]bool
	objects             map[string][]byte
	versions            map[string]bool
	propertyPresent     bool
	xcardAdvertised     bool
	omitDefaultMetadata bool
	fault               string
	whitespace          bool
	puts                int
	gets                int
	reports             int
	depthErrors         int
}

func newStrictCardConversionFake() *strictCardConversionFake {
	return &strictCardConversionFake{
		addressbooks: map[string]bool{}, objects: map[string][]byte{},
		versions: map[string]bool{"3.0": true, "4.0": true}, propertyPresent: true,
	}
}

func strictTestConversionVersion(body []byte) string {
	properties := strictExtensionProperties(body, "VCARD", "VERSION")
	if len(properties) != 1 {
		return ""
	}
	return properties[0].Value
}

func strictTestConversionXCardValid(body []byte) bool {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != strictCardXCardNamespace || root.Name.Local != "vcards" {
		return false
	}
	cards := strictXMLChildren(root, strictCardXCardNamespace, "vcard")
	if len(cards) != 1 {
		return false
	}
	card := cards[0]
	uid := strictXMLFirst(card, strictCardXCardNamespace, "uid")
	fn := strictXMLFirst(card, strictCardXCardNamespace, "fn")
	n := strictXMLFirst(card, strictCardXCardNamespace, "n")
	return uid != nil && strictXMLFirst(uid, strictCardXCardNamespace, "uri") != nil && fn != nil && strictXMLFirst(fn, strictCardXCardNamespace, "text") != nil && n != nil && strictXMLFirst(n, strictCardXCardNamespace, "surname") != nil && strictXMLFirst(n, strictCardXCardNamespace, "given") != nil && strictXMLFirst(card, strictCardXCardNamespace, "version") == nil
}

func strictTestConversionCanonical(body []byte) []string {
	var canonical []string
	for _, property := range strictExtensionContentProperties(body) {
		if property.Name == "VERSION" {
			continue
		}
		parameters := make([]string, 0, len(property.Parameters))
		for name, value := range property.Parameters {
			parameters = append(parameters, name+"="+value)
		}
		sort.Strings(parameters)
		canonical = append(canonical, fmt.Sprintf("%v|%s|%s|%s|%v", property.Components, property.Group, property.Name, property.Value, parameters))
	}
	sort.Strings(canonical)
	return canonical
}

func strictTestConversionBody(body []byte, source, target, fault string, whitespace bool) []byte {
	if fault == "malformed-data" {
		return []byte("not a vcard\r\n")
	}
	lines := ical.Unfold(string(body))
	converted := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		if strings.HasPrefix(upper, "VERSION:") {
			line = "VERSION:" + target
		}
		if source != target && fault == "drop-property" && strings.HasPrefix(upper, "X-CALDAVTEST-CONVERSION") {
			continue
		}
		if source != target && fault == "change-value" && strings.HasPrefix(upper, "FN:") {
			line = "FN:Changed Alias"
		}
		if whitespace && !strings.HasPrefix(upper, "BEGIN:") && !strings.HasPrefix(upper, "END:") {
			if colon := strings.Index(line, ":"); colon >= 0 {
				left := line[:colon]
				nameEnd := strings.Index(left, ";")
				if nameEnd < 0 {
					nameEnd = len(left)
				}
				line = strings.ToLower(left[:nameEnd]) + left[nameEnd:] + line[colon:]
			}
		}
		converted = append(converted, line)
	}
	if whitespace && len(converted) > 2 {
		for left, right := 1, len(converted)-2; left < right; left, right = left+1, right-1 {
			converted[left], converted[right] = converted[right], converted[left]
		}
	}
	serialized := strings.Join(converted, "\r\n") + "\r\n"
	if whitespace {
		serialized = strictFakeCalendarFold(serialized)
	}
	return []byte(serialized)
}

func (f *strictCardConversionFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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
		if f.xcardAdvertised {
			_, _ = fmt.Fprint(w, `<C:address-data-type content-type="application/vcard+xml" version="4.0"/>`)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictCardConversionFake) refusal(source, target string) bool {
	if f.fault == "same-version-refusal" && source == target {
		return true
	}
	return source != target && (f.fault == "refuse-cross" || f.fault == "wrong-refusal" || f.fault == "refusal-leak" || f.fault == "conversion-href-200")
}

func (f *strictCardConversionFake) precondition() string {
	if f.fault == "wrong-refusal" {
		return "supported-address-data"
	}
	return "supported-address-data-conversion"
}

func (f *strictCardConversionFake) writeTopLevelRefusal(w http.ResponseWriter, path string, body []byte) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(403)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:%s/>`, f.precondition())
	if f.fault == "refusal-leak" {
		_, _ = fmt.Fprintf(w, `<C:address-data>%s</C:address-data>`, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</D:error>`)
}

func (f *strictCardConversionFake) writeUnsupportedStorage(w http.ResponseWriter, body []byte) {
	status := 403
	if f.fault == "unadvertised-207" {
		status = 207
	}
	precondition := "supported-address-data"
	if f.fault == "unadvertised-wrong-precondition" {
		precondition = "valid-address-data"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:%s/>`, precondition)
	if f.fault == "unadvertised-leak" {
		_, _ = fmt.Fprintf(w, `<C:address-data>%s</C:address-data>`, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</D:error>`)
}

func (f *strictCardConversionFake) writeHref(w http.ResponseWriter, r *http.Request, path string) {
	href := path
	if f.whitespace {
		href = "  http://" + r.Host + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, href)
}

func (f *strictCardConversionFake) writePerHrefRefusal(w http.ResponseWriter, r *http.Request, path string, body []byte, version string) {
	_, _ = fmt.Fprint(w, `<D:response>`)
	f.writeHref(w, r, path)
	status := "HTTP/1.1 415 Unsupported Media Type"
	if f.fault == "conversion-href-200" {
		status = "HTTP/1.1 200 OK"
	}
	_, _ = fmt.Fprintf(w, `<D:status>%s</D:status><D:error><C:%s/></D:error>`, status, f.precondition())
	if f.fault == "refusal-leak" {
		_, _ = fmt.Fprintf(w, `<D:propstat><D:prop><C:address-data content-type="text/vcard" version="%s">%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`, version, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</D:response>`)
}

func (f *strictCardConversionFake) writeDataResponse(w http.ResponseWriter, r *http.Request, path string, body []byte, version string) {
	_, _ = fmt.Fprint(w, `<D:response>`)
	f.writeHref(w, r, path)
	_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`)
	if f.omitDefaultMetadata && version == "3.0" {
		_, _ = fmt.Fprintf(w, `<C:address-data>%s</C:address-data>`, xmlEsc(string(body)))
	} else if f.whitespace {
		_, _ = fmt.Fprintf(w, `<C:address-data content-type="text/vcard; charset=utf-8" version="%s"><![CDATA[%s]]></C:address-data>`, version, string(body))
	} else {
		_, _ = fmt.Fprintf(w, `<C:address-data content-type="text/vcard" version="%s">%s</C:address-data>`, version, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func (f *strictCardConversionFake) reportTarget(root *strictXMLNode, collection string) string {
	if root.Name.Local == "addressbook-multiget" {
		hrefs := strictXMLChildren(root, davNamespace, "href")
		if len(hrefs) == 1 {
			return strictHrefPath(strictXMLText(hrefs[0]))
		}
		return ""
	}
	match := strictXMLDescendant(root, carddavNamespace, "text-match")
	if match == nil {
		return ""
	}
	uid := strictXMLText(match)
	for path, body := range f.objects {
		if !strings.HasPrefix(path, collection+"/") {
			continue
		}
		properties := strictExtensionProperties(body, "VCARD", "UID")
		if len(properties) == 1 && properties[0].Value == uid {
			return path
		}
	}
	return ""
}

func (f *strictCardConversionFake) serveGET(w http.ResponseWriter, r *http.Request, path string) {
	if r.Header.Get("Accept") != "" {
		f.gets++
	}
	stored, ok := f.objects[path]
	if !ok {
		w.WriteHeader(404)
		return
	}
	source := strictTestConversionVersion(stored)
	target := "3.0"
	if accept := r.Header.Get("Accept"); accept != "" {
		_, parameters, err := mime.ParseMediaType(accept)
		if err == nil && parameters["version"] != "" {
			target = parameters["version"]
		}
	}
	if f.refusal(source, target) {
		f.writeTopLevelRefusal(w, path, stored)
		return
	}
	actual := target
	if source != target && f.fault == "ignore-get-conversion" {
		actual = source
	}
	metadata := actual
	if source != target && f.fault == "get-metadata" {
		metadata = source
	}
	body := strictTestConversionBody(stored, source, actual, f.fault, f.whitespace)
	if f.omitDefaultMetadata && metadata == "3.0" {
		w.Header().Set("Content-Type", "text/vcard")
	} else if f.whitespace {
		w.Header().Set("Content-Type", "text/vcard; charset=utf-8; version="+metadata)
	} else {
		w.Header().Set("Content-Type", "text/vcard; version="+metadata)
	}
	if f.fault == "get-207" {
		w.WriteHeader(207)
	} else {
		w.WriteHeader(200)
	}
	_, _ = w.Write(body)
}

func (f *strictCardConversionFake) serveREPORT(w http.ResponseWriter, r *http.Request, path string) {
	f.reports++
	payload, _ := io.ReadAll(r.Body)
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if root.Name.Local == "addressbook-query" && r.Header.Get("Depth") != "1" || root.Name.Local == "addressbook-multiget" && r.Header.Get("Depth") != "0" {
		f.depthErrors++
	}
	data := strictXMLDescendant(root, carddavNamespace, "address-data")
	if data == nil {
		w.WriteHeader(400)
		return
	}
	contentType := strictXMLAttr(data, "", "content-type")
	if contentType == "" {
		contentType = "text/vcard"
	}
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	targetVersion := strictXMLAttr(data, "", "version")
	if targetVersion == "" {
		targetVersion = parameters["version"]
	}
	if targetVersion == "" {
		targetVersion = "3.0"
	}
	advertised := err == nil && (strings.EqualFold(mediaType, "text/vcard") && f.versions[targetVersion] || strings.EqualFold(mediaType, "application/vcard+xml") && f.xcardAdvertised)
	if err == nil && !advertised {
		f.writeUnsupportedStorage(w, nil)
		return
	}
	if err != nil || !advertised {
		w.WriteHeader(403)
		return
	}
	targetPath := f.reportTarget(root, path)
	stored, ok := f.objects[targetPath]
	if !ok {
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	source := strictTestConversionVersion(stored)
	if f.refusal(source, targetVersion) {
		body := strictTestConversionBody(stored, source, targetVersion, f.fault, f.whitespace)
		if root.Name.Local == "addressbook-multiget" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
			f.writePerHrefRefusal(w, r, targetPath, body, targetVersion)
			_, _ = fmt.Fprint(w, `</D:multistatus>`)
		} else {
			f.writeTopLevelRefusal(w, path, body)
		}
		return
	}
	paths := []string{targetPath}
	switch f.fault {
	case "report-missing":
		paths = nil
	case "report-duplicate":
		paths = []string{targetPath, targetPath}
	case "report-over-return":
		paths = nil
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, path+"/") {
				paths = append(paths, objectPath)
			}
		}
		sort.Strings(paths)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	for _, objectPath := range paths {
		object := f.objects[objectPath]
		objectSource := strictTestConversionVersion(object)
		actual := targetVersion
		if objectSource != targetVersion && f.fault == "ignore-report-conversion" {
			actual = objectSource
		}
		metadata := actual
		if objectSource != targetVersion && f.fault == "report-metadata" {
			metadata = objectSource
		}
		body := strictTestConversionBody(object, objectSource, actual, f.fault, f.whitespace)
		f.writeDataResponse(w, r, objectPath, body, metadata)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictCardConversionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		parent := path[:strings.LastIndex(path, "/")]
		if !f.addressbooks[parent] {
			w.WriteHeader(404)
			return
		}
		if f.fault == "reject-storage" {
			w.WriteHeader(403)
			return
		}
		contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		version := parameters["version"]
		if version == "" {
			version = "3.0"
		}
		body, _ := io.ReadAll(r.Body)
		advertised := err == nil && (strings.EqualFold(contentType, "text/vcard") && f.versions[version] || strings.EqualFold(contentType, "application/vcard+xml") && f.xcardAdvertised)
		if err == nil && !advertised {
			if f.fault == "unadvertised-accepted" || f.fault == "unadvertised-stored" {
				f.objects[path] = append([]byte(nil), body...)
			}
			if f.fault == "unadvertised-accepted" {
				w.WriteHeader(201)
				return
			}
			f.writeUnsupportedStorage(w, body)
			return
		}
		if err != nil || !advertised {
			w.WriteHeader(403)
			return
		}
		if strings.EqualFold(contentType, "application/vcard+xml") {
			if !strictTestConversionXCardValid(body) {
				w.WriteHeader(403)
				return
			}
			f.objects[path] = append([]byte(nil), body...)
			w.WriteHeader(201)
			return
		}
		if !strings.EqualFold(contentType, "text/vcard") || strictTestConversionVersion(body) != version {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = append([]byte(nil), body...)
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

func runStrictCardConversionFakeCase(t *testing.T, setup func(*strictCardConversionFake), fault string, whitespace bool) (*strictCardConversionFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardConversionFake()
	if setup != nil {
		setup(fake)
	}
	fake.fault = fault
	fake.whitespace = whitespace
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
	registerStrictCardConversion(runner)
	runner.RunSelected(context.Background(), []string{"19e.3a-carddav-address-data-conversion"})
	return fake, results.Snapshot()
}

func TestStrictCardConversionReference(t *testing.T) {
	for _, source := range []string{"3.0", "4.0"} {
		body := strictCardConversionBody(source, "urn:caldavtest:conversion:reference")
		for _, target := range []string{"3.0", "4.0"} {
			for _, whitespace := range []bool{false, true} {
				converted := strictTestConversionBody(body, source, target, "", whitespace)
				if got := strictTestConversionVersion(converted); got != target {
					t.Errorf("%s to %s whitespace %v: VERSION = %q", source, target, whitespace, got)
				}
				if !reflect.DeepEqual(strictTestConversionCanonical(body), strictTestConversionCanonical(converted)) {
					t.Errorf("%s to %s whitespace %v: semantic properties changed", source, target, whitespace)
				}
			}
		}
		for _, fault := range []string{"drop-property", "change-value"} {
			target := "3.0"
			if source == target {
				target = "4.0"
			}
			converted := strictTestConversionBody(body, source, target, fault, false)
			if reflect.DeepEqual(strictTestConversionCanonical(body), strictTestConversionCanonical(converted)) {
				t.Errorf("%s to %s fault %s did not change the reference semantics", source, target, fault)
			}
		}
	}
}

func TestStrictCardConversionSemanticComparison(t *testing.T) {
	const uid = "urn:caldavtest:conversion:semantic"
	body := strictCardConversionBody("4.0", uid)
	verify := func(candidate []byte) bool {
		return strictCardConversionVerify(&harness.T{}, "test", candidate, "4.0", uid)
	}
	if !verify(body) {
		t.Fatal("unchanged conversion was rejected")
	}
	withProdid := []byte(strings.Replace(string(body), "END:VCARD", "PRODID:-//server//EN\r\nEND:VCARD", 1))
	if !verify(withProdid) {
		t.Error("single nonempty added PRODID was rejected")
	}
	for _, candidate := range [][]byte{
		[]byte(strings.Replace(string(body), "END:VCARD", "PRODID:-//one//EN\r\nPRODID:-//two//EN\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(body), "END:VCARD", "PRODID:\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(body), "END:VCARD", "REV:20260101T000000Z\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(body), "N:Conversion;Alias;;;\r\n", "", 1)),
		[]byte(strings.Replace(string(body), "fn:Conversion Alias", "fn:Changed", 1)),
		[]byte(strings.Replace(string(body), "END:VCARD", "TEL:tel:+1-555-0100\r\nEND:VCARD", 1)),
		[]byte(strings.Replace(string(body), "END:VCARD", "FN:Duplicate\r\nEND:VCARD", 1)),
	} {
		if verify(candidate) {
			t.Errorf("invalid conversion was accepted: %q", candidate)
		}
	}
}

func TestStrictCardConversionEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictCardConversionFake)
		fault       string
		whitespace  bool
		single      bool
		noRetrieval bool
		want        harness.Status
		wantDetail  string
	}{
		{name: "compliant both versions", want: harness.StatusPass},
		{name: "folded reordered case and CDATA variations", whitespace: true, want: harness.StatusPass},
		{name: "absent property defaults to version three", setup: func(fake *strictCardConversionFake) {
			fake.propertyPresent = false
			fake.versions = map[string]bool{"3.0": true}
		}, single: true, want: harness.StatusPass},
		{name: "version three only", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{"3.0": true}
		}, single: true, want: harness.StatusPass},
		{name: "default version three metadata", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{"3.0": true}
			fake.omitDefaultMetadata = true
		}, single: true, want: harness.StatusPass},
		{name: "version four only", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, single: true, want: harness.StatusPass},
		{name: "explicit cross-version refusals", fault: "refuse-cross", want: harness.StatusPass, wantDetail: "conversion not possible"},
		{name: "rejected advertised storage", fault: "reject-storage", noRetrieval: true, want: harness.StatusFail, wantDetail: "advertised input format"},
		{name: "GET ignores conversion", fault: "ignore-get-conversion", want: harness.StatusFail, wantDetail: "media type version"},
		{name: "GET metadata mismatch", fault: "get-metadata", want: harness.StatusFail, wantDetail: "media type version"},
		{name: "REPORT ignores conversion", fault: "ignore-report-conversion", want: harness.StatusFail, wantDetail: "address-data version"},
		{name: "REPORT metadata mismatch", fault: "report-metadata", want: harness.StatusFail, wantDetail: "address-data version"},
		{name: "conversion drops property", fault: "drop-property", want: harness.StatusFail, wantDetail: "missing property"},
		{name: "conversion changes value", fault: "change-value", want: harness.StatusFail, wantDetail: "missing property"},
		{name: "same-version refusal", fault: "same-version-refusal", want: harness.StatusFail, wantDetail: "want 200 or an explicit"},
		{name: "wrong refusal precondition", fault: "wrong-refusal", want: harness.StatusFail, wantDetail: "want 200 or an explicit"},
		{name: "refusal leaks data", fault: "refusal-leak", want: harness.StatusFail, wantDetail: "conversion refusal leaked"},
		{name: "REPORT missing response", fault: "report-missing", want: harness.StatusFail, wantDetail: "response count"},
		{name: "REPORT duplicate response", fault: "report-duplicate", want: harness.StatusFail, wantDetail: "response count"},
		{name: "REPORT over-return", fault: "report-over-return", want: harness.StatusFail, wantDetail: "response count"},
		{name: "malformed response data", fault: "malformed-data", want: harness.StatusFail, wantDetail: "VCARD BEGIN/END counts"},
		{name: "GET returns 207", fault: "get-207", want: harness.StatusFail, wantDetail: "want 200 or an explicit"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardConversionFakeCase(t, probe.setup, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CardDAV conversion result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			wantPuts, wantGets, wantReports := 2, 4, 8
			if probe.single {
				wantPuts, wantGets, wantReports = 1, 1, 2
			}
			if probe.noRetrieval {
				wantGets, wantReports = 0, 0
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != wantPuts || fake.gets != wantGets || fake.reports != wantReports {
				t.Errorf("request counts PUT/GET/REPORT = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, wantPuts, wantGets, wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV conversion fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
