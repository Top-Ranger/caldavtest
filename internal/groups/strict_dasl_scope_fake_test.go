package groups

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

type strictDASLScopeFake struct {
	base         *strictDASLQSDFake
	fault        string
	externalHref string
	mu           sync.Mutex
	searches     []strictDASLQSDFakeRequest
	bodies       []string
}

func newStrictDASLScopeFake(fault string) *strictDASLScopeFake {
	return &strictDASLScopeFake{base: newStrictDASLQSDFake(fault), fault: fault, externalHref: "http://127.0.0.1:1"}
}

func strictDASLScopeFakePath(path string) string {
	if path == "/dav/" {
		return path
	}
	return strings.TrimSuffix(path, "/")
}

func (f *strictDASLScopeFake) progeny(path string) []string {
	result := []string{path}
	for _, child := range f.base.children(path) {
		result = append(result, f.progeny(child)...)
	}
	return result
}

func strictDASLScopeFakeWhere(root *strictPrincipalSearchFakeNode) (bool, bool) {
	where := strictPrincipalSearchFakeFirst(root, davNamespace, "where")
	if where == nil {
		return false, false
	}
	for _, content := range where.content {
		operator := content.child
		if operator == nil || operator.name.Space != davNamespace {
			continue
		}
		if operator.name.Local == "is-collection" {
			return true, true
		}
		if operator.name.Local == "not" {
			nested := strictPrincipalSearchFakeFirst(operator, davNamespace, "is-collection")
			if nested != nil {
				return false, true
			}
		}
	}
	return false, false
}

func (f *strictDASLScopeFake) serveSearch(w http.ResponseWriter, r *http.Request, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	f.searches = append(f.searches, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
	f.bodies = append(f.bodies, string(body))
	if f.fault == "search-status" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.fault == "malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	basic := strictPrincipalSearchFakeFirst(root, davNamespace, "basicsearch")
	from := strictPrincipalSearchFakeFirst(basic, davNamespace, "from")
	scope := strictPrincipalSearchFakeFirst(from, davNamespace, "scope")
	href := strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(scope, davNamespace, "href"))
	depth := strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(scope, davNamespace, "depth"))
	reference, err := url.Parse(href)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	baseURL := &url.URL{Scheme: "http", Host: r.Host, Path: r.URL.Path}
	resolved := baseURL.ResolveReference(reference)
	scopePath := strictDASLScopeFakePath(resolved.EscapedPath())
	if f.fault == "relative-misresolve" && !reference.IsAbs() {
		scopePath = strictDASLScopeFakePath(strings.TrimSuffix(r.URL.Path, "/") + "/" + href)
	}
	if f.fault == "absolute-scope-ignored" && reference.IsAbs() {
		scopePath = strictDASLScopeFakePath(r.URL.Path)
	}
	resource := f.base.resources[scopePath]
	if resource == nil {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:search-scope-valid/></D:error>`))
		return
	}
	collections, validWhere := strictDASLScopeFakeWhere(basic)
	if !validWhere {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	effectiveDepth := depth
	if f.fault == "depth-zero-includes-children" && depth == "0" {
		effectiveDepth = "1"
	}
	if f.fault == "depth-one-includes-progeny" && depth == "1" {
		effectiveDepth = "infinity"
	}
	if f.fault == "infinity-shallow" && depth == "infinity" {
		effectiveDepth = "1"
	}
	var candidates []string
	if !resource.collection {
		candidates = []string{scopePath}
		if f.fault == "noncollection-depth" && depth != "0" {
			candidates = append(candidates, strings.TrimSuffix(scopePath, "/nested.txt"))
		}
	} else {
		switch effectiveDepth {
		case "0":
			candidates = []string{scopePath}
		case "1":
			candidates = append([]string{scopePath}, f.base.children(scopePath)...)
		case "infinity":
			candidates = f.progeny(scopePath)
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	var responses []string
	for _, candidate := range candidates {
		candidateResource := f.base.resources[candidate]
		matches := candidateResource.collection
		if !collections {
			matches = !matches
		}
		if f.fault == "collection-blind" {
			matches = true
		}
		if !matches {
			continue
		}
		href := candidate
		if f.fault == "cross-origin" {
			href = f.externalHref + candidate
		}
		if f.fault == "missing-propstat" {
			responses = append(responses, `<D:response><D:href>`+xmlEsc(href)+`</D:href></D:response>`)
			continue
		}
		requested := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
		value, code := f.base.value(candidate, requested)
		if f.fault == "wrong-resourcetype" {
			value = &strictPrincipalSearchFakeNode{name: requested.name}
			code = http.StatusOK
		}
		response := strictDASLQSDFakeResponse(href, []*strictPrincipalSearchFakeNode{value}, []int{code})
		responses = append(responses, response)
		if f.fault == "duplicate-response" && len(responses) == 1 {
			responses = append(responses, response)
		}
	}
	if f.fault == "truncated" {
		responses = append(responses, `<D:response><D:href>`+xmlEsc(r.URL.Path)+`</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`)
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
}

func (f *strictDASLScopeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && f.fault == "sentinel-mutation" && strings.Contains(r.URL.Path, "strict-dasl-scope-sentinel") {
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

func (f *strictDASLScopeFake) counters() (int, map[string]int, []string) {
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

func (f *strictDASLScopeFake) restored() bool {
	return f.base.restored()
}
