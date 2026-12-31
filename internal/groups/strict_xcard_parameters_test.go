package groups

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictXCardParameterReferenceFixture struct {
	fragment         string
	sourceProperties int
	targetChildren   int
}

var strictXCardParameterReferenceFixtures = map[string]strictXCardParameterReferenceFixture{
	"fn-altid": {
		fragment:         `<fn><parameters><language><language-tag>fr</language-tag></language><altid><text>name</text></altid></parameters><text>Contact Paramètre</text></fn><fn><parameters><language><language-tag>en</language-tag></language><altid><text>name</text></altid></parameters><text>Parameter Contact</text></fn>`,
		sourceProperties: 5,
		targetChildren:   4,
	},
	"n-altid": {
		fragment:         `<n><parameters><language><language-tag>fr</language-tag></language><altid><text>name</text></altid></parameters><surname>Contact</surname><given>Structuré</given><additional></additional><prefix></prefix><suffix></suffix></n><n><parameters><language><language-tag>en</language-tag></language><altid><text>name</text></altid></parameters><surname>Contact</surname><given>Structured</given><additional></additional><prefix></prefix><suffix></suffix></n>`,
		sourceProperties: 5,
		targetChildren:   4,
	},
	"n-lists": {
		fragment:         `<n><parameters><sort-as><text>Contact</text><text>Structured</text></sort-as></parameters><surname>Contact</surname><surname>Family</surname><given>Structured</given><given>Paul</given><additional></additional><prefix>Dr.</prefix><prefix>Prof.</prefix><suffix>Jr.</suffix><suffix>M.D.</suffix></n>`,
		sourceProperties: 4,
		targetChildren:   3,
	},
	"email-pref": {
		fragment:         `<email><parameters><pref><integer>0100</integer></pref><type><text>home</text></type></parameters><text>home@example.test</text></email><email><parameters><pref><integer>01</integer></pref><type><text>work</text></type></parameters><text>work@example.test</text></email>`,
		sourceProperties: 5,
		targetChildren:   4,
	},
	"pid-maps": {
		fragment:         `<clientpidmap><sourceid>002</sourceid><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></clientpidmap><clientpidmap><sourceid>01</sourceid><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></clientpidmap><email><parameters><pid><text>1.1</text><text>2.1</text></pid></parameters><text>contact@example.test</text></email>`,
		sourceProperties: 6,
		targetChildren:   5,
	},
	"group-multi": {
		fragment:         `<group name="item1"><title><parameters><language><language-tag>en</language-tag></language></parameters><text>Researcher</text></title><email><parameters><type><text>work</text></type></parameters><text>contact@example.test</text></email></group>`,
		sourceProperties: 5,
		targetChildren:   3,
	},
	"tz-default":      {fragment: `<tz><text>America/New_York</text></tz>`, sourceProperties: 4, targetChildren: 3},
	"sound-default":   {fragment: `<sound><parameters><mediatype><text>audio/basic</text></mediatype></parameters><uri>https://example.test/sound.au</uri></sound>`, sourceProperties: 4, targetChildren: 3},
	"photo-default":   {fragment: `<photo><parameters><mediatype><text>image/png</text></mediatype></parameters><uri>https://example.test/photo.png</uri></photo>`, sourceProperties: 4, targetChildren: 3},
	"tel-default":     {fragment: `<tel><text>+1-555-0100</text></tel>`, sourceProperties: 4, targetChildren: 3},
	"key-default":     {fragment: `<key><uri>https://example.test/key.pem</uri></key>`, sourceProperties: 4, targetChildren: 3},
	"related-default": {fragment: `<related><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></related>`, sourceProperties: 4, targetChildren: 3},
	"bday-default":    {fragment: `<bday><date>19960415</date></bday>`, sourceProperties: 4, targetChildren: 3},
	"prodid-default":  {fragment: `<prodid><text>-//caldavtest//EN</text></prodid>`, sourceProperties: 4, targetChildren: 3},
}

func strictXCardParameterReferenceDocument(uid, name string) []byte {
	fixture := strictXCardParameterReferenceFixtures[name]
	return []byte(`<vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` + fixture.fragment + `<fn><text>Parameter Contact</text></fn><uid><uri>` + xmlEsc(uid) + `</uri></uid></vcard></vcards>`)
}

func strictXCardParameterReferenceNormalize(body []byte) []byte {
	return []byte(strings.ReplaceAll(string(body), "><", ">\n  <"))
}

func strictXCardParameterReferenceReverseParameters(line string) string {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return line
	}
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	for left, right := 1, len(nameAndParameters)-1; left < right; left, right = left+1, right-1 {
		nameAndParameters[left], nameAndParameters[right] = nameAndParameters[right], nameAndParameters[left]
	}
	return strings.Join(nameAndParameters, ";") + ":" + strings.Join(parts[1:], ":")
}

func strictXCardParameterReferenceNormalizePlain(body []byte, name string) []byte {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil || len(lines) < 4 {
		panic("invalid parameter reference fixture")
	}
	normalized := []string{string(lines[0]), string(lines[1])}
	for index := len(lines) - 2; index >= 2; index-- {
		line := string(lines[index])
		line = strings.NewReplacer(";VALUE=text", "", ";VALUE=uri", "", ";VALUE=date-and-or-time", "").Replace(line)
		if line == "FN:Parameter Contact" {
			line = "FN:Parameter \r\n Contact"
		}
		if name == "tel-default" && strings.HasPrefix(line, "TEL:") {
			line = "TEL;value=text" + strings.TrimPrefix(line, "TEL")
		}
		if name == "email-pref" {
			line = strings.Replace(line, "PREF=1:work", "PREF=01:work", 1)
		}
		if name == "pid-maps" {
			line = strings.Replace(line, "CLIENTPIDMAP:1;", "CLIENTPIDMAP:01;", 1)
			line = strings.Replace(line, "CLIENTPIDMAP:2;", "CLIENTPIDMAP:002;", 1)
		}
		line = strings.NewReplacer(
			"LANGUAGE=en", "LANGUAGE=EN", "LANGUAGE=fr", "LANGUAGE=FR",
			"TYPE=work", "TYPE=WORK", "TYPE=home", "TYPE=HOME",
			"ALTID=", "altid=", "LANGUAGE=", "language=", "PREF=", "pref=",
			"TYPE=", "type=", "MEDIATYPE=", "mediatype=", "SORT-AS=", "sort-as=",
			"PID=", "pid=", "VALUE=", "value=",
		).Replace(line)
		normalized = append(normalized, strictXCardParameterReferenceReverseParameters(line))
	}
	normalized = append(normalized, string(lines[len(lines)-1]))
	return []byte(strings.Join(normalized, "\r\n") + "\r\n")
}

func strictXCardParameterReferenceUID(body []byte) string {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		return ""
	}
	for _, raw := range lines {
		parts := strictICalSplitUnquoted(string(raw), ':')
		if len(parts) < 2 {
			continue
		}
		name := strictICalSplitUnquoted(parts[0], ';')[0]
		base := strings.ToUpper(strings.TrimSpace(name))
		if dot := strings.LastIndex(base, "."); dot >= 0 {
			base = base[dot+1:]
		}
		if base == "UID" {
			return strings.Join(parts[1:], ":")
		}
	}
	return ""
}

func strictXCardParameterTestFixture(t *testing.T, name string) strictXCardParameterFixture {
	t.Helper()
	for _, fixture := range strictXCardParameterFixtures() {
		if fixture.name == name {
			return fixture
		}
	}
	t.Fatalf("unknown fixture %q", name)
	return strictXCardParameterFixture{}
}

func strictXCardParameterReferenceValidatePID(t *testing.T, card *strictXMLNode) {
	t.Helper()
	maps := map[int]bool{}
	for _, mapping := range strictXMLChildren(card, strictCardXCardNamespace, "clientpidmap") {
		sourceText := strictXMLText(strictXMLFirst(mapping, strictCardXCardNamespace, "sourceid"))
		source, err := strconv.Atoi(sourceText)
		if err != nil || source <= 0 {
			t.Errorf("CLIENTPIDMAP source = %q, want a positive integer", sourceText)
			continue
		}
		maps[source] = true
		parameters := strictXMLFirst(mapping, strictCardXCardNamespace, "parameters")
		if strictXMLFirst(parameters, strictCardXCardNamespace, "pid") != nil {
			t.Error("CLIENTPIDMAP unexpectedly has a PID parameter")
		}
	}
	if len(maps) != 2 {
		t.Errorf("CLIENTPIDMAP count = %d, want 2", len(maps))
	}
	email := strictXMLFirst(card, strictCardXCardNamespace, "email")
	parameters := strictXMLFirst(email, strictCardXCardNamespace, "parameters")
	pid := strictXMLFirst(parameters, strictCardXCardNamespace, "pid")
	values := strictXMLChildren(pid, strictCardXCardNamespace, "text")
	if len(values) != 2 {
		t.Errorf("PID value count = %d, want 2", len(values))
	}
	for _, value := range values {
		sourceText, _, found := strings.Cut(strictXMLText(value), ".")
		source, err := strconv.Atoi(sourceText)
		if !found || err != nil || !maps[source] {
			t.Errorf("PID value %q has no matching CLIENTPIDMAP", strictXMLText(value))
		}
	}
}

func TestStrictXCardParameterReference(t *testing.T) {
	fixtures := strictXCardParameterFixtures()
	if len(fixtures) != 14 || len(strictXCardParameterReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 14", len(fixtures), len(strictXCardParameterReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-parameter:" + fixture.name + ":reference"
			source := strictXCardParameterSource(uid, fixture)
			document, err := strictBoundaryParseDocument(source, "4.0")
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			reference := strictXCardParameterReferenceFixtures[fixture.name]
			if len(document.properties) != reference.sourceProperties {
				t.Errorf("source property count = %d, want %d", len(document.properties), reference.sourceProperties)
			}
			referenceBody := strictXCardParameterReferenceDocument(uid, fixture.name)
			referenceRoot, err := strictParseXML(referenceBody)
			if err != nil {
				t.Fatal(err)
			}
			card := strictXMLFirst(referenceRoot, strictCardXCardNamespace, "vcard")
			if card == nil || len(card.Children) != reference.targetChildren {
				t.Errorf("reference structure = %+v, want %d children", card, reference.targetChildren)
			}
			if strictXMLFirst(card, strictCardXCardNamespace, "version") != nil {
				t.Error("reference contains VERSION")
			}
			switch fixture.name {
			case "fn-altid":
				if got := len(strictXMLChildren(card, strictCardXCardNamespace, "fn")); got != 3 {
					t.Errorf("FN instance count = %d, want 3", got)
				}
			case "n-altid":
				if got := len(strictXMLChildren(card, strictCardXCardNamespace, "n")); got != 2 {
					t.Errorf("N instance count = %d, want 2", got)
				}
			case "n-lists":
				n := strictXMLFirst(card, strictCardXCardNamespace, "n")
				for element, want := range map[string]int{"surname": 2, "given": 2, "additional": 1, "prefix": 2, "suffix": 2} {
					if got := len(strictXMLChildren(n, strictCardXCardNamespace, element)); got != want {
						t.Errorf("N %s count = %d, want %d", element, got, want)
					}
				}
			case "email-pref":
				var preferences []string
				for _, email := range strictXMLChildren(card, strictCardXCardNamespace, "email") {
					parameters := strictXMLFirst(email, strictCardXCardNamespace, "parameters")
					pref := strictXMLFirst(parameters, strictCardXCardNamespace, "pref")
					preferences = append(preferences, strictXMLText(strictXMLFirst(pref, strictCardXCardNamespace, "integer")))
				}
				if len(preferences) != 2 || preferences[0] != "0100" || preferences[1] != "01" {
					t.Errorf("reference PREF lexical forms = %v, want [0100 01]", preferences)
				}
			case "pid-maps":
				strictXCardParameterReferenceValidatePID(t, card)
			case "group-multi":
				groups := strictXMLChildren(card, strictCardXCardNamespace, "group")
				if len(groups) != 1 || len(groups[0].Children) != 2 || strictXMLAttr(groups[0], "", "name") != "item1" {
					t.Errorf("reference group structure = %+v", groups)
				}
			}
			expectedRoot, err := strictParseXML(strictXCardParameterExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(referenceRoot) {
				t.Error("independent reference differs from the production reference")
			}
			normalizedRoot, err := strictParseXML(strictXCardParameterReferenceNormalize(referenceBody))
			if err != nil {
				t.Fatal(err)
			}
			if strictXCardValueCanonical(expectedRoot) != strictXCardValueCanonical(normalizedRoot) {
				t.Error("normalized reference changed semantics")
			}
			normalizedPlain := strictXCardParameterReferenceNormalizePlain(source, fixture.name)
			if bytes.Equal(source, normalizedPlain) {
				t.Error("plain normalization was a no-op")
			}
			if err := strictXCardConversionPlainEqual(source, normalizedPlain); err != nil {
				t.Errorf("normalized plain source differs: %v", err)
			}
		})
	}
}

func TestStrictXCardParameterCardinality(t *testing.T) {
	uid := "urn:caldavtest:xcard-parameter:cardinality"
	fnFixture := strictXCardParameterTestFixture(t, "fn-altid")
	fnDocument, err := strictBoundaryParseDocument(strictXCardParameterSource(uid, fnFixture), "4.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := strictBoundaryActualCount(fnDocument.properties, "FN"); got != 3 {
		t.Errorf("FN actual count = %d, want 3", got)
	}
	if got := strictBoundaryLogicalCount(fnDocument.properties, "FN"); got != 2 {
		t.Errorf("FN logical count = %d, want 2", got)
	}
	duplicate := strictXCardParameterFixture{name: "duplicate", properties: []string{"FN;VALUE=text:Parameter Contact"}}
	duplicateDocument, err := strictBoundaryParseDocument(strictXCardParameterSource(uid, duplicate), "4.0")
	if err != nil {
		t.Fatalf("duplicate FN was rejected: %v", err)
	}
	if got := strictBoundaryActualCount(duplicateDocument.properties, "FN"); got != 2 {
		t.Errorf("duplicate FN count = %d, want 2", got)
	}
	nFixture := strictXCardParameterTestFixture(t, "n-altid")
	nSource := strictXCardParameterSource(uid, nFixture)
	nDocument, err := strictBoundaryParseDocument(nSource, "4.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := strictBoundaryActualCount(nDocument.properties, "N"); got != 2 {
		t.Errorf("N actual count = %d, want 2", got)
	}
	if got := strictBoundaryLogicalCount(nDocument.properties, "N"); got != 1 {
		t.Errorf("N logical count = %d, want 1", got)
	}
	for name, mutated := range map[string]string{
		"untagged N":     strings.Replace(string(nSource), "END:VCARD", "N:Other;Name;;;\r\nEND:VCARD", 1),
		"distinct ALTID": strings.Replace(string(nSource), "ALTID=name", "ALTID=other", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := strictBoundaryParseDocument([]byte(mutated), "4.0"); err == nil {
				t.Error("invalid N logical cardinality was accepted")
			}
		})
	}
	emailSource := string(strictXCardParameterSource(uid, strictXCardParameterTestFixture(t, "email-pref")))
	for _, preference := range []string{"0", "101"} {
		t.Run("PREF "+preference, func(t *testing.T) {
			mutated := strings.Replace(emailSource, "PREF=1:work", "PREF="+preference+":work", 1)
			if _, err := strictBoundaryParseDocument([]byte(mutated), "4.0"); err == nil {
				t.Error("out-of-range PREF was accepted")
			}
		})
	}
}

func TestStrictXCardParameterReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		fixture string
		old     string
		new     string
	}{
		{fixture: "fn-altid", old: `<fn><text>Parameter Contact</text></fn>`, new: ""},
		{fixture: "n-altid", old: `<altid><text>name</text></altid>`, new: `<altid><text>other</text></altid>`},
		{fixture: "n-lists", old: `<surname>Contact</surname><surname>Family</surname><given>Structured</given>`, new: `<given>Structured</given><surname>Contact</surname><surname>Family</surname>`},
		{fixture: "email-pref", old: `<integer>0100</integer>`, new: `<integer>0101</integer>`},
		{fixture: "pid-maps", old: `<text>2.1</text>`, new: `<text>3.1</text>`},
		{fixture: "group-multi", old: `name="item1"`, new: `name="item2"`},
		{fixture: "tel-default", old: `<tel><text>+1-555-0100</text></tel>`, new: `<tel><uri>+1-555-0100</uri></tel>`},
		{fixture: "key-default", old: `<key><uri>https://example.test/key.pem</uri></key>`, new: `<key><text>https://example.test/key.pem</text></key>`},
		{fixture: "prodid-default", old: strictXCardParameterReferenceFixtures["prodid-default"].fragment, new: ""},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			uid := "urn:caldavtest:xcard-parameter:mutation"
			fixture := strictXCardParameterTestFixture(t, test.fixture)
			expectedRoot, err := strictParseXML(strictXCardParameterExpected(uid, fixture))
			if err != nil {
				t.Fatal(err)
			}
			reference := string(strictXCardParameterReferenceDocument(uid, test.fixture))
			mutatedBody := strings.Replace(reference, test.old, test.new, 1)
			if mutatedBody == reference {
				t.Fatal("mutation vector was a no-op")
			}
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

type strictXCardParameterFakeObject struct {
	path    string
	body    []byte
	uid     string
	fixture string
}

type strictXCardParameterFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardParameterFakeObject
	fault           string
	faultFixture    string
	normalize       bool
	textAdvertised  bool
	xcardAdvertised bool
	puts            int
	gets            int
}

func newStrictXCardParameterFake() *strictXCardParameterFake {
	return &strictXCardParameterFake{
		addressbooks: map[string]bool{}, objects: map[string]strictXCardParameterFakeObject{},
		textAdvertised: true, xcardAdvertised: true,
	}
}

func (f *strictXCardParameterFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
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

func (f *strictXCardParameterFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		f.objects[path] = strictXCardParameterFakeObject{path: path, body: append([]byte(nil), body...), uid: strictXCardParameterReferenceUID(body), fixture: name}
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
			payload := strictXCardParameterReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				switch f.fault {
				case "wrong-namespace":
					payload = []byte(strings.ReplaceAll(string(payload), strictCardXCardNamespace, "urn:example:wrong-vcard"))
				case "parameter-mutation":
					payload = []byte(strings.Replace(string(payload), `<language-tag>en</language-tag>`, `<language-tag>de</language-tag>`, 1))
				case "cardinality-mutation":
					payload = []byte(strings.Replace(string(payload), `<fn><text>Parameter Contact</text></fn>`, "", 1))
				case "structured-mutation":
					payload = []byte(strings.Replace(string(payload), `<surname>Contact</surname><surname>Family</surname><given>Structured</given>`, `<given>Structured</given><surname>Contact</surname><surname>Family</surname>`, 1))
				case "typed-mutation":
					payload = []byte(strings.Replace(string(payload), `<integer>0100</integer>`, `<integer>0101</integer>`, 1))
				case "pid-mutation":
					payload = []byte(strings.Replace(string(payload), `<text>2.1</text>`, `<text>3.1</text>`, 1))
				case "group-mutation":
					payload = []byte(strings.Replace(string(payload), `name="item1"`, `name="item2"`, 1))
				case "default-type-mutation":
					payload = []byte(strings.Replace(string(payload), `<tel><text>+1-555-0100</text></tel>`, `<tel><uri>+1-555-0100</uri></tel>`, 1))
				case "property-loss":
					payload = []byte(strings.Replace(string(payload), strictXCardParameterReferenceFixtures[object.fixture].fragment, "", 1))
				}
			}
			if f.normalize {
				payload = strictXCardParameterReferenceNormalize(payload)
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
			body = strictXCardParameterReferenceNormalizePlain(body, object.fixture)
		}
		if f.fault == "source-type" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "KEY;VALUE=uri:", "KEY;VALUE=text:", 1))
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

func runStrictXCardParameterFakeCase(t *testing.T, setup func(*strictXCardParameterFake)) (*strictXCardParameterFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardParameterFake()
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
	registerStrictXCardParameters(runner)
	runner.RunSelected(context.Background(), []string{"19e.21d-xcard-parameter-cardinality"})
	return fake, results.Snapshot()
}

func TestStrictXCardParameterEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictXCardParameterFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 14, wantGets: 28},
		{name: "normalized", setup: func(fake *strictXCardParameterFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 14, wantGets: 28},
		{name: "text vCard not advertised", setup: func(fake *strictXCardParameterFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/vCard 4.0"},
		{name: "xCard not advertised", setup: func(fake *strictXCardParameterFake) {
			fake.xcardAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard 4.0"},
		{name: "source rejected", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "fn-altid"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "get-status"
			fake.faultFixture = "fn-altid"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 1, wantGets: 1},
		{name: "GET media", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "get-media"
			fake.faultFixture = "fn-altid"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 1},
		{name: "wrong namespace", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "wrong-namespace"
			fake.faultFixture = "fn-altid"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 1, wantGets: 1},
		{name: "parameter mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "parameter-mutation"
			fake.faultFixture = "n-altid"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 2, wantGets: 3},
		{name: "cardinality mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "cardinality-mutation"
			fake.faultFixture = "fn-altid"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 1, wantGets: 1},
		{name: "structured mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "structured-mutation"
			fake.faultFixture = "n-lists"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 3, wantGets: 5},
		{name: "typed mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "typed-mutation"
			fake.faultFixture = "email-pref"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 4, wantGets: 7},
		{name: "PID mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "pid-mutation"
			fake.faultFixture = "pid-maps"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 5, wantGets: 9},
		{name: "group mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "group-mutation"
			fake.faultFixture = "group-multi"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 6, wantGets: 11},
		{name: "default type mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "default-type-mutation"
			fake.faultFixture = "tel-default"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 10, wantGets: 19},
		{name: "source type mutation", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "source-type"
			fake.faultFixture = "key-default"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 11, wantGets: 22},
		{name: "property loss", setup: func(fake *strictXCardParameterFake) {
			fake.fault = "property-loss"
			fake.faultFixture = "prodid-default"
		}, want: harness.StatusFail, wantDetail: "property, parameter, cardinality, or value", wantPuts: 14, wantGets: 27},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardParameterFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("xCard parameter result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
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
