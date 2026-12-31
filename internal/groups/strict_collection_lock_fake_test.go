package groups

import (
	"fmt"
	"io"
	"net/http"
	pathpkg "path"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type strictCollectionFakeLock struct {
	token   string
	root    string
	depth   string
	scope   string
	owner   string
	timeout string
}

type strictCollectionFakeNode struct {
	body        []byte
	contentType string
	marker      string
	collection  bool
	noIndirect  bool
	locks       map[string]strictCollectionFakeLock
}

type strictCollectionFakeRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

type strictCollectionFakeCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	lock      int
	unlock    int
	move      int
	delete    int
}

type strictCollectionFakeSnapshot struct {
	counters strictCollectionFakeCounters
	nodes    int
	baseline bool
}

type strictCollectionFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictCollectionFakeNode
	requests []strictCollectionFakeRequest
	fault    string
	baseline *strictCollectionFakeNode
	seq      int
}

var strictCollectionFakeIfPattern = regexp.MustCompile(`<([^>]+)>\s*\(<([^>]+)>\)`)

func newStrictCollectionFakeNode() *strictCollectionFakeNode {
	return &strictCollectionFakeNode{locks: map[string]strictCollectionFakeLock{}}
}

func newStrictCollectionFake(fault string) *strictCollectionFake {
	baseline := newStrictCollectionFakeNode()
	baseline.body = []byte("untouched")
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	clone := newStrictCollectionFakeNode()
	clone.body = append([]byte(nil), baseline.body...)
	clone.contentType = baseline.contentType
	clone.marker = baseline.marker
	root := newStrictCollectionFakeNode()
	root.collection = true
	return &strictCollectionFake{
		nodes: map[string]*strictCollectionFakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: clone,
	}
}

func strictCollectionFakeScenario(path, label string) bool {
	return strings.Contains(path, "col-19b-19") && strings.Contains(path, "/"+label+"/")
}

func strictCollectionFakeParents(path string) []string {
	var parents []string
	for parent := pathpkg.Dir(path); ; parent = pathpkg.Dir(parent) {
		parents = append(parents, parent)
		if parent == "/" || parent == "." {
			break
		}
	}
	return parents
}

func strictCollectionFakeDedup(locks []strictCollectionFakeLock) []strictCollectionFakeLock {
	seen := map[string]bool{}
	var result []strictCollectionFakeLock
	for _, lock := range locks {
		if seen[lock.token] {
			continue
		}
		seen[lock.token] = true
		result = append(result, lock)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].token < result[j].token })
	return result
}

func (f *strictCollectionFake) directLocks(path string) []strictCollectionFakeLock {
	node := f.nodes[path]
	if node == nil {
		return nil
	}
	var locks []strictCollectionFakeLock
	for _, lock := range node.locks {
		locks = append(locks, lock)
	}
	return locks
}

func (f *strictCollectionFake) locksOnNode(path string) []strictCollectionFakeLock {
	node := f.nodes[path]
	if node == nil {
		return nil
	}
	locks := f.directLocks(path)
	if !node.noIndirect {
		for _, parent := range strictCollectionFakeParents(path) {
			parentNode := f.nodes[parent]
			if parentNode == nil || !parentNode.collection {
				continue
			}
			for _, lock := range parentNode.locks {
				if lock.depth == "infinity" {
					locks = append(locks, lock)
				}
			}
		}
	}
	return strictCollectionFakeDedup(locks)
}

func (f *strictCollectionFake) membershipLocks(parent string) []strictCollectionFakeLock {
	node := f.nodes[parent]
	if node == nil {
		return nil
	}
	locks := f.directLocks(parent)
	if !node.noIndirect {
		for _, ancestor := range strictCollectionFakeParents(parent) {
			ancestorNode := f.nodes[ancestor]
			if ancestorNode == nil || !ancestorNode.collection {
				continue
			}
			for _, lock := range ancestorNode.locks {
				if lock.depth == "infinity" {
					locks = append(locks, lock)
				}
			}
		}
	}
	return strictCollectionFakeDedup(locks)
}

func (f *strictCollectionFake) requiredForPut(path string) []strictCollectionFakeLock {
	if f.nodes[path] != nil {
		locks := f.locksOnNode(path)
		if f.fault == "put-depth0-member-requires-parent" && strictCollectionFakeScenario(path, "member0") {
			locks = append(locks, f.membershipLocks(pathpkg.Dir(path))...)
		}
		if f.fault == "put-depthI-member-needs-both" && strictCollectionFakeScenario(path, "three") {
			var direct []strictCollectionFakeLock
			for _, lock := range locks {
				if lock.root == path {
					direct = append(direct, lock)
				}
			}
			locks = direct
		}
		return strictCollectionFakeDedup(locks)
	}
	return f.membershipLocks(pathpkg.Dir(path))
}

func (f *strictCollectionFake) requiredForMove(source, destination string) []strictCollectionFakeLock {
	locks := f.directLocks(source)
	locks = append(locks, f.membershipLocks(pathpkg.Dir(source))...)
	locks = append(locks, f.membershipLocks(pathpkg.Dir(destination))...)
	return strictCollectionFakeDedup(locks)
}

func (f *strictCollectionFake) parseIf(header string) ([]strictCollectionToken, bool) {
	matches := strictCollectionFakeIfPattern.FindAllStringSubmatch(header, -1)
	if len(matches) == 0 {
		return nil, false
	}
	tokens := make([]strictCollectionToken, 0, len(matches))
	trueEvaluation := false
	for _, match := range matches {
		token := strictCollectionToken{root: strictCollectionHeaderPath(match[1]), value: match[2]}
		tokens = append(tokens, token)
		for _, lock := range f.locksOnNode(token.root) {
			if lock.token == token.value {
				trueEvaluation = true
			}
		}
	}
	return tokens, trueEvaluation
}

func (f *strictCollectionFake) authorize(required []strictCollectionFakeLock, header string) (int, string) {
	submitted := map[string]bool{}
	if header != "" {
		tokens, trueEvaluation := f.parseIf(header)
		if !trueEvaluation {
			return http.StatusPreconditionFailed, ""
		}
		for _, token := range tokens {
			submitted[token.value] = true
		}
	}
	for _, lock := range required {
		if !submitted[lock.token] {
			return http.StatusLocked, lock.root
		}
	}
	return 0, ""
}

func (f *strictCollectionFake) writeError(w http.ResponseWriter, status int, href string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.fault == "precondition-omitted" {
		return
	}
	if status == http.StatusLocked {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:lock-token-submitted><D:href>`+href+`</D:href></D:lock-token-submitted></D:error>`)
		return
	}
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"></D:error>`)
}

func (f *strictCollectionFake) activeXML(lock strictCollectionFakeLock, depthOverride string) string {
	depth := lock.depth
	if depthOverride != "" {
		depth = depthOverride
	}
	out := `<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:` + lock.scope + `/></D:lockscope><D:depth>` + depth + `</D:depth>`
	if lock.owner != "" {
		out += lock.owner
	}
	out += `<D:timeout>` + lock.timeout + `</D:timeout><D:locktoken><D:href>` + xmlEsc(lock.token) + `</D:href></D:locktoken><D:lockroot><D:href>` + xmlEsc(lock.root) + `</D:href></D:lockroot></D:activelock>`
	return out
}

func (f *strictCollectionFake) serveLock(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if f.fault == "first-lock-refused" && strictCollectionFakeScenario(path, "IU") || f.fault == "reduced-lock-refused" && strictCollectionFakeScenario(path, "UZ") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	scope := strictClass2FakeScope(payload)
	if scope == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	depth := r.Header.Get("Depth")
	if depth == "" {
		depth = "infinity"
	}
	affecting := f.locksOnNode(path)
	conflict := len(affecting) != 0 && scope == "exclusive"
	for _, lock := range affecting {
		if lock.scope == "exclusive" {
			conflict = true
		}
	}
	if depth == "infinity" {
		for candidate, candidateNode := range f.nodes {
			if candidate == path || !strings.HasPrefix(candidate, path+"/") {
				continue
			}
			for _, lock := range candidateNode.locks {
				if scope == "exclusive" || lock.scope == "exclusive" {
					conflict = true
				}
			}
		}
	}
	if conflict {
		f.writeError(w, http.StatusLocked, path)
		return
	}
	f.seq++
	token := fmt.Sprintf("urn:uuid:collection-%04d", f.seq)
	lock := strictCollectionFakeLock{token: token, root: path, depth: depth, scope: scope, owner: strictClass2FakeOwner(payload), timeout: "Second-300"}
	node.locks[token] = lock
	headerToken := token
	if f.fault == "lock-token-mismatch" && strictCollectionFakeScenario(path, "IU") {
		headerToken = "urn:uuid:collection-header-mismatch"
	}
	w.Header().Set("Lock-Token", "<"+headerToken+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	depthOverride := ""
	if f.fault == "lock-wrong-depth" && strictCollectionFakeScenario(path, "IU") {
		depthOverride = "0"
	}
	_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`+f.activeXML(lock, depthOverride)+`</D:lockdiscovery></D:prop>`)
}

func (f *strictCollectionFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
		for _, lock := range f.locksOnNode(candidate) {
			_, _ = fmt.Fprint(w, f.activeXML(lock, ""))
		}
		_, _ = fmt.Fprint(w, `</D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictCollectionFake) servePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if strictCollectionFakeScenario(path, "sentinel") && f.fault == "sentinel-put-refused" || strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	required := f.requiredForPut(path)
	status, href := f.authorize(required, r.Header.Get("If"))
	if f.fault == "put-depth0-member-without-direct-token-accepted" && strictCollectionFakeScenario(path, "member0") && r.Header.Get("If") == "" {
		status = 0
	}
	if f.fault == "old-source-token-accepted" && strictCollectionFakeScenario(path, "II") && strings.Contains(r.Header.Get("If"), "/II/src>") {
		status = 0
	}
	if status != 0 {
		f.writeError(w, status, href)
		return
	}
	node := f.nodes[path]
	created := node == nil
	if created {
		node = newStrictCollectionFakeNode()
		f.nodes[path] = node
	}
	node.body = append([]byte(nil), payload...)
	node.contentType = r.Header.Get("Content-Type")
	if f.fault == "put-new-descendant-not-locked" && strings.HasSuffix(path, "/new.txt") {
		node.noIndirect = true
	}
	if created {
		w.WriteHeader(http.StatusCreated)
		return
	}
	if f.fault == "put-200" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictCollectionFake) serveMKCOL(w http.ResponseWriter, r *http.Request, path string) {
	if f.nodes[path] == nil && strings.Contains(path, "col-19b-19") && f.fault == "root-mkcol-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.nodes[path] != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	status, href := f.authorize(f.membershipLocks(pathpkg.Dir(path)), r.Header.Get("If"))
	if status != 0 {
		f.writeError(w, status, href)
		return
	}
	node := newStrictCollectionFakeNode()
	node.collection = true
	f.nodes[path] = node
	w.WriteHeader(http.StatusCreated)
}

func (f *strictCollectionFake) moveSubtree(source, destination string, keepSource bool, omitDestination bool) {
	paths := make([]string, 0)
	for candidate := range f.nodes {
		if candidate == source || strings.HasPrefix(candidate, source+"/") {
			paths = append(paths, candidate)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, candidate := range paths {
		node := f.nodes[candidate]
		suffix := strings.TrimPrefix(candidate, source)
		target := destination + suffix
		if !keepSource {
			delete(f.nodes, candidate)
		}
		if omitDestination {
			continue
		}
		clone := *node
		clone.body = append([]byte(nil), node.body...)
		clone.locks = map[string]strictCollectionFakeLock{}
		f.nodes[target] = &clone
	}
}

func (f *strictCollectionFake) serveMove(w http.ResponseWriter, r *http.Request, source string) {
	destination := strictCollectionHeaderPath(strictExtendedMKCOLInvalidPath(r.Header.Get("Destination")))
	if f.nodes[source] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.nodes[destination] != nil && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	required := f.requiredForMove(source, destination)
	status, href := f.authorize(required, r.Header.Get("If"))
	if f.fault == "move-without-token-accepted" && strictCollectionFakeScenario(source, "IU") && r.Header.Get("If") == "" || f.fault == "insufficient-token-accepted" && strictCollectionFakeScenario(source, "ZZ") {
		status = 0
	}
	if f.fault == "three-token-missing-accepted" && strictCollectionFakeScenario(source, "three") {
		tokens, _ := f.parseIf(r.Header.Get("If"))
		if len(tokens) == 2 {
			status = 0
		}
	}
	if f.fault == "rename-requires-two-tokens" && strictCollectionFakeScenario(source, "renameI") && r.Header.Get("If") != "" {
		status = http.StatusLocked
		href = source
	}
	if status != 0 {
		if f.fault == "failed-move-mutates-source" && strictCollectionFakeScenario(source, "IU") {
			f.nodes[source].body = []byte("mutated")
		}
		if f.fault == "failed-move-creates-destination" && strictCollectionFakeScenario(source, "IU") {
			f.moveSubtree(source, destination, true, false)
		}
		if f.fault == "failed-move-drops-lock" && strictCollectionFakeScenario(source, "IU") {
			parent := f.nodes[pathpkg.Dir(source)]
			parent.locks = map[string]strictCollectionFakeLock{}
		}
		f.writeError(w, status, href)
		return
	}
	keepSource := f.fault == "move-source-remains" && strictCollectionFakeScenario(source, "IU")
	omitDestination := f.fault == "move-dest-missing" && strictCollectionFakeScenario(source, "IU")
	f.moveSubtree(source, destination, keepSource, omitDestination)
	if f.fault == "tree-wrong-type" && strictCollectionFakeScenario(source, "dest-subtree") && f.nodes[destination] != nil {
		f.nodes[destination].collection = false
	}
	if f.fault == "move-dest-body-wrong" && strictCollectionFakeScenario(source, "IU") && f.nodes[destination] != nil {
		f.nodes[destination].body = []byte("wrong-body")
	}
	if f.fault == "move-source-lock-dropped" && strictCollectionFakeScenario(source, "IU") {
		f.nodes[pathpkg.Dir(source)].locks = map[string]strictCollectionFakeLock{}
	}
	if f.fault == "move-dest-lock-dropped" && strictCollectionFakeScenario(source, "UI") {
		f.nodes[pathpkg.Dir(destination)].locks = map[string]strictCollectionFakeLock{}
	}
	if f.fault == "move-member-lock-transferred" && strictCollectionFakeScenario(source, "IU") && f.nodes[destination] != nil {
		for _, lock := range required {
			lock.root = destination
			lock.depth = "0"
			f.nodes[destination].locks[lock.token] = lock
			break
		}
	}
	if f.fault == "move-member-unlocked-from-destI" && strictCollectionFakeScenario(source, "II") && f.nodes[destination] != nil {
		f.nodes[destination].noIndirect = true
	}
	if f.fault == "rename-lock-not-continued" && strictCollectionFakeScenario(source, "renameI") && f.nodes[destination] != nil {
		f.nodes[destination].noIndirect = true
	}
	if f.fault == "move-nested-source-lock-not-removed" && strictCollectionFakeScenario(source, "hierarchyI") && f.nodes[destination+"/nested.txt"] != nil {
		for _, lock := range required {
			lock.root = destination + "/nested.txt"
			lock.depth = "0"
			f.nodes[destination+"/nested.txt"].locks[lock.token] = lock
			break
		}
	}
	if f.fault == "move-wrong-success-status" && strictCollectionFakeScenario(source, "IU") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictCollectionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLInvalidPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictCollectionFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if f.fault == "options-refused" && strings.Contains(path, "col-19b-19") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.fault == "options-no-class2" {
			w.Header().Set("DAV", "1")
		} else {
			w.Header().Set("DAV", "1, 2")
		}
		w.Header().Set("Allow", "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH, LOCK, UNLOCK, MOVE")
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
		required := f.requiredForPut(path)
		if f.fault == "property-depth0-requires-parent" && strictCollectionFakeScenario(path, "properties0") && strings.HasSuffix(path, "/member.txt") {
			required = append(required, f.membershipLocks(pathpkg.Dir(path))...)
		}
		status, href := f.authorize(required, r.Header.Get("If"))
		if f.fault == "property-depthI-not-protected" && strictCollectionFakeScenario(path, "propertiesI") && strings.HasSuffix(path, "/member.txt") && r.Header.Get("If") == "" {
			status = 0
		}
		if f.fault == "property-collection-unprotected" && strictCollectionFakeScenario(path, "properties0") && strings.HasSuffix(path, "/parent") && r.Header.Get("If") == "" {
			status = 0
		}
		if status != 0 {
			f.writeError(w, status, href)
			return
		}
		root, err := strictParseXML(payload)
		marker := strictXMLDescendant(root, testNamespace, "marker")
		if err != nil || marker == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		node.marker = strictXMLText(marker)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+path+`</D:href><D:propstat><D:prop><X:marker>`+xmlEsc(node.marker)+`</X:marker></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(node.body)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "LOCK":
		f.serveLock(w, r, path, payload)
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
	case "MOVE":
		f.serveMove(w, r, path)
	case "DELETE":
		if strings.Contains(path, "col-19b-19") && f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if strings.Contains(path, "col-19b-19") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictCollectionFake) snapshot() strictCollectionFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictCollectionFakeCounters{total: len(f.requests)}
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
		case "MOVE":
			counters.move++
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
	return strictCollectionFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
