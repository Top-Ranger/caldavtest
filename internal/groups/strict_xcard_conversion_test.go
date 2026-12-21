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

const strictXCardConversionReferenceXML = `<x:a xmlns:x="http://www.w3.org/1999/xhtml" href="https://example.test/">My web page!</x:a>`

func strictXCardConversionReferenceExpected(uid string) []byte {
	return []byte(`<vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` +
		strictXCardConversionReferenceXML +
		`<group name="item1"><email><parameters><type><text>work</text></type></parameters><text>contact@example.test</text></email></group>` +
		`<x-caldavtest-coffee><parameters><x-caldavtest-meta><unknown>Metadata</unknown></x-caldavtest-meta></parameters><unknown>Stenophylla;Guinea,Africa</unknown></x-caldavtest-coffee>` +
		`<x-caldavtest-float><float>-0.0</float></x-caldavtest-float>` +
		`<x-caldavtest-integer><integer>10</integer></x-caldavtest-integer>` +
		`<x-caldavtest-boolean><boolean>true</boolean></x-caldavtest-boolean>` +
		`<lang><parameters><pref><integer>1</integer></pref></parameters><language-tag>fr-ca</language-tag></lang>` +
		`<tz><utc-offset>-0500</utc-offset></tz>` +
		`<rev><timestamp>20260102T030405Z</timestamp></rev>` +
		`<photo><parameters><mediatype><text>image/png</text></mediatype><pref><integer>1</integer></pref><type><text>work</text></type></parameters><uri>https://example.test/photo.png</uri></photo>` +
		`<categories><parameters><pid><text>1.1</text><text>1.2</text></pid><type><text>work</text><text>home</text></type></parameters><text>Meetings</text><text>Work</text></categories>` +
		"<adr><parameters><label><text>123 Main St\nAny Town, Suite</text></label><pref><integer>1</integer></pref></parameters><pobox></pobox><ext></ext><street>123 Main St</street><street>Suite</street><locality>Any Town</locality><region>CA</region><code>91921-1234</code><country>U.S.A.</country></adr>" +
		`<clientpidmap><sourceid>1</sourceid><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></clientpidmap>` +
		`<gender><sex>O</sex><identity>it's complicated</identity></gender>` +
		`<org><text>ABC, Inc.</text><text>North American Division</text><text>Marketing</text></org>` +
		`<n><parameters><sort-as><text>Contact</text><text>Structured</text></sort-as></parameters><surname>Contact</surname><given>Structured</given><additional></additional><prefix></prefix><suffix></suffix></n>` +
		`<fn><text>Structured Contact</text></fn>` +
		`<uid><uri>` + xmlEsc(uid) + `</uri></uid>` +
		`</vcard></vcards>`)
}

func strictXCardConversionReferenceNormalize(body []byte) []byte {
	text := string(body)
	text = strings.Replace(text, `<tz><utc-offset>-0500</utc-offset></tz><rev><timestamp>20260102T030405Z</timestamp></rev>`, `<rev><timestamp>20260102T030405Z</timestamp></rev><tz><utc-offset>-0500</utc-offset></tz>`, 1)
	text = strings.Replace(text, `<type><text>work</text><text>home</text></type>`, `<type><text>home</text><text>work</text></type>`, 1)
	return []byte(strings.ReplaceAll(text, "><", ">\n  <"))
}

func strictXCardConversionReferenceNormalizePlain(body []byte) []byte {
	text := string(body)
	text = strings.Replace(text, "REV:20260102T030405Z\r\nTZ;VALUE=utc-offset:-0500", "TZ;VALUE=utc-offset:-0500\r\nREV:20260102T030405Z", 1)
	text = strings.Replace(text, "CATEGORIES;TYPE=work,home;PID=1.1,1.2", "CATEGORIES;PID=1.1,1.2;TYPE=HOME,WORK", 1)
	text = strings.Replace(text, "PHOTO;TYPE=work;MEDIATYPE=image/png;PREF=1", "PHOTO;PREF=1;TYPE=WORK;MEDIATYPE=image/png", 1)
	text = strings.Replace(text, "FN:Structured Contact\r\n", "FN:Structured \r\n Contact\r\n", 1)
	text = strings.Replace(text, `<a xmlns="http://www.w3.org/1999/xhtml" href="https://example.test/">My web page!</a>`, strictXCardConversionReferenceXML, 1)
	return []byte(text)
}

func strictXCardConversionReferenceUID(body []byte) string {
	for _, line := range strings.Split(string(body), "\r\n") {
		if strings.HasPrefix(line, "UID:") {
			return strings.TrimPrefix(line, "UID:")
		}
	}
	return ""
}

func strictXCardConversionReferenceValidate(t *testing.T, body []byte, uid string) {
	t.Helper()
	root, err := strictParseXML(body)
	if err != nil {
		t.Fatal(err)
	}
	if root.Name.Space != strictCardXCardNamespace || root.Name.Local != "vcards" {
		t.Fatalf("reference root = %s %s", root.Name.Space, root.Name.Local)
	}
	cards := strictXMLChildren(root, strictCardXCardNamespace, "vcard")
	if len(cards) != 1 {
		t.Fatalf("reference vCard count = %d", len(cards))
	}
	card := cards[0]
	if len(card.Children) != 18 {
		t.Errorf("reference xCard child count = %d, want 18", len(card.Children))
	}
	if strictXMLFirst(card, strictCardXCardNamespace, "version") != nil {
		t.Error("reference xCard contains a VERSION property")
	}
	uidNode := strictXMLFirst(card, strictCardXCardNamespace, "uid")
	if got := strictXMLText(strictXMLFirst(uidNode, strictCardXCardNamespace, "uri")); got != uid {
		t.Errorf("reference UID = %q, want %q", got, uid)
	}
	n := strictXMLFirst(card, strictCardXCardNamespace, "n")
	wantN := []string{"parameters", "surname", "given", "additional", "prefix", "suffix"}
	if n == nil || len(n.Children) != len(wantN) {
		t.Errorf("reference N structure = %+v", n)
	} else {
		for index, name := range wantN {
			if n.Children[index].Name.Local != name {
				t.Errorf("reference N child %d = %q, want %q", index, n.Children[index].Name.Local, name)
			}
		}
		sortAS := strictXMLFirst(strictXMLFirst(n, strictCardXCardNamespace, "parameters"), strictCardXCardNamespace, "sort-as")
		if got := len(strictXMLChildren(sortAS, strictCardXCardNamespace, "text")); got != 2 {
			t.Errorf("reference SORT-AS value count = %d, want 2", got)
		}
	}
	adr := strictXMLFirst(card, strictCardXCardNamespace, "adr")
	streets := strictXMLChildren(adr, strictCardXCardNamespace, "street")
	if len(streets) != 2 || strictXMLText(streets[0]) != "123 Main St" || strictXMLText(streets[1]) != "Suite" {
		t.Errorf("reference ADR streets = %+v", streets)
	}
	parameters := strictXMLFirst(adr, strictCardXCardNamespace, "parameters")
	label := strictXMLFirst(parameters, strictCardXCardNamespace, "label")
	if got := strictXMLText(strictXMLFirst(label, strictCardXCardNamespace, "text")); got != "123 Main St\nAny Town, Suite" {
		t.Errorf("reference ADR LABEL = %q", got)
	}
	gender := strictXMLFirst(card, strictCardXCardNamespace, "gender")
	if strictXMLText(strictXMLFirst(gender, strictCardXCardNamespace, "sex")) != "O" || strictXMLText(strictXMLFirst(gender, strictCardXCardNamespace, "identity")) != "it's complicated" {
		t.Errorf("reference GENDER = %+v", gender)
	}
	clientpidmap := strictXMLFirst(card, strictCardXCardNamespace, "clientpidmap")
	if strictXMLText(strictXMLFirst(clientpidmap, strictCardXCardNamespace, "sourceid")) != "1" || strictXMLFirst(clientpidmap, strictCardXCardNamespace, "uri") == nil {
		t.Errorf("reference CLIENTPIDMAP = %+v", clientpidmap)
	}
	coffee := strictXMLFirst(card, strictCardXCardNamespace, "x-caldavtest-coffee")
	meta := strictXMLFirst(strictXMLFirst(coffee, strictCardXCardNamespace, "parameters"), strictCardXCardNamespace, "x-caldavtest-meta")
	if strictXMLText(strictXMLFirst(meta, strictCardXCardNamespace, "unknown")) != "Metadata" || strictXMLText(strictXMLFirst(coffee, strictCardXCardNamespace, "unknown")) != "Stenophylla;Guinea,Africa" {
		t.Errorf("reference unknown extension = %+v", coffee)
	}
	extension := strictXMLFirst(card, "http://www.w3.org/1999/xhtml", "a")
	if extension == nil || strictXMLAttr(extension, "", "href") != "https://example.test/" || strictXMLText(extension) != "My web page!" {
		t.Errorf("reference XML extension = %+v", extension)
	}
}

type strictXCardConversionFakeObject struct {
	path string
	body []byte
	uid  string
}

type strictXCardConversionFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardConversionFakeObject
	fault           string
	normalize       bool
	textAdvertised  bool
	xcardAdvertised bool
	puts            int
	gets            int
	reports         int
	queryOK         bool
	multigetOK      bool
}

func newStrictXCardConversionFake() *strictXCardConversionFake {
	return &strictXCardConversionFake{
		addressbooks: map[string]bool{}, objects: map[string]strictXCardConversionFakeObject{},
		textAdvertised: true, xcardAdvertised: true,
	}
}

func (f *strictXCardConversionFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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

func strictXCardConversionReferenceResponse(path, contentType, version string, payload []byte, nested bool) string {
	data := xmlEsc(string(payload))
	if nested {
		data = string(payload)
	}
	attributes := `content-type="` + xmlEsc(contentType) + `"`
	if version != "" {
		attributes += ` version="` + xmlEsc(version) + `"`
	}
	return fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop><C:address-data %s>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(path), attributes, data)
}

func (f *strictXCardConversionFake) reportObject() (strictXCardConversionFakeObject, bool) {
	for _, object := range f.objects {
		return object, true
	}
	return strictXCardConversionFakeObject{}, false
}

func (f *strictXCardConversionFake) serveReport(w http.ResponseWriter, r *http.Request, body []byte) {
	f.reports++
	object, exists := f.reportObject()
	root, err := strictParseXML(body)
	if !exists || err != nil {
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	report := root.Name.Local
	payload := strictXCardConversionReferenceExpected(object.uid)
	if f.normalize {
		payload = strictXCardConversionReferenceNormalize(payload)
	}
	contentType := strictXCardConversionMediaType
	version := "4.0"
	href := object.path
	nested := false
	extra := false
	switch report {
	case "addressbook-query":
		f.queryOK = r.Header.Get("Depth") == "1" && strings.Contains(string(body), `name="UID"`) && strings.Contains(string(body), xmlEsc(object.uid)) && strings.Contains(string(body), `content-type="application/vcard+xml"`) && strings.Contains(string(body), `version="4.0"`)
		if !f.queryOK {
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			return
		}
		if f.fault == "query-href" {
			href = "/wrong"
		}
		if f.fault == "query-media" {
			contentType = "text/vcard"
		}
		if f.fault == "query-nested" {
			nested = true
		}
		if f.fault == "query-version" {
			version = ""
		}
	case "addressbook-multiget":
		f.multigetOK = r.Header.Get("Depth") == "0" && strings.Contains(string(body), `<D:href>`+xmlEsc(object.path)+`</D:href>`) && strings.Contains(string(body), `content-type="application/vcard+xml"`) && strings.Contains(string(body), `version="4.0"`)
		if !f.multigetOK {
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			return
		}
		if f.fault == "multiget-extra" {
			extra = true
		}
	default:
		w.WriteHeader(405)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
	_, _ = fmt.Fprint(w, strictXCardConversionReferenceResponse(href, contentType, version, payload, nested))
	if extra {
		_, _ = fmt.Fprint(w, strictXCardConversionReferenceResponse("/extra", contentType, version, payload, false))
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictXCardConversionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		if f.fault == "reject-source" {
			w.WriteHeader(403)
			return
		}
		uid := strictXCardConversionReferenceUID(body)
		f.objects[path] = strictXCardConversionFakeObject{path: path, body: append([]byte(nil), body...), uid: uid}
		w.WriteHeader(201)
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictXCardConversionMediaType) {
			if f.fault == "get-status" {
				w.WriteHeader(400)
				return
			}
			payload := strictXCardConversionReferenceExpected(object.uid)
			switch f.fault {
			case "wrong-namespace":
				payload = []byte(strings.ReplaceAll(string(payload), strictCardXCardNamespace, "urn:example:wrong-vcard"))
			case "structured-mutation":
				payload = []byte(strings.Replace(string(payload), `<surname>Contact</surname><given>Structured</given>`, `<given>Structured</given><surname>Contact</surname>`, 1))
			case "extension-loss":
				payload = []byte(strings.Replace(string(payload), strictXCardConversionReferenceXML, "", 1))
			}
			if f.normalize {
				payload = strictXCardConversionReferenceNormalize(payload)
			}
			contentType := strictXCardConversionMediaType + "; charset=utf-8"
			if f.fault == "get-media" {
				contentType = "text/vcard; version=4.0"
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		body := object.body
		if f.normalize {
			body = strictXCardConversionReferenceNormalizePlain(body)
		}
		if f.fault == "source-mutation" {
			body = []byte(strings.Replace(string(body), "FN:Structured Contact", "FN:Changed Contact", 1))
		}
		w.Header().Set("Content-Type", strictExtensionVCard4MediaType)
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "REPORT":
		body, _ := io.ReadAll(r.Body)
		f.serveReport(w, r, body)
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

func runStrictXCardConversionFakeCase(t *testing.T, setup func(*strictXCardConversionFake)) (*strictXCardConversionFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardConversionFake()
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
	registerStrictXCardConversion(runner)
	runner.RunSelected(context.Background(), []string{"19e.21a-xcard-structured-conversion"})
	return fake, results.Snapshot()
}

func TestStrictXCardConversionReference(t *testing.T) {
	uid := "urn:caldavtest:xcard-structured:reference"
	source := strictXCardConversionSource(uid)
	document, err := strictBoundaryParseDocument(source, "4.0")
	if err != nil {
		t.Fatalf("invalid source fixture: %v", err)
	}
	if len(document.properties) != 19 {
		t.Errorf("source property count = %d, want 19", len(document.properties))
	}
	reference := strictXCardConversionReferenceExpected(uid)
	strictXCardConversionReferenceValidate(t, reference, uid)
	expectedRoot, err := strictParseXML(strictXCardConversionExpected(uid))
	if err != nil {
		t.Fatal(err)
	}
	referenceRoot, err := strictParseXML(reference)
	if err != nil {
		t.Fatal(err)
	}
	if strictXCardConversionCanonical(expectedRoot) != strictXCardConversionCanonical(referenceRoot) {
		t.Fatal("independent xCard reference differs from the production reference")
	}
	normalized := strictXCardConversionReferenceNormalize(reference)
	strictXCardConversionReferenceValidate(t, normalized, uid)
	normalizedRoot, err := strictParseXML(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if strictXCardConversionCanonical(expectedRoot) != strictXCardConversionCanonical(normalizedRoot) {
		t.Fatal("normalized xCard reference changed semantics")
	}
	if err := strictXCardConversionPlainEqual(source, strictXCardConversionReferenceNormalizePlain(source)); err != nil {
		t.Errorf("normalized plain source differs: %v", err)
	}
	for name, mutate := range map[string]func(string) string{
		"wrong-namespace": func(body string) string {
			return strings.ReplaceAll(body, strictCardXCardNamespace, "urn:example:wrong")
		},
		"structured-order": func(body string) string {
			return strings.Replace(body, `<surname>Contact</surname><given>Structured</given>`, `<given>Structured</given><surname>Contact</surname>`, 1)
		},
		"extension-loss": func(body string) string { return strings.Replace(body, strictXCardConversionReferenceXML, "", 1) },
		"version-injection": func(body string) string {
			return strings.Replace(body, `<vcard>`, `<vcard><version><text>4.0</text></version>`, 1)
		},
		"unknown-parameter-type": func(body string) string {
			return strings.Replace(body, `<x-caldavtest-meta><unknown>Metadata</unknown></x-caldavtest-meta>`, `<x-caldavtest-meta><text>Metadata</text></x-caldavtest-meta>`, 1)
		},
		"typed-value": func(body string) string { return strings.Replace(body, `-0500`, `-0600`, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			mutated, err := strictParseXML([]byte(mutate(string(reference))))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardConversionCanonical(expectedRoot) == strictXCardConversionCanonical(mutated) {
				t.Fatal("semantic mutation is canonically equivalent to the reference")
			}
		})
	}
	for name, mutate := range map[string]func(string) string{
		"ordinary-value": func(body string) string {
			return strings.Replace(body, "FN:Structured Contact", "FN:Changed Contact", 1)
		},
		"xml-attribute": func(body string) string {
			return strings.Replace(body, "https://example.test/", "https://wrong.test/", 1)
		},
		"extra-property": func(body string) string { return strings.Replace(body, "END:VCARD", "NOTE:extra\r\nEND:VCARD", 1) },
	} {
		t.Run("plain-"+name, func(t *testing.T) {
			if err := strictXCardConversionPlainEqual(source, []byte(mutate(string(source)))); err == nil {
				t.Fatal("plain semantic mutation was accepted")
			}
		})
	}
}

func strictXCardConversionDefaultDocument(property string) []byte {
	return []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:caldavtest:default-value\r\nFN:Default Contact\r\n" + property + "\r\nEND:VCARD\r\n")
}

func TestStrictXCardConversionDefaultValues(t *testing.T) {
	for _, test := range []struct {
		name     string
		property string
		base     string
		wantKind string
	}{
		{name: "photo URI", property: "PHOTO:https://example.test/photo.png", base: "PHOTO", wantKind: "uri"},
		{name: "sound URI", property: "SOUND:https://example.test/sound.au", base: "SOUND", wantKind: "uri"},
		{name: "key URI", property: "KEY:https://example.test/key.pem", base: "KEY", wantKind: "uri"},
		{name: "related URI", property: "RELATED:urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5", base: "RELATED", wantKind: "uri"},
		{name: "telephone text", property: "TEL:+1-555-0100", base: "TEL", wantKind: "text"},
		{name: "timezone text", property: "TZ:America/New_York", base: "TZ", wantKind: "text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			document, err := strictBoundaryParseDocument(strictXCardConversionDefaultDocument(test.property), "4.0")
			if err != nil {
				t.Fatal(err)
			}
			property := document.properties[len(document.properties)-1]
			if property.base != test.base || property.kind != test.wantKind {
				t.Errorf("property = %s kind %s, want %s kind %s", property.base, property.kind, test.base, test.wantKind)
			}
		})
	}
	for _, test := range []struct {
		name    string
		without string
		with    string
	}{
		{name: "photo", without: "PHOTO;MEDIATYPE=image/png:https://example.test/photo.png", with: "PHOTO;MEDIATYPE=image/png;VALUE=\"URI\":https://example.test/photo.png"},
		{name: "telephone", without: "TEL:+1-555-0100", with: "TEL;VALUE=text:+1-555-0100"},
		{name: "key", without: "KEY:https://example.test/key.pem", with: "KEY;VALUE=uri:https://example.test/key.pem"},
		{name: "birthday", without: "BDAY:19960415", with: "BDAY;VALUE=date-and-or-time:19960415"},
		{name: "grouped and folded", without: "item1.FN:Parameter Contact", with: "item1.FN;VALUE=\"TEXT\":Parameter \r\n Contact"},
	} {
		t.Run("equivalent "+test.name, func(t *testing.T) {
			without := strictXCardConversionDefaultDocument(test.without)
			with := strictXCardConversionDefaultDocument(test.with)
			if err := strictXCardConversionPlainEqual(without, with); err != nil {
				t.Errorf("default VALUE addition changed semantics: %v", err)
			}
			if err := strictXCardConversionPlainEqual(with, without); err != nil {
				t.Errorf("default VALUE removal changed semantics: %v", err)
			}
		})
	}
	for _, test := range []struct {
		name   string
		first  string
		second string
	}{
		{name: "telephone type", first: "TEL;VALUE=uri:tel:+1-555-0100", second: "TEL;VALUE=text:tel:+1-555-0100"},
		{name: "photo type", first: "PHOTO;VALUE=text:https://example.test/photo.png", second: "PHOTO:https://example.test/photo.png"},
		{name: "extension type", first: "X-CALDAVTEST-VALUE;VALUE=uri:https://example.test", second: "X-CALDAVTEST-VALUE;VALUE=text:https://example.test"},
	} {
		t.Run("different "+test.name, func(t *testing.T) {
			if err := strictXCardConversionPlainEqual(strictXCardConversionDefaultDocument(test.first), strictXCardConversionDefaultDocument(test.second)); err == nil {
				t.Error("type-changing VALUE mutation was accepted")
			}
		})
	}
}

func TestStrictXCardConversionEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictXCardConversionFake)
		want        harness.Status
		wantDetail  string
		wantPuts    int
		wantGets    int
		wantReports int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 1, wantGets: 2, wantReports: 2},
		{name: "normalized", setup: func(fake *strictXCardConversionFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 1, wantGets: 2, wantReports: 2},
		{name: "text vCard not advertised", setup: func(fake *strictXCardConversionFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/vCard 4.0"},
		{name: "xCard not advertised", setup: func(fake *strictXCardConversionFake) {
			fake.xcardAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard 4.0"},
		{name: "source rejected", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "reject-source"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "get-status"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "GET media", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "get-media"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "wrong namespace", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "wrong-namespace"
		}, want: harness.StatusFail, wantDetail: "differs from the source semantics", wantPuts: 1, wantGets: 1},
		{name: "structured mutation", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "structured-mutation"
		}, want: harness.StatusFail, wantDetail: "differs from the source semantics", wantPuts: 1, wantGets: 1},
		{name: "extension loss", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "extension-loss"
		}, want: harness.StatusFail, wantDetail: "differs from the source semantics", wantPuts: 1, wantGets: 1},
		{name: "query href", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "query-href"
		}, want: harness.StatusFail, wantDetail: "href", wantPuts: 1, wantGets: 1, wantReports: 1},
		{name: "query media", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "query-media"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1, wantReports: 1},
		{name: "query default version", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "query-version"
		}, want: harness.StatusFail, wantDetail: "version", wantPuts: 1, wantGets: 1, wantReports: 1},
		{name: "query nested payload", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "query-nested"
		}, want: harness.StatusFail, wantDetail: "escaped text payload", wantPuts: 1, wantGets: 1, wantReports: 1},
		{name: "multiget extra response", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "multiget-extra"
		}, want: harness.StatusFail, wantDetail: "response count", wantPuts: 1, wantGets: 1, wantReports: 2},
		{name: "source mutation", setup: func(fake *strictXCardConversionFake) {
			fake.fault = "source-mutation"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 1, wantGets: 2, wantReports: 2},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardConversionFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("xCard conversion result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.reports != profile.wantReports {
				t.Errorf("PUT/GET/REPORT = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, profile.wantPuts, profile.wantGets, profile.wantReports)
			}
			if profile.want == harness.StatusPass && (!fake.queryOK || !fake.multigetOK) {
				t.Errorf("REPORT request validation = query %t multiget %t, want both true", fake.queryOK, fake.multigetOK)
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
