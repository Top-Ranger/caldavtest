package groups

import (
	"context"
	"fmt"
	"io"
	"math/big"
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

func strictTestRawXMLText(node *strictXMLNode) string {
	if node == nil {
		return ""
	}
	text := node.Text
	for _, child := range node.Children {
		text += strictTestRawXMLText(child)
	}
	return text
}

func strictTestXMLAttrPresent(node *strictXMLNode, name string) (string, bool) {
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "" && attribute.Name.Local == name {
			return attribute.Value, true
		}
	}
	return "", false
}

func strictTestCardInvalidQuery(root *strictXMLNode) bool {
	filter := strictXMLFirst(root, carddavNamespace, "filter")
	if filter == nil {
		return true
	}
	if test, present := strictTestXMLAttrPresent(filter, "test"); present && test != "anyof" && test != "allof" {
		return true
	}
	for _, property := range strictXMLDescendants(root, carddavNamespace, "prop-filter") {
		if strictXMLAttr(property, "", "name") == "" {
			return true
		}
		if test, present := strictTestXMLAttrPresent(property, "test"); present && test != "anyof" && test != "allof" {
			return true
		}
	}
	for _, parameter := range strictXMLDescendants(root, carddavNamespace, "param-filter") {
		if strictXMLAttr(parameter, "", "name") == "" {
			return true
		}
	}
	for _, match := range strictXMLDescendants(root, carddavNamespace, "text-match") {
		if matchType, present := strictTestXMLAttrPresent(match, "match-type"); present {
			switch matchType {
			case "equals", "contains", "starts-with", "ends-with":
			default:
				return true
			}
		}
		if negate, present := strictTestXMLAttrPresent(match, "negate-condition"); present {
			switch negate {
			case "yes", "no":
			default:
				return true
			}
		}
	}
	limit := strictXMLFirst(root, carddavNamespace, "limit")
	if limit == nil {
		return false
	}
	if len(limit.Children) != 1 || limit.Children[0].Name.Space != carddavNamespace || limit.Children[0].Name.Local != "nresults" {
		return true
	}
	value := strictTestRawXMLText(limit.Children[0])
	if value == "" {
		return true
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return true
		}
	}
	return false
}

func strictXMLDescendants(node *strictXMLNode, space, local string) []*strictXMLNode {
	if node == nil {
		return nil
	}
	var nodes []*strictXMLNode
	if node.Name.Space == space && node.Name.Local == local {
		nodes = append(nodes, node)
	}
	for _, child := range node.Children {
		nodes = append(nodes, strictXMLDescendants(child, space, local)...)
	}
	return nodes
}

type strictCardInvalidFake struct {
	mu           sync.Mutex
	addressbooks map[string]bool
	objects      map[string]strictCardFilterFakeObject
	fault        string
	honorLimit   bool
	whitespace   bool
	puts         int
	reports      int
	depthErrors  int
}

func newStrictCardInvalidFake() *strictCardInvalidFake {
	return &strictCardInvalidFake{addressbooks: map[string]bool{}, objects: map[string]strictCardFilterFakeObject{}}
}

func (f *strictCardInvalidFake) writeAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, path)
}

func (f *strictCardInvalidFake) writeObject(w http.ResponseWriter, r *http.Request, path string, object strictCardFilterFakeObject) {
	href := path
	if f.whitespace {
		href = "  http://" + r.Host + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, xmlEsc(string(object.body)))
}

func (f *strictCardInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		if !f.addressbooks[path[:strings.LastIndex(path, "/")]] {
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
		if strictTestCardInvalidQuery(root) {
			switch f.fault {
			case "accept-invalid":
				w.WriteHeader(207)
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
				for objectPath, object := range f.objects {
					f.writeObject(w, r, objectPath, object)
				}
				_, _ = fmt.Fprint(w, `</D:multistatus>`)
			case "empty-207-invalid":
				w.WriteHeader(207)
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			case "invalid-unfiltered":
				w.WriteHeader(400)
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
				for objectPath, object := range f.objects {
					f.writeObject(w, r, objectPath, object)
				}
				_, _ = fmt.Fprint(w, `</D:multistatus>`)
			default:
				w.WriteHeader(400)
				_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
			}
			return
		}
		filter := strictXMLFirst(root, carddavNamespace, "filter")
		var matched []string
		for objectPath, object := range f.objects {
			if strings.HasPrefix(objectPath, path+"/") && strictTestCardFilterMatch(object.card, filter, "") {
				matched = append(matched, objectPath)
			}
		}
		sort.Strings(matched)
		limitNode := strictXMLFirst(strictXMLFirst(root, carddavNamespace, "limit"), carddavNamespace, "nresults")
		rawLimit := strictTestRawXMLText(limitNode)
		if f.fault == "zero-rejected" && rawLimit == "0" || f.fault == "huge-rejected" && len(rawLimit) > 10 {
			w.WriteHeader(400)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
			return
		}
		truncated := false
		if f.honorLimit && limitNode != nil {
			limit := new(big.Int)
			limit.SetString(rawLimit, 10)
			if limit.Cmp(big.NewInt(int64(len(matched)))) < 0 {
				truncated = true
				if limit.IsUint64() {
					matched = matched[:int(limit.Uint64())]
				} else {
					matched = nil
				}
			}
		}
		if f.fault == "truncation-no-507" && len(matched) > 1 {
			matched = matched[:1]
		}
		if f.fault == "truncation-over-limit" {
			truncated = true
			for objectPath, object := range f.objects {
				if strings.HasPrefix(objectPath, path+"/") && strictTestCardFilterMatch(object.card, filter, "") && !containsString(matched, objectPath) {
					matched = append(matched, objectPath)
				}
			}
			sort.Strings(matched)
		}
		if f.fault == "truncation-no-507" {
			truncated = false
		}
		if f.whitespace {
			for left, right := 0, len(matched)-1; left < right; left, right = left+1, right-1 {
				matched[left], matched[right] = matched[right], matched[left]
			}
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
		for _, objectPath := range matched {
			f.writeObject(w, r, objectPath, f.objects[objectPath])
		}
		if truncated {
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status>`, path)
			if f.fault != "truncation-missing-precondition" {
				_, _ = fmt.Fprint(w, `<D:error><D:number-of-matches-within-limits/></D:error>`)
			}
			_, _ = fmt.Fprint(w, `</D:response>`)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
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

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func runStrictCardInvalidFakeCase(t *testing.T, fault string, honorLimit, whitespace bool) (*strictCardInvalidFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardInvalidFake()
	fake.fault = fault
	fake.honorLimit = honorLimit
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
	registerStrictCardInvalidFilters(runner)
	runner.RunSelected(context.Background(), []string{"19e.7a-carddav-invalid-filter-values"})
	return fake, results.Snapshot()
}

func TestStrictCardInvalidProbeClassification(t *testing.T) {
	for _, probe := range strictCardInvalidProbes() {
		root, err := strictParseXML(probe.query)
		if err != nil {
			t.Errorf("%s: malformed probe XML: %v", probe.name, err)
			continue
		}
		if !strictTestCardInvalidQuery(root) {
			t.Errorf("%s: invalid probe was classified as valid", probe.name)
		}
	}
	for _, probe := range strictCardValidLimitProbes(2) {
		query := strictCardNegativeQuery(strictCardNegativeBaseFilter(), `<C:limit><C:nresults>`+probe.value+`</C:nresults></C:limit>`)
		root, err := strictParseXML(query)
		if err != nil {
			t.Errorf("%s: malformed valid limit XML: %v", probe.name, err)
			continue
		}
		if strictTestCardInvalidQuery(root) {
			t.Errorf("%s: valid limit was classified as invalid", probe.name)
		}
	}
}

func TestStrictCardInvalidFiltersEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		fault      string
		honorLimit bool
		whitespace bool
		want       harness.Status
		wantDetail string
	}{
		{name: "compliant complete results", want: harness.StatusPass},
		{name: "compliant truncation", honorLimit: true, want: harness.StatusPass},
		{name: "whitespace truncation", honorLimit: true, whitespace: true, want: harness.StatusPass},
		{name: "truncation missing SHOULD precondition", honorLimit: true, fault: "truncation-missing-precondition", want: harness.StatusPass, wantDetail: "SHOULD"},
		{name: "accepted invalid", fault: "accept-invalid", want: harness.StatusFail},
		{name: "empty 207 invalid", fault: "empty-207-invalid", want: harness.StatusFail},
		{name: "invalid unfiltered leak", fault: "invalid-unfiltered", want: harness.StatusFail},
		{name: "zero rejected", fault: "zero-rejected", want: harness.StatusFail},
		{name: "large unsigned rejected", fault: "huge-rejected", want: harness.StatusFail},
		{name: "truncation without 507", honorLimit: true, fault: "truncation-no-507", want: harness.StatusFail},
		{name: "truncation over limit", honorLimit: true, fault: "truncation-over-limit", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardInvalidFakeCase(t, probe.fault, probe.honorLimit, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CardDAV invalid filter result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != 3 {
				t.Errorf("PUT count = %d, want 3", fake.puts)
			}
			wantReports := 1 + len(strictCardValidLimitProbes(2)) + len(strictCardInvalidProbes())
			if fake.reports != wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV invalid-filter fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
