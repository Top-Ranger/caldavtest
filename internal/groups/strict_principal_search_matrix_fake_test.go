package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictPrincipalSearchMatrixFakeRequest struct {
	method string
	path   string
	depth  string
	body   string
}

type strictPrincipalSearchMatrixFake struct {
	mu             sync.Mutex
	fault          string
	values         map[string]map[string]*strictPrincipalSearchFakeNode
	baseline       map[string]map[string]*strictPrincipalSearchFakeNode
	members        map[string][]string
	collections    map[string]bool
	collectionSets map[string][]string
	searchable     map[string][]strictPrincipalSearchProperty
	requests       []strictPrincipalSearchMatrixFakeRequest
	patches        int
	depthOne       int
}

func newStrictPrincipalSearchMatrixFake(fault string) *strictPrincipalSearchMatrixFake {
	alpha := strictPrincipalSearchProperty{space: strictPrincipalSearchFakeNS, local: "alpha", prefix: "P"}
	beta := strictPrincipalSearchProperty{space: strictPrincipalSearchFakeNS, local: "beta", prefix: "P"}
	fake := &strictPrincipalSearchMatrixFake{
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
			"/principals/":         {"/principals/charlie/", "/nested/"},
			"/nested/":             {"/principals/alice/", "/principals/bob/"},
			"/directory/":          {"/principals/bob/", "/principals/charlie/"},
			"/principals/alice/":   {},
			"/principals/bob/":     {},
			"/principals/charlie/": {},
		},
		collections: map[string]bool{"/principals/": true, "/nested/": true, "/directory/": true},
		collectionSets: map[string][]string{
			"/principals/alice/": {"/principals/", "/directory/"},
			"/principals/":       {"/directory/"},
			"/directory/":        {"/principals/"},
			"/nested/":           {"/directory/"},
		},
		searchable: map[string][]strictPrincipalSearchProperty{
			"/principals/": {alpha, beta},
			"/nested/":     {alpha, beta},
			"/directory/":  {alpha, beta},
		},
	}
	if fault == "one-property" {
		fake.searchable["/principals/"] = []strictPrincipalSearchProperty{alpha}
		fake.searchable["/nested/"] = []strictPrincipalSearchProperty{alpha}
		fake.searchable["/directory/"] = []strictPrincipalSearchProperty{alpha}
	}
	if fault == "no-apply-to" {
		fake.collectionSets = map[string][]string{}
	}
	if fault == "unknown-apply-to" {
		fake.collectionSets["/principals/alice/"] = []string{"/principals/", "/unknown/"}
	}
	fake.baseline = strictPrincipalSearchFakeCloneValues(fake.values)
	return fake
}

func strictPrincipalSearchMatrixFakeCounters(fake *strictPrincipalSearchMatrixFake) (int, int, int, int) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	propfinds, reports := 0, 0
	for _, request := range fake.requests {
		switch request.method {
		case "PROPFIND":
			propfinds++
		case "REPORT":
			reports++
		}
	}
	return len(fake.requests), propfinds, reports, fake.patches
}

func strictPrincipalSearchMatrixFakeStatus(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

func strictPrincipalSearchMatrixFakeResourceType(path string, collection bool) *strictPrincipalSearchFakeNode {
	node := &strictPrincipalSearchFakeNode{name: xmlName(davNamespace, "resourcetype")}
	if collection {
		node.content = append(node.content, strictPrincipalSearchFakeContent{child: strictPrincipalSearchFakeSimple(davNamespace, "collection", "")})
	} else {
		node.content = append(node.content, strictPrincipalSearchFakeContent{child: strictPrincipalSearchFakeSimple(davNamespace, "principal", "")})
	}
	return node
}

func xmlName(space, local string) xml.Name {
	return xml.Name{Space: space, Local: local}
}

func strictPrincipalSearchMatrixFakeResponse(path string, properties []*strictPrincipalSearchFakeNode, codes []int) string {
	var body strings.Builder
	body.WriteString(`<D:response><D:href>` + xmlEsc(path) + `</D:href>`)
	for index, property := range properties {
		body.WriteString(`<D:propstat><D:prop>` + strictPrincipalSearchFakeRender(property, "") + `</D:prop><D:status>` + strictPrincipalSearchMatrixFakeStatus(codes[index]) + `</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response>`)
	return body.String()
}

func strictPrincipalSearchMatrixFakeMultistatus(responses []string) []byte {
	return []byte(`<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`)
}

func strictPrincipalSearchMatrixFakeRequestedProperties(root *strictPrincipalSearchFakeNode) []*strictPrincipalSearchFakeNode {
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

func (f *strictPrincipalSearchMatrixFake) servePropfind(w http.ResponseWriter, path, depth string, root *strictPrincipalSearchFakeNode) {
	requested := strictPrincipalSearchMatrixFakeRequestedProperties(root)
	if depth == "1" {
		f.depthOne++
		if f.fault == "enumeration-malformed" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`not-xml`))
			return
		}
		if f.fault == "after-capture-refused" && f.depthOne == 8 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		paths := []string{path}
		paths = append(paths, f.members[path]...)
		sort.Strings(paths[1:])
		var responses []string
		for _, member := range paths {
			collection := f.collections[member]
			if f.fault == "enumeration-omit-target" && member == path {
				continue
			}
			var properties []*strictPrincipalSearchFakeNode
			var codes []int
			for _, requestedProperty := range requested {
				key := strictPrincipalSearchKey(requestedProperty.name.Space, requestedProperty.name.Local)
				var value *strictPrincipalSearchFakeNode
				code := http.StatusOK
				if requestedProperty.name.Space == davNamespace && requestedProperty.name.Local == "resourcetype" {
					value = strictPrincipalSearchMatrixFakeResourceType(member, collection)
				} else {
					value = f.values[member][key]
					if value == nil {
						code = http.StatusNotFound
						value = &strictPrincipalSearchFakeNode{name: requestedProperty.name}
					}
					if f.fault == "hidden-member" && member != "/principals/alice/" {
						code = http.StatusForbidden
					}
				}
				properties = append(properties, value)
				codes = append(codes, code)
			}
			responses = append(responses, strictPrincipalSearchMatrixFakeResponse(member, properties, codes))
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictPrincipalSearchMatrixFakeMultistatus(responses))
		return
	}
	var properties []*strictPrincipalSearchFakeNode
	var codes []int
	for _, requestedProperty := range requested {
		key := strictPrincipalSearchKey(requestedProperty.name.Space, requestedProperty.name.Local)
		var value *strictPrincipalSearchFakeNode
		code := http.StatusOK
		switch {
		case requestedProperty.name.Space == davNamespace && requestedProperty.name.Local == "resourcetype":
			value = strictPrincipalSearchMatrixFakeResourceType(path, f.collections[path])
		case requestedProperty.name.Space == davNamespace && requestedProperty.name.Local == "principal-collection-set":
			hrefs := f.collectionSets[path]
			if len(hrefs) != 0 {
				value = &strictPrincipalSearchFakeNode{name: xmlName(davNamespace, "principal-collection-set")}
				for _, href := range hrefs {
					value.content = append(value.content, strictPrincipalSearchFakeContent{child: strictPrincipalSearchFakeSimple(davNamespace, "href", href)})
				}
			}
		case requestedProperty.name.Space == "urn:caldavtest:inaccessible-return":
			code = http.StatusNotFound
			if f.fault == "return-403" {
				code = http.StatusForbidden
			}
			value = &strictPrincipalSearchFakeNode{name: requestedProperty.name}
		default:
			value = f.values[path][key]
			if value == nil {
				code = http.StatusNotFound
				value = &strictPrincipalSearchFakeNode{name: requestedProperty.name}
			}
			if f.fault == "hidden-member" && path != "/principals/alice/" {
				code = http.StatusForbidden
			}
		}
		if value == nil {
			code = http.StatusNotFound
			value = &strictPrincipalSearchFakeNode{name: requestedProperty.name}
		}
		properties = append(properties, value)
		codes = append(codes, code)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrincipalSearchMatrixFakeMultistatus([]string{strictPrincipalSearchMatrixFakeResponse(path, properties, codes)}))
}

func (f *strictPrincipalSearchMatrixFake) servePatch(w http.ResponseWriter, path string, root *strictPrincipalSearchFakeNode) {
	f.patches++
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
		restore := f.fault == "restore-refused" && !strictPrincipalSearchFakeEqual(current, baseline) && (remove && baseline == nil || !remove && strictPrincipalSearchFakeEqual(property, baseline))
		code := http.StatusOK
		switch {
		case restore:
			code = http.StatusForbidden
		case f.fault == "probe-refused" && f.patches <= 2:
			code = http.StatusForbidden
		case f.fault == "no-mixed" && len(property.content) != 0:
			for _, item := range property.content {
				if item.child != nil {
					code = http.StatusForbidden
				}
			}
		}
		if code == http.StatusOK {
			if remove {
				delete(f.values[path], key)
			} else if f.fault == "normalized-probe" && f.patches == 1 {
				f.values[path][key] = strictPrincipalSearchFakeSimple(property.name.Space, property.name.Local, "normalized")
			} else {
				f.values[path][key] = strictPrincipalSearchFakeClone(property)
			}
		}
		if f.fault == "probe-mutation" && f.patches == 1 {
			f.values[path][key] = strictPrincipalSearchFakeClone(property)
			code = http.StatusForbidden
		}
		properties = append(properties, &strictPrincipalSearchFakeNode{name: property.name})
		codes = append(codes, code)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrincipalSearchMatrixFakeMultistatus([]string{strictPrincipalSearchMatrixFakeResponse(path, properties, codes)}))
}

func (f *strictPrincipalSearchMatrixFake) serveDiscovery(w http.ResponseWriter, path string) {
	var body strings.Builder
	body.WriteString(`<D:principal-search-property-set xmlns:D="DAV:" xmlns:P="` + strictPrincipalSearchFakeNS + `">`)
	for _, property := range f.searchable[path] {
		body.WriteString(`<D:principal-search-property><D:prop>` + strictPrincipalSearchFakeRender(&strictPrincipalSearchFakeNode{name: xmlName(property.space, property.local)}, "") + `</D:prop><D:description xml:lang="en">` + xmlEsc(property.local) + `</D:description></D:principal-search-property>`)
	}
	body.WriteString(`</D:principal-search-property-set>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictPrincipalSearchMatrixFake) searchableKey(collection, key string) bool {
	for _, property := range f.searchable[collection] {
		if strictPrincipalSearchPropertyKey(property) == key {
			return true
		}
	}
	return false
}

func (f *strictPrincipalSearchMatrixFake) segmentMatch(segment, match string) bool {
	if f.fault == "substring-fold" {
		return strings.Contains(strings.ToLower(segment), strings.ToLower(match))
	}
	return segment == match
}

func (f *strictPrincipalSearchMatrixFake) matches(principal, collection string, criteria []strictPrincipalSearchCriterion) bool {
	if f.fault == "or-and" {
		for _, criterion := range criteria {
			for _, property := range criterion.properties {
				key := strictPrincipalSearchPropertyKey(property)
				if !f.searchableKey(collection, key) {
					continue
				}
				for _, segment := range strictPrincipalSearchFakeSegments(f.values[principal][key]) {
					if f.segmentMatch(segment, criterion.match) {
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
			if f.fault == "unsupported-match" && property.space == "urn:caldavtest:unsupported-principal-search" {
				continue
			}
			if !f.searchableKey(collection, key) {
				return false
			}
			segments := strictPrincipalSearchFakeSegments(f.values[principal][key])
			if f.fault == "mixed-concat" {
				segments = []string{strings.Join(segments, "")}
			}
			matched := false
			for _, segment := range segments {
				if f.segmentMatch(segment, criterion.match) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

func (f *strictPrincipalSearchMatrixFake) recursiveMembers(collection string) []string {
	visitedCollections := map[string]bool{}
	visitedPrincipals := map[string]bool{}
	var principals []string
	var walk func(string)
	walk = func(current string) {
		if visitedCollections[current] {
			return
		}
		visitedCollections[current] = true
		for _, member := range f.members[current] {
			if f.collections[member] {
				walk(member)
				continue
			}
			if !visitedPrincipals[member] {
				visitedPrincipals[member] = true
				principals = append(principals, member)
			}
		}
	}
	walk(collection)
	sort.Strings(principals)
	return principals
}

func (f *strictPrincipalSearchMatrixFake) serveSearch(w http.ResponseWriter, r *http.Request, path string, root *strictPrincipalSearchFakeNode) {
	if f.fault == "status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.fault == "malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	if f.fault == "wrong-root" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:wrong xmlns:D="DAV:"/>`))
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
	if applyTo && f.fault != "apply-to-ignore" {
		collections = f.collectionSets[path]
	}
	matched := map[string]bool{}
	for _, collection := range collections {
		for _, principal := range f.recursiveMembers(collection) {
			if f.matches(principal, collection, criteria) {
				matched[principal] = true
			}
		}
	}
	if f.fault == "missing-match" {
		delete(matched, "/principals/alice/")
	}
	if f.fault == "extra-nonmatch" {
		matched["/principals/charlie/"] = true
	}
	principals := make([]string, 0, len(matched))
	for principal := range matched {
		principals = append(principals, principal)
	}
	sort.Strings(principals)
	var responses []string
	writeResponse := func(principal string) {
		href := principal
		if f.fault == "absolute-hrefs" {
			href = "http://" + r.Host + principal
		}
		if f.fault == "cross-origin" {
			href = "https://evil.invalid" + principal
		}
		var properties []*strictPrincipalSearchFakeNode
		var codes []int
		for _, property := range returnProperties {
			key := strictPrincipalSearchPropertyKey(property)
			value := f.values[principal][key]
			code := http.StatusOK
			if value == nil {
				code = http.StatusNotFound
				value = &strictPrincipalSearchFakeNode{name: xmlName(property.space, property.local)}
			}
			if property.space == "urn:caldavtest:inaccessible-return" {
				code = http.StatusNotFound
				value = &strictPrincipalSearchFakeNode{name: xmlName(property.space, property.local)}
				if f.fault == "return-403" {
					code = http.StatusForbidden
				}
				if f.fault == "return-200-private" {
					code = http.StatusOK
				}
			}
			if f.fault == "omit-return" && property.space == "urn:caldavtest:inaccessible-return" {
				continue
			}
			if f.fault == "wrong-return" && property.space == strictPrincipalSearchFakeNS {
				value = strictPrincipalSearchFakeSimple(property.space, property.local, "changed")
			}
			if f.fault == "wrong-return-status" && property.space == strictPrincipalSearchFakeNS {
				code = http.StatusNotFound
			}
			properties = append(properties, value)
			codes = append(codes, code)
		}
		response := strictPrincipalSearchMatrixFakeResponse(href, properties, codes)
		responses = append(responses, response)
		if f.fault == "duplicate-response" && principal == "/principals/alice/" {
			responses = append(responses, response)
		}
	}
	for _, principal := range principals {
		writeResponse(principal)
	}
	if f.fault == "report-mutation" {
		key := strictPrincipalSearchKey(strictPrincipalSearchFakeNS, "alpha")
		f.values["/principals/alice/"][key] = strictPrincipalSearchFakeSimple(strictPrincipalSearchFakeNS, "alpha", "mutated")
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrincipalSearchMatrixFakeMultistatus(responses))
}

func (f *strictPrincipalSearchMatrixFake) normalizePath(path string) string {
	if strings.HasSuffix(path, "/") {
		return path
	}
	candidate := path + "/"
	if _, ok := f.values[candidate]; ok {
		return candidate
	}
	if f.collections[candidate] {
		return candidate
	}
	if _, ok := f.members[candidate]; ok {
		return candidate
	}
	if _, ok := f.collectionSets[candidate]; ok {
		return candidate
	}
	return path
}

func (f *strictPrincipalSearchMatrixFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	requestPath := r.URL.Path
	path := f.normalizePath(requestPath)
	f.requests = append(f.requests, strictPrincipalSearchMatrixFakeRequest{method: r.Method, path: requestPath, depth: r.Header.Get("Depth"), body: string(body)})
	if f.fault == "enumeration-refused" && r.Method == "PROPFIND" && r.Header.Get("Depth") == "1" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case "PROPFIND":
		f.servePropfind(w, path, r.Header.Get("Depth"), root)
	case "PROPPATCH":
		f.servePatch(w, path, root)
	case "REPORT":
		if root.name.Space == davNamespace && root.name.Local == "principal-search-property-set" {
			f.serveDiscovery(w, path)
		} else if root.name.Space == davNamespace && root.name.Local == "principal-property-search" {
			f.serveSearch(w, r, path, root)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func strictPrincipalSearchMatrixFakeClean(t *testing.T, fake *strictPrincipalSearchMatrixFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !reflect.DeepEqual(fake.values, fake.baseline) {
		t.Errorf("principal property baseline differs")
	}
}
