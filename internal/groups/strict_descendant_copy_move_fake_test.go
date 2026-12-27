package groups

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type strictDescendantFakeLock struct {
	token string
	root  string
	depth string
}

type strictDescendantFakeNode struct {
	body        string
	contentType string
	marker      string
	collection  bool
	revision    int
	locks       map[string]strictDescendantFakeLock
}

type strictDescendantFakeRequest struct {
	method string
	path   string
	header http.Header
	body   string
}

type strictDescendantFakeCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	lock      int
	unlock    int
	copy      int
	move      int
	delete    int
}

type strictDescendantFakeSnapshot struct {
	counters strictDescendantFakeCounters
	nodes    int
	locks    int
	baseline bool
}

type strictDescendantFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictDescendantFakeNode
	requests []strictDescendantFakeRequest
	fault    string
	baseline *strictDescendantFakeNode
	seq      int
}

func newStrictDescendantFakeNode() *strictDescendantFakeNode {
	return &strictDescendantFakeNode{locks: map[string]strictDescendantFakeLock{}}
}

func strictDescendantFakeClone(node *strictDescendantFakeNode) *strictDescendantFakeNode {
	clone := *node
	clone.locks = map[string]strictDescendantFakeLock{}
	for token, lock := range node.locks {
		clone.locks[token] = lock
	}
	return &clone
}

func newStrictDescendantFake(fault string) *strictDescendantFake {
	baseline := newStrictDescendantFakeNode()
	baseline.body = "untouched"
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	baseline.revision = 1
	root := newStrictDescendantFakeNode()
	root.collection = true
	return &strictDescendantFake{
		nodes: map[string]*strictDescendantFakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictDescendantFakeClone(baseline),
	}
}

func strictDescendantFakeScenario(path string) string {
	for _, label := range []string{"copy-destination-lock", "move-source-lock", "move-destination-lock"} {
		if strings.Contains(path, label) {
			return label
		}
	}
	return ""
}

func (f *strictDescendantFake) activeXML(lock strictDescendantFakeLock) string {
	return `<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>` + lock.depth + `</D:depth><D:owner>caldavtest</D:owner><D:timeout>Second-300</D:timeout><D:locktoken><D:href>` + xmlEsc(lock.token) + `</D:href></D:locktoken><D:lockroot><D:href>` + xmlEsc(lock.root) + `</D:href></D:lockroot></D:activelock>`
}

func (f *strictDescendantFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	paths := []string{path}
	if r.Header.Get("Depth") == "1" && node.collection {
		var members []string
		for candidate := range f.nodes {
			if candidate == path || !strings.HasPrefix(candidate, path+"/") {
				continue
			}
			if !strings.Contains(strings.TrimPrefix(candidate, path+"/"), "/") {
				members = append(members, candidate)
			}
		}
		sort.Strings(members)
		paths = append(paths, members...)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
	for _, candidate := range paths {
		current := f.nodes[candidate]
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+candidate+`</D:href><D:propstat><D:prop><D:resourcetype>`)
		if current.collection {
			_, _ = fmt.Fprint(w, `<D:collection/>`)
		}
		_, _ = fmt.Fprint(w, `</D:resourcetype>`)
		if current.marker != "" {
			_, _ = fmt.Fprint(w, `<X:marker>`+xmlEsc(current.marker)+`</X:marker>`)
		}
		_, _ = fmt.Fprint(w, `<D:lockdiscovery>`)
		for _, lock := range current.locks {
			_, _ = fmt.Fprint(w, f.activeXML(lock))
		}
		_, _ = fmt.Fprint(w, `</D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictDescendantFake) serveLock(w http.ResponseWriter, r *http.Request, path string) {
	if f.fault == "lock-refused" && strings.Contains(path, "col-19b-22") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if len(node.locks) != 0 {
		w.WriteHeader(http.StatusLocked)
		return
	}
	f.seq++
	token := fmt.Sprintf("urn:uuid:descendant-%04d", f.seq)
	lock := strictDescendantFakeLock{token: token, root: path, depth: "infinity"}
	node.locks[token] = lock
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`+f.activeXML(lock)+`</D:lockdiscovery></D:prop>`)
}

func (f *strictDescendantFake) transfer(source, destination, prefix string, move bool) {
	paths := make([]string, 0)
	for candidate := range f.nodes {
		if candidate == source+prefix || strings.HasPrefix(candidate, source+prefix+"/") {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	for _, candidate := range paths {
		node := f.nodes[candidate]
		suffix := strings.TrimPrefix(candidate, source)
		target := destination + suffix
		clone := strictDescendantFakeClone(node)
		clone.locks = map[string]strictDescendantFakeLock{}
		f.nodes[target] = clone
		if move {
			delete(f.nodes, candidate)
		}
	}
}

func (f *strictDescendantFake) ensureCollection(path string) {
	if f.nodes[path] == nil {
		node := newStrictDescendantFakeNode()
		node.collection = true
		f.nodes[path] = node
	}
}

func (f *strictDescendantFake) failedLock(source, destination string) (string, string) {
	for _, path := range []string{source + "/failed", destination + "/failed"} {
		if node := f.nodes[path]; node != nil {
			for token := range node.locks {
				return path, token
			}
		}
	}
	return "", ""
}

func (f *strictDescendantFake) response(w http.ResponseWriter, source, destination, lockPath string) {
	if f.fault == "malformed-response" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
		return
	}
	href := lockPath
	if f.fault == "response-source-href" {
		href = source + "/failed"
	}
	if f.fault == "wrong-href" {
		href = destination + "/independent"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
	if f.fault != "missing-error" {
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+href+`</D:href><D:status>HTTP/1.1 423 Locked</D:status>`)
		if f.fault != "response-no-precondition" {
			_, _ = fmt.Fprint(w, `<D:error><D:lock-token-submitted><D:href>`+lockPath+`</D:href></D:lock-token-submitted></D:error>`)
		}
		_, _ = fmt.Fprint(w, `</D:response>`)
	}
	if f.fault == "descendant-error" {
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+lockPath+`/nested.txt</D:href><D:status>HTTP/1.1 423 Locked</D:status></D:response>`)
	}
	if f.fault == "response-success-entries" {
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+destination+`/independent/nested.txt</D:href><D:status>HTTP/1.1 201 Created</D:status></D:response><D:response><D:href>`+lockPath+`/nested.txt</D:href><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictDescendantFake) serveCopyMove(w http.ResponseWriter, r *http.Request, source string, move bool) {
	destination := strictHrefPath(r.Header.Get("Destination"))
	if f.nodes[source] == nil || destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	lockPath, token := f.failedLock(source, destination)
	if lockPath == "" {
		w.WriteHeader(http.StatusLocked)
		return
	}
	if f.fault == "status-423" {
		w.WriteHeader(http.StatusLocked)
		return
	}
	label := strictDescendantFakeScenario(source)
	if f.fault == "failed-subtree-copied" && !move && label == "copy-destination-lock" {
		f.transfer(source, destination, "/failed", false)
	}
	if f.fault == "failed-subtree-moved" && move {
		f.transfer(source, destination, "/failed", true)
	}
	if f.fault != "independent-rollback" {
		if f.fault == "independent-partial" {
			f.ensureCollection(destination)
			f.ensureCollection(destination + "/independent")
			f.transfer(source, destination, "/independent/nested.txt", move)
		} else {
			f.ensureCollection(destination)
			duplicate := f.fault == "move-duplicates-independent" && move
			f.transfer(source, destination, "/independent", move && !duplicate)
			f.transfer(source, destination, "/root.txt", move && !duplicate)
		}
	}
	if f.fault == "lock-dropped" {
		delete(f.nodes[lockPath].locks, token)
	}
	f.response(w, source, destination, lockPath)
}

func (f *strictDescendantFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictHrefPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictDescendantFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: string(payload)})
	switch r.Method {
	case "OPTIONS":
		if f.fault == "options-refused" && strings.Contains(path, "col-19b-22") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.fault == "options-no-class2" {
			w.Header().Set("DAV", "1")
		} else {
			w.Header().Set("DAV", "1, 2")
		}
		w.Header().Set("Allow", "OPTIONS, MKCOL, PUT, GET, PROPFIND, PROPPATCH, LOCK, UNLOCK, COPY, MOVE, DELETE")
		w.WriteHeader(http.StatusOK)
	case "MKCOL":
		if f.nodes[path] == nil && strings.Contains(path, "col-19b-22") && f.fault == "root-mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		node := newStrictDescendantFakeNode()
		node.collection = true
		f.nodes[path] = node
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		if strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		node := f.nodes[path]
		created := node == nil
		if created {
			node = newStrictDescendantFakeNode()
			f.nodes[path] = node
		}
		node.body = string(payload)
		node.contentType = r.Header.Get("Content-Type")
		node.revision++
		if created {
			w.WriteHeader(http.StatusCreated)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		w.Header().Set("ETag", fmt.Sprintf("\"descendant-%d\"", node.revision))
		w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, node.body)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "PROPPATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		root, err := strictParseXML(payload)
		marker := strictXMLDescendant(root, testNamespace, "marker")
		if err != nil || marker == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		node.marker = strictXMLText(marker)
		node.revision++
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+path+`</D:href><D:propstat><D:prop><X:marker>`+xmlEsc(node.marker)+`</X:marker></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "LOCK":
		f.serveLock(w, r, path)
	case "UNLOCK":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
		if _, ok := node.locks[token]; !ok {
			w.WriteHeader(http.StatusConflict)
			return
		}
		delete(node.locks, token)
		w.WriteHeader(http.StatusNoContent)
	case "COPY":
		f.serveCopyMove(w, r, path, false)
	case "MOVE":
		f.serveCopyMove(w, r, path, true)
	case "DELETE":
		if strings.Contains(path, "col-19b-22") && f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if strings.Contains(path, "col-19b-22") && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.nodes[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for candidate := range f.nodes {
			if candidate == path || strings.HasPrefix(candidate, path+"/") {
				delete(f.nodes, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictDescendantFake) snapshot() strictDescendantFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictDescendantFakeCounters{total: len(f.requests)}
	for _, request := range f.requests {
		switch request.method {
		case "OPTIONS":
			counters.options++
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
		case "LOCK":
			counters.lock++
		case "UNLOCK":
			counters.unlock++
		case "COPY":
			counters.copy++
		case "MOVE":
			counters.move++
		case "DELETE":
			counters.delete++
		}
	}
	nodes, locks := 0, 0
	for path, node := range f.nodes {
		if path != "/dav" && path != "/dav/unrelated.txt" {
			nodes++
			locks += len(node.locks)
		}
	}
	baseline := false
	if current := f.nodes["/dav/unrelated.txt"]; current != nil {
		baseline = reflect.DeepEqual(current, f.baseline)
	}
	return strictDescendantFakeSnapshot{counters: counters, nodes: nodes, locks: locks, baseline: baseline}
}
