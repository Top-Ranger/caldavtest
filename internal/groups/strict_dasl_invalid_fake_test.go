package groups

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

type strictDASLInvalidFake struct {
	base         *strictDASLQSDFake
	fault        string
	externalHref string
	mu           sync.Mutex
	searches     []strictDASLQSDFakeRequest
	bodies       []string
}

func newStrictDASLInvalidFake(fault string) *strictDASLInvalidFake {
	return &strictDASLInvalidFake{base: newStrictDASLQSDFake(fault), fault: fault, externalHref: "http://127.0.0.1:1"}
}

func strictDASLInvalidFakeError(w http.ResponseWriter, status int, condition, detail string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:` + condition + `>` + detail + `</D:` + condition + `></D:error>`))
}

func strictDASLInvalidFakeResult(w http.ResponseWriter, status int, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(strictDASLQSDFakeMultistatus(responses))
}

func (f *strictDASLInvalidFake) result(path, href string) string {
	requested := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
	value, code := f.base.value(path, requested)
	return strictDASLQSDFakeResponse(href, []*strictPrincipalSearchFakeNode{value}, []int{code})
}

func (f *strictDASLInvalidFake) mutate(suffix string) {
	for path, resource := range f.base.resources {
		if strings.Contains(path, "strict-dasl-invalid") && strings.HasSuffix(path, suffix) {
			resource.body = "mutated"
		}
	}
}

func (f *strictDASLInvalidFake) serveGrammarDiscovery(w http.ResponseWriter, r *http.Request) {
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	path := r.URL.Path
	f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: path})
	property := `<D:supported-query-grammar-set/>`
	status := http.StatusNotFound
	if f.fault == "grammar-advertised" {
		status = http.StatusOK
		property = `<D:supported-query-grammar-set><D:supported-query-grammar><D:grammar><D:basicsearch/></D:grammar></D:supported-query-grammar><D:supported-query-grammar><D:grammar><X:unsupported xmlns:X="` + strictDASLInvalidGrammarSpace + `"/></D:grammar></D:supported-query-grammar></D:supported-query-grammar-set>`
	}
	response := `<D:response><D:href>` + xmlEsc(path) + `</D:href><D:propstat><D:prop>` + property + `</D:prop><D:status>` + strictDASLQSDFakeStatus(status) + `</D:status></D:propstat></D:response>`
	strictDASLQSDFakeWriteMultistatus(w, []string{response})
}

func (f *strictDASLInvalidFake) serveSearch(w http.ResponseWriter, r *http.Request, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	f.searches = append(f.searches, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
	f.bodies = append(f.bodies, string(body))
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(root.content) != 0 && root.content[0].child != nil && root.content[0].child.name.Space == strictDASLInvalidGrammarSpace && root.content[0].child.name.Local == strictDASLInvalidGrammarLocal {
		f.serveGrammar(w, r)
		return
	}
	basic := strictPrincipalSearchFakeFirst(root, davNamespace, "basicsearch")
	from := strictPrincipalSearchFakeFirst(basic, davNamespace, "from")
	scopes := strictPrincipalSearchFakeChildren(from, davNamespace, "scope")
	if len(scopes) > 1 {
		f.serveMultiple(w, r, scopes)
		return
	}
	if len(scopes) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	depth := strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(scopes[0], davNamespace, "depth"))
	if depth == "2" {
		f.serveInvalidScope(w, r, scopes[0])
		return
	}
	f.serveControl(w, r, scopes[0])
}

func strictDASLInvalidFakeScopePath(r *http.Request, scope *strictPrincipalSearchFakeNode) string {
	href := strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(scope, davNamespace, "href"))
	reference, _ := url.Parse(href)
	base := &url.URL{Scheme: "http", Host: r.Host, Path: r.URL.Path}
	return strictDASLScopeFakePath(base.ResolveReference(reference).EscapedPath())
}

func (f *strictDASLInvalidFake) serveControl(w http.ResponseWriter, r *http.Request, scope *strictPrincipalSearchFakeNode) {
	path := strictDASLInvalidFakeScopePath(r, scope)
	if f.fault == "control-refused" && strings.HasSuffix(path, "-strict-dasl-invalid-a") {
		strictDASLInvalidFakeError(w, http.StatusForbidden, "search-grammar-supported", "")
		return
	}
	response := f.result(path, path)
	strictDASLInvalidFakeResult(w, http.StatusMultiStatus, []string{response})
	if f.fault == "control-mutation" && strings.HasSuffix(path, "-strict-dasl-invalid-a") {
		f.mutate("/a.txt")
	}
}

func (f *strictDASLInvalidFake) serveMultiple(w http.ResponseWriter, r *http.Request, scopes []*strictPrincipalSearchFakeNode) {
	condition := "search-multiple-scope-supported"
	if f.fault == "multiple-wrong-precondition" {
		condition = "search-scope-valid"
	}
	if f.fault == "multiple-results" {
		strictDASLInvalidFakeResult(w, http.StatusForbidden, []string{f.result(strictDASLInvalidFakeScopePath(r, scopes[0]), strictDASLInvalidFakeScopePath(r, scopes[0]))})
		return
	}
	if f.fault == "multiple-mutation" {
		strictDASLInvalidFakeError(w, http.StatusForbidden, condition, "")
		f.mutate("/b.txt")
		return
	}
	switch f.fault {
	case "multiple-accepted", "multiple-wrong-union", "cross-origin", "truncated":
		var responses []string
		for index, scope := range scopes {
			if f.fault == "multiple-wrong-union" && index == 1 {
				continue
			}
			path := strictDASLInvalidFakeScopePath(r, scope)
			href := path
			if f.fault == "cross-origin" {
				href = f.externalHref + path
			}
			responses = append(responses, f.result(path, href))
		}
		if f.fault == "truncated" {
			responses = append(responses, `<D:response><D:href>`+xmlEsc(r.URL.Path)+`</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`)
		}
		strictDASLInvalidFakeResult(w, http.StatusMultiStatus, responses)
	default:
		strictDASLInvalidFakeError(w, http.StatusForbidden, condition, "")
	}
}

func (f *strictDASLInvalidFake) serveInvalidScope(w http.ResponseWriter, r *http.Request, scope *strictPrincipalSearchFakeNode) {
	path := strictDASLInvalidFakeScopePath(r, scope)
	if f.fault == "invalid-scope-accepted" {
		strictDASLInvalidFakeResult(w, http.StatusMultiStatus, []string{f.result(path, path)})
		return
	}
	condition := "search-scope-valid"
	if f.fault == "invalid-scope-wrong-precondition" {
		condition = "search-grammar-supported"
	}
	status := http.StatusConflict
	if f.fault == "invalid-scope-status" {
		status = http.StatusInternalServerError
	}
	detail := `<D:response><D:href>` + xmlEsc(path) + `</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response>`
	strictDASLInvalidFakeError(w, status, condition, detail)
}

func (f *strictDASLInvalidFake) serveGrammar(w http.ResponseWriter, r *http.Request) {
	if f.fault == "grammar-accepted" {
		path := r.URL.Path
		strictDASLInvalidFakeResult(w, http.StatusMultiStatus, []string{f.result(path, path)})
		return
	}
	if f.fault == "grammar-results" {
		path := r.URL.Path
		strictDASLInvalidFakeResult(w, http.StatusUnprocessableEntity, []string{f.result(path, path)})
		return
	}
	condition := "search-grammar-supported"
	if f.fault == "grammar-wrong-precondition" {
		condition = "search-scope-valid"
	}
	strictDASLInvalidFakeError(w, http.StatusUnprocessableEntity, condition, "")
	if f.fault == "grammar-mutation" {
		f.mutate("/a.txt")
	}
}

func (f *strictDASLInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && f.fault == "sentinel-mutation" && strings.Contains(r.URL.Path, "strict-dasl-invalid-sentinel") {
		_, _ = io.ReadAll(r.Body)
		f.base.mu.Lock()
		f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
		resource := f.base.resources[r.URL.Path]
		f.base.mu.Unlock()
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("mutated"))
		return
	}
	if r.Method == "PROPFIND" && (f.fault == "grammar-advertised" || f.fault == "grammar-set-absent") {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if strings.Contains(string(body), "supported-query-grammar-set") {
			f.serveGrammarDiscovery(w, r)
			return
		}
	}
	if r.Method != "SEARCH" {
		f.base.ServeHTTP(w, r)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.serveSearch(w, r, body)
}

func (f *strictDASLInvalidFake) counters() (int, map[string]int, []string) {
	f.mu.Lock()
	searches := len(f.searches)
	bodies := append([]string(nil), f.bodies...)
	f.mu.Unlock()
	total, methods := f.base.counters()
	if searches != 0 {
		methods["SEARCH"] = searches
	}
	return total + searches, methods, bodies
}

func (f *strictDASLInvalidFake) restored() bool {
	return f.base.restored()
}
