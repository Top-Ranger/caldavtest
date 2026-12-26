package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type strictLiveFakeNode struct {
	collection       bool
	body             []byte
	contentType      string
	properties       map[string]string
	creation         int64
	modified         int64
	overrides        map[string]string
	omit             map[string]bool
	resourceTypeText string
}

type strictLiveFakeRequest struct {
	method string
	path   string
}

type strictLiveFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	copy      int
	move      int
	lock      int
	unlock    int
	delete    int
}

type strictLiveFakeSnapshot struct {
	counters strictLiveFakeCounters
	nodes    int
	locks    int
	baseline bool
}

type strictLivePropertyCopyMoveFake struct {
	mu           sync.Mutex
	nodes        map[string]*strictLiveFakeNode
	locks        map[string]map[string]bool
	requests     []strictLiveFakeRequest
	sequence     int64
	lockSequence int
	fault        string
	staleUnlocks map[string]bool
	baseline     *strictLiveFakeNode
}

func strictLiveFakeCloneNode(node *strictLiveFakeNode) *strictLiveFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.properties = map[string]string{}
	for key, value := range node.properties {
		clone.properties[key] = value
	}
	clone.overrides = map[string]string{}
	for key, value := range node.overrides {
		clone.overrides[key] = value
	}
	clone.omit = map[string]bool{}
	for key, value := range node.omit {
		clone.omit[key] = value
	}
	return &clone
}

func newStrictLivePropertyCopyMoveFake(fault string) *strictLivePropertyCopyMoveFake {
	baseline := &strictLiveFakeNode{
		body:        []byte("untouched-baseline"),
		contentType: "text/plain; charset=utf-8",
		properties: map[string]string{
			"displayname":        "untouched",
			"getcontentlanguage": "de",
			"dead":               "untouched-dead",
		},
		creation:  1,
		modified:  1,
		overrides: map[string]string{},
		omit:      map[string]bool{},
	}
	fake := &strictLivePropertyCopyMoveFake{
		nodes: map[string]*strictLiveFakeNode{
			"/dav": {
				collection:  true,
				contentType: "text/html; charset=utf-8",
				properties:  map[string]string{},
				creation:    1,
				modified:    1,
				overrides:   map[string]string{},
				omit:        map[string]bool{},
			},
			"/dav/unrelated.txt": baseline,
		},
		locks:        map[string]map[string]bool{},
		sequence:     1,
		fault:        fault,
		staleUnlocks: map[string]bool{},
		baseline:     strictLiveFakeCloneNode(baseline),
	}
	return fake
}

func strictLiveFakePath(value string) string {
	if len(value) > 1 {
		value = strings.TrimSuffix(value, "/")
	}
	return value
}

func strictLiveFakeTime(sequence int64) time.Time {
	return time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(sequence) * time.Second)
}

func strictLiveFakeETag(node *strictLiveFakeNode) string {
	kind := "resource"
	if node.collection {
		kind = "collection"
	}
	return strconv.Quote(fmt.Sprintf("live-%d-%d-%s", node.modified, len(node.body), kind))
}

func strictLiveFakeProperty(node *strictLiveFakeNode, name string, locks map[string]bool, path string) (string, bool) {
	if node.omit[name] {
		return "", false
	}
	if value, ok := node.overrides[name]; ok {
		return value, true
	}
	switch name {
	case "creationdate":
		if node.creation == 0 {
			return "", false
		}
		return strictLiveFakeTime(node.creation).Format(time.RFC3339), true
	case "displayname", "getcontentlanguage", "dead":
		value, ok := node.properties[name]
		return value, ok
	case "getcontentlength":
		return strconv.Itoa(len(node.body)), true
	case "getcontenttype":
		return node.contentType, true
	case "getetag":
		return strictLiveFakeETag(node), true
	case "getlastmodified":
		return strictLiveFakeTime(node.modified).Format(http.TimeFormat), true
	case "lockdiscovery":
		var out strings.Builder
		out.WriteString(`<D:lockdiscovery xmlns:D="DAV:">`)
		tokens := make([]string, 0, len(locks))
		for token := range locks {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			out.WriteString(`<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:timeout>Second-120</D:timeout><D:locktoken><D:href>`)
			out.WriteString(strictLiveEscape(token))
			out.WriteString(`</D:href></D:locktoken><D:lockroot><D:href>`)
			out.WriteString(strictLiveEscape(path))
			out.WriteString(`</D:href></D:lockroot></D:activelock>`)
		}
		out.WriteString(`</D:lockdiscovery>`)
		return out.String(), true
	case "resourcetype":
		var out strings.Builder
		out.WriteString(`<D:resourcetype xmlns:D="DAV:">`)
		out.WriteString(node.resourceTypeText)
		if node.collection {
			out.WriteString(`<D:collection/>`)
		}
		out.WriteString(`</D:resourcetype>`)
		return out.String(), true
	case "supportedlock":
		return `<D:supportedlock xmlns:D="DAV:"><D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock>`, true
	}
	return "", false
}

func strictLiveFakePropertyXML(name, value string) string {
	if name == "lockdiscovery" || name == "resourcetype" || name == "supportedlock" {
		return value
	}
	space := "D"
	namespace := `DAV:`
	if name == "dead" {
		space = "X"
		namespace = testNamespace
	}
	return `<` + space + `:` + name + ` xmlns:` + space + `="` + namespace + `">` + strictLiveEscape(value) + `</` + space + `:` + name + `>`
}

func strictLiveFakeHiddenProperty(fault, name string) bool {
	if fault == "lockdiscovery-absent" {
		return name == "lockdiscovery"
	}
	if fault != "optional-properties-absent" {
		return false
	}
	switch name {
	case "creationdate", "displayname", "getcontentlanguage", "supportedlock":
		return true
	}
	return false
}

func (f *strictLivePropertyCopyMoveFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(404)
		return
	}
	paths := []string{path}
	if r.Header.Get("Depth") == "1" && node.collection {
		members := []string{}
		for candidate, candidateNode := range f.nodes {
			if candidate == path || !strings.HasPrefix(candidate, path+"/") {
				continue
			}
			relative := strings.TrimPrefix(candidate, path+"/")
			if !strings.Contains(relative, "/") {
				members = append(members, candidate)
			}
			_ = candidateNode
		}
		sort.Strings(members)
		paths = append(paths, members...)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
	for _, candidate := range paths {
		current := f.nodes[candidate]
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictLiveEscape(candidate)+`</D:href><D:propstat><D:prop>`)
		for _, name := range strictLivePropertyNames {
			value, ok := strictLiveFakeProperty(current, name, f.locks[candidate], candidate)
			if !ok {
				continue
			}
			if strictLiveFakeHiddenProperty(f.fault, name) {
				continue
			}
			_, _ = fmt.Fprint(w, strictLiveFakePropertyXML(name, value))
		}
		if value, ok := strictLiveFakeProperty(current, "dead", f.locks[candidate], candidate); ok {
			_, _ = fmt.Fprint(w, strictLiveFakePropertyXML("dead", value))
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop>`)
		for _, name := range strictLivePropertyNames {
			_, ok := strictLiveFakeProperty(current, name, f.locks[candidate], candidate)
			if ok && !strictLiveFakeHiddenProperty(f.fault, name) {
				continue
			}
			_, _ = fmt.Fprint(w, `<D:`+name+` xmlns:D="DAV:"/>`)
		}
		if _, ok := strictLiveFakeProperty(current, "dead", f.locks[candidate], candidate); !ok {
			_, _ = fmt.Fprint(w, `<X:dead xmlns:X="`+testNamespace+`"/>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictLivePropertyCopyMoveFake) copyMove(source, destination string, move bool, depth, ifHeader string) int {
	node := f.nodes[source]
	if node == nil {
		return 404
	}
	if _, exists := f.nodes[destination]; exists {
		return 412
	}
	for token := range f.locks[source] {
		if !strings.Contains(ifHeader, token) {
			return 423
		}
	}
	if node.collection && move && depth != "infinity" {
		return 400
	}
	paths := []string{source}
	if node.collection && (depth == "infinity" || f.fault == "depth-zero-copied-descendants") && f.fault != "infinity-skips-descendant" {
		for candidate := range f.nodes {
			if candidate != source && strings.HasPrefix(candidate, source+"/") {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
	}
	type mapping struct {
		source      string
		destination string
		node        *strictLiveFakeNode
	}
	mappings := []mapping{}
	for _, path := range paths {
		current := f.nodes[path]
		relative := strings.TrimPrefix(path, source)
		target := destination + relative
		clone := strictLiveFakeCloneNode(current)
		if !move && f.fault != "should-creationdate-copy-same" {
			f.sequence++
			clone.creation = f.sequence
		}
		if move && f.fault == "move-creationdate-changed" {
			f.sequence++
			clone.creation = f.sequence
		}
		if f.fault == "move-dead-lost" && move || f.fault == "copy-dead-lost" && !move {
			delete(clone.properties, "dead")
		}
		if f.fault == "should-displayname-change" {
			clone.properties["displayname"] = "changed-destination-name"
		}
		if f.fault == "missing-conditional-property" {
			clone.omit["getcontenttype"] = true
		}
		if f.fault == "wrong-resourcetype" {
			clone.collection = !clone.collection
		}
		if f.fault == "resourcetype-text" {
			clone.resourceTypeText = "forbidden-text"
		}
		for _, name := range []string{"getcontentlength", "getetag", "getlastmodified"} {
			if f.fault == "freeze-"+name {
				value, _ := strictLiveFakeProperty(current, name, f.locks[path], path)
				clone.overrides[name] = value
			}
		}
		mappings = append(mappings, mapping{source: path, destination: target, node: clone})
	}
	for _, mapping := range mappings {
		f.nodes[mapping.destination] = mapping.node
	}
	if f.fault == "copy-lock-transferred" && !move || f.fault == "move-lock-transferred" && move {
		f.locks[destination] = map[string]bool{}
		for token := range f.locks[source] {
			f.locks[destination][token] = true
		}
	}
	if move && f.fault != "move-source-remains" {
		for _, mapping := range mappings {
			delete(f.nodes, mapping.source)
			delete(f.locks, mapping.source)
		}
	}
	return 201
}

func (f *strictLivePropertyCopyMoveFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strictLiveFakePath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictLiveFakeRequest{method: r.Method, path: path})
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-3") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.sequence++
		f.nodes[path] = &strictLiveFakeNode{collection: true, contentType: "text/html; charset=utf-8", properties: map[string]string{}, creation: f.sequence, modified: f.sequence, overrides: map[string]string{}, omit: map[string]bool{}}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "baseline-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			f.sequence++
			node = &strictLiveFakeNode{properties: map[string]string{}, creation: f.sequence, overrides: map[string]string{}, omit: map[string]bool{}}
			f.nodes[path] = node
			status = 201
		}
		if node.collection {
			w.WriteHeader(405)
			return
		}
		f.sequence++
		node.body = append([]byte(nil), body...)
		node.modified = f.sequence
		node.contentType = r.Header.Get("Content-Type")
		if node.contentType == "" {
			node.contentType = "text/plain; charset=utf-8"
		}
		if language := r.Header.Get("Content-Language"); language != "" {
			node.properties["getcontentlanguage"] = language
		}
		if f.fault == "copy-source-mutated" && strings.Contains(path, "-dst") && strings.HasSuffix(path, ".txt") {
			sourcePath := strings.Replace(path, "-dst", "-src", 1)
			if source := f.nodes[sourcePath]; source != nil {
				f.sequence++
				source.body = append([]byte(nil), body...)
				source.modified = f.sequence
				source.contentType = node.contentType
				source.properties["getcontentlanguage"] = node.properties["getcontentlanguage"]
			}
		}
		w.WriteHeader(status)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		if f.fault == "get-collection-refused" && node.collection {
			w.WriteHeader(405)
			return
		}
		if language, ok := node.properties["getcontentlanguage"]; ok && f.fault != "optional-properties-absent" {
			w.Header().Set("Content-Language", language)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(node.body)))
		w.Header().Set("Content-Type", node.contentType)
		w.Header().Set("ETag", strictLiveFakeETag(node))
		w.Header().Set("Last-Modified", strictLiveFakeTime(node.modified).Format(http.TimeFormat))
		w.WriteHeader(200)
		_, _ = w.Write(node.body)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "PROPPATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		root, err := strictParseXML(body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		set := strictXMLDescendant(root, davNamespace, "set")
		prop := strictXMLFirst(set, davNamespace, "prop")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href>`)
		for _, child := range prop.Children {
			status := 200
			if f.fault == "proppatch-dead-refused" && child.Name.Local == "dead" {
				status = 403
			} else {
				node.properties[child.Name.Local] = strictXMLText(child)
			}
			space := "D"
			if child.Name.Space == testNamespace {
				space = "X"
			}
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><`+space+`:`+child.Name.Local+` xmlns:`+space+`="`+child.Name.Space+`"/></D:prop><D:status>HTTP/1.1 `+strconv.Itoa(status)+` Status</D:status></D:propstat>`)
		}
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	case "COPY", "MOVE":
		destinationURL, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		destination := strictLiveFakePath(destinationURL.Path)
		status := f.copyMove(path, destination, r.Method == "MOVE", r.Header.Get("Depth"), r.Header.Get("If"))
		w.WriteHeader(status)
	case "LOCK":
		if f.nodes[path] == nil {
			w.WriteHeader(404)
			return
		}
		if f.fault == "lock-refused" || f.fault == "destination-lock-refused" && strings.Contains(path, "-dst") {
			w.WriteHeader(403)
			return
		}
		f.lockSequence++
		token := fmt.Sprintf("urn:uuid:live-%d", f.lockSequence)
		if f.locks[path] == nil {
			f.locks[path] = map[string]bool{}
		}
		f.locks[path][token] = true
		w.Header().Set("Lock-Token", "<"+token+">")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(200)
		value, _ := strictLiveFakeProperty(f.nodes[path], "lockdiscovery", f.locks[path], path)
		_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:">`+value+`</D:prop>`)
	case "UNLOCK":
		if f.fault == "cleanup-unlock-refused" {
			w.WriteHeader(423)
			return
		}
		token := strings.Trim(strings.TrimSpace(r.Header.Get("Lock-Token")), "<>")
		key := path + " " + token
		if f.fault == "destination-lock-stale" && f.locks[path][token] && !f.staleUnlocks[key] {
			f.staleUnlocks[key] = true
			w.WriteHeader(204)
			return
		}
		if f.locks[path][token] {
			delete(f.locks[path], token)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(409)
	case "DELETE":
		cleanupTarget := strings.Contains(path, "resource-copy-dst.txt") || strings.HasSuffix(path, "col-19b-3")
		if cleanupTarget && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if cleanupTarget && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(204)
			return
		}
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		for candidate, tokens := range f.locks {
			if len(tokens) != 0 && (candidate == path || strings.HasPrefix(candidate, path+"/")) {
				w.WriteHeader(423)
				return
			}
		}
		for candidate := range f.nodes {
			if candidate == path || strings.HasPrefix(candidate, path+"/") {
				delete(f.nodes, candidate)
				delete(f.locks, candidate)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictLivePropertyCopyMoveFake) snapshot() strictLiveFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictLiveFakeCounters{total: len(f.requests)}
	for _, request := range f.requests {
		switch request.method {
		case "MKCOL":
			counters.mkcol++
		case "PUT":
			counters.put++
		case "GET":
			counters.get++
		case "PROPFIND":
			counters.propfind++
		case "PROPPATCH":
			counters.proppatch++
		case "COPY":
			counters.copy++
		case "MOVE":
			counters.move++
		case "LOCK":
			counters.lock++
		case "UNLOCK":
			counters.unlock++
		case "DELETE":
			counters.delete++
		}
	}
	nodes := 0
	for path := range f.nodes {
		if path != "/dav" && path != "/dav/unrelated.txt" {
			nodes++
		}
	}
	locks := 0
	for _, tokens := range f.locks {
		locks += len(tokens)
	}
	baseline := false
	if current := f.nodes["/dav/unrelated.txt"]; current != nil {
		baseline = reflectDeepEqualFakeNode(current, f.baseline)
	}
	return strictLiveFakeSnapshot{counters: counters, nodes: nodes, locks: locks, baseline: baseline}
}

func reflectDeepEqualFakeNode(left, right *strictLiveFakeNode) bool {
	return reflect.DeepEqual(left, right)
}
