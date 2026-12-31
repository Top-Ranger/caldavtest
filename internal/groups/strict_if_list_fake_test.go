package groups

import (
	"fmt"
	"io"
	"net/http"
	pathpkg "path"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type strictIfListFakeLock struct {
	token string
	root  string
	depth string
}

type strictIfListFakeNode struct {
	body        string
	contentType string
	marker      string
	etag        string
	modified    string
	collection  bool
	locks       map[string]strictIfListFakeLock
}

type strictIfListFakeRequest struct {
	method string
	path   string
	header http.Header
	body   string
}

type strictIfListFakeCounters struct {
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

type strictIfListFakeSnapshot struct {
	counters strictIfListFakeCounters
	nodes    int
	baseline bool
}

type strictIfListFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictIfListFakeNode
	requests []strictIfListFakeRequest
	fault    string
	baseline *strictIfListFakeNode
	seq      int
}

type strictIfListFakeCondition struct {
	not   bool
	token string
	etag  string
}

type strictIfListFakeProduction struct {
	tag   string
	lists [][]strictIfListFakeCondition
}

type strictIfListFakeHeader struct {
	productions []strictIfListFakeProduction
	submitted   map[string]bool
}

func newStrictIfListFakeNode() *strictIfListFakeNode {
	return &strictIfListFakeNode{locks: map[string]strictIfListFakeLock{}}
}

func strictIfListFakeClone(node *strictIfListFakeNode) *strictIfListFakeNode {
	clone := *node
	clone.locks = map[string]strictIfListFakeLock{}
	for token, lock := range node.locks {
		clone.locks[token] = lock
	}
	return &clone
}

func newStrictIfListFake(fault string) *strictIfListFake {
	baseline := newStrictIfListFakeNode()
	baseline.body = "untouched"
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	baseline.etag = `"untouched"`
	baseline.modified = "Mon, 01 Jan 2024 00:00:00 GMT"
	root := newStrictIfListFakeNode()
	root.collection = true
	return &strictIfListFake{
		nodes: map[string]*strictIfListFakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictIfListFakeClone(baseline),
	}
}

func strictIfListFakeScenario(path, label string) bool {
	return strings.Contains(path, "col-19b-20") && strings.HasSuffix(path, "/"+label)
}

func strictIfListFakeParents(path string) []string {
	var parents []string
	for parent := pathpkg.Dir(path); ; parent = pathpkg.Dir(parent) {
		parents = append(parents, parent)
		if parent == "/" || parent == "." {
			break
		}
	}
	return parents
}

func strictIfListFakeDedup(locks []strictIfListFakeLock) []strictIfListFakeLock {
	seen := map[string]bool{}
	var result []strictIfListFakeLock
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

func (f *strictIfListFake) directLocks(path string) []strictIfListFakeLock {
	node := f.nodes[path]
	if node == nil {
		return nil
	}
	var locks []strictIfListFakeLock
	for _, lock := range node.locks {
		locks = append(locks, lock)
	}
	return locks
}

func (f *strictIfListFake) locksOnNode(path string) []strictIfListFakeLock {
	node := f.nodes[path]
	if node == nil {
		return nil
	}
	locks := f.directLocks(path)
	if f.fault == "scope-rejected" && strictIfListFakeScenario(path, "scope/child.txt") {
		return strictIfListFakeDedup(locks)
	}
	for _, parent := range strictIfListFakeParents(path) {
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
	return strictIfListFakeDedup(locks)
}

func (f *strictIfListFake) membershipLocks(parent string) []strictIfListFakeLock {
	node := f.nodes[parent]
	if node == nil {
		return nil
	}
	locks := f.directLocks(parent)
	for _, ancestor := range strictIfListFakeParents(parent) {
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
	return strictIfListFakeDedup(locks)
}

func strictIfListFakeParseList(value string) ([]strictIfListFakeCondition, error) {
	var conditions []strictIfListFakeCondition
	for offset := 0; offset < len(value); {
		for offset < len(value) && (value[offset] == ' ' || value[offset] == '\t') {
			offset++
		}
		if offset == len(value) {
			break
		}
		condition := strictIfListFakeCondition{}
		if strings.HasPrefix(value[offset:], "Not") {
			after := offset + len("Not")
			if after < len(value) && value[after] != ' ' && value[after] != '\t' {
				return nil, fmt.Errorf("invalid Not condition")
			}
			condition.not = true
			offset = after
			for offset < len(value) && (value[offset] == ' ' || value[offset] == '\t') {
				offset++
			}
		}
		if offset >= len(value) {
			return nil, fmt.Errorf("missing condition")
		}
		switch value[offset] {
		case '<':
			end := strings.IndexByte(value[offset+1:], '>')
			if end < 0 {
				return nil, fmt.Errorf("unterminated state token")
			}
			end += offset + 1
			condition.token = value[offset+1 : end]
			offset = end + 1
		case '[':
			end := strings.IndexByte(value[offset+1:], ']')
			if end < 0 {
				return nil, fmt.Errorf("unterminated entity-tag")
			}
			end += offset + 1
			condition.etag = value[offset+1 : end]
			offset = end + 1
		default:
			return nil, fmt.Errorf("invalid condition")
		}
		conditions = append(conditions, condition)
	}
	if len(conditions) == 0 {
		return nil, fmt.Errorf("empty list")
	}
	return conditions, nil
}

func strictIfListFakeParse(header string) (strictIfListFakeHeader, error) {
	parsed := strictIfListFakeHeader{submitted: map[string]bool{}}
	current := -1
	untagged := false
	for offset := 0; offset < len(header); {
		for offset < len(header) && (header[offset] == ' ' || header[offset] == '\t' || header[offset] == '\r' || header[offset] == '\n') {
			offset++
		}
		if offset == len(header) {
			break
		}
		switch header[offset] {
		case '<':
			if untagged {
				return parsed, fmt.Errorf("mixed tagged and untagged lists")
			}
			end := strings.IndexByte(header[offset+1:], '>')
			if end < 0 {
				return parsed, fmt.Errorf("unterminated resource tag")
			}
			end += offset + 1
			tag := strictHrefPath(header[offset+1 : end])
			parsed.productions = append(parsed.productions, strictIfListFakeProduction{tag: tag})
			current = len(parsed.productions) - 1
			offset = end + 1
		case '(':
			end := strings.IndexByte(header[offset+1:], ')')
			if end < 0 {
				return parsed, fmt.Errorf("unterminated list")
			}
			end += offset + 1
			conditions, err := strictIfListFakeParseList(header[offset+1 : end])
			if err != nil {
				return parsed, err
			}
			if current < 0 {
				parsed.productions = append(parsed.productions, strictIfListFakeProduction{})
				current = len(parsed.productions) - 1
				untagged = true
			}
			parsed.productions[current].lists = append(parsed.productions[current].lists, conditions)
			for _, condition := range conditions {
				if condition.token != "" {
					parsed.submitted[condition.token] = true
				}
			}
			offset = end + 1
		default:
			return parsed, fmt.Errorf("invalid If header")
		}
	}
	if len(parsed.productions) == 0 {
		return parsed, fmt.Errorf("empty If header")
	}
	for _, production := range parsed.productions {
		if len(production.lists) == 0 {
			return parsed, fmt.Errorf("resource tag without a list")
		}
	}
	return parsed, nil
}

func strictIfListFakeWeakETag(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "W/")
}

func (f *strictIfListFake) entityTagMatches(node *strictIfListFakeNode, wanted string) bool {
	if node == nil || node.etag == "" {
		return false
	}
	if f.fault == "strong-comparison" {
		if strings.HasPrefix(node.etag, "W/") || strings.HasPrefix(wanted, "W/") {
			return false
		}
		return node.etag == wanted
	}
	return strictIfListFakeWeakETag(node.etag) == strictIfListFakeWeakETag(wanted)
}

func (f *strictIfListFake) tokenMatches(path, token string) bool {
	if token == "DAV:no-lock" {
		return f.fault == "no-lock-matched"
	}
	for _, lock := range f.locksOnNode(path) {
		if lock.token == token {
			return true
		}
	}
	return false
}

func (f *strictIfListFake) conditionMatches(requestPath string, production strictIfListFakeProduction, condition strictIfListFakeCondition) bool {
	path := production.tag
	if path == "" {
		path = requestPath
	}
	matched := false
	if condition.etag != "" {
		matched = f.entityTagMatches(f.nodes[path], condition.etag)
	} else {
		matched = f.tokenMatches(path, condition.token)
	}
	if condition.not {
		return !matched
	}
	return matched
}

func (f *strictIfListFake) evaluate(header strictIfListFakeHeader, requestPath string) bool {
	for _, production := range header.productions {
		productionMatched := false
		for _, list := range production.lists {
			listMatched := true
			for _, condition := range list {
				if !f.conditionMatches(requestPath, production, condition) {
					listMatched = false
					break
				}
			}
			if listMatched {
				productionMatched = true
				break
			}
		}
		if productionMatched {
			return true
		}
	}
	return false
}

func (f *strictIfListFake) requiredForPut(path string) []strictIfListFakeLock {
	if f.nodes[path] != nil {
		return f.locksOnNode(path)
	}
	return f.membershipLocks(pathpkg.Dir(path))
}

func (f *strictIfListFake) requiredForMove(source, destination string) []strictIfListFakeLock {
	locks := f.locksOnNode(source)
	locks = append(locks, f.locksOnNode(destination)...)
	locks = append(locks, f.membershipLocks(pathpkg.Dir(source))...)
	locks = append(locks, f.membershipLocks(pathpkg.Dir(destination))...)
	return strictIfListFakeDedup(locks)
}

func (f *strictIfListFake) forcedStatus(path, body string, header http.Header) (int, bool) {
	if len(header.Values("If")) == 0 {
		return 0, false
	}
	status := 0
	matched := true
	switch {
	case f.fault == "and-accepted" && strictIfListFakeScenario(path, "and.txt"):
	case f.fault == "or-rejected" && strictIfListFakeScenario(path, "or.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "not-accepted" && strictIfListFakeScenario(path, "not.txt"):
	case f.fault == "not-or-rejected" && strictIfListFakeScenario(path, "not-or.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "tagged-or-rejected" && strictIfListFakeScenario(path, "tagged-or.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "tagged-association-accepted" && strictIfListFakeScenario(path, "tagged-association.txt"):
	case f.fault == "sticky-rejected" && strictIfListFakeScenario(path, "sticky.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "strong-rejected" && strictIfListFakeScenario(path, "strong.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "weak-inconsistent" && strictIfListFakeScenario(path, "weak-not.txt"):
	case f.fault == "unmapped-etag-accepted" && strictIfListFakeScenario(path, "unmapped-etag.txt"):
	case f.fault == "unmapped-not-etag-rejected" && strictIfListFakeScenario(path, "unmapped-not-etag.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "unmapped-token-accepted" && strictIfListFakeScenario(path, "unmapped-token.txt"):
	case f.fault == "unmapped-not-token-rejected" && strictIfListFakeScenario(path, "unmapped-not-token.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "scope-rejected" && strictIfListFakeScenario(path, "scope/child.txt"):
		status = http.StatusPreconditionFailed
	case f.fault == "exact-accepted" && strictIfListFakeScenario(path, "exact.txt"):
	case f.fault == "stale-token-authorized" && strictIfListFakeScenario(path, "stale-submission.txt"):
	case f.fault == "mixed-accepted" && strictIfListFakeScenario(path, "mixed.txt"):
	case f.fault == "repeated-accepted" && strictIfListFakeScenario(path, "repeated.txt"):
	case f.fault == "move-old-source-authorized" && strictIfListFakeScenario(path, "move-destination.txt") && body == "must-not-change":
	default:
		matched = false
	}
	return status, matched
}

func (f *strictIfListFake) authorize(path, body string, header http.Header, required []strictIfListFakeLock) int {
	if status, matched := f.forcedStatus(path, body, header); matched {
		return status
	}
	values, present := header[http.CanonicalHeaderKey("If")]
	if !present || len(values) == 0 {
		for range required {
			return http.StatusLocked
		}
		return 0
	}
	if len(values) != 1 {
		return http.StatusBadRequest
	}
	parsed, err := strictIfListFakeParse(values[0])
	if err != nil {
		return http.StatusBadRequest
	}
	if !f.evaluate(parsed, path) {
		return http.StatusPreconditionFailed
	}
	destination := strictHrefPath(header.Get("Destination"))
	for _, lock := range required {
		submitted := parsed.submitted[lock.token]
		if f.fault == "false-list-token-ignored" && strictIfListFakeScenario(path, "false-list-submission.txt") && lock.root == path {
			submitted = false
		}
		if f.fault == "move-source-token-ignored" && destination != "" && lock.root == path {
			submitted = false
		}
		if f.fault == "move-destination-token-ignored" && destination != "" && lock.root == destination {
			submitted = false
		}
		if !submitted {
			return http.StatusLocked
		}
	}
	return 0
}

func (f *strictIfListFake) nextETag() string {
	f.seq++
	return fmt.Sprintf("\"if-%04d\"", f.seq)
}

func (f *strictIfListFake) activeXML(lock strictIfListFakeLock) string {
	return `<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>` + lock.depth + `</D:depth><D:owner>caldavtest</D:owner><D:timeout>Second-300</D:timeout><D:locktoken><D:href>` + xmlEsc(lock.token) + `</D:href></D:locktoken><D:lockroot><D:href>` + xmlEsc(lock.root) + `</D:href></D:lockroot></D:activelock>`
}

func (f *strictIfListFake) serveLock(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if f.fault == "lock-refused" && strings.Contains(path, "col-19b-20") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if strictClass2FakeScope(payload) != "exclusive" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(f.locksOnNode(path)) != 0 {
		w.WriteHeader(http.StatusLocked)
		return
	}
	depth := r.Header.Get("Depth")
	if depth == "" {
		depth = "infinity"
	}
	f.seq++
	token := fmt.Sprintf("urn:uuid:if-lock-%04d", f.seq)
	lock := strictIfListFakeLock{token: token, root: path, depth: depth}
	node.locks[token] = lock
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`+f.activeXML(lock)+`</D:lockdiscovery></D:prop>`)
}

func (f *strictIfListFake) servePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	status := f.authorize(path, string(payload), r.Header, f.requiredForPut(path))
	if status != 0 {
		if f.fault == "rejected-mutates" && strictIfListFakeScenario(path, "and.txt") && status == http.StatusPreconditionFailed {
			f.nodes[path].body = "mutated"
			f.nodes[path].etag = f.nextETag()
		}
		w.WriteHeader(status)
		return
	}
	node := f.nodes[path]
	created := node == nil
	if created {
		node = newStrictIfListFakeNode()
		f.nodes[path] = node
	}
	node.body = string(payload)
	node.contentType = r.Header.Get("Content-Type")
	node.etag = f.nextETag()
	node.modified = "Tue, 02 Jan 2024 00:00:00 GMT"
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

func (f *strictIfListFake) serveMove(w http.ResponseWriter, r *http.Request, source string) {
	destination := strictHrefPath(r.Header.Get("Destination"))
	sourceNode := f.nodes[source]
	destinationNode := f.nodes[destination]
	if sourceNode == nil || destinationNode == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	status := f.authorize(source, "", r.Header, f.requiredForMove(source, destination))
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	if f.fault != "move-source-remains" {
		delete(f.nodes, source)
	}
	destinationNode.body = sourceNode.body
	destinationNode.contentType = sourceNode.contentType
	destinationNode.marker = sourceNode.marker
	destinationNode.etag = f.nextETag()
	destinationNode.modified = "Tue, 02 Jan 2024 00:00:00 GMT"
	if f.fault == "move-destination-body-wrong" {
		destinationNode.body = "wrong-body"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictIfListFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
			_, _ = fmt.Fprint(w, f.activeXML(lock))
		}
		_, _ = fmt.Fprint(w, `</D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictIfListFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictHrefPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictIfListFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: string(payload)})
	switch r.Method {
	case "OPTIONS":
		if f.fault == "options-refused" && strings.Contains(path, "col-19b-20") {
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
		if f.nodes[path] == nil && strings.Contains(path, "col-19b-20") && f.fault == "root-mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		status := f.authorize(path, "", r.Header, f.membershipLocks(pathpkg.Dir(path)))
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		node := newStrictIfListFakeNode()
		node.collection = true
		f.nodes[path] = node
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		f.servePut(w, r, path, payload)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		if f.fault == "weak-etag" && node.etag != "" {
			w.Header().Set("ETag", "W/"+node.etag)
		} else if f.fault != "no-etag" && node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
		if node.modified != "" {
			w.Header().Set("Last-Modified", node.modified)
		}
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
		status := f.authorize(path, string(payload), r.Header, f.requiredForPut(path))
		if status != 0 {
			w.WriteHeader(status)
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
		if strings.Contains(path, "col-19b-20") && f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if strings.Contains(path, "col-19b-20") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictIfListFake) snapshot() strictIfListFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictIfListFakeCounters{total: len(f.requests)}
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
	return strictIfListFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
