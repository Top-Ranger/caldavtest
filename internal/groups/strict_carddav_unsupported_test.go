package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictTestUnsupportedClass struct {
	kind      string
	element   string
	name      string
	collation string
}

func strictTestUnsupportedClassify(root *strictXMLNode) strictTestUnsupportedClass {
	for _, property := range strictXMLDescendants(root, carddavNamespace, "prop-filter") {
		name := strictXMLAttr(property, "", "name")
		if strings.HasPrefix(strings.ToUpper(name), "X-CALDAVTEST-") {
			return strictTestUnsupportedClass{kind: "optional", element: "prop-filter", name: name}
		}
		for _, parameter := range strictXMLChildren(property, carddavNamespace, "param-filter") {
			name := strictXMLAttr(parameter, "", "name")
			if strings.HasPrefix(strings.ToUpper(name), "X-CALDAVTEST-") {
				return strictTestUnsupportedClass{kind: "optional", element: "param-filter", name: name}
			}
		}
	}
	for _, match := range strictXMLDescendants(root, carddavNamespace, "text-match") {
		collation := strictXMLAttr(match, "", "collation")
		if collation != "" && collation != strictCollationASCII && collation != strictCollationUnicode && collation != strictCollationOctet {
			return strictTestUnsupportedClass{kind: "collation", collation: collation}
		}
	}
	return strictTestUnsupportedClass{}
}

type strictCardUnsupportedFake struct {
	mu           sync.Mutex
	addressbooks map[string]bool
	objects      map[string]strictCardFilterFakeObject
	fault        string
	whitespace   bool
	puts         int
	reports      int
	depthErrors  int
}

func newStrictCardUnsupportedFake() *strictCardUnsupportedFake {
	return &strictCardUnsupportedFake{addressbooks: map[string]bool{}, objects: map[string]strictCardFilterFakeObject{}}
}

func (f *strictCardUnsupportedFake) writeAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data><C:address-data-type content-type="text/vcard" version="3.0"/><C:address-data-type content-type="text/vcard" version="4.0"/></C:supported-address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path)
}

func (f *strictCardUnsupportedFake) writeCollations(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-collation-set><C:supported-collation>%s</C:supported-collation><C:supported-collation>%s</C:supported-collation></C:supported-collation-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, strictCollationASCII, strictCollationUnicode)
}

func (f *strictCardUnsupportedFake) writeObject(w http.ResponseWriter, r *http.Request, path string) {
	object := f.objects[path]
	href := path
	if f.whitespace {
		href = "  http://" + r.Host + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, xmlEsc(string(object.body)))
}

func (f *strictCardUnsupportedFake) objectPaths(path string) []string {
	var paths []string
	for objectPath := range f.objects {
		if strings.HasPrefix(objectPath, path+"/") {
			paths = append(paths, objectPath)
		}
	}
	sort.Strings(paths)
	if f.whitespace {
		for left, right := 0, len(paths)-1; left < right; left, right = left+1, right-1 {
			paths[left], paths[right] = paths[right], paths[left]
		}
	}
	return paths
}

func (f *strictCardUnsupportedFake) writeMultistatus(w http.ResponseWriter, r *http.Request, paths []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	if f.whitespace {
		_, _ = fmt.Fprint(w, "\n  ")
	}
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	for _, path := range paths {
		f.writeObject(w, r, path)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictCardUnsupportedFake) writeError(w http.ResponseWriter, r *http.Request, path, precondition string, leak bool) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(403)
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	_, _ = fmt.Fprint(w, precondition)
	if leak {
		for _, objectPath := range f.objectPaths(path) {
			f.writeObject(w, r, objectPath)
		}
	}
	_, _ = fmt.Fprint(w, `</D:error>`)
}

func strictTestUnsupportedFilterPrecondition(class strictTestUnsupportedClass, fault string) string {
	switch fault {
	case "wrong-filter-precondition":
		return `<C:supported-collation/>`
	case "missing-filter-precondition":
		return ""
	case "missing-filter-identification":
		return `<C:supported-filter/>`
	case "wrong-filter-identification":
		return `<C:supported-filter><C:prop-filter name="X-WRONG"/></C:supported-filter>`
	default:
		return `<C:supported-filter><C:` + class.element + ` name="` + xmlEsc(class.name) + `"/></C:supported-filter>`
	}
}

func (f *strictCardUnsupportedFake) serveOptional(w http.ResponseWriter, r *http.Request, path string, class strictTestUnsupportedClass) {
	switch f.fault {
	case "support-optional":
		for _, objectPath := range f.objectPaths(path) {
			if strings.HasSuffix(objectPath, "/extension.vcf") {
				f.writeMultistatus(w, r, []string{objectPath})
				return
			}
		}
		w.WriteHeader(500)
		return
	case "optional-empty-207":
		f.writeMultistatus(w, r, nil)
		return
	case "optional-over-return", "optional-unfiltered":
		if f.fault == "optional-over-return" {
			f.writeMultistatus(w, r, f.objectPaths(path))
			return
		}
	}
	leak := f.fault == "optional-unfiltered"
	f.writeError(w, r, path, strictTestUnsupportedFilterPrecondition(class, f.fault), leak)
}

func (f *strictCardUnsupportedFake) serveCollation(w http.ResponseWriter, r *http.Request, path string, class strictTestUnsupportedClass) {
	accepted := f.fault == "empty-207-collation" || f.fault == "accept-unsupported-collation" && class.collation != "i;*" || f.fault == "accept-wildcard-collation" && class.collation == "i;*"
	if accepted {
		if f.fault == "empty-207-collation" {
			f.writeMultistatus(w, r, nil)
		} else {
			f.writeMultistatus(w, r, f.objectPaths(path))
		}
		return
	}
	precondition := `<C:supported-collation/>`
	if f.fault == "wrong-collation-precondition" {
		precondition = `<C:supported-filter/>`
	}
	f.writeError(w, r, path, precondition, f.fault == "collation-unfiltered")
}

func (f *strictCardUnsupportedFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
			f.writeAddressData(w, path)
			return
		}
		if strings.Contains(string(payload), "supported-collation-set") {
			f.writeCollations(w, path)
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
		body, _ := io.ReadAll(r.Body)
		card := strictTestCardParse("", body)
		if card.FN == "" {
			w.WriteHeader(400)
			return
		}
		f.objects[path] = strictCardFilterFakeObject{body: append([]byte(nil), body...), card: card}
		w.WriteHeader(201)
	case "GET":
		object, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(object.body)
	case "REPORT":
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
		class := strictTestUnsupportedClassify(root)
		switch class.kind {
		case "optional":
			f.serveOptional(w, r, path, class)
			return
		case "collation":
			f.serveCollation(w, r, path, class)
			return
		}
		filter := strictXMLFirst(root, carddavNamespace, "filter")
		var matched []string
		for _, objectPath := range f.objectPaths(path) {
			if strictTestCardFilterMatch(f.objects[objectPath].card, filter, "") {
				matched = append(matched, objectPath)
			}
		}
		f.writeMultistatus(w, r, matched)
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

func runStrictCardUnsupportedFakeCase(t *testing.T, fault string, whitespace bool) (*strictCardUnsupportedFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardUnsupportedFake()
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
	registerStrictCardUnsupportedFilters(runner)
	runner.RunSelected(context.Background(), []string{"19e.7b-carddav-unsupported-filters"})
	return fake, results.Snapshot()
}

func TestStrictCardUnsupportedProbeClassification(t *testing.T) {
	probes := strictCardUnsupportedProbes("i;caldavtest-unsupported")
	if len(probes) != 4 {
		t.Fatalf("probe count = %d, want 4", len(probes))
	}
	for _, probe := range probes {
		root, err := strictParseXML(probe.query)
		if err != nil {
			t.Errorf("%s: malformed probe XML: %v", probe.name, err)
			continue
		}
		class := strictTestUnsupportedClassify(root)
		wantKind := "collation"
		if probe.optional {
			wantKind = "optional"
		}
		if class.kind != wantKind || class.element != probe.element && probe.optional || class.name != probe.filterName && probe.optional {
			t.Errorf("%s: classification = %+v, want kind %s element %s name %s", probe.name, class, wantKind, probe.element, probe.filterName)
		}
		if probe.collation && class.collation == "" {
			t.Errorf("%s: collation was not classified", probe.name)
		}
	}
	control, err := strictParseXML(strictCardNegativeQuery(strictCardNegativeBaseFilter(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if class := strictTestUnsupportedClassify(control); class.kind != "" {
		t.Errorf("standard control classified as unsupported: %+v", class)
	}
}

func TestStrictCardUnsupportedFiltersEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		fault      string
		whitespace bool
		want       harness.Status
		wantDetail string
	}{
		{name: "compliant rejections", want: harness.StatusPass},
		{name: "compliant whitespace", whitespace: true, want: harness.StatusPass},
		{name: "optional filters supported", fault: "support-optional", want: harness.StatusPass},
		{name: "optional filters supported whitespace", fault: "support-optional", whitespace: true, want: harness.StatusPass},
		{name: "missing filter identification SHOULD", fault: "missing-filter-identification", want: harness.StatusPass, wantDetail: "SHOULD"},
		{name: "wrong filter identification SHOULD", fault: "wrong-filter-identification", want: harness.StatusPass, wantDetail: "SHOULD"},
		{name: "wrong filter precondition", fault: "wrong-filter-precondition", want: harness.StatusFail},
		{name: "missing filter precondition", fault: "missing-filter-precondition", want: harness.StatusFail},
		{name: "optional empty 207", fault: "optional-empty-207", want: harness.StatusFail},
		{name: "optional over-return", fault: "optional-over-return", want: harness.StatusFail},
		{name: "optional unfiltered error", fault: "optional-unfiltered", want: harness.StatusFail},
		{name: "accepted unsupported collation", fault: "accept-unsupported-collation", want: harness.StatusFail},
		{name: "accepted wildcard collation", fault: "accept-wildcard-collation", want: harness.StatusFail},
		{name: "empty 207 collations", fault: "empty-207-collation", want: harness.StatusFail},
		{name: "wrong collation precondition", fault: "wrong-collation-precondition", want: harness.StatusFail},
		{name: "collation unfiltered error", fault: "collation-unfiltered", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardUnsupportedFakeCase(t, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CardDAV unsupported-filter result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != 3 {
				t.Errorf("PUT count = %d, want 3", fake.puts)
			}
			if fake.reports != 5 {
				t.Errorf("REPORT count = %d, want 5", fake.reports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV unsupported-filter fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
