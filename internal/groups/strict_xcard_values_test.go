package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictXCardValueReferenceFixture struct {
	element  string
	fragment string
}

var strictXCardValueReferenceFixtures = map[string]strictXCardValueReferenceFixture{
	"bday-basic":            {element: "bday", fragment: `<bday><parameters><calscale><text>gregorian</text></calscale></parameters><date>19960415</date></bday>`},
	"bday-reduced":          {element: "bday", fragment: `<bday><date>1985-04</date></bday>`},
	"bday-truncated":        {element: "bday", fragment: `<bday><date>---12</date></bday>`},
	"bday-text":             {element: "bday", fragment: `<bday><text>circa 1800</text></bday>`},
	"anniversary-date-time": {element: "anniversary", fragment: `<anniversary><date-time>19870927T083000-0600</date-time></anniversary>`},
	"anniversary-time":      {element: "anniversary", fragment: `<anniversary><time>102200-0800</time></anniversary>`},
	"anniversary-truncated": {element: "anniversary", fragment: `<anniversary><date-time>--1022T1400</date-time></anniversary>`},
	"rev-offset":            {element: "rev", fragment: `<rev><timestamp>19961022T140000-05</timestamp></rev>`},
	"tel-text":              {element: "tel", fragment: `<tel><text>+1-555-0100</text></tel>`},
	"tz-text":               {element: "tz", fragment: `<tz><text>America/New_York</text></tz>`},
	"key-text":              {element: "key", fragment: `<key><text>public key material</text></key>`},
	"related-text":          {element: "related", fragment: `<related><text>Jane Doe</text></related>`},
	"related-uri":           {element: "related", fragment: `<related><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></related>`},
	"boolean-case":          {element: "x-caldavtest-boolean", fragment: `<x-caldavtest-boolean><boolean>1</boolean></x-caldavtest-boolean>`},
	"integer-lexical":       {element: "x-caldavtest-integer", fragment: `<x-caldavtest-integer><integer>+0010</integer></x-caldavtest-integer>`},
	"float-lexical":         {element: "x-caldavtest-float", fragment: `<x-caldavtest-float><float>+001.2500</float></x-caldavtest-float>`},
	"language-case":         {element: "lang", fragment: `<lang><language-tag>fr-ca</language-tag></lang>`},
}

func strictXCardValueReferenceDocument(uid, name string) []byte {
	fixture := strictXCardValueReferenceFixtures[name]
	return []byte(`<vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` + fixture.fragment + `<fn><text>Value Contact</text></fn><uid><uri>` + xmlEsc(uid) + `</uri></uid></vcard></vcards>`)
}

func strictXCardValueReferenceNormalize(body []byte) []byte {
	text := string(body)
	text = strings.Replace(text, `<boolean>1</boolean>`, `<boolean>true</boolean>`, 1)
	text = strings.Replace(text, `<integer>+0010</integer>`, `<integer>10</integer>`, 1)
	text = strings.Replace(text, `<float>+001.2500</float>`, `<float>1.25</float>`, 1)
	return []byte(strings.ReplaceAll(text, "><", ">\n  <"))
}

func strictXCardValueReferenceNormalizePlain(body []byte, fixture strictXCardValueFixture) []byte {
	lines := strings.Split(strings.TrimSuffix(string(body), "\r\n"), "\r\n")
	lines[3], lines[4] = lines[4], lines[3]
	lines[3] = strings.ReplaceAll(lines[3], "VALUE=", "value=")
	lines[3] = strings.ReplaceAll(lines[3], "CALSCALE=", "calscale=")
	switch fixture.name {
	case "boolean-case":
		lines[3] = strings.Replace(lines[3], "value=boolean:TRUE", "value=boolean:true", 1)
	case "integer-lexical":
		lines[3] = strings.Replace(lines[3], "value=integer:+0010", "value=integer:10", 1)
	case "float-lexical":
		lines[3] = strings.Replace(lines[3], "value=float:+001.2500", "value=float:1.25", 1)
	case "language-case":
		lines[3] = strings.Replace(lines[3], "LANG:FR-CA", "LANG:fr-ca", 1)
	}
	lines[4] = "FN:Value \r\n Contact"
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictXCardValueReferenceUID(body []byte) string {
	for _, line := range strings.Split(string(body), "\r\n") {
		if strings.HasPrefix(line, "UID:") {
			return strings.TrimPrefix(line, "UID:")
		}
	}
	return ""
}

type strictXCardValueFakeObject struct {
	path    string
	body    []byte
	uid     string
	fixture string
}

type strictXCardValueFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardValueFakeObject
	fault           string
	faultFixture    string
	normalize       bool
	textAdvertised  bool
	xcardAdvertised bool
	puts            int
	gets            int
}

func newStrictXCardValueFake() *strictXCardValueFake {
	return &strictXCardValueFake{
		addressbooks: map[string]bool{}, objects: map[string]strictXCardValueFakeObject{},
		textAdvertised: true, xcardAdvertised: true,
	}
}

func (f *strictXCardValueFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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

func (f *strictXCardValueFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".vcf")
		if f.fault == "reject-source" && name == f.faultFixture {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = strictXCardValueFakeObject{path: path, body: append([]byte(nil), body...), uid: strictXCardValueReferenceUID(body), fixture: name}
		w.WriteHeader(201)
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictXCardConversionMediaType) {
			if f.fault == "get-status" && object.fixture == f.faultFixture {
				w.WriteHeader(400)
				return
			}
			payload := strictXCardValueReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				switch f.fault {
				case "wrong-namespace":
					payload = []byte(strings.ReplaceAll(string(payload), strictCardXCardNamespace, "urn:example:wrong-vcard"))
				case "temporal-mutation":
					payload = []byte(strings.Replace(string(payload), "19870927T083000-0600", "19870927T083000-0700", 1))
				case "extension-loss":
					payload = []byte(strings.Replace(string(payload), strictXCardValueReferenceFixtures[object.fixture].fragment, "", 1))
				case "typed-mutation":
					payload = []byte(strings.Replace(string(payload), `<boolean>1</boolean>`, `<boolean>0</boolean>`, 1))
				}
			}
			if f.normalize {
				payload = strictXCardValueReferenceNormalize(payload)
			}
			contentType := strictXCardConversionMediaType + "; charset=utf-8"
			if f.fault == "get-media" && object.fixture == f.faultFixture {
				contentType = "text/vcard; version=4.0"
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		body := object.body
		if f.normalize {
			body = strictXCardValueReferenceNormalizePlain(body, strictXCardValueFixture{name: object.fixture})
		}
		if f.fault == "source-mutation" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "BDAY:1985-04", "BDAY:1985-05", 1))
		}
		w.Header().Set("Content-Type", strictExtensionVCard4MediaType)
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		if f.addressbooks[path] && strings.Contains(string(body), "supported-address-data") {
			f.writeSupportedAddressData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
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

func runStrictXCardValueFakeCase(t *testing.T, setup func(*strictXCardValueFake)) (*strictXCardValueFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardValueFake()
	if setup != nil {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true, SupportsXCard: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictXCardValues(runner)
	runner.RunSelected(context.Background(), []string{"19e.21b-xcard-value-conversion"})
	return fake, results.Snapshot()
}

func TestStrictXCardValueReference(t *testing.T) {
	fixtures := strictXCardValueFixtures()
	if len(fixtures) != 17 || len(strictXCardValueReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 17", len(fixtures), len(strictXCardValueReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-value:" + fixture.name + ":reference"
			source := strictXCardValueSource(uid, fixture)
			document, err := strictBoundaryParseDocument(source, "4.0")
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			if len(document.properties) != 4 {
				t.Errorf("source property count = %d, want 4", len(document.properties))
			}
			reference, ok := strictXCardValueReferenceFixtures[fixture.name]
			if !ok {
				t.Fatal("missing independent reference")
			}
			referenceBody := strictXCardValueReferenceDocument(uid, fixture.name)
			referenceRoot, err := strictParseXML(referenceBody)
			if err != nil {
				t.Fatal(err)
			}
			card := strictXMLFirst(referenceRoot, strictCardXCardNamespace, "vcard")
			if card == nil || len(card.Children) != 3 || card.Children[0].Name.Local != reference.element {
				t.Errorf("reference structure = %+v, want target %s and three children", card, reference.element)
			}
			if strictXMLFirst(card, strictCardXCardNamespace, "version") != nil {
				t.Error("reference contains VERSION")
			}
			expectedRoot, err := strictParseXML(strictXCardValueExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(referenceRoot) {
				t.Error("independent reference differs from the production reference")
			}
			normalizedRoot, err := strictParseXML(strictXCardValueReferenceNormalize(referenceBody))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(normalizedRoot) {
				t.Error("normalized reference changed semantics")
			}
			if err := strictXCardConversionPlainEqual(source, strictXCardValueReferenceNormalizePlain(source, fixture)); err != nil {
				t.Errorf("normalized plain source differs: %v", err)
			}
		})
	}
}

func TestStrictXCardValueReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		fixture string
		old     string
		new     string
	}{
		{fixture: "anniversary-date-time", old: "19870927T083000-0600", new: "19870927T083000-0700"},
		{fixture: "anniversary-time", old: "<time>102200-0800</time>", new: "<time>T102200-0800</time>"},
		{fixture: "tel-text", old: "<tel><text>+1-555-0100</text></tel>", new: "<tel><uri>+1-555-0100</uri></tel>"},
		{fixture: "boolean-case", old: "<boolean>1</boolean>", new: "<boolean>0</boolean>"},
		{fixture: "integer-lexical", old: "<integer>+0010</integer>", new: "<integer>+0011</integer>"},
		{fixture: "float-lexical", old: "<float>+001.2500</float>", new: "<float>+001.2501</float>"},
		{fixture: "language-case", old: "<language-tag>fr-ca</language-tag>", new: "<language-tag>de-de</language-tag>"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-value:mutation"
			var fixture strictXCardValueFixture
			for _, candidate := range strictXCardValueFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			expectedRoot, err := strictParseXML(strictXCardValueExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			mutatedBody := strings.Replace(string(strictXCardValueReferenceDocument(uid, test.fixture)), test.old, test.new, 1)
			mutatedRoot, err := strictParseXML([]byte(mutatedBody))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) == strictXCardValueCanonical(mutatedRoot) {
				t.Fatal("semantic mutation was accepted")
			}
		})
	}
}

func TestStrictXCardValueEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictXCardValueFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 17, wantGets: 34},
		{name: "normalized", setup: func(fake *strictXCardValueFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 17, wantGets: 34},
		{name: "text vCard not advertised", setup: func(fake *strictXCardValueFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/vCard 4.0"},
		{name: "xCard not advertised", setup: func(fake *strictXCardValueFake) {
			fake.xcardAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard 4.0"},
		{name: "source rejected", setup: func(fake *strictXCardValueFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "bday-basic"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictXCardValueFake) {
			fake.fault = "get-status"
			fake.faultFixture = "bday-basic"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "GET media", setup: func(fake *strictXCardValueFake) {
			fake.fault = "get-media"
			fake.faultFixture = "bday-basic"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "wrong namespace", setup: func(fake *strictXCardValueFake) {
			fake.fault = "wrong-namespace"
			fake.faultFixture = "bday-basic"
		}, want: harness.StatusFail, wantDetail: "value or structure", wantPuts: 1, wantGets: 1},
		{name: "temporal mutation", setup: func(fake *strictXCardValueFake) {
			fake.fault = "temporal-mutation"
			fake.faultFixture = "anniversary-date-time"
		}, want: harness.StatusFail, wantDetail: "value or structure", wantPuts: 5, wantGets: 9},
		{name: "extension loss", setup: func(fake *strictXCardValueFake) {
			fake.fault = "extension-loss"
			fake.faultFixture = "key-text"
		}, want: harness.StatusFail, wantDetail: "value or structure", wantPuts: 11, wantGets: 21},
		{name: "typed mutation", setup: func(fake *strictXCardValueFake) {
			fake.fault = "typed-mutation"
			fake.faultFixture = "boolean-case"
		}, want: harness.StatusFail, wantDetail: "value or structure", wantPuts: 14, wantGets: 27},
		{name: "source mutation", setup: func(fake *strictXCardValueFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "bday-reduced"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 2, wantGets: 4},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardValueFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("xCard value result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
			}
			for path := range fake.addressbooks {
				t.Errorf("address book fixture leaked: %s", path)
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
