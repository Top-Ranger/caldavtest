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

type strictXCardPropertyReferenceFixture struct {
	element  string
	fragment string
}

var strictXCardPropertyReferenceFixtures = map[string]strictXCardPropertyReferenceFixture{
	"source-altid":      {element: "source", fragment: `<source><parameters><pref><integer>1</integer></pref><altid><text>source</text></altid></parameters><uri>https://example.test/source.vcf</uri></source>`},
	"kind":              {element: "kind", fragment: `<kind><text>individual</text></kind>`},
	"nickname-language": {element: "nickname", fragment: `<nickname><parameters><language><language-tag>en</language-tag></language></parameters><text>Johnny</text><text>John</text></nickname>`},
	"note-language":     {element: "note", fragment: "<note><parameters><altid><text>note</text></altid><language><language-tag>en</language-tag></language></parameters><text>First line\nSecond line</text></note>"},
	"title-language":    {element: "title", fragment: `<title><parameters><language><language-tag>fr</language-tag></language></parameters><text>Directeur</text></title>`},
	"role-altid":        {element: "role", fragment: `<role><parameters><altid><text>role</text></altid></parameters><text>Researcher</text></role>`},
	"logo":              {element: "logo", fragment: `<logo><parameters><mediatype><text>image/png</text></mediatype></parameters><uri>https://example.test/logo.png</uri></logo>`},
	"member":            {element: "kind", fragment: `<kind><text>group</text></kind><member><parameters><pref><integer>01</integer></pref></parameters><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></member>`},
	"impp":              {element: "impp", fragment: `<impp><parameters><type><text>work</text></type></parameters><uri>xmpp:contact@example.test</uri></impp>`},
	"sound":             {element: "sound", fragment: `<sound><parameters><mediatype><text>audio/basic</text></mediatype></parameters><uri>https://example.test/sound.au</uri></sound>`},
	"url":               {element: "url", fragment: `<url><uri>https://example.test/a,b;c:d</uri></url>`},
	"fburl":             {element: "fburl", fragment: `<fburl><uri>https://example.test/freebusy</uri></fburl>`},
	"caladruri":         {element: "caladruri", fragment: `<caladruri><uri>https://example.test/calendar/alice</uri></caladruri>`},
	"caluri":            {element: "caluri", fragment: `<caluri><uri>https://example.test/calendar</uri></caluri>`},
	"geo":               {element: "geo", fragment: `<geo><uri>geo:37.386013,-122.082932</uri></geo>`},
	"prodid":            {element: "prodid", fragment: `<prodid><text>-//caldavtest//EN</text></prodid>`},
	"adr-geo-tz":        {element: "adr", fragment: `<adr><parameters><tz><text>America/New_York</text></tz><geo><uri>geo:37.386013,-122.082932</uri></geo></parameters><pobox></pobox><ext></ext><street>1 Main St</street><locality>Town</locality><region>CA</region><code>12345</code><country>USA</country></adr>`},
}

func strictXCardPropertyReferenceDocument(uid, name string) []byte {
	fixture := strictXCardPropertyReferenceFixtures[name]
	return []byte(`<vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` + fixture.fragment + `<fn><text>Property Contact</text></fn><uid><uri>` + xmlEsc(uid) + `</uri></uid></vcard></vcards>`)
}

func strictXCardPropertyReferenceNormalize(body []byte) []byte {
	text := strings.Replace(string(body), `<integer>01</integer>`, `<integer>1</integer>`, 1)
	return []byte(strings.ReplaceAll(text, "><", ">\n  <"))
}

func strictXCardPropertyReferenceNormalizePlain(body []byte, fixture strictXCardPropertyFixture) []byte {
	lines := strings.Split(strings.TrimSuffix(string(body), "\r\n"), "\r\n")
	replacer := strings.NewReplacer(
		"ALTID=", "altid=", "LANGUAGE=", "language=", "PREF=", "pref=",
		"TYPE=", "type=", "MEDIATYPE=", "mediatype=", "GEO=", "geo=",
		"TZ=", "tz=", "VALUE=", "value=",
	)
	var normalized []string
	for _, line := range lines {
		if strings.HasPrefix(line, "FN:") {
			continue
		}
		if line == "END:VCARD" {
			normalized = append(normalized, "FN:Property \r\n Contact")
		}
		if line != "BEGIN:VCARD" && line != "VERSION:4.0" && line != "END:VCARD" && !strings.HasPrefix(line, "UID:") {
			line = replacer.Replace(line)
			switch fixture.name {
			case "member":
				line = strings.Replace(line, "pref=1", "pref=01", 1)
			case "nickname-language", "note-language":
				line = strings.Replace(line, "language=en", "language=EN", 1)
			case "title-language":
				line = strings.Replace(line, "language=fr", "language=FR", 1)
			case "impp":
				line = strings.Replace(line, "type=work", "type=WORK", 1)
			}
		}
		normalized = append(normalized, line)
	}
	return []byte(strings.Join(normalized, "\r\n") + "\r\n")
}

func strictXCardPropertyReferenceUID(body []byte) string {
	for _, line := range strings.Split(string(body), "\r\n") {
		if strings.HasPrefix(line, "UID:") {
			return strings.TrimPrefix(line, "UID:")
		}
	}
	return ""
}

type strictXCardPropertyFakeObject struct {
	path    string
	body    []byte
	uid     string
	fixture string
}

type strictXCardPropertyFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardPropertyFakeObject
	fault           string
	faultFixture    string
	normalize       bool
	textAdvertised  bool
	xcardAdvertised bool
	puts            int
	gets            int
}

func newStrictXCardPropertyFake() *strictXCardPropertyFake {
	return &strictXCardPropertyFake{
		addressbooks: map[string]bool{}, objects: map[string]strictXCardPropertyFakeObject{},
		textAdvertised: true, xcardAdvertised: true,
	}
}

func (f *strictXCardPropertyFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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

func (f *strictXCardPropertyFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		f.objects[path] = strictXCardPropertyFakeObject{path: path, body: append([]byte(nil), body...), uid: strictXCardPropertyReferenceUID(body), fixture: name}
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
			payload := strictXCardPropertyReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				switch f.fault {
				case "wrong-namespace":
					payload = []byte(strings.ReplaceAll(string(payload), strictCardXCardNamespace, "urn:example:wrong-vcard"))
				case "parameter-mutation":
					payload = []byte(strings.Replace(string(payload), `<language-tag>en</language-tag>`, `<language-tag>fr</language-tag>`, 1))
				case "typed-mutation":
					payload = []byte(strings.Replace(string(payload), `<integer>01</integer>`, `<integer>02</integer>`, 1))
				case "extension-loss":
					payload = []byte(strings.Replace(string(payload), strictXCardPropertyReferenceFixtures[object.fixture].fragment, "", 1))
				case "structured-mutation":
					payload = []byte(strings.Replace(string(payload), `<street>1 Main St</street><locality>Town</locality>`, `<locality>Town</locality><street>1 Main St</street>`, 1))
				}
			}
			if f.normalize {
				payload = strictXCardPropertyReferenceNormalize(payload)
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
			body = strictXCardPropertyReferenceNormalizePlain(body, strictXCardPropertyFixture{name: object.fixture})
		}
		if f.fault == "source-mutation" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "First line", "Changed line", 1))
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

func runStrictXCardPropertyFakeCase(t *testing.T, setup func(*strictXCardPropertyFake)) (*strictXCardPropertyFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardPropertyFake()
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
	registerStrictXCardProperties(runner)
	runner.RunSelected(context.Background(), []string{"19e.21c-xcard-standard-properties"})
	return fake, results.Snapshot()
}

func TestStrictXCardPropertyReference(t *testing.T) {
	fixtures := strictXCardPropertyFixtures()
	if len(fixtures) != 17 || len(strictXCardPropertyReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 17", len(fixtures), len(strictXCardPropertyReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-property:" + fixture.name + ":reference"
			source := strictXCardPropertySource(uid, fixture)
			document, err := strictBoundaryParseDocument(source, "4.0")
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			wantProperties, wantChildren := 4, 3
			if fixture.name == "member" {
				wantProperties, wantChildren = 5, 4
				if !strings.Contains(string(source), "KIND:group\r\nMEMBER;PREF=1:") {
					t.Error("MEMBER source lacks its required KIND:group companion")
				}
			}
			if len(document.properties) != wantProperties {
				t.Errorf("source property count = %d, want %d", len(document.properties), wantProperties)
			}
			reference := strictXCardPropertyReferenceFixtures[fixture.name]
			referenceBody := strictXCardPropertyReferenceDocument(uid, fixture.name)
			referenceRoot, err := strictParseXML(referenceBody)
			if err != nil {
				t.Fatal(err)
			}
			card := strictXMLFirst(referenceRoot, strictCardXCardNamespace, "vcard")
			if card == nil || len(card.Children) != wantChildren || card.Children[0].Name.Local != reference.element {
				t.Errorf("reference structure = %+v, want first element %s and %d children", card, reference.element, wantChildren)
			}
			if strictXMLFirst(card, strictCardXCardNamespace, "version") != nil {
				t.Error("reference contains VERSION")
			}
			expectedRoot, err := strictParseXML(strictXCardPropertyExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(referenceRoot) {
				t.Error("independent reference differs from the production reference")
			}
			normalizedRoot, err := strictParseXML(strictXCardPropertyReferenceNormalize(referenceBody))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(normalizedRoot) {
				t.Error("normalized reference changed semantics")
			}
			if err := strictXCardConversionPlainEqual(source, strictXCardPropertyReferenceNormalizePlain(source, fixture)); err != nil {
				t.Errorf("normalized plain source differs: %v", err)
			}
		})
	}
}

func TestStrictXCardPropertyReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		fixture string
		old     string
		new     string
	}{
		{fixture: "source-altid", old: "<text>source</text>", new: "<text>changed</text>"},
		{fixture: "nickname-language", old: "<language-tag>en</language-tag>", new: "<language-tag>fr</language-tag>"},
		{fixture: "note-language", old: "First line\nSecond line", new: "Changed line\nSecond line"},
		{fixture: "member", old: "<integer>01</integer>", new: "<integer>02</integer>"},
		{fixture: "impp", old: "xmpp:contact@example.test", new: "mailto:contact@example.test"},
		{fixture: "url", old: "https://example.test/a,b;c:d", new: "https://example.test/changed"},
		{fixture: "kind", old: "<text>individual</text>", new: "<text>group</text>"},
		{fixture: "adr-geo-tz", old: "<street>1 Main St</street><locality>Town</locality>", new: "<locality>Town</locality><street>1 Main St</street>"},
		{fixture: "adr-geo-tz", old: "<tz><text>America/New_York</text></tz>", new: "<tz><uri>America/New_York</uri></tz>"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-property:mutation"
			var fixture strictXCardPropertyFixture
			for _, candidate := range strictXCardPropertyFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			expectedRoot, err := strictParseXML(strictXCardPropertyExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			mutatedBody := strings.Replace(string(strictXCardPropertyReferenceDocument(uid, test.fixture)), test.old, test.new, 1)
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

func TestStrictXCardPropertyEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictXCardPropertyFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 17, wantGets: 34},
		{name: "normalized", setup: func(fake *strictXCardPropertyFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 17, wantGets: 34},
		{name: "text vCard not advertised", setup: func(fake *strictXCardPropertyFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/vCard 4.0"},
		{name: "xCard not advertised", setup: func(fake *strictXCardPropertyFake) {
			fake.xcardAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard 4.0"},
		{name: "source rejected", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "source-altid"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "get-status"
			fake.faultFixture = "source-altid"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "GET media", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "get-media"
			fake.faultFixture = "source-altid"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "wrong namespace", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "wrong-namespace"
			fake.faultFixture = "source-altid"
		}, want: harness.StatusFail, wantDetail: "property, parameter, or value", wantPuts: 1, wantGets: 1},
		{name: "parameter mutation", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "parameter-mutation"
			fake.faultFixture = "nickname-language"
		}, want: harness.StatusFail, wantDetail: "property, parameter, or value", wantPuts: 3, wantGets: 5},
		{name: "typed mutation", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "typed-mutation"
			fake.faultFixture = "member"
		}, want: harness.StatusFail, wantDetail: "property, parameter, or value", wantPuts: 8, wantGets: 15},
		{name: "extension loss", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "extension-loss"
			fake.faultFixture = "caluri"
		}, want: harness.StatusFail, wantDetail: "property, parameter, or value", wantPuts: 14, wantGets: 27},
		{name: "structured mutation", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "structured-mutation"
			fake.faultFixture = "adr-geo-tz"
		}, want: harness.StatusFail, wantDetail: "property, parameter, or value", wantPuts: 17, wantGets: 33},
		{name: "source mutation", setup: func(fake *strictXCardPropertyFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "note-language"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 4, wantGets: 8},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardPropertyFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("xCard property result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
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
