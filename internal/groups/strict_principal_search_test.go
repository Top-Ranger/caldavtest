package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictPrincipalSearchFakeNS = "urn:caldavtest:principal-search"

type strictPrincipalSearchFakeContent struct {
	text  string
	child *strictPrincipalSearchFakeNode
}

type strictPrincipalSearchFakeNode struct {
	name    xml.Name
	attrs   []xml.Attr
	content []strictPrincipalSearchFakeContent
}

type strictPrincipalSearchFake struct {
	fault          string
	mu             sync.Mutex
	values         map[string]map[string]*strictPrincipalSearchFakeNode
	baseline       map[string]map[string]*strictPrincipalSearchFakeNode
	members        map[string][]string
	collectionSets map[string][]string
	searchable     map[string][]strictPrincipalSearchProperty
	requests       int
	reports        int
	propfinds      int
	patches        int
}

func strictPrincipalSearchFakeSimple(space, local, text string) *strictPrincipalSearchFakeNode {
	return &strictPrincipalSearchFakeNode{name: xml.Name{Space: space, Local: local}, content: []strictPrincipalSearchFakeContent{{text: text}}}
}

func strictPrincipalSearchFakeParseNode(decoder *xml.Decoder, start xml.StartElement) (*strictPrincipalSearchFakeNode, error) {
	node := &strictPrincipalSearchFakeNode{name: start.Name}
	for _, attribute := range start.Attr {
		if attribute.Name.Space != "xmlns" && attribute.Name.Local != "xmlns" {
			node.attrs = append(node.attrs, attribute)
		}
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			child, err := strictPrincipalSearchFakeParseNode(decoder, value)
			if err != nil {
				return nil, err
			}
			node.content = append(node.content, strictPrincipalSearchFakeContent{child: child})
		case xml.CharData:
			node.content = append(node.content, strictPrincipalSearchFakeContent{text: string(value)})
		case xml.EndElement:
			return node, nil
		}
	}
}

func strictPrincipalSearchFakeParse(body []byte) (*strictPrincipalSearchFakeNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		if start, ok := token.(xml.StartElement); ok {
			return strictPrincipalSearchFakeParseNode(decoder, start)
		}
	}
}

func strictPrincipalSearchFakeClone(node *strictPrincipalSearchFakeNode) *strictPrincipalSearchFakeNode {
	if node == nil {
		return nil
	}
	clone := &strictPrincipalSearchFakeNode{name: node.name}
	if node.attrs != nil {
		clone.attrs = append([]xml.Attr{}, node.attrs...)
	}
	for _, content := range node.content {
		clone.content = append(clone.content, strictPrincipalSearchFakeContent{text: content.text, child: strictPrincipalSearchFakeClone(content.child)})
	}
	return clone
}

func strictPrincipalSearchFakeCloneValues(values map[string]map[string]*strictPrincipalSearchFakeNode) map[string]map[string]*strictPrincipalSearchFakeNode {
	clone := map[string]map[string]*strictPrincipalSearchFakeNode{}
	for principal, properties := range values {
		clone[principal] = map[string]*strictPrincipalSearchFakeNode{}
		for key, node := range properties {
			clone[principal][key] = strictPrincipalSearchFakeClone(node)
		}
	}
	return clone
}

func strictPrincipalSearchFakeChildren(node *strictPrincipalSearchFakeNode, space, local string) []*strictPrincipalSearchFakeNode {
	var children []*strictPrincipalSearchFakeNode
	if node == nil {
		return nil
	}
	for _, content := range node.content {
		if content.child != nil && content.child.name.Space == space && content.child.name.Local == local {
			children = append(children, content.child)
		}
	}
	return children
}

func strictPrincipalSearchFakeFirst(node *strictPrincipalSearchFakeNode, space, local string) *strictPrincipalSearchFakeNode {
	children := strictPrincipalSearchFakeChildren(node, space, local)
	if len(children) == 0 {
		return nil
	}
	return children[0]
}

func strictPrincipalSearchFakeText(node *strictPrincipalSearchFakeNode) string {
	var text strings.Builder
	if node == nil {
		return ""
	}
	for _, content := range node.content {
		if content.child == nil {
			text.WriteString(content.text)
		} else {
			text.WriteString(strictPrincipalSearchFakeText(content.child))
		}
	}
	return strings.TrimSpace(text.String())
}

func strictPrincipalSearchFakePrefix(space string) string {
	if space == davNamespace {
		return "D"
	}
	if space == strictPrincipalSearchFakeNS {
		return "P"
	}
	return "X"
}

func strictPrincipalSearchFakeRender(node *strictPrincipalSearchFakeNode, parentSpace string) string {
	if node == nil {
		return ""
	}
	prefix := strictPrincipalSearchFakePrefix(node.name.Space)
	var output strings.Builder
	output.WriteString(`<` + prefix + `:` + node.name.Local)
	if node.name.Space != parentSpace {
		output.WriteString(` xmlns:` + prefix + `="` + xmlEsc(node.name.Space) + `"`)
	}
	for _, attribute := range node.attrs {
		name := attribute.Name.Local
		if attribute.Name.Space == xmlNamespace {
			name = "xml:" + name
		}
		output.WriteString(` ` + name + `="` + xmlEsc(attribute.Value) + `"`)
	}
	if len(node.content) == 0 {
		output.WriteString(`/>`)
		return output.String()
	}
	output.WriteString(`>`)
	for _, content := range node.content {
		if content.child == nil {
			output.WriteString(xmlEsc(content.text))
		} else {
			output.WriteString(strictPrincipalSearchFakeRender(content.child, node.name.Space))
		}
	}
	output.WriteString(`</` + prefix + `:` + node.name.Local + `>`)
	return output.String()
}

func strictPrincipalSearchFakeSegments(node *strictPrincipalSearchFakeNode) []string {
	type frame struct {
		node  *strictPrincipalSearchFakeNode
		index int
		text  strings.Builder
	}
	if node == nil {
		return nil
	}
	stack := []*frame{{node: node}}
	var segments []string
	flush := func(current *frame) {
		if current.text.Len() != 0 {
			segments = append(segments, current.text.String())
			current.text.Reset()
		}
	}
	for len(stack) != 0 {
		current := stack[len(stack)-1]
		if current.index >= len(current.node.content) {
			flush(current)
			stack = stack[:len(stack)-1]
			continue
		}
		content := current.node.content[current.index]
		current.index++
		if content.child == nil {
			current.text.WriteString(content.text)
			continue
		}
		flush(current)
		stack = append(stack, &frame{node: content.child})
	}
	return segments
}

func newStrictPrincipalSearchFake(fault string) *strictPrincipalSearchFake {
	alpha := strictPrincipalSearchProperty{space: strictPrincipalSearchFakeNS, local: "alpha", prefix: "P"}
	beta := strictPrincipalSearchProperty{space: strictPrincipalSearchFakeNS, local: "beta", prefix: "P"}
	fake := &strictPrincipalSearchFake{
		fault: fault,
		values: map[string]map[string]*strictPrincipalSearchFakeNode{
			"/principals/alice/": {
				strictPrincipalSearchPropertyKey(alpha): strictPrincipalSearchFakeSimple(alpha.space, alpha.local, "Alice Alpha"),
				strictPrincipalSearchPropertyKey(beta):  strictPrincipalSearchFakeSimple(beta.space, beta.local, "Alice Beta"),
			},
			"/principals/bob/": {
				strictPrincipalSearchPropertyKey(alpha): strictPrincipalSearchFakeSimple(alpha.space, alpha.local, "Bob Alpha"),
				strictPrincipalSearchPropertyKey(beta):  strictPrincipalSearchFakeSimple(beta.space, beta.local, "Bob Beta"),
			},
			"/principals/charlie/": {
				strictPrincipalSearchPropertyKey(alpha): strictPrincipalSearchFakeSimple(alpha.space, alpha.local, "Charlie Alpha"),
				strictPrincipalSearchPropertyKey(beta):  strictPrincipalSearchFakeSimple(beta.space, beta.local, "Charlie Beta"),
			},
		},
		members: map[string][]string{
			"/principals/": {"/principals/alice/", "/principals/charlie/"},
			"/directory/":  {"/principals/bob/", "/principals/charlie/"},
		},
		collectionSets: map[string][]string{
			"/principals/alice/": {"/principals/", "/directory/"},
			"/principals/":       {"/principals/", "/directory/"},
			"/directory/":        {"/principals/", "/directory/"},
		},
		searchable: map[string][]strictPrincipalSearchProperty{
			"/principals/": {alpha, beta},
			"/directory/":  {alpha, beta},
		},
	}
	if fault == "search-one-property" {
		fake.searchable["/principals/"] = []strictPrincipalSearchProperty{alpha}
		fake.searchable["/directory/"] = []strictPrincipalSearchProperty{alpha}
	}
	fake.baseline = strictPrincipalSearchFakeCloneValues(fake.values)
	return fake
}

func strictPrincipalSearchFakeStatus(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

func strictPrincipalSearchFakeMultistatus(path string, properties []*strictPrincipalSearchFakeNode, codes []int) []byte {
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + xmlEsc(path) + `</D:href>`)
	for index, property := range properties {
		body.WriteString(`<D:propstat><D:prop>` + strictPrincipalSearchFakeRender(property, "") + `</D:prop><D:status>` + strictPrincipalSearchFakeStatus(codes[index]) + `</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response></D:multistatus>`)
	return []byte(body.String())
}

func (f *strictPrincipalSearchFake) servePropfind(w http.ResponseWriter, path string, body []byte) {
	f.propfinds++
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	prop := strictPrincipalSearchFakeFirst(root, davNamespace, "prop")
	var properties []*strictPrincipalSearchFakeNode
	var codes []int
	for _, content := range prop.content {
		requested := content.child
		if requested == nil {
			continue
		}
		key := strictPrincipalSearchKey(requested.name.Space, requested.name.Local)
		var value *strictPrincipalSearchFakeNode
		if requested.name.Space == davNamespace && requested.name.Local == "principal-collection-set" {
			if len(f.collectionSets[path]) != 0 {
				value = &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "principal-collection-set"}}
			}
			for _, href := range f.collectionSets[path] {
				value.content = append(value.content, strictPrincipalSearchFakeContent{child: strictPrincipalSearchFakeSimple(davNamespace, "href", href)})
			}
		} else {
			value = f.values[path][key]
		}
		if f.fault == "search-no-apply-to" && requested.name.Space == davNamespace && requested.name.Local == "principal-collection-set" {
			value = nil
		}
		code := http.StatusOK
		if value == nil {
			code = http.StatusNotFound
			value = &strictPrincipalSearchFakeNode{name: requested.name}
		}
		if f.fault == "search-hidden-baseline" && requested.name.Space == strictPrincipalSearchFakeNS {
			code = http.StatusForbidden
		}
		properties = append(properties, value)
		codes = append(codes, code)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrincipalSearchFakeMultistatus(path, properties, codes))
}

func strictPrincipalSearchFakeEqual(a, b *strictPrincipalSearchFakeNode) bool {
	return reflect.DeepEqual(a, b)
}

func (f *strictPrincipalSearchFake) servePatch(w http.ResponseWriter, path string, body []byte) {
	f.patches++
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	instruction := strictPrincipalSearchFakeFirst(root, davNamespace, "set")
	remove := false
	if instruction == nil {
		instruction = strictPrincipalSearchFakeFirst(root, davNamespace, "remove")
		remove = true
	}
	prop := strictPrincipalSearchFakeFirst(instruction, davNamespace, "prop")
	var properties []*strictPrincipalSearchFakeNode
	var codes []int
	for _, content := range prop.content {
		property := content.child
		if property == nil {
			continue
		}
		key := strictPrincipalSearchKey(property.name.Space, property.name.Local)
		current := f.values[path][key]
		baseline := f.baseline[path][key]
		restore := f.fault == "search-restore-refused" && !strictPrincipalSearchFakeEqual(current, baseline) && (remove && baseline == nil || !remove && strictPrincipalSearchFakeEqual(property, baseline))
		code := http.StatusOK
		switch {
		case restore:
			code = http.StatusForbidden
		case f.fault == "search-probe-refused":
			code = http.StatusForbidden
		case f.fault == "search-no-mixed" && len(property.content) != 0:
			for _, item := range property.content {
				if item.child != nil {
					code = http.StatusForbidden
				}
			}
		}
		if code == http.StatusOK {
			if remove {
				delete(f.values[path], key)
			} else if f.fault == "search-normalized-probe" && f.patches == 1 {
				f.values[path][key] = strictPrincipalSearchFakeSimple(property.name.Space, property.name.Local, "normalized")
			} else {
				f.values[path][key] = strictPrincipalSearchFakeClone(property)
			}
		}
		if f.fault == "search-probe-mutation" && f.patches == 1 {
			f.values[path][key] = strictPrincipalSearchFakeClone(property)
			code = http.StatusForbidden
		}
		properties = append(properties, &strictPrincipalSearchFakeNode{name: property.name})
		codes = append(codes, code)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrincipalSearchFakeMultistatus(path, properties, codes))
}

func strictPrincipalSearchFakePropertyNodes(prop *strictPrincipalSearchFakeNode) []strictPrincipalSearchProperty {
	var properties []strictPrincipalSearchProperty
	for index, content := range prop.content {
		if content.child != nil {
			properties = append(properties, strictPrincipalSearchProperty{space: content.child.name.Space, local: content.child.name.Local, prefix: fmt.Sprintf("P%d", index)})
		}
	}
	return properties
}

func (f *strictPrincipalSearchFake) searchableKey(collection, key string) bool {
	for _, property := range f.searchable[collection] {
		if strictPrincipalSearchPropertyKey(property) == key {
			return true
		}
	}
	return false
}

func (f *strictPrincipalSearchFake) matches(principal, collection string, criteria []strictPrincipalSearchCriterion) bool {
	if f.fault == "search-or-and" {
		for _, criterion := range criteria {
			for _, property := range criterion.properties {
				key := strictPrincipalSearchPropertyKey(property)
				if !f.searchableKey(collection, key) {
					continue
				}
				node := f.values[principal][key]
				for _, segment := range strictPrincipalSearchFakeSegments(node) {
					if segment == criterion.match {
						return true
					}
				}
			}
		}
		return false
	}
	for _, criterion := range criteria {
		for _, property := range criterion.properties {
			key := strictPrincipalSearchPropertyKey(property)
			if f.fault == "search-unsupported-match" && property.space == "urn:caldavtest:unsupported-principal-search" {
				continue
			}
			if !f.searchableKey(collection, key) {
				return false
			}
			node := f.values[principal][key]
			segments := strictPrincipalSearchFakeSegments(node)
			matched := false
			for _, segment := range segments {
				if f.fault == "search-mixed-substring" && strings.Contains(strings.Join(segments, ""), criterion.match) || segment == criterion.match {
					matched = true
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

func (f *strictPrincipalSearchFake) serveSearch(w http.ResponseWriter, path string, root *strictPrincipalSearchFakeNode) {
	f.reports++
	if f.fault == "search-malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	var criteria []strictPrincipalSearchCriterion
	for _, content := range root.content {
		search := content.child
		if search == nil || search.name.Space != davNamespace || search.name.Local != "property-search" {
			continue
		}
		prop := strictPrincipalSearchFakeFirst(search, davNamespace, "prop")
		match := strictPrincipalSearchFakeFirst(search, davNamespace, "match")
		criteria = append(criteria, strictPrincipalSearchCriterion{properties: strictPrincipalSearchFakePropertyNodes(prop), match: strictPrincipalSearchFakeText(match)})
	}
	var returnProperties []strictPrincipalSearchProperty
	for _, content := range root.content {
		if content.child != nil && content.child.name.Space == davNamespace && content.child.name.Local == "prop" {
			returnProperties = strictPrincipalSearchFakePropertyNodes(content.child)
		}
	}
	applyTo := strictPrincipalSearchFakeFirst(root, davNamespace, "apply-to-principal-collection-set") != nil
	collections := []string{path}
	if applyTo && f.fault != "search-apply-to-ignore" {
		collections = f.collectionSets[path]
	}
	matched := map[string]bool{}
	for _, collection := range collections {
		for _, principal := range f.members[collection] {
			if f.matches(principal, collection, criteria) {
				matched[principal] = true
			}
		}
	}
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	writeResponse := func(principal string, crossOrigin bool) {
		href := principal
		if crossOrigin {
			href = "https://evil.invalid" + principal
		}
		body.WriteString(`<D:response><D:href>` + xmlEsc(href) + `</D:href>`)
		for _, property := range returnProperties {
			if property.space == "urn:caldavtest:inaccessible-return" && f.fault == "search-omit-return-propstat" {
				continue
			}
			key := strictPrincipalSearchPropertyKey(property)
			value := f.values[principal][key]
			code := http.StatusOK
			if value == nil {
				code = http.StatusNotFound
				value = &strictPrincipalSearchFakeNode{name: xml.Name{Space: property.space, Local: property.local}}
			}
			if property.space == "urn:caldavtest:inaccessible-return" {
				code = http.StatusNotFound
				if f.fault == "search-return-200-private" {
					code = http.StatusOK
				}
			}
			body.WriteString(`<D:propstat><D:prop>` + strictPrincipalSearchFakeRender(value, "") + `</D:prop><D:status>` + strictPrincipalSearchFakeStatus(code) + `</D:status></D:propstat>`)
		}
		body.WriteString(`</D:response>`)
	}
	for principal := range matched {
		writeResponse(principal, false)
		if f.fault == "search-duplicate-response" && principal == "/principals/alice/" {
			writeResponse(principal, false)
		}
	}
	if f.fault == "search-cross-origin" {
		writeResponse("/principals/alice/", true)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictPrincipalSearchFake) serveDiscovery(w http.ResponseWriter, path string) {
	f.reports++
	properties := f.searchable[path]
	var body strings.Builder
	body.WriteString(`<D:principal-search-property-set xmlns:D="DAV:" xmlns:P="` + strictPrincipalSearchFakeNS + `">`)
	for _, property := range properties {
		body.WriteString(`<D:principal-search-property><D:prop>` + strictPrincipalSearchFakeRender(&strictPrincipalSearchFakeNode{name: xml.Name{Space: property.space, Local: property.local}}, "") + `</D:prop><D:description xml:lang="en">` + xmlEsc(property.local) + `</D:description></D:principal-search-property>`)
	}
	body.WriteString(`</D:principal-search-property-set>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictPrincipalSearchFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	path := r.URL.Path
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case "PROPFIND":
		f.servePropfind(w, path, body)
	case "PROPPATCH":
		f.servePatch(w, path, body)
	case "REPORT":
		root, err := strictPrincipalSearchFakeParse(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if root.name.Space == davNamespace && root.name.Local == "principal-search-property-set" {
			f.serveDiscovery(w, path)
		} else if root.name.Space == davNamespace && root.name.Local == "principal-property-search" {
			f.serveSearch(w, path, root)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func runStrictPrincipalSearchCase(t *testing.T, fake *strictPrincipalSearchFake, id string, collections []string, appleToken bool) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	cl2, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2"})
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]bool{"acl": true}
	if appleToken {
		tokens["calendarserver-principal-property-search"] = true
	}
	features := &discovery.Features{DAVTokens: tokens, HasACL: true, CurrentPrincipal: "/principals/alice/", PrincipalCollections: collections, HasSecondUser: true}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 91, FixturePrefixes: []string{"/principals/"}})
	registerACL(runner)
	registerPPS(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPrincipalSearchFakeClean(t *testing.T, fake *strictPrincipalSearchFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for principal, properties := range fake.baseline {
		for key, baseline := range properties {
			current := fake.values[principal][key]
			if !strictPrincipalSearchFakeEqual(current, baseline) {
				t.Errorf("principal %s property %s current = %s baseline = %s; current node %#v baseline node %#v", principal, key, strictPrincipalSearchFakeRender(current, ""), strictPrincipalSearchFakeRender(baseline, ""), current, baseline)
			}
		}
	}
	if !reflect.DeepEqual(fake.values, fake.baseline) {
		t.Errorf("principal property baseline differs")
	}
}

func TestStrictPrincipalSearchCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		apple     bool
		detail    string
		total     int
		reports   int
		propfinds int
		patches   int
	}{
		{name: "default", detail: "RFC 3744 base REPORT profiles and original-property restoration completed", total: 50, reports: 26, propfinds: 17, patches: 7},
		{name: "apple-token-present", apple: true, detail: "Apple-token semantics remain unasserted", total: 50, reports: 26, propfinds: 17, patches: 7},
		{name: "no-apply-to", fault: "search-no-apply-to", detail: "apply-to profile is skipped", total: 49, reports: 23, propfinds: 19, patches: 7},
		{name: "no-mixed", fault: "search-no-mixed", detail: "mixed-content profile is skipped", total: 45, reports: 18, propfinds: 19, patches: 8},
		{name: "one-property", fault: "search-one-property", detail: "AND profiles are skipped", total: 29, reports: 18, propfinds: 8, patches: 3},
		{name: "normalized-probe", fault: "search-normalized-probe", detail: "normalized the probe value", total: 36, reports: 18, propfinds: 13, patches: 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchFake(test.fault)
			result := runStrictPrincipalSearchCase(t, fake, "19i.5-principal-property-search", []string{"/principals/", "/directory/"}, test.apple)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictPrincipalSearchFakeClean(t, fake)
			if fake.requests != test.total || fake.reports != test.reports || fake.propfinds != test.propfinds || fake.patches != test.patches {
				t.Errorf("requests = total %d reports %d propfinds %d patches %d, want %d/%d/%d/%d", fake.requests, fake.reports, fake.propfinds, fake.patches, test.total, test.reports, test.propfinds, test.patches)
			}
		})
	}
}

func TestStrictPrincipalSearchSkip(t *testing.T) {
	for _, test := range []struct {
		name        string
		fault       string
		collections []string
		detail      string
	}{
		{name: "probe-refused", fault: "search-probe-refused", collections: []string{"/principals/", "/directory/"}, detail: "no discovered searchable property accepted"},
		{name: "hidden-baseline", fault: "search-hidden-baseline", collections: []string{"/principals/", "/directory/"}, detail: "no discovered searchable property accepted"},
		{name: "no-collections", collections: nil, detail: "not advertised"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchFake(test.fault)
			result := runStrictPrincipalSearchCase(t, fake, "19i.5-principal-property-search", test.collections, false)
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			strictPrincipalSearchFakeClean(t, fake)
			if test.collections == nil && fake.requests != 0 {
				t.Errorf("feature-gated SKIP performed %d requests", fake.requests)
			}
		})
	}
}

func TestStrictPrincipalSearchLegacySpecificationBlocker(t *testing.T) {
	for _, id := range []string{"13a.1-email-address-set", "13a.2-pps-email-address-set", "13a.3-pps-displayname", "13a.4-pps-malformed-400", "13a.5-pps-unknown-email-empty", "13a.6-principal-search-property-set"} {
		t.Run(id, func(t *testing.T) {
			fake := newStrictPrincipalSearchFake("")
			result := runStrictPrincipalSearchCase(t, fake, id, []string{"/principals/", "/directory/"}, true)
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "SKIP (specification not pinned)") {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if fake.requests != 0 {
				t.Errorf("blocked Apple-specific case performed %d requests", fake.requests)
			}
			strictPrincipalSearchFakeClean(t, fake)
		})
	}
}

func TestStrictPrincipalSearchFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "or-and", fault: "search-or-and", detail: "AND negative returned"},
		{name: "mixed-substring", fault: "search-mixed-substring", detail: "mixed noncontiguous negative returned"},
		{name: "apply-to-ignore", fault: "search-apply-to-ignore", detail: "apply-to href set differs"},
		{name: "omit-return-propstat", fault: "search-omit-return-propstat", detail: "19i.5 return propstats response"},
		{name: "return-200-private", fault: "search-return-200-private", detail: "inaccessible return property propstat code = 200"},
		{name: "cross-origin", fault: "search-cross-origin", detail: "cross-origin or non-HTTP principal search href"},
		{name: "duplicate-response", fault: "search-duplicate-response", detail: "duplicate response href"},
		{name: "malformed", fault: "search-malformed", detail: "character data outside the XML root"},
		{name: "unsupported-match", fault: "search-unsupported-match", detail: "unsupported property returned"},
		{name: "probe-mutation", fault: "search-probe-mutation", detail: "mutated the property"},
		{name: "restore-refused", fault: "search-restore-refused", detail: "fixture restoration"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchFake(test.fault)
			result := runStrictPrincipalSearchCase(t, fake, "19i.5-principal-property-search", []string{"/principals/", "/directory/"}, false)
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			if test.fault == "search-restore-refused" {
				fake.mu.Lock()
				fake.values = strictPrincipalSearchFakeCloneValues(fake.baseline)
				fake.mu.Unlock()
			}
			strictPrincipalSearchFakeClean(t, fake)
		})
	}
}

func TestStrictPrincipalSearchResolveReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "https://example.test/base/"})
	if err != nil {
		t.Fatal(err)
	}
	response := &client.Response{URL: &url.URL{Scheme: "https", Host: "example.test", Path: "/principals/"}}
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, "alice/")
	if err != nil || resolved != "/principals/alice/" {
		t.Errorf("relative response resolution = %q, %v", resolved, err)
	}
	resolved, err = strictPrincipalSearchResolveResource(cl, "/principals/", "../directory/")
	if err != nil || resolved != "/directory/" {
		t.Errorf("relative resource resolution = %q, %v", resolved, err)
	}
	if _, err := strictPrincipalSearchResolveResponse(cl, response, "https://evil.invalid/principals/alice/"); err == nil {
		t.Error("cross-origin response href was accepted")
	}
}
