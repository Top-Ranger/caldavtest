package groups

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type strictDASLLimitFake struct {
	base            *strictDASLQSDFake
	fault           string
	externalHref    string
	mu              sync.Mutex
	searches        []strictDASLQSDFakeRequest
	bodies          []string
	sentinelMutated bool
}

func newStrictDASLLimitFake(fault string) *strictDASLLimitFake {
	return &strictDASLLimitFake{base: newStrictDASLQSDFake(fault), fault: fault, externalHref: "http://127.0.0.1:1"}
}

func strictDASLLimitFakeReverse(paths []string) []string {
	result := append([]string(nil), paths...)
	for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
		result[left], result[right] = result[right], result[left]
	}
	return result
}

func strictDASLLimitFakeNonHighest(ordered []string) []string {
	if len(ordered) < 4 {
		return append([]string(nil), ordered...)
	}
	return []string{ordered[1], ordered[3]}
}

func strictDASLLimitFakeSelection(ordered []string, direction string, limit int, fault string) ([]string, bool) {
	if limit == 0 {
		if fault == "unordered-control" {
			return strictDASLLimitFakeReverse(ordered), false
		}
		return append([]string(nil), ordered...), false
	}
	prefix := func(count int) []string {
		if count > len(ordered) {
			count = len(ordered)
		}
		return append([]string(nil), ordered[:count]...)
	}
	switch fault {
	case "disregard-limit", "complete-truncated":
		return append([]string(nil), ordered...), fault == "complete-truncated"
	case "empty-partial":
		return nil, true
	case "non-highest":
		return strictDASLLimitFakeNonHighest(ordered), true
	case "over-limit":
		return prefix(limit + 1), true
	case "unordered-partial":
		return strictDASLLimitFakeReverse(prefix(2)), true
	case "missing-507":
		return prefix(1), false
	case "duplicate-response", "out-of-scope", "cross-origin", "missing-propstat", "wrong-value", "malformed", "search-status", "wrong-arbiter", "arbiter-propstat":
		return prefix(1), true
	}
	if direction == "ascending" && limit == 1 {
		return prefix(1), true
	}
	if direction == "ascending" && limit == 2 {
		return append([]string(nil), ordered...), false
	}
	if direction == "descending" && limit == 1 {
		return nil, true
	}
	return strictDASLLimitFakeNonHighest(ordered), true
}

func (f *strictDASLLimitFake) serveSearch(w http.ResponseWriter, r *http.Request, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	f.searches = append(f.searches, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
	f.bodies = append(f.bodies, string(body))
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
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
	if f.base.resources[scopePath] == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	orderby := strictXMLFirst(basic, davNamespace, "orderby")
	order := strictXMLFirst(orderby, davNamespace, "order")
	direction := "ascending"
	if strictXMLFirst(order, davNamespace, "descending") != nil {
		direction = "descending"
	}
	limit := 0
	if limitNode := strictXMLFirst(basic, davNamespace, "limit"); limitNode != nil {
		limit, err = strconv.Atoi(strictXMLText(strictXMLFirst(limitNode, davNamespace, "nresults")))
		if err != nil || limit < 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if f.fault == "control-refused" && limit == 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "search-status" && limit > 0 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.fault == "malformed" && limit > 0 {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	var matched []string
	for _, candidate := range f.base.children(scopePath) {
		if !f.base.resources[candidate].collection {
			matched = append(matched, candidate)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		left := len(f.base.resources[matched[i]].body)
		right := len(f.base.resources[matched[j]].body)
		if direction == "descending" {
			return left > right
		}
		return left < right
	})
	selected, truncated := strictDASLLimitFakeSelection(matched, direction, limit, f.fault)
	requested := &strictPrincipalSearchFakeNode{name: xml.Name{Space: davNamespace, Local: "getcontentlength"}}
	var responses []string
	for index, candidate := range selected {
		responseHref := candidate
		if index == 0 && (f.fault == "all-cross-origin" || f.fault == "cross-origin" && limit > 0) {
			responseHref = f.externalHref + candidate
		}
		if f.fault == "missing-propstat" && limit > 0 && index == 0 {
			responses = append(responses, `<D:response><D:href>`+xmlEsc(responseHref)+`</D:href></D:response>`)
			continue
		}
		value, code := f.base.value(candidate, requested)
		if f.fault == "wrong-value" && limit > 0 && index == 0 {
			value = strictPrincipalSearchFakeSimple(davNamespace, "getcontentlength", strconv.Itoa(len(f.base.resources[candidate].body)+1))
			code = http.StatusOK
		}
		response := strictDASLQSDFakeResponse(responseHref, []*strictPrincipalSearchFakeNode{value}, []int{code})
		responses = append(responses, response)
		if f.fault == "duplicate-response" && limit > 0 && index == 0 {
			responses = append(responses, response)
		}
	}
	if f.fault == "out-of-scope" && limit > 0 {
		outside := scopePath + "/outside.txt"
		value, code := f.base.value(outside, requested)
		responses = append(responses, strictDASLQSDFakeResponse(outside, []*strictPrincipalSearchFakeNode{value}, []int{code}))
	}
	if truncated {
		arbiterHref := r.URL.Path
		if f.fault == "wrong-arbiter" && limit > 0 {
			arbiterHref = scopePath + "/outside.txt"
		}
		response := `<D:response><D:href>` + xmlEsc(arbiterHref) + `</D:href><D:status>` + strictDASLQSDFakeStatus(http.StatusInsufficientStorage) + `</D:status>`
		if f.fault == "arbiter-propstat" && limit > 0 {
			value, code := f.base.value(scopePath, requested)
			response += `<D:propstat><D:prop>` + strictPrincipalSearchFakeRender(value, "") + `</D:prop><D:status>` + strictDASLQSDFakeStatus(code) + `</D:status></D:propstat>`
		}
		response += `</D:response>`
		responses = append(responses, response)
	}
	strictDASLQSDFakeWriteMultistatus(w, responses)
	if f.fault == "search-mutation" {
		for path, resource := range f.base.resources {
			if strings.Contains(path, "strict-dasl-limit") && strings.HasSuffix(path, "/a.txt") {
				resource.body = "mutated"
			}
		}
	}
	if f.fault == "sentinel-mutation" {
		f.sentinelMutated = true
	}
}

func (f *strictDASLLimitFake) serveSentinelMutation(w http.ResponseWriter, r *http.Request) bool {
	if f.fault != "sentinel-mutation" || r.Method != "GET" || !strings.Contains(r.URL.Path, "strict-dasl-limit-sentinel") {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	f.base.requests = append(f.base.requests, strictDASLQSDFakeRequest{method: r.Method, path: r.URL.Path})
	resource := f.base.resources[r.URL.Path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	body := resource.body
	if f.sentinelMutated {
		body = "mutated"
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
	return true
}

func (f *strictDASLLimitFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.serveSentinelMutation(w, r) {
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

func (f *strictDASLLimitFake) counters() (int, map[string]int, []string) {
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

func (f *strictDASLLimitFake) restored() bool {
	return f.base.restored()
}
