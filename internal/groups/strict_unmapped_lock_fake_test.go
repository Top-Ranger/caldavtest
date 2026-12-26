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

type strictUnmappedFakeNode struct {
	body           []byte
	contentType    string
	marker         string
	collection     bool
	null           bool
	locks          map[string]strictClass2LockDetails
	unlockAttempts map[string]int
	getAttempts    int
}

type strictUnmappedFakeRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

type strictUnmappedFakeCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	lock      int
	unlock    int
	delete    int
}

type strictUnmappedFakeSnapshot struct {
	counters strictUnmappedFakeCounters
	nodes    int
	baseline bool
}

type strictUnmappedFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictUnmappedFakeNode
	requests []strictUnmappedFakeRequest
	fault    string
	baseline *strictUnmappedFakeNode
	seq      int
}

func newStrictUnmappedFakeNode() *strictUnmappedFakeNode {
	return &strictUnmappedFakeNode{locks: map[string]strictClass2LockDetails{}, unlockAttempts: map[string]int{}}
}

func newStrictUnmappedFake(fault string) *strictUnmappedFake {
	baseline := newStrictUnmappedFakeNode()
	baseline.body = []byte("untouched")
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	clone := newStrictUnmappedFakeNode()
	clone.body = append([]byte(nil), baseline.body...)
	clone.contentType = baseline.contentType
	clone.marker = baseline.marker
	root := newStrictUnmappedFakeNode()
	root.collection = true
	return &strictUnmappedFake{
		nodes: map[string]*strictUnmappedFakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: clone,
	}
}

func strictUnmappedFakeResource(path, suffix string) bool {
	return strings.Contains(path, "col-19b-18") && strings.HasSuffix(path, suffix)
}

func (f *strictUnmappedFake) nullProfile(path string) bool {
	switch f.fault {
	case "lock-null", "null-405", "null-persists":
		return true
	case "mixed-profile":
		return strictUnmappedFakeResource(path, "/put.txt")
	default:
		return false
	}
}

func (f *strictUnmappedFake) nextToken() string {
	f.seq++
	if f.fault == "relative-token" {
		return "/relative-unmapped-token"
	}
	return fmt.Sprintf("urn:uuid:unmapped-%04d", f.seq)
}

func strictUnmappedFakeToken(header string) string {
	value := strings.TrimSpace(header)
	value = strings.TrimPrefix(value, "(<")
	value = strings.TrimSuffix(value, ">)")
	return strictClass2HeaderToken(value)
}

func (f *strictUnmappedFake) activeXML(path string, lock strictClass2LockDetails, scopeOverride string) string {
	scope := lock.scope
	if scopeOverride != "" {
		scope = scopeOverride
	}
	out := `<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:` + scope + `/></D:lockscope><D:depth>0</D:depth>`
	if lock.ownerXML != "" {
		out += lock.ownerXML
	}
	out += `<D:timeout>` + xmlEsc(lock.timeout) + `</D:timeout><D:locktoken><D:href>` + xmlEsc(lock.token) + `</D:href></D:locktoken><D:lockroot><D:href>` + xmlEsc(path) + `</D:href></D:lockroot></D:activelock>`
	return out
}

func (f *strictUnmappedFake) sortedLocks(node *strictUnmappedFakeNode) []strictClass2LockDetails {
	tokens := make([]string, 0, len(node.locks))
	for token := range node.locks {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	locks := make([]strictClass2LockDetails, 0, len(tokens))
	for _, token := range tokens {
		locks = append(locks, node.locks[token])
	}
	return locks
}

func (f *strictUnmappedFake) lockDiscoveryXML(path string, node *strictUnmappedFakeNode) string {
	out := `<D:lockdiscovery>`
	for _, lock := range f.sortedLocks(node) {
		out += f.activeXML(path, lock, "")
	}
	return out + `</D:lockdiscovery>`
}

func (f *strictUnmappedFake) writeLockResponse(w http.ResponseWriter, path string, node *strictUnmappedFakeNode, token string) {
	headerToken := token
	if f.fault == "lock-token-mismatch" {
		headerToken = "urn:uuid:header-mismatch"
	}
	if f.fault != "lock-token-missing" {
		w.Header().Set("Lock-Token", "<"+headerToken+">")
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	status := http.StatusCreated
	if f.fault == "lock-status-200" {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if f.fault == "lock-discovery-missing" {
		_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"></D:prop>`)
		return
	}
	scopeOverride := ""
	if f.fault == "wrong-scope" {
		scopeOverride = "shared"
	}
	_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`)
	for _, lock := range f.sortedLocks(node) {
		_, _ = fmt.Fprint(w, f.activeXML(path, lock, scopeOverride))
	}
	_, _ = fmt.Fprint(w, `</D:lockdiscovery></D:prop>`)
}

func (f *strictUnmappedFake) serveLock(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if r.Header.Get("If-Match") == "*" && f.fault != "if-match-ignored" {
		if f.fault == "prevent-status-403" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if f.fault == "lock-refused" && strictUnmappedFakeResource(path, "/empty.txt") || f.fault == "put-lock-refused" && strictUnmappedFakeResource(path, "/put.txt") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	if node != nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	node = newStrictUnmappedFakeNode()
	node.null = f.nullProfile(path)
	if f.fault == "get-nonempty" && strictUnmappedFakeResource(path, "/empty.txt") {
		node.body = []byte("nonempty")
		node.contentType = "text/plain"
	}
	token := f.nextToken()
	lock := strictClass2LockDetails{token: token, path: path, scope: "exclusive", ownerXML: strictClass2FakeOwner(payload), timeout: "Second-120"}
	node.locks[token] = lock
	f.nodes[path] = node
	f.writeLockResponse(w, path, node, token)
}

func (f *strictUnmappedFake) supportedLockXML() string {
	return `<D:supportedlock><D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock>`
}

func (f *strictUnmappedFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
	if f.fault == "properties-refused" && strictUnmappedFakeResource(path, "/empty.txt") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	paths := []string{path}
	if r.Header.Get("Depth") == "1" && node.collection {
		members := []string{}
		for candidate := range f.nodes {
			if candidate == path || !strings.HasPrefix(candidate, path+"/") {
				continue
			}
			if !strings.Contains(strings.TrimPrefix(candidate, path+"/"), "/") {
				if f.fault == "parent-member-missing" && strictUnmappedFakeResource(candidate, "/empty.txt") {
					continue
				}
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
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+candidate+`</D:href><D:propstat><D:prop>`)
		if !current.null {
			_, _ = fmt.Fprint(w, `<D:resourcetype>`)
			if current.collection || f.fault == "resourcetype-collection" && strictUnmappedFakeResource(candidate, "/empty.txt") {
				_, _ = fmt.Fprint(w, `<D:collection/>`)
			}
			_, _ = fmt.Fprint(w, `</D:resourcetype>`)
		}
		if current.marker != "" {
			_, _ = fmt.Fprint(w, `<X:marker>`+xmlEsc(current.marker)+`</X:marker>`)
		}
		if f.fault != "supportedlock-missing" || !strictUnmappedFakeResource(candidate, "/empty.txt") {
			_, _ = fmt.Fprint(w, f.supportedLockXML())
		}
		if f.fault != "lockdiscovery-property-missing" || !strictUnmappedFakeResource(candidate, "/empty.txt") {
			_, _ = fmt.Fprint(w, f.lockDiscoveryXML(candidate, current))
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictUnmappedFake) serveGet(w http.ResponseWriter, path string) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if node.null {
		if f.fault == "null-405" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	node.getAttempts++
	if f.fault == "get-status-500" && strictUnmappedFakeResource(path, "/empty.txt") && node.getAttempts == 1 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.fault == "get-length-missing" && strictUnmappedFakeResource(path, "/empty.txt") && node.getAttempts == 1 {
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(http.StatusOK)
		return
	}
	if len(node.body) == 0 && !node.collection {
		if f.fault == "empty-200" {
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if node.contentType != "" {
		w.Header().Set("Content-Type", node.contentType)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(node.body)
}

func (f *strictUnmappedFake) servePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if strictUnmappedFakeResource(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	status := http.StatusNoContent
	if node == nil {
		node = newStrictUnmappedFakeNode()
		f.nodes[path] = node
		status = http.StatusCreated
	}
	token := strictUnmappedFakeToken(r.Header.Get("If"))
	if len(node.locks) != 0 {
		lock, ok := node.locks[token]
		if token == "" || !ok {
			if f.fault != "put-without-token-accepted" || token != "" || !strictUnmappedFakeResource(path, "/put.txt") {
				w.WriteHeader(http.StatusLocked)
				return
			}
		} else if f.fault == "put-token-refused" && strictUnmappedFakeResource(path, "/put.txt") {
			w.WriteHeader(http.StatusForbidden)
			return
		} else {
			_ = lock
		}
	}
	node.body = append([]byte(nil), payload...)
	if f.fault == "put-body-wrong" && strictUnmappedFakeResource(path, "/put.txt") && token != "" {
		node.body = []byte("wrong-body")
	}
	node.contentType = r.Header.Get("Content-Type")
	if f.fault == "put-content-type-wrong" && strictUnmappedFakeResource(path, "/put.txt") && token != "" {
		node.contentType = "application/json"
	}
	if f.fault == "put-converts-collection" && strictUnmappedFakeResource(path, "/put.txt") && token != "" {
		node.collection = true
	}
	node.null = false
	if f.fault == "put-status-201" && strictUnmappedFakeResource(path, "/put.txt") && token != "" {
		status = http.StatusCreated
	}
	w.WriteHeader(status)
}

func (f *strictUnmappedFake) serveMKCOL(w http.ResponseWriter, r *http.Request, path string) {
	node := f.nodes[path]
	if node == nil {
		if f.fault == "root-mkcol-refused" && strings.Contains(path, "col-19b-18") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		node = newStrictUnmappedFakeNode()
		node.collection = true
		f.nodes[path] = node
		w.WriteHeader(http.StatusCreated)
		return
	}
	token := strictUnmappedFakeToken(r.Header.Get("If"))
	if len(node.locks) != 0 {
		if _, ok := node.locks[token]; !ok {
			w.WriteHeader(http.StatusLocked)
			return
		}
	}
	if strictUnmappedFakeResource(path, "/empty.txt") {
		switch f.fault {
		case "mkcol-converted":
			node.collection = true
			w.WriteHeader(http.StatusCreated)
			return
		case "mkcol-mutates":
			node.collection = true
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		case "mkcol-status-403":
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (f *strictUnmappedFake) serveUnlock(w http.ResponseWriter, path string, token string) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if _, ok := node.locks[token]; !ok {
		w.WriteHeader(http.StatusConflict)
		return
	}
	node.unlockAttempts[token]++
	if f.fault == "unlock-status-200" && strictUnmappedFakeResource(path, "/empty.txt") && node.unlockAttempts[token] == 1 {
		delete(node.locks, token)
		w.WriteHeader(http.StatusOK)
		return
	}
	if f.fault != "unlock-leaves-lock" || !strictUnmappedFakeResource(path, "/empty.txt") || node.unlockAttempts[token] != 1 {
		delete(node.locks, token)
	}
	if node.null {
		if f.fault == "null-persists" {
			node.null = false
		} else {
			delete(f.nodes, path)
		}
	} else if f.fault == "empty-disappears" && strictUnmappedFakeResource(path, "/empty.txt") {
		delete(f.nodes, path)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictUnmappedFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLInvalidPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictUnmappedFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if f.fault == "options-refused" && strings.Contains(path, "col-19b-18") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.fault == "options-no-class2" {
			w.Header().Set("DAV", "1")
		} else {
			w.Header().Set("DAV", "1, 2")
		}
		allow := "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH, LOCK, UNLOCK"
		if f.fault == "allow-missing" {
			allow = "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH, UNLOCK"
		}
		w.Header().Set("Allow", allow)
		w.WriteHeader(http.StatusOK)
	case "MKCOL":
		f.serveMKCOL(w, r, path)
	case "PUT":
		f.servePut(w, r, path, payload)
	case "PROPPATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		node.marker = "unrelated-sentinel"
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+path+`</D:href><D:propstat><D:prop><X:marker>unrelated-sentinel</X:marker></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "GET":
		f.serveGet(w, path)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "LOCK":
		f.serveLock(w, r, path, payload)
	case "UNLOCK":
		f.serveUnlock(w, path, strictClass2HeaderToken(r.Header.Get("Lock-Token")))
	case "DELETE":
		if strings.Contains(path, "col-19b-18") && f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if strings.Contains(path, "col-19b-18") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictUnmappedFake) snapshot() strictUnmappedFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictUnmappedFakeCounters{total: len(f.requests)}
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
	baseline := false
	if current := f.nodes["/dav/unrelated.txt"]; current != nil {
		baseline = reflect.DeepEqual(current, f.baseline)
	}
	return strictUnmappedFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
