package groups

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"strings"
	"sync"
)

type strictDASLRejectFake struct {
	base         *strictDASLQSDFake
	fault        string
	externalHref string
	mu           sync.Mutex
	bodies       []string
}

func newStrictDASLRejectFake(fault string) *strictDASLRejectFake {
	return &strictDASLRejectFake{base: newStrictDASLQSDFake(fault), fault: fault, externalHref: "http://127.0.0.1:1"}
}

func strictDASLRejectFakeError(w http.ResponseWriter, status int, condition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if condition != "" {
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:` + condition + `/></D:error>`))
	}
}

func strictDASLRejectFakeSchema(root, fault string) []byte {
	operators := ""
	if fault == "operator-advertised" {
		operators = `<D:opdesc><D:like/><D:operand-property/><D:operand-literal/></D:opdesc>`
	}
	return []byte(`<D:multistatus xmlns:D="DAV:" xmlns:xs="` + strictDASLXMLSchema + `"><D:response><D:href>` + xmlEsc(root) + `</D:href><D:status>HTTP/1.1 200 OK</D:status><D:query-schema><D:basicsearchschema><D:properties>` +
		`<D:propdesc><D:prop><D:getcontentlength/></D:prop><D:datatype><xs:nonNegativeInteger/></D:datatype><D:searchable/><D:selectable/><D:sortable/></D:propdesc>` +
		`<D:propdesc><D:prop><D:displayname/></D:prop><D:datatype><xs:string/></D:datatype><D:searchable/><D:selectable/><D:sortable/></D:propdesc>` +
		`</D:properties><D:operators>` + operators + `</D:operators></D:basicsearchschema></D:query-schema></D:response></D:multistatus>`)
}

func strictDASLRejectFakeDescendant(node *strictXMLNode, space, local string) *strictXMLNode {
	if node == nil {
		return nil
	}
	if node.Name.Space == space && node.Name.Local == local {
		return node
	}
	for _, child := range node.Children {
		if found := strictDASLRejectFakeDescendant(child, space, local); found != nil {
			return found
		}
	}
	return nil
}

func (f *strictDASLRejectFake) paths(root string) []string {
	var paths []string
	for _, candidate := range f.base.children(root) {
		resource := f.base.resources[candidate]
		if resource != nil && !resource.collection && (strings.HasSuffix(candidate, "/one.txt") || strings.HasSuffix(candidate, "/three.txt")) {
			paths = append(paths, candidate)
		}
	}
	return paths
}

func (f *strictDASLRejectFake) one(root string) string {
	for _, path := range f.paths(root) {
		if strings.HasSuffix(path, "/one.txt") {
			return path
		}
	}
	return ""
}

func (f *strictDASLRejectFake) response(path, href string, property xml.Name) string {
	value, status := f.base.value(path, &strictPrincipalSearchFakeNode{name: property})
	if f.fault == "wrong-property" && property.Local == "getcontentlength" {
		value = strictPrincipalSearchFakeSimple(property.Space, property.Local, "999")
		status = http.StatusOK
	}
	return strictDASLQSDFakeResponse(href, []*strictPrincipalSearchFakeNode{value}, []int{status})
}

func (f *strictDASLRejectFake) writeMembers(w http.ResponseWriter, root string, paths []string, property xml.Name, crossOrigin, truncated bool) {
	var responses []string
	if truncated {
		responses = append(responses, `<D:response><D:href>`+xmlEsc(root)+`</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`)
	}
	for index, path := range paths {
		href := path
		if crossOrigin && index == 0 {
			href = f.externalHref + path
		}
		responses = append(responses, f.response(path, href, property))
	}
	if f.fault == "duplicate-control" && len(responses) > 0 {
		responses = append(responses, responses[len(responses)-1])
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
}

func (f *strictDASLRejectFake) mutate(root string) {
	path := f.one(root)
	if resource := f.base.resources[path]; resource != nil {
		resource.body = "mutated"
	}
}

func (f *strictDASLRejectFake) serveBasic(w http.ResponseWriter, root string) {
	property := xml.Name{Space: davNamespace, Local: "getcontentlength"}
	paths := f.paths(root)
	switch f.fault {
	case "basic-refused":
		strictDASLRejectFakeError(w, http.StatusForbidden, "")
		return
	case "malformed-control":
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus`))
		return
	case "basic-wrong-set":
		paths = paths[:1]
	}
	if f.fault == "mutation" {
		f.mutate(root)
	}
	f.writeMembers(w, root, paths, property, f.fault == "basic-cross-origin", f.fault == "basic-truncated")
}

func (f *strictDASLRejectFake) serveLimit(w http.ResponseWriter, root, value string) {
	property := xml.Name{Space: davNamespace, Local: "getcontentlength"}
	paths := f.paths(root)
	if value == "2" {
		switch f.fault {
		case "nresults-control-refused":
			strictDASLRejectFakeError(w, http.StatusForbidden, "")
			return
		}
		f.writeMembers(w, root, paths, property, f.fault == "nresults-cross-origin" || f.fault == "all-reduced", f.fault == "nresults-truncated")
		return
	}
	if f.fault == "nresults-accepted" {
		f.writeMembers(w, root, paths, property, false, false)
		return
	}
	status := map[string]int{"": 400, "-1": 422, "1.5": 400, "abc": 422, "1e2": 409, "0x1": 400}[value]
	if f.fault == "nresults-redirect" {
		status = http.StatusFound
	}
	if f.fault == "nresults-server" {
		status = http.StatusInternalServerError
	}
	strictDASLRejectFakeError(w, status, "")
}

func (f *strictDASLRejectFake) serveTyped(w http.ResponseWriter, root string, literal *strictXMLNode) {
	property := xml.Name{Space: davNamespace, Local: "getcontentlength"}
	paths := f.paths(root)
	if f.fault == "typed-refused" || f.fault == "all-reduced" {
		strictDASLRejectFakeError(w, http.StatusUnprocessableEntity, "")
		return
	}
	typeName := strictXMLAttr(literal, strictDASLXMLSchemaInstance, "type")
	value := strictXMLText(literal)
	if typeName != "xs:integer" {
		switch f.fault {
		case "unknown-type-status":
			strictDASLRejectFakeError(w, http.StatusBadRequest, "")
		case "unknown-type-accepted":
			f.writeMembers(w, root, paths, property, false, false)
		default:
			strictDASLRejectFakeError(w, http.StatusUnprocessableEntity, "")
		}
		return
	}
	if value == "1" {
		one := f.one(root)
		f.writeMembers(w, root, []string{one}, property, f.fault == "typed-cross-origin", f.fault == "typed-truncated")
		return
	}
	switch f.fault {
	case "uncastable-accepted":
		f.writeMembers(w, root, paths, property, false, false)
	case "uncastable-status":
		strictDASLRejectFakeError(w, http.StatusInternalServerError, "")
	default:
		strictDASLRejectFakeError(w, http.StatusBadRequest, "")
	}
}

func (f *strictDASLRejectFake) serveOperator(w http.ResponseWriter, root string) {
	switch f.fault {
	case "operator-status":
		strictDASLRejectFakeError(w, http.StatusBadRequest, "")
	case "operator-accepted":
		f.writeMembers(w, root, f.paths(root), xml.Name{Space: davNamespace, Local: "displayname"}, false, false)
	default:
		strictDASLRejectFakeError(w, http.StatusUnprocessableEntity, "")
	}
}

func (f *strictDASLRejectFake) serveDisplay(w http.ResponseWriter, root string, equation *strictXMLNode) {
	property := xml.Name{Space: davNamespace, Local: "displayname"}
	caseless := strictXMLAttr(equation, "", "caseless") == "yes"
	if !caseless {
		if f.fault == "displayname-control-refused" {
			strictDASLRejectFakeError(w, http.StatusForbidden, "")
			return
		}
		f.writeMembers(w, root, []string{f.one(root)}, property, false, false)
		return
	}
	switch f.fault {
	case "caseless-accepted", "all-reduced":
		f.writeMembers(w, root, []string{f.one(root)}, property, false, false)
	case "caseless-other-status":
		strictDASLRejectFakeError(w, http.StatusBadRequest, "")
	case "caseless-wrong-set":
		f.writeMembers(w, root, nil, property, false, false)
	case "caseless-cross-origin":
		f.writeMembers(w, root, []string{f.one(root)}, property, true, false)
	default:
		strictDASLRejectFakeError(w, http.StatusUnprocessableEntity, "")
	}
}

func (f *strictDASLRejectFake) serveInclude(w http.ResponseWriter, root string) {
	property := xml.Name{Space: davNamespace, Local: "getcontentlength"}
	switch f.fault {
	case "include-accepted":
		f.writeMembers(w, root, f.paths(root), property, false, false)
	case "include-cross-origin", "all-reduced":
		f.writeMembers(w, root, f.paths(root), property, true, false)
	case "include-wrong-precondition":
		strictDASLRejectFakeError(w, http.StatusForbidden, "search-grammar-supported")
	case "include-status":
		strictDASLRejectFakeError(w, http.StatusBadRequest, "")
	case "include-wrong-set":
		f.writeMembers(w, root, []string{f.one(root)}, property, false, false)
	default:
		strictDASLRejectFakeError(w, http.StatusForbidden, "search-scope-valid")
	}
}

func (f *strictDASLRejectFake) serveSearch(w http.ResponseWriter, r *http.Request, body []byte) {
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if root.Name.Space == davNamespace && root.Name.Local == "query-schema-discovery" {
		if f.fault == "qsd-refused" || f.fault == "all-reduced" {
			strictDASLRejectFakeError(w, http.StatusForbidden, "search-grammar-discovery-supported")
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		href := r.URL.Path
		if f.fault == "qsd-cross-origin" {
			href = f.externalHref + href
		}
		_, _ = w.Write(strictDASLRejectFakeSchema(href, f.fault))
		return
	}
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	if basic == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	scope := strictXMLFirst(strictXMLFirst(basic, davNamespace, "from"), davNamespace, "scope")
	if strictXMLFirst(scope, davNamespace, "include-versions") != nil {
		f.serveInclude(w, r.URL.Path)
		return
	}
	if limit := strictXMLFirst(basic, davNamespace, "limit"); limit != nil {
		nresults := strictXMLFirst(limit, davNamespace, "nresults")
		value := ""
		if nresults != nil {
			value = nresults.Text
		}
		f.serveLimit(w, r.URL.Path, value)
		return
	}
	where := strictXMLFirst(basic, davNamespace, "where")
	if literal := strictDASLRejectFakeDescendant(where, davNamespace, "typed-literal"); literal != nil {
		f.serveTyped(w, r.URL.Path, literal)
		return
	}
	if equation := strictDASLRejectFakeDescendant(where, davNamespace, "eq"); equation != nil {
		f.serveDisplay(w, r.URL.Path, equation)
		return
	}
	for _, operator := range []struct{ space, local string }{{davNamespace, "like"}, {davNamespace, "contains"}, {davNamespace, "language-defined"}, {davNamespace, "language-matches"}, {strictDASLRejectNamespace, "unsupported"}} {
		if strictDASLRejectFakeDescendant(where, operator.space, operator.local) != nil {
			f.serveOperator(w, r.URL.Path)
			return
		}
	}
	f.serveBasic(w, r.URL.Path)
}

func (f *strictDASLRejectFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if r.Method == "SEARCH" {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.base.mu.Lock()
		defer f.base.mu.Unlock()
		f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
		f.bodies = append(f.bodies, string(body))
		f.serveSearch(w, r, body)
		return
	}
	if r.Method == "PROPPATCH" && f.fault == "displayname-refused" {
		strictDASLRejectFakeError(w, http.StatusForbidden, "")
		return
	}
	f.base.ServeHTTP(w, r)
}

func (f *strictDASLRejectFake) counters() (int, map[string]int, []string) {
	f.mu.Lock()
	bodies := append([]string(nil), f.bodies...)
	f.mu.Unlock()
	total, methods := f.base.counters()
	return total, methods, bodies
}

func (f *strictDASLRejectFake) restored() bool {
	return f.base.restored()
}
