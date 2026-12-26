package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictXCardInvalidReferenceNode struct {
	Name     xml.Name
	Attr     []xml.Attr
	Text     string
	Children []*strictXCardInvalidReferenceNode
}

func strictXCardInvalidReferenceDecode(body []byte) (*strictXCardInvalidReferenceNode, string) {
	if strings.Count(string(body), "<vcards") > 1 {
		return nil, "trailing-root"
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	var root *strictXCardInvalidReferenceNode
	var stack []*strictXCardInvalidReferenceNode
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			if len(stack) != 0 || root == nil {
				return nil, "malformed-xml"
			}
			return root, ""
		}
		if err != nil {
			return nil, "malformed-xml"
		}
		switch value := token.(type) {
		case xml.StartElement:
			node := &strictXCardInvalidReferenceNode{Name: value.Name, Attr: value.Attr}
			if len(stack) == 0 {
				if root != nil {
					return nil, "trailing-root"
				}
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(value)) != "" {
					return nil, "malformed-xml"
				}
			} else {
				stack[len(stack)-1].Text += string(value)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, "malformed-xml"
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func strictXCardInvalidReferenceChildren(node *strictXCardInvalidReferenceNode, local string) []*strictXCardInvalidReferenceNode {
	if node == nil {
		return nil
	}
	var children []*strictXCardInvalidReferenceNode
	for _, child := range node.Children {
		if child.Name.Local == local {
			children = append(children, child)
		}
	}
	return children
}

func strictXCardInvalidReferenceFirst(node *strictXCardInvalidReferenceNode, local string) *strictXCardInvalidReferenceNode {
	children := strictXCardInvalidReferenceChildren(node, local)
	if len(children) == 0 {
		return nil
	}
	return children[0]
}

func strictXCardInvalidReferenceAttr(node *strictXCardInvalidReferenceNode, local string) string {
	if node == nil {
		return ""
	}
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "" && attribute.Name.Local == local {
			return attribute.Value
		}
	}
	return ""
}

func strictXCardInvalidReferenceLowercase(node *strictXCardInvalidReferenceNode) bool {
	if node.Name.Space == strictCardXCardNamespace && node.Name.Local != strings.ToLower(node.Name.Local) {
		return false
	}
	for _, child := range node.Children {
		if !strictXCardInvalidReferenceLowercase(child) {
			return false
		}
	}
	return true
}

func strictXCardInvalidReferenceSequence(node *strictXCardInvalidReferenceNode, names []string) bool {
	var actual []string
	for _, child := range node.Children {
		if child.Name.Local == "parameters" {
			continue
		}
		actual = append(actual, child.Name.Local)
	}
	if len(actual) != len(names) {
		return false
	}
	for index := range names {
		if actual[index] != names[index] {
			return false
		}
	}
	return true
}

func strictXCardInvalidReferenceClass(body []byte, contentType string) string {
	_, parameters, err := mime.ParseMediaType(contentType)
	if err == nil && parameters["version"] == "9.9" {
		return "unsupported-version"
	}
	root, class := strictXCardInvalidReferenceDecode(body)
	if class != "" {
		return class
	}
	if root.Name.Local != "vcards" {
		return "root-name"
	}
	if root.Name.Space != strictCardXCardNamespace {
		return "root-namespace"
	}
	vcards := strictXCardInvalidReferenceChildren(root, "vcard")
	if len(vcards) == 0 {
		return "empty-vcards"
	}
	if len(vcards) != 1 {
		return "structure"
	}
	if !strictXCardInvalidReferenceLowercase(root) {
		return "uppercase-property"
	}
	vcard := vcards[0]
	groups := strictXCardInvalidReferenceChildren(vcard, "group")
	if len(groups) != 1 || strictXCardInvalidReferenceAttr(groups[0], "name") == "" {
		return "group-missing-name"
	}
	fns := strictXCardInvalidReferenceChildren(groups[0], "fn")
	if len(fns) == 0 {
		return "missing-fn"
	}
	for _, fn := range fns {
		if len(strictXCardInvalidReferenceChildren(fn, "text")) != 1 {
			return "fn-missing-value"
		}
	}
	n := strictXCardInvalidReferenceFirst(vcard, "n")
	if n == nil {
		return "structure"
	}
	if !strictXCardInvalidReferenceSequence(n, []string{"surname", "given", "additional", "prefix", "suffix"}) {
		if strictXCardInvalidReferenceFirst(n, "surname") == nil {
			return "n-missing-surname"
		}
		return "n-order"
	}
	adr := strictXCardInvalidReferenceFirst(vcard, "adr")
	if adr == nil {
		return "structure"
	}
	if !strictXCardInvalidReferenceSequence(adr, []string{"pobox", "ext", "street", "locality", "region", "code", "country"}) {
		if strictXCardInvalidReferenceFirst(adr, "street") == nil {
			return "adr-missing-street"
		}
		return "adr-order"
	}
	tel := strictXCardInvalidReferenceFirst(vcard, "tel")
	if tel == nil || len(tel.Children) != 2 || tel.Children[0].Name.Local != "parameters" || tel.Children[1].Name.Local != "uri" {
		return "parameter-outside"
	}
	parametersNode := tel.Children[0]
	typeNode := strictXCardInvalidReferenceFirst(parametersNode, "type")
	if typeNode == nil || len(typeNode.Children) != 2 {
		return "type-value"
	}
	for _, child := range typeNode.Children {
		if child.Name.Local != "text" {
			return "type-value"
		}
	}
	pref := strictXCardInvalidReferenceFirst(parametersNode, "pref")
	if pref == nil || len(pref.Children) != 1 {
		return "pref-text"
	}
	integer := pref.Children[0]
	if integer.Name.Local != "integer" {
		return "pref-text"
	}
	preference, err := strconv.Atoi(strings.TrimSpace(integer.Text))
	if err != nil {
		return "pref-text"
	}
	if preference < 1 || preference > 100 {
		return "pref-range"
	}
	geo := strictXCardInvalidReferenceFirst(vcard, "geo")
	if geo == nil || len(geo.Children) != 1 || geo.Children[0].Name.Local != "uri" {
		return "geo-value"
	}
	bday := strictXCardInvalidReferenceFirst(vcard, "bday")
	date := strictXCardInvalidReferenceFirst(bday, "date")
	if date == nil {
		return "bday-date"
	}
	dateValue := strings.TrimSpace(date.Text)
	if dateValue != "--0203" {
		if _, err := time.Parse("2006-01-02", dateValue); err != nil {
			return "bday-date"
		}
	}
	lang := strictXCardInvalidReferenceFirst(vcard, "lang")
	language := strictXCardInvalidReferenceFirst(lang, "language-tag")
	if language == nil {
		return "lang-tag"
	}
	if strings.Contains(strings.TrimSpace(language.Text), " ") {
		return "lang-tag"
	}
	return "valid"
}

func strictXCardInvalidReferenceUID(body []byte) string {
	root, class := strictXCardInvalidReferenceDecode(body)
	if class != "" || root.Name.Local != "vcards" {
		return ""
	}
	vcard := strictXCardInvalidReferenceFirst(root, "vcard")
	uid := strictXCardInvalidReferenceFirst(vcard, "uid")
	uri := strictXCardInvalidReferenceFirst(uid, "uri")
	if uri == nil {
		return ""
	}
	return strings.TrimSpace(uri.Text)
}

func strictXCardInvalidReferenceNormalizeXCard(body []byte) []byte {
	text := string(body)
	text = strings.Replace(text, strictXCardInvalidGEO+strictXCardInvalidBDAY, strictXCardInvalidBDAY+strictXCardInvalidGEO, 1)
	normalizedTEL := `<tel><parameters><pref><integer>1</integer></pref><type><text>voice</text><text>work</text></type></parameters><uri>tel:+1-555-0100</uri></tel>`
	text = strings.Replace(text, strictXCardInvalidTEL, normalizedTEL, 1)
	return []byte(strings.ReplaceAll(text, "><", ">\n  <"))
}

func strictXCardInvalidReferenceNormalizeVCard(body []byte) []byte {
	text := string(body)
	text = strings.Replace(text, "TEL;TYPE=work,voice;PREF=1;VALUE=uri:tel:+1-555-0100", "TEL;PREF=1;TYPE=VOICE,WORK;VALUE=URI:tel:+1-555-0100", 1)
	text = strings.Replace(text, "GEO:geo:37.386013,-122.082932\r\nBDAY:--0203", "BDAY:--0203\r\nGEO:geo:37.386013,-122.082932", 1)
	text = strings.Replace(text, "contact.FN:Structured Contact\r\n", "contact.FN;VALUE=text:Structured \r\n Contact\r\n", 1)
	return []byte(text)
}

type strictXCardInvalidFakeObject struct {
	body []byte
	uid  string
}

type strictXCardInvalidFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string]strictXCardInvalidFakeObject
	fault           string
	normalize       bool
	inputAdvertised bool
	textAdvertised  bool
	version99       bool
	puts            int
	gets            int
	rejected        int
}

func newStrictXCardInvalidFake() *strictXCardInvalidFake {
	return &strictXCardInvalidFake{
		addressbooks: map[string]bool{}, objects: map[string]strictXCardInvalidFakeObject{},
		inputAdvertised: true, textAdvertised: true,
	}
}

func (f *strictXCardInvalidFake) store(path string, body []byte) {
	f.objects[path] = strictXCardInvalidFakeObject{body: append([]byte(nil), body...), uid: strictXCardInvalidReferenceUID(body)}
}

func (f *strictXCardInvalidFake) writeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.fault == "missing-precondition" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	if f.fault == "wrong-namespace" {
		_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><D:%s/></D:error>`, precondition)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:%s/></D:error>`, precondition)
}

func (f *strictXCardInvalidFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:address-data-type content-type="text/vcard" version="4.0"/>`)
	}
	if f.inputAdvertised {
		_, _ = fmt.Fprint(w, `<C:address-data-type content-type="application/vcard+xml" version="4.0"/>`)
	}
	if f.version99 {
		_, _ = fmt.Fprint(w, `<C:address-data-type content-type="application/vcard+xml" version="9.9"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictXCardInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		class := strictXCardInvalidReferenceClass(body, r.Header.Get("Content-Type"))
		_, exists := f.objects[path]
		if class != "valid" {
			precondition := "valid-address-data"
			if class == "unsupported-version" {
				precondition = "supported-address-data"
			}
			if f.fault == "accept" {
				f.store(path, body)
				if exists {
					w.WriteHeader(204)
				} else {
					w.WriteHeader(201)
				}
				return
			}
			f.rejected++
			if f.fault == "source" {
				f.store(path, body)
			}
			status := 403
			if strings.Contains(path, "-overwrite") {
				status = 409
			}
			if f.fault == "status-418" {
				status = 418
			}
			if f.fault == "wrong-status" {
				status = 307
			}
			if f.fault == "wrong-precondition" {
				precondition = "supported-collation-set"
			}
			f.writeError(w, status, precondition)
			return
		}
		if f.fault == "reject-valid" {
			f.rejected++
			f.writeError(w, 403, "valid-address-data")
			return
		}
		f.store(path, body)
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), "application/vcard+xml") {
			body := object.body
			if f.normalize && strictXCardInvalidReferenceClass(body, strictXCardInvalidInputMediaType) == "valid" {
				body = strictXCardInvalidReferenceNormalizeXCard(body)
			}
			w.Header().Set("Content-Type", strictXCardInvalidInputMediaType)
			w.WriteHeader(200)
			_, _ = w.Write(body)
			return
		}
		body := object.body
		if object.uid != "" {
			body = strictXCardInvalidExpectedVCard(object.uid)
			if f.normalize {
				body = strictXCardInvalidReferenceNormalizeVCard(body)
			}
		}
		w.Header().Set("Content-Type", "text/vcard; charset=utf-8; version=4.0")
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

func runStrictXCardInvalidFakeCase(t *testing.T, setup func(*strictXCardInvalidFake)) (*strictXCardInvalidFake, []harness.Result) {
	t.Helper()
	fake := newStrictXCardInvalidFake()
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
	registerStrictXCardInvalid(runner)
	runner.RunSelected(context.Background(), []string{"19e.22-xcard-invalid-input"})
	return fake, results.Snapshot()
}

func TestStrictXCardInvalidReferenceClassification(t *testing.T) {
	uid := "urn:caldavtest:xcard-invalid:reference"
	valid := []byte(strictXCardInvalidControl(uid))
	if class := strictXCardInvalidReferenceClass(valid, strictXCardInvalidInputMediaType); class != "valid" {
		t.Fatalf("valid control class = %q", class)
	}
	normalized := strictXCardInvalidReferenceNormalizeXCard(valid)
	if class := strictXCardInvalidReferenceClass(normalized, strictXCardInvalidInputMediaType); class != "valid" {
		t.Fatalf("normalized control class = %q", class)
	}
	duplicateFN := []byte(strings.Replace(string(valid), strictXCardInvalidFN, strictXCardInvalidFN+strictXCardInvalidFN, 1))
	if class := strictXCardInvalidReferenceClass(duplicateFN, strictXCardInvalidInputMediaType); class != "valid" {
		t.Fatalf("multiple-FN control class = %q, want valid", class)
	}
	root, err := strictParseXML(valid)
	if err != nil {
		t.Fatal(err)
	}
	normalizedRoot, err := strictParseXML(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if strictXCardInvalidCanonical(root) != strictXCardInvalidCanonical(normalizedRoot) {
		t.Fatal("normalized control changed canonical xCard semantics")
	}
	probes := append(strictXCardInvalidProbes(), strictXCardInvalidVersionProbe())
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			body := valid
			if probe.mutate != nil {
				body = []byte(probe.mutate(string(valid)))
			}
			contentType := probe.contentType
			if contentType == "" {
				contentType = strictXCardInvalidInputMediaType
			}
			if class := strictXCardInvalidReferenceClass(body, contentType); class != probe.name {
				t.Fatalf("class = %q, want %q", class, probe.name)
			}
			if probe.name != "unsupported-version" {
				mutatedRoot, err := strictParseXML(body)
				if err == nil && strictXCardInvalidCanonical(mutatedRoot) == strictXCardInvalidCanonical(root) {
					t.Fatal("malformed vector is canonically equivalent to the valid control")
				}
			}
		})
	}
}

func TestStrictXCardInvalidValueParameters(t *testing.T) {
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "FN", value: "text", want: true},
		{name: "TEL", value: "text", want: true},
		{name: "TEL", value: "URI", want: false},
		{name: "BDAY", value: "date-and-or-time", want: true},
		{name: "BDAY", value: "date", want: false},
		{name: "GEO", value: "text", want: false},
		{name: "LANG", value: "text", want: false},
		{name: "X-CALDAVTEST-COFFEE", value: "text", want: false},
	} {
		if got := strictXCardInvalidHarmlessValueParameter(test.name, test.value); got != test.want {
			t.Errorf("VALUE=%s on %s harmless = %t, want %t", test.value, test.name, got, test.want)
		}
	}
}

func TestStrictXCardInvalidEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		setup        func(*strictXCardInvalidFake)
		want         harness.Status
		wantDetail   string
		wantPuts     int
		wantGets     int
		wantRejected int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "normalized", setup: func(fake *strictXCardInvalidFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "HTTP 418 recorded", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "status-418"
		}, want: harness.StatusPass, wantDetail: "HTTP 418", wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "xCard input not advertised", setup: func(fake *strictXCardInvalidFake) {
			fake.inputAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "xCard input is not advertised"},
		{name: "version 9.9 advertised", setup: func(fake *strictXCardInvalidFake) {
			fake.version99 = true
		}, want: harness.StatusPass, wantDetail: "unsupported-version variants skipped", wantPuts: 61, wantGets: 42, wantRejected: 40},
		{name: "text vCard not advertised", setup: func(fake *strictXCardInvalidFake) {
			fake.textAdvertised = false
		}, want: harness.StatusPass, wantDetail: "text/vCard 4.0 retrieval skipped", wantPuts: 64, wantGets: 43, wantRejected: 42},
		{name: "valid control rejected", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "reject-valid"
		}, want: harness.StatusFail, wantDetail: "valid xCard control", wantPuts: 1, wantRejected: 1},
		{name: "wrong status", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "wrong-status"
		}, want: harness.StatusFail, wantDetail: "status", wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "wrong precondition", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "wrong-precondition"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "missing precondition", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "missing-precondition"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "wrong precondition namespace", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "wrong-namespace"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 64, wantGets: 44, wantRejected: 42},
		{name: "accepted invalid", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "accept"
		}, want: harness.StatusFail, wantDetail: "rejection", wantPuts: 64, wantGets: 65},
		{name: "stored invalid", setup: func(fake *strictXCardInvalidFake) {
			fake.fault = "source"
		}, want: harness.StatusFail, wantDetail: "rejected create", wantPuts: 64, wantGets: 65, wantRejected: 42},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictXCardInvalidFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("xCard invalid result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.rejected != profile.wantRejected {
				t.Errorf("PUT/GET/rejected = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.rejected, profile.wantPuts, profile.wantGets, profile.wantRejected)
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
