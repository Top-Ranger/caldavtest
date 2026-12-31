package groups

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictNonstandardCardFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string][]byte
	versions        map[string]bool
	propertyPresent bool
	fault           string
	whitespace      bool
	puts            int
	gets            int
	reports         int
	depthErrors     int
}

func newStrictNonstandardCardFake() *strictNonstandardCardFake {
	return &strictNonstandardCardFake{
		addressbooks: map[string]bool{}, objects: map[string][]byte{},
		versions: map[string]bool{"3.0": true, "4.0": true}, propertyPresent: true,
	}
}

func strictFakeCardVersion(body []byte) string {
	properties := strictExtensionProperties(body, "VCARD", "VERSION")
	if len(properties) != 1 {
		return ""
	}
	return properties[0].Value
}

func strictFakeCardConvert(body []byte, version string) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		properties := strictExtensionContentProperties([]byte(line))
		if len(properties) != 1 {
			continue
		}
		property := properties[0]
		value := ""
		switch property.Name {
		case "VERSION":
			value = version
		case "TEL":
			value = property.Value
			if version == "4.0" && !strings.HasPrefix(strings.ToLower(value), "tel:") {
				value = "tel:" + value
			}
			if version == "3.0" {
				value = strings.TrimPrefix(value, "tel:")
			}
		default:
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		lines[i] = parts[0] + ":" + value
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictFakeCardSelectorMatches(property strictExtensionContentProperty, selection *strictXMLNode, fault string) bool {
	raw := strings.TrimSpace(strictXMLAttr(selection, "", "name"))
	requested := strings.ToUpper(raw)
	if fault == "case-sensitive-names" {
		requested = raw
	}
	group := ""
	name := requested
	if dot := strings.Index(requested, "."); dot >= 0 {
		group = requested[:dot]
		name = requested[dot+1:]
	}
	if fault == "group-overmatch" {
		group = ""
	}
	if property.Name != name {
		return false
	}
	if group != "" {
		return property.Group == group
	}
	return fault != "group-undermatch" || property.Group == ""
}

func strictFakeCardNormalizeTypes(line string) string {
	return strings.NewReplacer(
		";TYPE=VOICE", ";type=voice",
		";TYPE=WORK", ";type=work",
		";TYPE=HOME", ";type=home",
	).Replace(line)
}

func strictFakeCardResponseBody(body []byte, data *strictXMLNode, fault string, reverse, fold bool) []byte {
	properties := strictExtensionContentProperties(body)
	selected := make([]strictExtensionContentProperty, 0, len(properties))
	full := data == nil || len(data.Children) == 0 || fault == "over-return"
	if data != nil && len(data.Children) == 0 && fault == "empty-selection-partial" {
		full = false
	}
	for _, property := range properties {
		include := full
		novalue := false
		matches := 0
		propIndex := 0
		if !full {
			for _, selection := range data.Children {
				if selection.Name.Space != carddavNamespace {
					continue
				}
				switch selection.Name.Local {
				case "allprop":
					include = fault != "allprop-partial"
				case "prop":
					propIndex++
					if fault == "first-selector-only" && propIndex > 1 {
						continue
					}
					if strictFakeCardSelectorMatches(property, selection, fault) {
						include = true
						matches++
						novalue = novalue || strings.EqualFold(strictXMLAttr(selection, "", "novalue"), "yes")
					}
				}
			}
		}
		if !include || !full && fault == "partial-under-return" && property.Name == "FN" {
			continue
		}
		if novalue && fault != "novalue-leak" {
			parts := strictICalSplitUnquoted(property.Raw, ':')
			property.Raw = parts[0] + ":"
			if fault == "novalue-drop-parameters" {
				property.Raw = strings.Split(parts[0], ";")[0] + ":"
			}
			if fault == "novalue-no-colon" {
				property.Raw = parts[0]
			}
			property.Value = ""
		}
		selected = append(selected, property)
		if fault == "duplicate-selection" && matches > 1 {
			selected = append(selected, property)
		}
	}
	if full && fault == "full-over-return" {
		selected = append(selected, strictExtensionContentProperty{Raw: "X-CALDAVTEST-UNREQUESTED:extra"})
	}
	var response strings.Builder
	response.WriteString("BEGIN:VCARD\r\n")
	for i := range selected {
		property := selected[i]
		if reverse {
			property = selected[len(selected)-1-i]
			property.Raw = strictFakeCardNormalizeTypes(property.Raw)
		}
		response.WriteString(property.Raw + "\r\n")
	}
	response.WriteString("END:VCARD\r\n")
	serialized := response.String()
	if fold {
		serialized = strictFakeCalendarFold(serialized)
	}
	return []byte(serialized)
}

func (f *strictNonstandardCardFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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

func (f *strictNonstandardCardFake) reportTarget(root *strictXMLNode, collection string) string {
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

func (f *strictNonstandardCardFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		if !f.addressbooks[path[:strings.LastIndex(path, "/")]] {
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
		if err != nil || !strings.EqualFold(contentType, "text/vcard") || !f.versions[version] {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strictFakeCardVersion(body) != version {
			w.WriteHeader(400)
			return
		}
		if f.fault == "drop-extension" {
			body = strictFakeCalendarDropExtensions(body)
		}
		if f.fault == "drop-parameter" {
			body = strictFakeCalendarDropParameters(body)
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(201)
	case "GET":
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
		if requested != version && (requested == "3.0" || requested == "4.0") {
			body = strictFakeCardConvert(body, requested)
			version = requested
		}
		w.Header().Set("Content-Type", "text/vcard; version="+version)
		w.WriteHeader(200)
		_, _ = w.Write(strictFakeCardResponseBody(body, nil, "", f.whitespace, f.whitespace))
	case "REPORT":
		if !f.addressbooks[path] {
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
		if root.Name.Local == "addressbook-query" && r.Header.Get("Depth") != "1" || root.Name.Local == "addressbook-multiget" && r.Header.Get("Depth") != "0" {
			f.depthErrors++
		}
		data := strictXMLDescendant(root, carddavNamespace, "address-data")
		if data == nil {
			w.WriteHeader(400)
			return
		}
		version := strictXMLAttr(data, "", "version")
		if version == "" {
			version = "3.0"
		}
		if !f.versions[version] {
			w.WriteHeader(403)
			return
		}
		target := f.reportTarget(root, path)
		body, ok := f.objects[target]
		if !ok {
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			return
		}
		if strictFakeCardVersion(body) != version {
			body = strictFakeCardConvert(body, version)
		}
		selected := strictFakeCardResponseBody(body, data, f.fault, f.whitespace, f.whitespace)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>  http://%s%s  </D:href><D:propstat><D:prop><C:address-data content-type="text/vcard" version="%s">%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, r.Host, target, version, xmlEsc(string(selected)))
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

func runStrictNonstandardCardFakeCase(t *testing.T, setup func(*strictNonstandardCardFake), fault string, whitespace bool) (*strictNonstandardCardFake, []harness.Result) {
	t.Helper()
	fake := newStrictNonstandardCardFake()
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
	registerStrictNonstandardCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"19d.31b-carddav-nonstandard-selection"})
	return fake, results.Snapshot()
}

func TestStrictNonstandardCardDAVEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictNonstandardCardFake)
		fault       string
		whitespace  bool
		want        harness.Status
		wantPuts    int
		wantReports int
	}{
		{name: "compliant both versions", want: harness.StatusPass, wantPuts: 2, wantReports: 48},
		{name: "folded reordered absolute href responses", whitespace: true, want: harness.StatusPass, wantPuts: 2, wantReports: 48},
		{name: "absent supported address data defaults to three", setup: func(fake *strictNonstandardCardFake) {
			fake.propertyPresent = false
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, wantPuts: 1, wantReports: 24},
		{name: "version four only advertisement", setup: func(fake *strictNonstandardCardFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, wantPuts: 1, wantReports: 24},
		{name: "rejected storage", fault: "reject-storage", want: harness.StatusFail, wantPuts: 1},
		{name: "dropped extension", fault: "drop-extension", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
		{name: "dropped parameter", fault: "drop-parameter", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
		{name: "partial selection over-return", fault: "over-return", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
		{name: "novalue value leakage", fault: "novalue-leak", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
		{name: "exact group overmatch", fault: "group-overmatch", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
		{name: "ungrouped name undermatch", fault: "group-undermatch", want: harness.StatusFail, wantPuts: 2, wantReports: 48},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictNonstandardCardFakeCase(t, probe.setup, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("non-standard CardDAV result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != probe.wantPuts {
				t.Errorf("PUT count = %d, want %d", fake.puts, probe.wantPuts)
			}
			if fake.reports != probe.wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, probe.wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("non-standard CardDAV fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
