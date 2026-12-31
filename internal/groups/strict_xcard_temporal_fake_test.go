package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictXCardTemporalFakeObject struct {
	path    string
	body    []byte
	uid     string
	fixture string
}

type strictXCardTemporalFakeRequest struct {
	method string
	path   string
	accept string
	depth  string
	body   string
}

type strictXCardTemporalFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardTemporalFakeObject
	fault           string
	normalize       bool
	absoluteHrefs   bool
	topLevelReports bool
	crossOrigin     string
	textAdvertised  bool
	xcardAdvertised bool
	requests        []strictXCardTemporalFakeRequest
}

func newStrictXCardTemporalFake() *strictXCardTemporalFake {
	return &strictXCardTemporalFake{
		addressbooks:    map[string]bool{},
		objects:         map[string]strictXCardTemporalFakeObject{},
		crossOrigin:     "http://127.0.0.1:1",
		textAdvertised:  true,
		xcardAdvertised: true,
	}
}

func strictXCardTemporalFakeFixture(name string) strictXCardTemporalFixture {
	for _, fixture := range strictXCardTemporalFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	panic("unknown temporal fixture " + name)
}

func (f *strictXCardTemporalFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:address-data-type content-type="text/vcard" version="4.0"/>`)
	}
	if f.xcardAdvertised {
		_, _ = fmt.Fprint(w, `<C:address-data-type content-type="application/vcard+xml" version="4.0"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictXCardTemporalFake) writeTopLevelRefusal(w http.ResponseWriter, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(403)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:%s/></D:error>`, precondition)
}

func (f *strictXCardTemporalFake) payload(object strictXCardTemporalFakeObject) []byte {
	payload := strictXCardTemporalReferenceDocument(object.uid, object.fixture)
	if f.fault == "semantic-mutation" && object.fixture == "mismatch-bday-year" {
		payload = []byte(strings.Replace(string(payload), `<date>1985</date>`, `<text>1985</text>`, 1))
	}
	if f.fault == "temporal-mutation" && object.fixture == "control-date" {
		payload = []byte(strings.Replace(string(payload), "19960415", "19960416", 1))
	}
	if f.normalize {
		payload = []byte(strings.ReplaceAll(string(payload), "><", ">\n  <"))
	}
	return payload
}

func (f *strictXCardTemporalFake) refusalPrecondition() string {
	if f.fault == "wrong-refusal" {
		return "supported-address-data"
	}
	return "supported-address-data-conversion"
}

func (f *strictXCardTemporalFake) serveGET(w http.ResponseWriter, r *http.Request, path string) {
	object, exists := f.objects[path]
	if !exists {
		w.WriteHeader(404)
		return
	}
	fixture := strictXCardTemporalFakeFixture(object.fixture)
	if strings.Contains(r.Header.Get("Accept"), strictXCardConversionMediaType) {
		refuse := fixture.mismatch
		if f.fault == "control-refused" && object.fixture == "control-date" {
			refuse = true
		}
		if (f.fault == "schema-invalid-success" || f.fault == "semantic-mutation") && object.fixture == "mismatch-bday-year" {
			refuse = false
		}
		if refuse {
			f.writeTopLevelRefusal(w, f.refusalPrecondition())
			return
		}
		w.Header().Set("Content-Type", strictXCardConversionMediaType+"; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(f.payload(object))
		return
	}
	body := object.body
	if f.normalize {
		body = strictXCardValueReferenceNormalizePlain(body, strictXCardValueFixture{name: object.fixture})
	}
	if f.fault == "refusal-mutation" && object.fixture == "mismatch-bday-year" {
		body = []byte(strings.Replace(string(body), "BDAY:1985", "BDAY:1986", 1))
	}
	w.Header().Set("Content-Type", strictExtensionVCard4MediaType)
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func (f *strictXCardTemporalFake) reportTarget(root *strictXMLNode, collection string) string {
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
	for path, object := range f.objects {
		if strings.HasPrefix(path, collection+"/") && object.uid == uid {
			return path
		}
	}
	return ""
}

func (f *strictXCardTemporalFake) writeHref(w http.ResponseWriter, r *http.Request, path string, crossOrigin bool) {
	href := path
	if f.absoluteHrefs {
		href = "http://" + r.Host + path
	}
	if crossOrigin {
		href = f.crossOrigin + path
	}
	if f.normalize {
		href = "  " + href + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, xmlEsc(href))
}

func (f *strictXCardTemporalFake) writeReportResponse(w http.ResponseWriter, r *http.Request, object strictXCardTemporalFakeObject, collection string, refuse bool) {
	_, _ = fmt.Fprint(w, `<D:response>`)
	f.writeHref(w, r, object.path, f.fault == "cross-origin" && object.fixture == "mismatch-bday-year")
	if refuse {
		precondition := f.refusalPrecondition()
		if f.fault == "report-wrong-precondition" && object.fixture == "mismatch-bday-year" {
			precondition = "supported-address-data"
		}
		_, _ = fmt.Fprintf(w, `<D:status>HTTP/1.1 403 Forbidden</D:status><D:error><C:%s xmlns:C="urn:ietf:params:xml:ns:carddav"/></D:error>`, precondition)
		_, _ = fmt.Fprint(w, `</D:response>`)
		return
	}
	_, _ = fmt.Fprint(w, `<D:propstat><D:prop><C:address-data xmlns:C="urn:ietf:params:xml:ns:carddav" content-type="application/vcard+xml" version="4.0">`)
	_, _ = fmt.Fprint(w, xmlEsc(string(f.payload(object))))
	_, _ = fmt.Fprint(w, `</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func (f *strictXCardTemporalFake) serveREPORT(w http.ResponseWriter, r *http.Request, collection string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	path := f.reportTarget(root, collection)
	object, exists := f.objects[path]
	if !exists {
		w.WriteHeader(404)
		return
	}
	fixture := strictXCardTemporalFakeFixture(object.fixture)
	refuse := fixture.mismatch
	if refuse && f.topLevelReports {
		f.writeTopLevelRefusal(w, f.refusalPrecondition())
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	f.writeReportResponse(w, r, object, collection, refuse)
	if f.fault == "report-duplicate" && object.fixture == "mismatch-bday-year" {
		f.writeReportResponse(w, r, object, collection, refuse)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictXCardTemporalFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	f.requests = append(f.requests, strictXCardTemporalFakeRequest{method: r.Method, path: path, accept: r.Header.Get("Accept"), depth: r.Header.Get("Depth"), body: string(body)})
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if f.addressbooks[path] && strings.Contains(string(body), "supported-address-data") {
			f.writeSupportedAddressData(w, path)
			return
		}
		w.WriteHeader(404)
	case "PUT":
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".vcf")
		if f.fault == "source-rejected" && name == "control-date" {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = strictXCardTemporalFakeObject{path: path, body: append([]byte(nil), body...), uid: strictXCardValueReferenceUID(body), fixture: name}
		w.WriteHeader(201)
	case "GET":
		f.serveGET(w, r, path)
	case "REPORT":
		f.serveREPORT(w, r, path, body)
	case "DELETE":
		if f.fault == "cleanup-refused" && f.addressbooks[path] {
			w.WriteHeader(403)
			return
		}
		if f.addressbooks[path] {
			delete(f.addressbooks, path)
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, path+"/") {
					delete(f.objects, candidate)
				}
			}
			w.WriteHeader(204)
			return
		}
		if _, exists := f.objects[path]; exists {
			delete(f.objects, path)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictXCardTemporalFake) counters() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := map[string]int{"total": len(f.requests)}
	for _, request := range f.requests {
		counters[request.method]++
	}
	return counters
}

func runStrictXCardTemporalFakeCase(t *testing.T, setup func(*strictXCardTemporalFake), featureGate ...bool) (*strictXCardTemporalFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardTemporalFake()
	if setup != nil {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	supportsXCard := true
	if len(featureGate) != 0 {
		supportsXCard = featureGate[0]
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true, SupportsXCard: supportsXCard,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 41, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictXCardTemporal(runner)
	runner.RunSelected(context.Background(), []string{strictXCardTemporalCaseID})
	return fake, results.Snapshot()
}

func TestStrictXCardTemporalEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictXCardTemporalFake)
		featureGate []bool
		want        harness.Status
		wantDetail  string
	}{
		{name: "compliant", want: harness.StatusPass, wantDetail: "validated 2 aligned controls and 2 year-only"},
		{name: "normalized", setup: func(fake *strictXCardTemporalFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantDetail: "validated 2 aligned controls"},
		{name: "absolute hrefs", setup: func(fake *strictXCardTemporalFake) {
			fake.absoluteHrefs = true
		}, want: harness.StatusPass, wantDetail: "validated 2 aligned controls"},
		{name: "top-level report refusals", setup: func(fake *strictXCardTemporalFake) {
			fake.topLevelReports = true
		}, want: harness.StatusPass, wantDetail: "validated 2 aligned controls"},
		{name: "text vCard not advertised", setup: func(fake *strictXCardTemporalFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/vCard 4.0"},
		{name: "xCard not advertised", setup: func(fake *strictXCardTemporalFake) {
			fake.xcardAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard 4.0"},
		{name: "registration gate", featureGate: []bool{false}, want: harness.StatusSkip, wantDetail: "not advertised"},
		{name: "source rejected", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "source-rejected"
		}, want: harness.StatusFail, wantDetail: "source PUT"},
		{name: "control refused", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "control-refused"
		}, want: harness.StatusFail, wantDetail: "aligned valid control"},
		{name: "wrong refusal", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "wrong-refusal"
		}, want: harness.StatusFail, wantDetail: "supported-address-data-conversion"},
		{name: "schema-invalid success", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "schema-invalid-success"
		}, want: harness.StatusFail, wantDetail: "outside the RFC 6351"},
		{name: "semantic mutation", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "semantic-mutation"
		}, want: harness.StatusFail, wantDetail: "source semantics"},
		{name: "temporal mutation", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "temporal-mutation"
		}, want: harness.StatusFail, wantDetail: "source semantics"},
		{name: "refusal mutation", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "refusal-mutation"
		}, want: harness.StatusFail, wantDetail: "source preservation"},
		{name: "report wrong precondition", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "report-wrong-precondition"
		}, want: harness.StatusFail, wantDetail: "supported-address-data-conversion"},
		{name: "report duplicate", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "report-duplicate"
		}, want: harness.StatusFail, wantDetail: "response count"},
		{name: "cleanup refused", setup: func(fake *strictXCardTemporalFake) {
			fake.fault = "cleanup-refused"
		}, want: harness.StatusError, wantDetail: "teardown"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardTemporalFakeCase(t, profile.setup, profile.featureGate...)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("temporal result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			strictXCardTemporalCheckCounters(t, fake, profile.name)
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if profile.want != harness.StatusError {
				for path := range fake.addressbooks {
					t.Errorf("address book fixture leaked: %s", path)
				}
				for path := range fake.objects {
					t.Errorf("object fixture leaked: %s", path)
				}
			} else if len(fake.addressbooks) != 1 || len(fake.objects) != 0 {
				t.Errorf("cleanup residual addressbooks/objects = %d/%d, want 1/0", len(fake.addressbooks), len(fake.objects))
			}
		})
	}
}

func TestStrictXCardTemporalCrossOriginNotDereferenced(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(500)
	}))
	defer external.Close()
	fake, items := runStrictXCardTemporalFakeCase(t, func(fake *strictXCardTemporalFake) {
		fake.fault = "cross-origin"
		fake.crossOrigin = external.URL
	})
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "cross-origin") {
		t.Fatalf("cross-origin result = %+v", items)
	}
	if got := externalRequests.Load(); got != 0 {
		t.Errorf("cross-origin href was dereferenced %d times", got)
	}
	strictXCardTemporalCheckCounters(t, fake, "cross-origin")
}

func TestStrictXCardTemporalWire(t *testing.T) {
	fake, items := runStrictXCardTemporalFakeCase(t, nil)
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("wire profile result = %+v", items)
	}
	strictXCardTemporalCheckCounters(t, fake, "compliant")
	fake.mu.Lock()
	defer fake.mu.Unlock()
	puts := 0
	xcardGets := 0
	plainGets := 0
	reports := 0
	for _, request := range fake.requests {
		switch request.method {
		case "PUT":
			puts++
			if !strings.Contains(request.body, "BEGIN:VCARD") || !strings.Contains(request.body, "VERSION:4.0") {
				t.Errorf("PUT body is not vCard 4.0: %q", request.body)
			}
		case "GET":
			switch {
			case strings.Contains(request.accept, strictXCardConversionMediaType):
				xcardGets++
			case strings.Contains(request.accept, "text/vcard"):
				plainGets++
			}
		case "REPORT":
			reports++
			if !strings.Contains(request.body, `content-type="application/vcard+xml"`) || !strings.Contains(request.body, `version="4.0"`) {
				t.Errorf("REPORT does not request xCard 4.0: %q", request.body)
			}
			wantDepth := "1"
			if strings.Contains(request.body, "addressbook-multiget") {
				wantDepth = "0"
			}
			if request.depth != wantDepth {
				t.Errorf("REPORT Depth = %q, want %q", request.depth, wantDepth)
			}
		}
	}
	if puts != 4 || xcardGets != 4 || plainGets != 5 || reports != 8 {
		t.Errorf("wire PUT/xCard-GET/plain-GET/REPORT = %d/%d/%d/%d, want 4/4/5/8", puts, xcardGets, plainGets, reports)
	}
}
