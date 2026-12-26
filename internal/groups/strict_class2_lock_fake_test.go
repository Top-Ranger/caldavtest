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

type strictClass2FakeNode struct {
	body           []byte
	contentType    string
	marker         string
	collection     bool
	locks          map[string]strictClass2LockDetails
	history        []string
	unlockAttempts map[string]int
}

type strictClass2FakeRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

type strictClass2FakeCounters struct {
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

type strictClass2FakeSnapshot struct {
	counters strictClass2FakeCounters
	nodes    int
	baseline bool
}

type strictClass2Fake struct {
	mu       sync.Mutex
	nodes    map[string]*strictClass2FakeNode
	requests []strictClass2FakeRequest
	fault    string
	baseline *strictClass2FakeNode
	seq      int
}

func newStrictClass2FakeNode() *strictClass2FakeNode {
	return &strictClass2FakeNode{locks: map[string]strictClass2LockDetails{}, unlockAttempts: map[string]int{}}
}

func newStrictClass2Fake(fault string) *strictClass2Fake {
	baseline := newStrictClass2FakeNode()
	baseline.body = []byte("untouched")
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	clone := newStrictClass2FakeNode()
	clone.body = append([]byte(nil), baseline.body...)
	clone.contentType = baseline.contentType
	clone.marker = baseline.marker
	root := newStrictClass2FakeNode()
	root.collection = true
	return &strictClass2Fake{
		nodes: map[string]*strictClass2FakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: clone,
	}
}

func strictClass2FakeResource(path, suffix string) bool {
	return strings.Contains(path, "col-19b-17") && strings.HasSuffix(path, suffix)
}

func strictClass2FakeOwner(payload []byte) string {
	text := string(payload)
	start := strings.Index(text, "<D:owner")
	if start < 0 {
		return ""
	}
	end := strings.Index(text[start:], "</D:owner>")
	if end < 0 {
		return ""
	}
	end += start + len("</D:owner>")
	return text[start:end]
}

func strictClass2FakeScope(payload []byte) string {
	root, err := strictParseXML(payload)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "lockinfo" {
		return ""
	}
	lockscope := strictXMLFirst(root, davNamespace, "lockscope")
	if strictXMLFirst(lockscope, davNamespace, "exclusive") != nil {
		return "exclusive"
	}
	if strictXMLFirst(lockscope, davNamespace, "shared") != nil {
		return "shared"
	}
	return ""
}

func (f *strictClass2Fake) nextToken(path string, node *strictClass2FakeNode) string {
	f.seq++
	if f.fault == "creation-relative-token" {
		return "/relative-lock-token"
	}
	if f.fault == "duplicate-token" && len(node.history) == 0 && (strictClass2FakeResource(path, "/exclusive.txt") || strictClass2FakeResource(path, "/collection")) {
		return "urn:uuid:duplicate"
	}
	if f.fault == "relock-token-reused" && len(node.history) > 0 {
		return node.history[0]
	}
	return fmt.Sprintf("urn:uuid:class2-%04d", f.seq)
}

func (f *strictClass2Fake) timeout(path, requested string, refresh bool) string {
	if f.fault == "infinite-choice" {
		return "Infinite"
	}
	if !refresh && strictClass2FakeResource(path, "/collection") && requested == "Second-120" {
		return "Second-90"
	}
	if requested != "" {
		return requested
	}
	return "Second-120"
}

func (f *strictClass2Fake) activeXML(path string, lock strictClass2LockDetails, selected, tokenOverride, scopeOverride, ownerOverride string) string {
	token := lock.token
	scope := lock.scope
	owner := lock.ownerXML
	if selected != "" && lock.token == selected {
		if tokenOverride != "" {
			token = tokenOverride
		}
		if scopeOverride != "" {
			scope = scopeOverride
		}
		if ownerOverride != "" {
			owner = ownerOverride
		}
	}
	out := `<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:` + scope + `/></D:lockscope><D:depth>0</D:depth>`
	if f.fault != "owner-omitted" && owner != "" {
		out += owner
	}
	out += `<D:timeout>` + xmlEsc(lock.timeout) + `</D:timeout><D:locktoken><D:href>` + xmlEsc(token) + `</D:href></D:locktoken>`
	if f.fault != "lockroot-omitted" {
		out += `<D:lockroot><D:href>` + xmlEsc(path) + `</D:href></D:lockroot>`
	}
	return out + `</D:activelock>`
}

func (f *strictClass2Fake) sortedLocks(node *strictClass2FakeNode) []strictClass2LockDetails {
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

func (f *strictClass2Fake) writeLockResponse(w http.ResponseWriter, path string, node *strictClass2FakeNode, selected, tokenOverride, scopeOverride, ownerOverride string, creation bool) {
	lock := node.locks[selected]
	if f.fault != "creation-missing-token-header" && creation || f.fault == "refresh-token-header" && !creation {
		w.Header().Set("Lock-Token", "<"+selected+">")
	}
	if f.fault != "timeout-header-missing" {
		header := "Time-Out"
		if f.fault == "alternate-timeout-header" {
			header = "Timeout"
		}
		value := lock.timeout
		if f.fault == "timeout-mismatch" {
			value = "Second-999"
		}
		w.Header().Set(header, value)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(200)
	_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`)
	for _, current := range f.sortedLocks(node) {
		_, _ = fmt.Fprint(w, f.activeXML(path, current, selected, tokenOverride, scopeOverride, ownerOverride))
	}
	_, _ = fmt.Fprint(w, `</D:lockdiscovery></D:prop>`)
}

func (f *strictClass2Fake) serveLock(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(409)
		return
	}
	if len(payload) == 0 {
		if f.fault == "refresh-refused" {
			w.WriteHeader(403)
			return
		}
		token := strings.TrimSpace(r.Header.Get("If"))
		token = strings.TrimPrefix(token, "(<")
		token = strings.TrimSuffix(token, ">)")
		lock, ok := node.locks[token]
		if !ok {
			w.WriteHeader(412)
			return
		}
		lock.timeout = f.timeout(path, r.Header.Get("Timeout"), true)
		node.locks[token] = lock
		if f.fault == "refresh-other-shared-changed" && strictClass2FakeResource(path, "/shared.txt") {
			for otherToken, other := range node.locks {
				if otherToken != token {
					other.timeout = "Second-300"
					node.locks[otherToken] = other
				}
			}
		}
		f.writeLockResponse(w, path, node, token, "", "", "", false)
		return
	}
	scope := strictClass2FakeScope(payload)
	if scope == "" {
		w.WriteHeader(400)
		return
	}
	if f.fault == "lock-refused" || f.fault == "shared-refused" && scope == "shared" && len(node.locks) == 0 {
		w.WriteHeader(403)
		return
	}
	conflict := false
	for _, current := range node.locks {
		if scope == "exclusive" || current.scope == "exclusive" {
			conflict = true
		}
	}
	acceptConflict := f.fault == "conflict-accepted" && strictClass2FakeResource(path, "/exclusive.txt") && scope == "shared"
	if conflict && !acceptConflict {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(423)
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:no-conflicting-lock/></D:error>`)
		return
	}
	token := f.nextToken(path, node)
	lock := strictClass2LockDetails{token: token, path: path, scope: scope, ownerXML: strictClass2FakeOwner(payload), timeout: f.timeout(path, r.Header.Get("Timeout"), false)}
	node.locks[token] = lock
	node.history = append(node.history, token)
	tokenOverride, scopeOverride, ownerOverride := "", "", ""
	if f.fault == "creation-token-mismatch" {
		tokenOverride = "urn:uuid:body-mismatch"
	}
	if f.fault == "wrong-scope" {
		if scope == "exclusive" {
			scopeOverride = "shared"
		} else {
			scopeOverride = "exclusive"
		}
	}
	if f.fault == "owner-altered" {
		ownerOverride = `<D:owner><D:href>urn:example:altered</D:href></D:owner>`
	}
	f.writeLockResponse(w, path, node, token, tokenOverride, scopeOverride, ownerOverride, true)
}

func (f *strictClass2Fake) supportedLockXML() string {
	return `<D:supportedlock><D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry><D:lockentry><D:lockscope><D:shared/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock>`
}

func (f *strictClass2Fake) lockDiscoveryXML(path string, node *strictClass2FakeNode) string {
	out := `<D:lockdiscovery>`
	if f.fault == "baseline-lock-present" && strictClass2FakeResource(path, "/exclusive.txt") && len(node.history) == 0 && len(node.locks) == 0 {
		lock := strictClass2LockDetails{token: "urn:uuid:baseline", path: path, scope: "exclusive", timeout: "Second-120"}
		out += f.activeXML(path, lock, "", "", "", "")
	}
	for _, lock := range f.sortedLocks(node) {
		out += f.activeXML(path, lock, "", "", "", "")
	}
	return out + `</D:lockdiscovery>`
}

func (f *strictClass2Fake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
	if f.fault == "properties-refused" && (strictClass2FakeResource(path, "/exclusive.txt") || strictClass2FakeResource(path, "/collection") || strictClass2FakeResource(path, "/shared.txt")) {
		w.WriteHeader(403)
		return
	}
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(404)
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
				members = append(members, candidate)
			}
		}
		sort.Strings(members)
		paths = append(paths, members...)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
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
		if f.fault != "supportedlock-missing" {
			_, _ = fmt.Fprint(w, f.supportedLockXML())
		}
		if f.fault != "lockdiscovery-missing" {
			_, _ = fmt.Fprint(w, f.lockDiscoveryXML(candidate, current))
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictClass2Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLInvalidPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictClass2FakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if strings.Contains(path, "col-19b-17") && f.fault == "options-refused" {
			w.WriteHeader(405)
			return
		}
		w.Header().Set("DAV", "1, 2")
		if f.fault == "options-no-class2" {
			w.Header().Set("DAV", "1")
		}
		w.Header().Set("Allow", "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH, LOCK, UNLOCK")
		w.WriteHeader(200)
	case "MKCOL":
		if f.fault == "root-mkcol-refused" && strings.Contains(path, "col-19b-17") && !strictClass2FakeResource(path, "/collection") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		node := newStrictClass2FakeNode()
		node.collection = true
		f.nodes[path] = node
		w.WriteHeader(201)
	case "PUT":
		if strictClass2FakeResource(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" || strictClass2FakeResource(path, "/exclusive.txt") && f.fault == "resource-put-refused" {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = newStrictClass2FakeNode()
			f.nodes[path] = node
			status = 201
		}
		node.body = append([]byte(nil), payload...)
		node.contentType = r.Header.Get("Content-Type")
		w.WriteHeader(status)
	case "PROPPATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		node.marker = "unrelated-sentinel"
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+path+`</D:href><D:propstat><D:prop><X:marker>unrelated-sentinel</X:marker></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		w.WriteHeader(200)
		_, _ = w.Write(node.body)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "LOCK":
		f.serveLock(w, r, path, payload)
	case "UNLOCK":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(409)
			return
		}
		token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
		if _, ok := node.locks[token]; !ok {
			w.WriteHeader(409)
			return
		}
		node.unlockAttempts[token]++
		if f.fault == "unlock-leaves-lock" && node.unlockAttempts[token] == 1 {
			w.WriteHeader(204)
			return
		}
		delete(node.locks, token)
		w.WriteHeader(204)
	case "DELETE":
		if strings.Contains(path, "col-19b-17") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-17") && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(204)
			return
		}
		if f.nodes[path] == nil {
			w.WriteHeader(404)
			return
		}
		for candidate := range f.nodes {
			if candidate == path || strings.HasPrefix(candidate, path+"/") {
				delete(f.nodes, candidate)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictClass2Fake) snapshot() strictClass2FakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictClass2FakeCounters{total: len(f.requests)}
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
	return strictClass2FakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
