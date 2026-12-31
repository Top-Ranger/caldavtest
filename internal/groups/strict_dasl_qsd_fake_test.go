package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type strictDASLQSDFakeResource struct {
	collection bool
	body       string
	properties map[string]*strictPrincipalSearchFakeNode
}

type strictDASLQSDFakeRequest struct {
	method string
	path   string
}

type strictDASLQSDFake struct {
	mu           sync.Mutex
	fault        string
	resources    map[string]*strictDASLQSDFakeResource
	requests     []strictDASLQSDFakeRequest
	externalHref string
}

func strictDASLQSDFakeNewResource(collection bool, body string) *strictDASLQSDFakeResource {
	return &strictDASLQSDFakeResource{collection: collection, body: body, properties: map[string]*strictPrincipalSearchFakeNode{}}
}

func strictDASLQSDFakeDisplayname(value, language string) *strictPrincipalSearchFakeNode {
	node := strictPrincipalSearchFakeSimple(davNamespace, "displayname", value)
	if language != "" {
		node.attrs = []xml.Attr{{Name: xml.Name{Space: strictDASLXMLNamespace, Local: "lang"}, Value: language}}
	}
	return node
}

func newStrictDASLQSDFake(fault string) *strictDASLQSDFake {
	home := strictDASLQSDFakeNewResource(true, "")
	keep := strictDASLQSDFakeNewResource(false, "keep")
	keep.properties[strictPrincipalSearchKey(davNamespace, "displayname")] = strictDASLQSDFakeDisplayname("Keep", "")
	return &strictDASLQSDFake{
		fault: fault,
		resources: map[string]*strictDASLQSDFakeResource{
			"/dav/":         home,
			"/dav/keep.txt": keep,
		},
		externalHref: "http://127.0.0.1:1",
	}
}

func strictDASLQSDFakeStatus(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

func strictDASLQSDFakeResponse(path string, properties []*strictPrincipalSearchFakeNode, codes []int) string {
	var body strings.Builder
	body.WriteString(`<D:response><D:href>` + xmlEsc(path) + `</D:href>`)
	for index, property := range properties {
		body.WriteString(`<D:propstat><D:prop>` + strictPrincipalSearchFakeRender(property, "") + `</D:prop><D:status>` + strictDASLQSDFakeStatus(codes[index]) + `</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response>`)
	return body.String()
}

func strictDASLQSDFakeMultistatus(responses []string) []byte {
	return []byte(`<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`)
}

func strictDASLQSDFakeWriteMultistatus(w http.ResponseWriter, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictDASLQSDFakeMultistatus(responses))
}

func strictDASLQSDFakeCollectionPath(path string) string {
	if !strings.HasSuffix(path, "/") {
		return path + "/"
	}
	return path
}

func (f *strictDASLQSDFake) parent(path string) *strictDASLQSDFakeResource {
	parent := path[:strings.LastIndex(path, "/")+1]
	if resource := f.resources[parent]; resource != nil {
		return resource
	}
	return f.resources[strings.TrimSuffix(parent, "/")]
}

func (f *strictDASLQSDFake) children(path string) []string {
	prefix := strictDASLQSDFakeCollectionPath(path)
	var children []string
	for candidate := range f.resources {
		if candidate == path || !strings.HasPrefix(candidate, prefix) {
			continue
		}
		remainder := strings.TrimPrefix(candidate, prefix)
		if remainder != "" && !strings.Contains(remainder, "/") {
			children = append(children, candidate)
		}
	}
	sort.Strings(children)
	return children
}

func (f *strictDASLQSDFake) value(path string, requested *strictPrincipalSearchFakeNode) (*strictPrincipalSearchFakeNode, int) {
	resource := f.resources[path]
	if resource == nil {
		return &strictPrincipalSearchFakeNode{name: requested.name}, http.StatusNotFound
	}
	key := strictPrincipalSearchKey(requested.name.Space, requested.name.Local)
	if requested.name.Space == davNamespace {
		switch requested.name.Local {
		case "resourcetype":
			node := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
			if resource.collection {
				node.content = []strictPrincipalSearchFakeContent{{child: strictPrincipalSearchFakeSimple(davNamespace, "collection", "")}}
			}
			return node, http.StatusOK
		case "getcontentlength":
			if resource.collection {
				return &strictPrincipalSearchFakeNode{name: requested.name}, http.StatusNotFound
			}
			return strictPrincipalSearchFakeSimple(davNamespace, "getcontentlength", strconv.Itoa(len(resource.body))), http.StatusOK
		case "supported-query-grammar-set":
			if !resource.collection {
				break
			}
			grammar := strictPrincipalSearchFakeSimple(davNamespace, "basicsearch", "")
			if f.fault == "grammar-mismatch" {
				grammar = strictPrincipalSearchFakeSimple("urn:caldavtest:other-grammar", "search", "")
			}
			supported := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "supported-query-grammar"}}
			grammarNode := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "grammar"}}
			grammarNode.content = []strictPrincipalSearchFakeContent{{child: grammar}}
			supported.content = []strictPrincipalSearchFakeContent{{child: grammarNode}}
			node := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "supported-query-grammar-set"}}
			node.content = []strictPrincipalSearchFakeContent{{child: supported}}
			return node, http.StatusOK
		case "supported-method-set":
			if !resource.collection {
				break
			}
			method := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "supported-method"}, attrs: []xml.Attr{{Name: xml.Name{Local: "name"}, Value: "SEARCH"}}}
			node := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "supported-method-set"}}
			node.content = []strictPrincipalSearchFakeContent{{child: method}}
			return node, http.StatusOK
		}
	}
	value := resource.properties[key]
	if value == nil {
		return &strictPrincipalSearchFakeNode{name: requested.name}, http.StatusNotFound
	}
	return strictPrincipalSearchFakeClone(value), http.StatusOK
}

func strictDASLQSDFakeRequested(root *strictPrincipalSearchFakeNode) []*strictPrincipalSearchFakeNode {
	prop := strictPrincipalSearchFakeFirst(root, davNamespace, "prop")
	var properties []*strictPrincipalSearchFakeNode
	if prop == nil {
		return properties
	}
	for _, content := range prop.content {
		if content.child != nil {
			properties = append(properties, content.child)
		}
	}
	return properties
}

func (f *strictDASLQSDFake) servePropfind(w http.ResponseWriter, path, depth string, body []byte) {
	resource := f.resources[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	requested := strictDASLQSDFakeRequested(root)
	paths := []string{path}
	if depth == "1" {
		paths = append(paths, f.children(path)...)
	}
	var responses []string
	for _, target := range paths {
		var properties []*strictPrincipalSearchFakeNode
		var codes []int
		for _, property := range requested {
			value, code := f.value(target, property)
			properties = append(properties, value)
			codes = append(codes, code)
		}
		responses = append(responses, strictDASLQSDFakeResponse(target, properties, codes))
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
}

func (f *strictDASLQSDFake) servePatch(w http.ResponseWriter, path string, body []byte) {
	resource := f.resources[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "patch-refused-http" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	set := strictPrincipalSearchFakeFirst(root, davNamespace, "set")
	remove := false
	instruction := set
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
		code := http.StatusOK
		if f.fault == "patch-refused" {
			code = http.StatusForbidden
		} else if remove {
			delete(resource.properties, strictPrincipalSearchKey(property.name.Space, property.name.Local))
		} else {
			resource.properties[strictPrincipalSearchKey(property.name.Space, property.name.Local)] = strictPrincipalSearchFakeClone(property)
		}
		properties = append(properties, &strictPrincipalSearchFakeNode{name: property.name})
		codes = append(codes, code)
	}
	strictDASLQSDFakeWriteMultistatus(w, []string{strictDASLQSDFakeResponse(path, properties, codes)})
}

func strictDASLQSDFakeSchema(root, fault string) []byte {
	properties := ``
	operators := ``
	if fault != "schema-empty" {
		properties = `<D:propdesc><D:prop><D:getcontentlength/></D:prop><D:datatype><xs:nonNegativeInteger/></D:datatype><D:searchable/><D:selectable/><D:sortable/></D:propdesc>` +
			`<D:propdesc><D:prop><D:displayname/></D:prop><D:datatype><xs:string/></D:datatype><D:searchable/><D:selectable/><D:sortable/><D:caseless/></D:propdesc><X:extension xmlns:X="urn:caldavtest:extension"/>`
		operators = `<D:opdesc><D:like/><D:operand-property/><D:operand-literal/></D:opdesc>` +
			`<D:opdesc><D:like/><D:operand-property/><D:operand-typed-literal/></D:opdesc>` +
			`<D:opdesc allow-pcdata="yes"><D:contains/></D:opdesc>` +
			`<D:opdesc><D:language-defined/><D:operand-property/></D:opdesc>` +
			`<D:opdesc><D:language-matches/><D:operand-property/><D:operand-literal/></D:opdesc>` +
			`<D:opdesc><D:is-defined/><D:operand-property/></D:opdesc>`
	}
	status := `<D:status>HTTP/1.1 200 OK</D:status>`
	if fault == "qsd-missing-status" {
		status = ``
	}
	return []byte(`<D:multistatus xmlns:D="DAV:" xmlns:xs="` + strictDASLXMLSchema + `"><D:response><D:href>` + xmlEsc(root) + `</D:href>` + status + `<D:query-schema><D:basicsearchschema><D:properties>` + properties + `</D:properties><D:operators>` + operators + `</D:operators><X:schema-extension xmlns:X="urn:caldavtest:extension"/></D:basicsearchschema></D:query-schema></D:response></D:multistatus>`)
}

func (f *strictDASLQSDFake) serveQSD(w http.ResponseWriter, path string) {
	if f.fault == "qsd-refused" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:search-grammar-discovery-supported/></D:error>`))
		return
	}
	if f.fault == "qsd-malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	if f.fault == "qsd-cross-origin" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + xmlEsc(f.externalHref+path) + `</D:href></D:response></D:multistatus>`))
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictDASLQSDFakeSchema(path, f.fault))
}

func strictDASLQSDFakePropertyOperand(node *strictPrincipalSearchFakeNode) *strictPrincipalSearchFakeNode {
	prop := strictPrincipalSearchFakeFirst(node, davNamespace, "prop")
	if prop == nil {
		return nil
	}
	for _, content := range prop.content {
		if content.child != nil {
			return content.child
		}
	}
	return nil
}

func strictDASLQSDFakeLiteralOperand(node *strictPrincipalSearchFakeNode) string {
	literal := strictPrincipalSearchFakeFirst(node, davNamespace, "literal")
	if literal == nil {
		literal = strictPrincipalSearchFakeFirst(node, davNamespace, "typed-literal")
	}
	return strictPrincipalSearchFakeText(literal)
}

func strictDASLQSDFakeWildcard(value, pattern string, caseless bool) bool {
	if caseless {
		value = strings.ToLower(value)
		pattern = strings.ToLower(pattern)
	}
	valueRunes := []rune(value)
	patternRunes := []rune(pattern)
	previous := make([]bool, len(valueRunes)+1)
	previous[0] = true
	for _, token := range patternRunes {
		current := make([]bool, len(valueRunes)+1)
		if token == '%' {
			current[0] = previous[0]
			for index := 1; index <= len(valueRunes); index++ {
				current[index] = previous[index] || current[index-1]
			}
		} else {
			for index := 1; index <= len(valueRunes); index++ {
				current[index] = previous[index-1] && (token == '_' || token == valueRunes[index-1])
			}
		}
		previous = current
	}
	return previous[len(valueRunes)]
}

func (f *strictDASLQSDFake) equal(path string, operator *strictPrincipalSearchFakeNode, like bool) bool {
	property := strictDASLQSDFakePropertyOperand(operator)
	if property == nil {
		return false
	}
	value, status := f.value(path, property)
	if status != http.StatusOK {
		return false
	}
	actual := strictPrincipalSearchFakeText(value)
	expected := strictDASLQSDFakeLiteralOperand(operator)
	caseless := property.name.Space == davNamespace && property.name.Local == "displayname"
	if property.name.Space == davNamespace && property.name.Local == "getcontentlength" {
		left, leftOK := new(big.Int).SetString(actual, 10)
		right, rightOK := new(big.Int).SetString(expected, 10)
		return leftOK && rightOK && left.Cmp(right) == 0
	}
	if like {
		if f.fault == "like-rejection" {
			return false
		}
		return strictDASLQSDFakeWildcard(actual, expected, caseless)
	}
	if f.fault == "searchable-rejection" && caseless {
		return false
	}
	if caseless {
		return strings.EqualFold(actual, expected)
	}
	return actual == expected
}

func (f *strictDASLQSDFake) matches(path string, operator *strictPrincipalSearchFakeNode) bool {
	if operator == nil {
		return true
	}
	resource := f.resources[path]
	if resource == nil {
		return false
	}
	children := func() []*strictPrincipalSearchFakeNode {
		var nodes []*strictPrincipalSearchFakeNode
		for _, content := range operator.content {
			if content.child != nil {
				nodes = append(nodes, content.child)
			}
		}
		return nodes
	}
	switch operator.name.Local {
	case "and":
		for _, child := range children() {
			if !f.matches(path, child) {
				return false
			}
		}
		return true
	case "or":
		for _, child := range children() {
			if f.matches(path, child) {
				return true
			}
		}
		return false
	case "not":
		nodes := children()
		return len(nodes) == 1 && !f.matches(path, nodes[0])
	case "is-collection":
		return resource.collection
	case "eq":
		return f.equal(path, operator, false)
	case "like":
		return f.equal(path, operator, true)
	case "contains":
		if f.fault == "contains-rejection" {
			return false
		}
		return strings.Contains(resource.body, strictPrincipalSearchFakeText(operator))
	case "is-defined":
		property := strictDASLQSDFakePropertyOperand(operator)
		if property == nil {
			return false
		}
		_, status := f.value(path, property)
		return status == http.StatusOK
	case "language-defined":
		property := strictDASLQSDFakePropertyOperand(operator)
		if property == nil {
			return false
		}
		value, status := f.value(path, property)
		if status != http.StatusOK {
			return false
		}
		if f.fault == "language-rejection" {
			return false
		}
		for _, attribute := range value.attrs {
			if attribute.Name.Space == strictDASLXMLNamespace && attribute.Name.Local == "lang" && attribute.Value != "" {
				return true
			}
		}
		return false
	case "language-matches":
		property := strictDASLQSDFakePropertyOperand(operator)
		if property == nil {
			return false
		}
		value, status := f.value(path, property)
		if status != http.StatusOK {
			return false
		}
		if f.fault == "language-rejection" {
			return false
		}
		expected := strings.ToLower(strictDASLQSDFakeLiteralOperand(operator))
		for _, attribute := range value.attrs {
			if attribute.Name.Space != strictDASLXMLNamespace || attribute.Name.Local != "lang" {
				continue
			}
			language := strings.ToLower(attribute.Value)
			return language == expected || strings.HasPrefix(language, expected+"-")
		}
		return false
	default:
		return false
	}
}

func (f *strictDASLQSDFake) compare(path, other string, property *strictPrincipalSearchFakeNode) int {
	left, leftStatus := f.value(path, property)
	right, rightStatus := f.value(other, property)
	if leftStatus != http.StatusOK || rightStatus != http.StatusOK {
		return strings.Compare(path, other)
	}
	leftText := strictPrincipalSearchFakeText(left)
	rightText := strictPrincipalSearchFakeText(right)
	comparison := 0
	if property.name.Space == davNamespace && property.name.Local == "getcontentlength" {
		leftValue, leftOK := new(big.Int).SetString(leftText, 10)
		rightValue, rightOK := new(big.Int).SetString(rightText, 10)
		if leftOK && rightOK {
			comparison = leftValue.Cmp(rightValue)
		}
	} else {
		if property.name.Space == davNamespace && property.name.Local == "displayname" {
			leftText = strings.ToLower(leftText)
			rightText = strings.ToLower(rightText)
		}
		comparison = strings.Compare(leftText, rightText)
	}
	if comparison == 0 {
		return strings.Compare(path, other)
	}
	return comparison
}

func (f *strictDASLQSDFake) serveSearch(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if root.name.Space == davNamespace && root.name.Local == "query-schema-discovery" {
		f.serveQSD(w, path)
		return
	}
	basic := strictPrincipalSearchFakeFirst(root, davNamespace, "basicsearch")
	if basic == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.fault == "search-status" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	where := strictPrincipalSearchFakeFirst(basic, davNamespace, "where")
	if where != nil {
		for _, content := range where.content {
			if content.child != nil {
				where = content.child
				break
			}
		}
	}
	var matched []string
	for _, candidate := range f.children(path) {
		if f.matches(candidate, where) {
			matched = append(matched, candidate)
		}
	}
	orderby := strictPrincipalSearchFakeFirst(basic, davNamespace, "orderby")
	if orderby != nil {
		order := strictPrincipalSearchFakeFirst(orderby, davNamespace, "order")
		property := strictDASLQSDFakePropertyOperand(order)
		if property != nil {
			sort.SliceStable(matched, func(i, j int) bool {
				comparison := f.compare(matched[i], matched[j], property)
				if f.fault == "sortable-wrong-order" && property.name.Space == davNamespace && property.name.Local == "displayname" {
					return comparison > 0
				}
				if strictPrincipalSearchFakeFirst(order, davNamespace, "descending") != nil {
					return comparison > 0
				}
				return comparison < 0
			})
		}
	}
	selectNode := strictPrincipalSearchFakeFirst(basic, davNamespace, "select")
	allprop := strictPrincipalSearchFakeFirst(selectNode, davNamespace, "allprop") != nil
	var responses []string
	for _, candidate := range matched {
		var requested []*strictPrincipalSearchFakeNode
		if allprop {
			requested = []*strictPrincipalSearchFakeNode{
				{name: xml.Name{Space: davNamespace, Local: "displayname"}},
				{name: xml.Name{Space: davNamespace, Local: "getcontentlength"}},
				{name: xml.Name{Space: davNamespace, Local: "resourcetype"}},
			}
		} else {
			requested = strictDASLQSDFakeRequested(selectNode)
		}
		var properties []*strictPrincipalSearchFakeNode
		var codes []int
		for _, property := range requested {
			value, code := f.value(candidate, property)
			if allprop && code != http.StatusOK {
				continue
			}
			if f.fault == "selectable-mutation" && !allprop && property.name.Space == davNamespace && property.name.Local == "displayname" && code == http.StatusOK {
				value = strictPrincipalSearchFakeSimple(davNamespace, "displayname", "mutated")
			}
			properties = append(properties, value)
			codes = append(codes, code)
		}
		href := candidate
		if f.fault == "cross-origin" && len(responses) == 0 {
			href = f.externalHref + candidate
		}
		response := strictDASLQSDFakeResponse(href, properties, codes)
		responses = append(responses, response)
		if f.fault == "duplicate-response" && len(responses) == 1 {
			responses = append(responses, response)
		}
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
}

func (f *strictDASLQSDFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	f.requests = append(f.requests, strictDASLQSDFakeRequest{method: r.Method, path: path})
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("Allow", "OPTIONS, MKCOL, PUT, GET, DELETE, PROPFIND, PROPPATCH, SEARCH")
		w.Header().Add("DASL", "<DAV:basicsearch>, <urn:caldavtest:other-grammar>")
		w.Header().Add("DASL", "<DAV:basicsearch>")
		w.WriteHeader(http.StatusOK)
	case "MKCOL":
		resource := f.resources[path]
		if resource != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := f.parent(path)
		if parent == nil || !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.resources[path] = strictDASLQSDFakeNewResource(true, "")
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		parent := f.parent(path)
		if parent == nil || !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		_, existed := f.resources[path]
		resource := strictDASLQSDFakeNewResource(false, string(body))
		if existing := f.resources[path]; existing != nil {
			resource.properties = existing.properties
		}
		f.resources[path] = resource
		if existed {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case "GET":
		resource := f.resources[path]
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "sentinel-mutation" && strings.Contains(path, "strict-dasl-qsd-sentinel") {
			_, _ = w.Write([]byte("mutated"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(resource.body))
	case "DELETE":
		if f.fault == "cleanup-refused" && strings.Contains(path, "caldavtest-") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.resources[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		prefix := strictDASLQSDFakeCollectionPath(path)
		for candidate := range f.resources {
			if candidate == path || strings.HasPrefix(candidate, prefix) {
				delete(f.resources, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		f.servePropfind(w, path, r.Header.Get("Depth"), body)
	case "PROPPATCH":
		f.servePatch(w, path, body)
	case "SEARCH":
		f.serveSearch(w, r, path, body)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictDASLQSDFake) counters() (int, map[string]int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	methods := map[string]int{}
	for _, request := range f.requests {
		methods[request.method]++
	}
	return len(f.requests), methods
}

func (f *strictDASLQSDFake) restored() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.resources) != 2 || f.resources["/dav/"] == nil || f.resources["/dav/keep.txt"] == nil {
		return false
	}
	keep := f.resources["/dav/keep.txt"]
	return keep.body == "keep" && strictPrincipalSearchFakeText(keep.properties[strictPrincipalSearchKey(davNamespace, "displayname")]) == "Keep"
}
