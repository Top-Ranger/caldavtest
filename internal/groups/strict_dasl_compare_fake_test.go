package groups

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
)

type strictDASLCompareFakeVersion struct {
	target     string
	history    string
	old        string
	new        string
	checkedOut bool
}

type strictDASLCompareFake struct {
	base         *strictDASLQSDFake
	fault        string
	externalHref string
	mu           sync.Mutex
	bodies       []string
	version      *strictDASLCompareFakeVersion
}

func newStrictDASLCompareFake(fault string) *strictDASLCompareFake {
	return &strictDASLCompareFake{base: newStrictDASLQSDFake(fault), fault: fault, externalHref: "http://127.0.0.1:1"}
}

func strictDASLCompareFakeHrefProperty(local string, hrefs ...string) *strictPrincipalSearchFakeNode {
	node := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: local}}
	for _, href := range hrefs {
		node.content = append(node.content, strictPrincipalSearchFakeContent{child: strictPrincipalSearchFakeSimple(davNamespace, "href", href)})
	}
	return node
}

func strictDASLCompareFakeSetProperty(resource *strictDASLQSDFakeResource, local string, node *strictPrincipalSearchFakeNode) {
	resource.properties[strictPrincipalSearchKey(davNamespace, local)] = node
}

func strictDASLCompareFakeSchema(root, fault string) []byte {
	properties := ""
	if fault != "no-any-other" {
		properties = `<D:propdesc><D:any-other-property/><D:datatype><xs:string/></D:datatype><D:searchable/><D:selectable/>`
		if fault != "no-sortable" {
			properties += `<D:sortable/>`
		}
		properties += `</D:propdesc>`
	}
	operators := ""
	if fault != "no-optional" {
		operators = `<D:opdesc><D:like/><D:operand-property/><D:operand-literal/></D:opdesc>` +
			`<D:opdesc><D:like/><D:operand-property/><D:operand-typed-literal/></D:opdesc>` +
			`<D:opdesc allow-pcdata="yes"><D:contains/></D:opdesc>` +
			`<D:opdesc><D:language-defined/><D:operand-property/></D:opdesc>` +
			`<D:opdesc><D:language-matches/><D:operand-property/><D:operand-literal/></D:opdesc>` +
			`<D:opdesc><D:language-matches/><D:operand-property/><D:operand-typed-literal/></D:opdesc>` +
			`<D:opdesc><D:is-defined/><D:operand-property/></D:opdesc>`
	}
	return []byte(`<D:multistatus xmlns:D="DAV:" xmlns:xs="` + strictDASLXMLSchema + `"><D:response><D:href>` + xmlEsc(root) + `</D:href><D:status>HTTP/1.1 200 OK</D:status><D:query-schema><D:basicsearchschema><D:properties>` + properties + `</D:properties><D:operators>` + operators + `</D:operators></D:basicsearchschema></D:query-schema></D:response></D:multistatus>`)
}

func strictDASLCompareFakeProperty(node *strictXMLNode) (*strictPrincipalSearchFakeNode, error) {
	prop := strictXMLFirst(node, davNamespace, "prop")
	if prop == nil || len(prop.Children) != 1 {
		return nil, fmt.Errorf("operator requires one property")
	}
	return &strictPrincipalSearchFakeNode{name: prop.Children[0].Name}, nil
}

func strictDASLCompareFakeValue(f *strictDASLCompareFake, path string, requested *strictPrincipalSearchFakeNode) (*strictPrincipalSearchFakeNode, int) {
	return f.base.value(path, requested)
}

func strictDASLCompareFakeChildren(node *strictPrincipalSearchFakeNode) []*strictPrincipalSearchFakeNode {
	var result []*strictPrincipalSearchFakeNode
	for _, content := range node.content {
		if content.child != nil {
			result = append(result, content.child)
		}
	}
	return result
}

func strictDASLCompareFakeLanguage(node *strictPrincipalSearchFakeNode) string {
	for _, attribute := range node.attrs {
		if attribute.Name.Space == strictDASLXMLNamespace && attribute.Name.Local == "lang" {
			return attribute.Value
		}
	}
	return ""
}

func strictDASLCompareFakeLiteral(node *strictXMLNode) (string, string) {
	literal := strictXMLFirst(node, davNamespace, "literal")
	if literal != nil {
		return strictXMLText(literal), ""
	}
	typed := strictXMLFirst(node, davNamespace, "typed-literal")
	if typed == nil {
		return "", ""
	}
	datatype := "string"
	for _, attribute := range typed.Attr {
		if attribute.Name.Space == strictDASLXMLSchemaInstance && attribute.Name.Local == "type" {
			parts := strings.Split(attribute.Value, ":")
			datatype = parts[len(parts)-1]
		}
	}
	return strictXMLText(typed), datatype
}

func strictDASLCompareFakeCompare(f *strictDASLCompareFake, path string, node *strictXMLNode) (strictDASLCompareTruth, error) {
	requested, err := strictDASLCompareFakeProperty(node)
	if err != nil {
		return strictDASLCompareUnknown, err
	}
	value, status := strictDASLCompareFakeValue(f, path, requested)
	if status != http.StatusOK {
		return strictDASLCompareUnknown, nil
	}
	if len(strictDASLCompareFakeChildren(value)) != 0 {
		return strictDASLCompareUnknown, nil
	}
	literal, datatype := strictDASLCompareFakeLiteral(node)
	if f.fault == "typed-lexical" && datatype != "" {
		datatype = "string"
	}
	property := strictDASLProperty{name: strictPrincipalSearchProperty{space: requested.name.Space, local: requested.name.Local, prefix: "X"}}
	if datatype != "" {
		property.datatype = &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "datatype"}, Children: []*strictXMLNode{{Name: xml.Name{Space: strictDASLXMLSchema, Local: datatype}}}}
	}
	comparison, ok := strictDASLCompare(property, strictPrincipalSearchFakeText(value), literal)
	if !ok {
		return strictDASLCompareUnknown, nil
	}
	matched := strictDASLCompareOpResult(node.Name.Local, comparison)
	if f.fault == "comparison-wrong" && node.Name.Local != "eq" {
		matched = !matched
	}
	if matched {
		return strictDASLCompareTrue, nil
	}
	return strictDASLCompareFalse, nil
}

func (f *strictDASLCompareFake) eval(path string, node *strictXMLNode) (strictDASLCompareTruth, error) {
	if node == nil {
		return strictDASLCompareFalse, nil
	}
	if node.Name.Space != davNamespace {
		return strictDASLCompareUnknown, nil
	}
	var operands []*strictXMLNode
	for _, child := range node.Children {
		if child.Name.Space == davNamespace {
			operands = append(operands, child)
		}
	}
	switch node.Name.Local {
	case "and":
		result := strictDASLCompareTrue
		for _, operand := range operands {
			value, err := f.eval(path, operand)
			if err != nil {
				return result, err
			}
			result = strictDASLCompareAnd(result, value)
		}
		return result, nil
	case "or":
		result := strictDASLCompareFalse
		for _, operand := range operands {
			value, err := f.eval(path, operand)
			if err != nil {
				return result, err
			}
			result = strictDASLCompareOr(result, value)
		}
		return result, nil
	case "not":
		if len(operands) != 1 {
			return strictDASLCompareUnknown, fmt.Errorf("not requires one operand")
		}
		value, err := f.eval(path, operands[0])
		if f.fault == "and-two-valued" && value == strictDASLCompareUnknown {
			value = strictDASLCompareFalse
		}
		return strictDASLCompareNot(value), err
	case "is-collection":
		if f.base.resources[path].collection {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	case "is-defined":
		requested, err := strictDASLCompareFakeProperty(node)
		if err != nil {
			return strictDASLCompareUnknown, err
		}
		_, status := strictDASLCompareFakeValue(f, path, requested)
		if status == http.StatusOK {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	case "eq", "lt", "lte", "gt", "gte":
		value, err := strictDASLCompareFakeCompare(f, path, node)
		if f.fault == "and-two-valued" && value == strictDASLCompareUnknown {
			value = strictDASLCompareFalse
		}
		return value, err
	case "like":
		requested, err := strictDASLCompareFakeProperty(node)
		if err != nil {
			return strictDASLCompareUnknown, err
		}
		value, status := strictDASLCompareFakeValue(f, path, requested)
		if status != http.StatusOK || len(strictDASLCompareFakeChildren(value)) != 0 {
			return strictDASLCompareUnknown, nil
		}
		pattern, _ := strictDASLCompareFakeLiteral(node)
		if f.fault == "like-rejection" {
			return strictDASLCompareFalse, nil
		}
		var matched bool
		if f.fault == "like-no-escape" {
			matched = strictDASLQSDFakeWildcard(strictPrincipalSearchFakeText(value), pattern, false)
		} else {
			matched, err = strictDASLCompareWildcard(strictPrincipalSearchFakeText(value), pattern)
			if err != nil {
				return strictDASLCompareUnknown, err
			}
		}
		if matched {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	case "language-defined":
		requested, err := strictDASLCompareFakeProperty(node)
		if err != nil {
			return strictDASLCompareUnknown, err
		}
		value, status := strictDASLCompareFakeValue(f, path, requested)
		if status != http.StatusOK {
			return strictDASLCompareUnknown, nil
		}
		if f.fault == "language-rejection" {
			return strictDASLCompareFalse, nil
		}
		if strictDASLCompareFakeLanguage(value) != "" {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	case "language-matches":
		requested, err := strictDASLCompareFakeProperty(node)
		if err != nil {
			return strictDASLCompareUnknown, err
		}
		value, status := strictDASLCompareFakeValue(f, path, requested)
		if status != http.StatusOK {
			return strictDASLCompareUnknown, nil
		}
		language := strictDASLCompareFakeLanguage(value)
		literal, _ := strictDASLCompareFakeLiteral(node)
		if f.fault == "language-rejection" {
			return strictDASLCompareFalse, nil
		}
		matched := strictDASLCompareLanguageMatch(language, literal)
		if f.fault == "language-prefix-wrong" && language != "" && literal != "" {
			matched = strings.HasPrefix(strings.ToLower(language), strings.ToLower(literal))
		}
		if matched {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	case "contains":
		if f.fault == "contains-rejection" {
			return strictDASLCompareFalse, nil
		}
		if strings.Contains(f.base.resources[path].body, strictXMLText(node)) {
			return strictDASLCompareTrue, nil
		}
		return strictDASLCompareFalse, nil
	default:
		return strictDASLCompareUnknown, nil
	}
}

func strictDASLCompareFakeHasOperator(node *strictXMLNode, local string) bool {
	if node == nil {
		return false
	}
	if node.Name.Space == davNamespace && node.Name.Local == local {
		return true
	}
	for _, child := range node.Children {
		if strictDASLCompareFakeHasOperator(child, local) {
			return true
		}
	}
	return false
}

func strictDASLCompareFakeHasTypedComparison(node *strictXMLNode) bool {
	if node == nil {
		return false
	}
	if node.Name.Space == davNamespace {
		switch node.Name.Local {
		case "eq", "lt", "lte", "gt", "gte":
			if strictDASLCompareFakeHasOperator(node, "typed-literal") {
				return true
			}
		}
	}
	for _, child := range node.Children {
		if strictDASLCompareFakeHasTypedComparison(child) {
			return true
		}
	}
	return false
}

func (f *strictDASLCompareFake) orderValue(path string, requested *strictPrincipalSearchFakeNode) (int, string) {
	value, status := strictDASLCompareFakeValue(f, path, requested)
	if status != http.StatusOK {
		rank := 0
		if f.fault == "null-order-wrong" {
			rank = 1
		}
		return rank, ""
	}
	text := strictPrincipalSearchFakeText(value)
	if text == "" {
		rank := 1
		if f.fault == "null-order-wrong" {
			rank = 0
		}
		return rank, text
	}
	return 2, text
}

func (f *strictDASLCompareFake) serveSearch(w http.ResponseWriter, r *http.Request, body []byte) {
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if root.Name.Space == davNamespace && root.Name.Local == "query-schema-discovery" {
		if f.fault == "qsd-refused" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:search-grammar-discovery-supported/></D:error>`))
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictDASLCompareFakeSchema(r.URL.Path, f.fault))
		return
	}
	if f.fault == "search-status" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.fault == "typed-refused" && strictDASLCompareFakeHasTypedComparison(root) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	from := strictXMLFirst(basic, davNamespace, "from")
	scope := strictXMLFirst(from, davNamespace, "scope")
	href := strictXMLText(strictXMLFirst(scope, davNamespace, "href"))
	reference, err := url.Parse(href)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	baseURL := &url.URL{Scheme: "http", Host: r.Host, Path: r.URL.Path}
	scopePath := strictDASLScopeFakePath(baseURL.ResolveReference(reference).EscapedPath())
	includeVersions := strictXMLFirst(scope, davNamespace, "include-versions") != nil
	if includeVersions && f.fault == "include-refused" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:search-scope-valid/></D:error>`))
		return
	}
	if f.base.resources[scopePath] == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	where := strictXMLFirst(basic, davNamespace, "where")
	if where != nil && len(where.Children) == 1 {
		where = where.Children[0]
	}
	var matched []string
	for _, candidate := range append([]string{scopePath}, f.base.children(scopePath)...) {
		value, err := f.eval(candidate, where)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.fault == "and-two-valued" && value == strictDASLCompareUnknown {
			value = strictDASLCompareFalse
		}
		if value == strictDASLCompareTrue {
			matched = append(matched, candidate)
		}
	}
	if includeVersions && f.version != nil && scopePath == strings.TrimSuffix(f.version.target, "/target.txt") && f.fault != "include-ignored" {
		matched = append(matched, f.version.old)
		if f.version.new != "" {
			matched = append(matched, f.version.new)
		}
		if f.fault == "include-extra" {
			matched = append(matched, f.version.history)
		}
	}
	orderby := strictXMLFirst(basic, davNamespace, "orderby")
	if order := strictXMLFirst(orderby, davNamespace, "order"); order != nil {
		requested, err := strictDASLCompareFakeProperty(order)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		sort.SliceStable(matched, func(i, j int) bool {
			leftRank, left := f.orderValue(matched[i], requested)
			rightRank, right := f.orderValue(matched[j], requested)
			if leftRank != rightRank {
				return leftRank < rightRank
			}
			if left != right {
				return left < right
			}
			return matched[i] < matched[j]
		})
	} else {
		sort.Strings(matched)
	}
	if f.fault == "truncated" && len(matched) > 1 {
		matched = matched[:1]
	}
	contains := strictDASLCompareFakeHasOperator(where, "contains")
	var responses []string
	for index, candidate := range matched {
		responseHref := candidate
		if index == 0 && (f.fault == "all-cross-origin" || f.fault == "cross-origin" && len(f.bodies) == 2) {
			responseHref = f.externalHref + candidate
		}
		if f.fault == "missing-propstat" && index == 0 {
			responses = append(responses, `<D:response><D:href>`+xmlEsc(responseHref)+`</D:href></D:response>`)
			continue
		}
		requested := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
		value, code := f.base.value(candidate, requested)
		if f.fault == "out-of-scope" && index == 0 {
			responseHref = scopePath + "/outside.txt"
			value = &strictPrincipalSearchFakeNode{name: requested.name}
			code = http.StatusOK
		}
		response := strictDASLQSDFakeResponse(responseHref, []*strictPrincipalSearchFakeNode{value}, []int{code})
		if contains && f.fault != "score-absent" {
			score := "500"
			if f.fault == "score-invalid" {
				score = "10001"
			}
			response = strings.TrimSuffix(response, `</D:response>`) + `<D:score>` + score + `</D:score></D:response>`
		}
		responses = append(responses, response)
		if f.fault == "duplicate-response" && index == 0 {
			responses = append(responses, response)
		}
	}
	if f.fault == "optional-refused" && strictDASLCompareFakeHasOperator(where, "like") {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if f.fault == "truncated" {
		responses = append(responses, `<D:response><D:href>`+xmlEsc(r.URL.Path)+`</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`)
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
	if f.fault == "mutation" {
		for path, resource := range f.base.resources {
			if strings.Contains(path, "strict-dasl-compare-sentinel") {
				resource.body = "mutated"
			}
		}
	}
}

func (f *strictDASLCompareFake) serveVersionPreflight(w http.ResponseWriter, r *http.Request) {
	if f.fault == "version-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("DAV", "1, version-control, checkout-in-place, version-history")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<D:options-response xmlns:D="DAV:"><D:version-history-collection-set><D:href>/dav/</D:href></D:version-history-collection-set></D:options-response>`))
}

func (f *strictDASLCompareFake) serveVersionMethod(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if f.version == nil && r.Method != "VERSION-CONTROL" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	switch r.Method {
	case "VERSION-CONTROL":
		target := f.base.resources[path]
		if target == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		history := strings.TrimSuffix(path, "/versions/target.txt") + "-history"
		old := history + "/v1"
		newPath := history + "/v2"
		historyResource := strictDASLQSDFakeNewResource(true, "")
		oldResource := strictDASLQSDFakeNewResource(false, target.body)
		oldResource.properties = target.properties
		f.base.resources[history] = historyResource
		f.base.resources[old] = oldResource
		strictDASLCompareFakeSetProperty(target, "checked-in", strictDASLCompareFakeHrefProperty("checked-in", old))
		strictDASLCompareFakeSetProperty(target, "version-history", strictDASLCompareFakeHrefProperty("version-history", history))
		strictDASLCompareFakeSetProperty(historyResource, "version-set", strictDASLCompareFakeHrefProperty("version-set", old))
		strictDASLCompareFakeSetProperty(historyResource, "root-version", strictDASLCompareFakeHrefProperty("root-version", old))
		f.version = &strictDASLCompareFakeVersion{target: path, history: history, old: old, new: newPath}
		w.WriteHeader(http.StatusCreated)
	case "CHECKOUT":
		f.version.checkedOut = true
		target := f.base.resources[path]
		strictDASLCompareFakeSetProperty(target, "checked-out", strictDASLCompareFakeHrefProperty("checked-out", path))
		w.WriteHeader(http.StatusOK)
	case "CHECKIN":
		if f.fault == "checkin-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		target := f.base.resources[path]
		newResource := strictDASLQSDFakeNewResource(false, target.body)
		newResource.properties = target.properties
		f.base.resources[f.version.new] = newResource
		history := f.base.resources[f.version.history]
		strictDASLCompareFakeSetProperty(history, "version-set", strictDASLCompareFakeHrefProperty("version-set", f.version.old, f.version.new))
		strictDASLCompareFakeSetProperty(target, "checked-in", strictDASLCompareFakeHrefProperty("checked-in", f.version.new))
		delete(target.properties, strictPrincipalSearchKey(davNamespace, "checked-out"))
		f.version.checkedOut = false
		w.Header().Set("Location", "http://"+r.Host+f.version.new)
		w.WriteHeader(http.StatusCreated)
	}
}

func (f *strictDASLCompareFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "SEARCH" {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.base.mu.Lock()
		defer f.base.mu.Unlock()
		f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
		f.bodies = append(f.bodies, string(body))
		f.serveSearch(w, r, body)
		return
	}
	if r.Method == "OPTIONS" {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if bytes.Contains(body, []byte("version-history-collection-set")) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.base.mu.Lock()
			defer f.base.mu.Unlock()
			f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
			f.serveVersionPreflight(w, r)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if r.Method == "VERSION-CONTROL" || r.Method == "CHECKOUT" || r.Method == "CHECKIN" {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.base.mu.Lock()
		defer f.base.mu.Unlock()
		f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
		f.serveVersionMethod(w, r)
		return
	}
	f.base.ServeHTTP(w, r)
}

func (f *strictDASLCompareFake) counters() (int, map[string]int, []string) {
	f.mu.Lock()
	bodies := append([]string(nil), f.bodies...)
	f.mu.Unlock()
	total, methods := f.base.counters()
	return total, methods, bodies
}

func (f *strictDASLCompareFake) restored() bool {
	return f.base.restored()
}
