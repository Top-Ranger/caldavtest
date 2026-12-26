package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

type strictReturnFakeNode struct {
	collection   bool
	body         []byte
	contentType  string
	props        map[string]string
	etag         string
	lastModified time.Time
	aclRead      bool
	lockToken    string
}

type strictReturnFakeRequest struct {
	method    string
	path      string
	prefer    string
	lockToken string
}

type strictReturnFakeCounters struct {
	total     int
	options   int
	put       int
	post      int
	proppatch int
	copy      int
	move      int
	patch     int
	lock      int
	unlock    int
	delete    int
	mkcol     int
	acl       int
	get       int
	propfind  int
}

type strictReturnFakeSnapshot struct {
	counters   strictReturnFakeCounters
	nodes      int
	locks      int
	lockErrors int
	baseline   bool
}

type strictReturnPreferencesFake struct {
	mu         sync.Mutex
	nodes      map[string]*strictReturnFakeNode
	requests   []strictReturnFakeRequest
	seq        uint64
	fault      string
	baseline   *strictReturnFakeNode
	lockErrors int
}

func strictReturnFakeClone(node *strictReturnFakeNode) *strictReturnFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.props = map[string]string{}
	for key, value := range node.props {
		clone.props[key] = value
	}
	return &clone
}

func newStrictReturnPreferencesFake(fault string) *strictReturnPreferencesFake {
	baseline := &strictReturnFakeNode{
		body: []byte("untouched"), contentType: "text/plain", props: map[string]string{"marker": "untouched"},
		etag: `"untouched"`, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	return &strictReturnPreferencesFake{
		nodes: map[string]*strictReturnFakeNode{
			"/dav":               {collection: true, props: map[string]string{}, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictReturnFakeClone(baseline),
	}
}

func strictReturnFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func (f *strictReturnPreferencesFake) applyPUT(path string, payload []byte, contentType string) (*strictReturnFakeNode, int) {
	node := f.nodes[path]
	status := 204
	if node == nil {
		node = &strictReturnFakeNode{props: map[string]string{}}
		f.nodes[path] = node
		status = 201
	}
	f.seq++
	node.body = append([]byte(nil), payload...)
	node.contentType = contentType
	node.etag = fmt.Sprintf("\"return-%d\"", f.seq)
	node.lastModified = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	return node, status
}

func strictReturnLockXML(path, token string) string {
	return `<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:timeout>Second-120</D:timeout><D:locktoken><D:href>` + token + `</D:href></D:locktoken><D:lockroot><D:href>` + strictLiveEscape(path) + `</D:href></D:lockroot></D:activelock></D:lockdiscovery></D:prop>`
}

func strictReturnMarkerXML(path, value string) string {
	return `<D:multistatus xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:response><D:href>` + strictLiveEscape(path) + `</D:href><D:propstat><D:prop><X:marker>` + strictLiveEscape(value) + `</X:marker></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
}

func strictReturnCollectionXML(path string, collection bool) string {
	value := ""
	if collection {
		value = "<D:collection/>"
	}
	return `<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictLiveEscape(path) + `</D:href><D:propstat><D:prop><D:resourcetype>` + value + `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
}

func strictReturnACLXML(path string, read bool) string {
	privilege := ""
	if read {
		privilege = "<D:grant><D:privilege><D:read/></D:privilege></D:grant>"
	}
	return `<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictLiveEscape(path) + `</D:href><D:propstat><D:prop><D:acl><D:ace><D:principal><D:all/></D:principal>` + privilege + `</D:ace></D:acl></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
}

func (f *strictReturnPreferencesFake) honored(r *http.Request) *strictPreferPreference {
	preferences := strictPreferFakePreferences(r.Header.Values("Prefer"))
	var minimal, representation *strictPreferPreference
	for index := range preferences {
		preference := &preferences[index]
		if preference.name != "return" {
			continue
		}
		if preference.value == "minimal" {
			minimal = preference
		}
		if preference.value == "representation" {
			representation = preference
		}
	}
	if minimal != nil && representation != nil || f.fault == "ignore-return" {
		return nil
	}
	if minimal != nil {
		return minimal
	}
	return representation
}

func (f *strictReturnPreferencesFake) respond(w http.ResponseWriter, r *http.Request, path string, node *strictReturnFakeNode, status int, lastBody []byte) {
	honored := f.honored(r)
	kind := "minimal"
	if honored != nil {
		kind = honored.value
	} else if r.Method == "LOCK" || r.Method == "PROPPATCH" || f.fault == "default-representation" {
		kind = "representation"
	}
	if f.fault == "post-minimal-body" && r.Method == "POST" && honored != nil && honored.value == "minimal" {
		kind = "representation"
	}
	if f.fault == "post-representation-empty" && r.Method == "POST" && honored != nil && honored.value == "representation" {
		kind = "minimal"
	}
	if f.fault == "delete-minimal-body" && r.Method == "DELETE" && honored != nil && honored.value == "minimal" {
		kind = "representation"
	}
	if f.fault != "no-vary" && f.fault != "ignore-return" {
		w.Header().Set("Vary", "Prefer")
	}
	if honored != nil && f.fault != "no-applied-header" {
		w.Header().Set("Preference-Applied", "return="+honored.value)
	}
	if f.fault == "conflict-both-applied" && r.Method == "POST" && honored == nil && strings.Contains(r.Header.Get("Prefer"), "return=minimal, return=representation") {
		w.Header().Set("Preference-Applied", "return=minimal")
		w.Header().Add("Preference-Applied", "return=representation")
	}
	if f.fault == "conflict-unknown-applied" && r.Method == "POST" && honored == nil && strings.Contains(r.Header.Get("Prefer"), "caldavtest-unknown") {
		w.Header().Add("Preference-Applied", "caldavtest-unknown")
	}
	if kind == "minimal" && f.fault == "minimal-200" && honored != nil && honored.value == "minimal" {
		status = 200
	} else if kind == "representation" && r.Method == "PROPPATCH" && status == 204 {
		status = 207
	} else if kind == "representation" && status == 204 {
		status = 200
	}
	destination := ""
	if r.Method == "COPY" || r.Method == "MOVE" {
		destinationURL, _ := url.Parse(r.Header.Get("Destination"))
		destination = strictReturnFakePath(destinationURL.Path)
	}
	if kind == "representation" {
		switch r.Method {
		case "PROPPATCH", "LOCK", "MKCOL", "ACL":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		default:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		if node != nil {
			w.Header().Set("ETag", node.etag)
			w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
		}
		if destination != "" {
			w.Header().Set("Content-Location", "http://"+r.Host+destination)
		}
		if f.fault == "copy-missing-location" && r.Method == "COPY" {
			w.Header().Del("Content-Location")
		}
		if f.fault == "move-wrong-location" && r.Method == "MOVE" {
			w.Header().Set("Content-Location", "http://"+r.Host+path)
		}
		if f.fault == "post-missing-type" && r.Method == "POST" {
			w.Header()["Content-Type"] = nil
		}
		if r.Method == "LOCK" && node != nil {
			w.Header().Set("Lock-Token", "<"+node.lockToken+">")
			if f.fault == "lock-token-mismatch" && honored != nil && honored.value == "representation" {
				w.Header().Set("Lock-Token", "<urn:uuid:wrong>")
			}
		} else if r.Method == "LOCK" {
			w.Header().Set("Lock-Token", "<urn:uuid:missing>")
		}
	}
	w.WriteHeader(status)
	if kind == "minimal" {
		return
	}
	switch r.Method {
	case "PROPPATCH":
		value := "updated"
		if f.fault == "proppatch-wrong-marker" {
			value = "stable"
		}
		_, _ = fmt.Fprint(w, strictReturnMarkerXML(path, value))
	case "LOCK":
		token := "urn:uuid:missing"
		if node != nil {
			token = node.lockToken
		}
		_, _ = fmt.Fprint(w, strictReturnLockXML(path, token))
	case "MKCOL":
		collection := true
		if f.fault == "mkcol-wrong-type" {
			collection = false
		}
		_, _ = fmt.Fprint(w, strictReturnCollectionXML(path, collection))
	case "ACL":
		read := true
		if f.fault == "acl-missing-read" {
			read = false
		}
		_, _ = fmt.Fprint(w, strictReturnACLXML(path, read))
	case "PATCH":
		if f.fault == "patch-wrong-body" {
			_, _ = fmt.Fprint(w, "wrong")
		} else if node != nil {
			_, _ = w.Write(node.body)
		}
	case "POST":
		if node != nil {
			_, _ = w.Write(node.body)
		}
	case "COPY", "MOVE":
		if destinationNode := f.nodes[destination]; destinationNode != nil {
			_, _ = w.Write(destinationNode.body)
		}
	case "UNLOCK":
		if f.fault == "unlock-wrong-body" {
			_, _ = fmt.Fprint(w, "wrong")
		} else if node != nil {
			_, _ = w.Write(node.body)
		}
	case "DELETE":
		_, _ = w.Write(lastBody)
	}
}

func (f *strictReturnPreferencesFake) writeGET(w http.ResponseWriter, path string, node *strictReturnFakeNode) {
	if node == nil {
		w.WriteHeader(404)
		return
	}
	if node.contentType != "" {
		w.Header().Set("Content-Type", node.contentType)
	}
	if node.etag != "" {
		w.Header().Set("ETag", node.etag)
	}
	if !node.lastModified.IsZero() {
		w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
	}
	w.WriteHeader(200)
	_, _ = w.Write(node.body)
}

func (f *strictReturnPreferencesFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictLiveEscape(candidate)+`</D:href><D:propstat><D:prop><D:resourcetype>`)
		if current.collection {
			_, _ = fmt.Fprint(w, `<D:collection/>`)
		}
		_, _ = fmt.Fprint(w, `</D:resourcetype>`)
		if marker, ok := current.props["marker"]; ok {
			_, _ = fmt.Fprint(w, `<X:marker>`+strictLiveEscape(marker)+`</X:marker>`)
		}
		if current.aclRead {
			_, _ = fmt.Fprint(w, `<D:acl><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
		}
		if current.lockToken != "" {
			_, _ = fmt.Fprint(w, `<D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:locktoken><D:href>`+current.lockToken+`</D:href></D:locktoken><D:lockroot><D:href>`+strictLiveEscape(candidate)+`</D:href></D:lockroot></D:activelock></D:lockdiscovery>`)
		} else {
			_, _ = fmt.Fprint(w, `<D:lockdiscovery/>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictReturnPreferencesFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictReturnFakePath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictReturnFakeRequest{method: r.Method, path: path, prefer: r.Header.Get("Prefer"), lockToken: strings.Trim(strings.TrimSpace(r.Header.Get("Lock-Token")), "<>")})
	if r.Method == "UNLOCK" && f.fault == "lock-cleanup-refused" && strings.Contains(path, "/lock-") {
		f.lockErrors++
		w.WriteHeader(423)
		return
	}
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, POST, PROPPATCH, COPY, MOVE, PATCH, LOCK, UNLOCK, DELETE, MKCOL, ACL, PROPFIND")
		w.Header().Set("Accept-Patch", "application/merge-patch+json")
		w.WriteHeader(200)
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-11") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictReturnFakeNode{collection: true, props: map[string]string{}, contentType: "application/xml", etag: fmt.Sprintf("\"return-%d\"", f.seq), lastModified: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)}
		f.respond(w, r, path, f.nodes[path], 201, nil)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		node, status := f.applyPUT(path, payload, r.Header.Get("Content-Type"))
		f.respond(w, r, path, node, status, nil)
	case "POST":
		if f.fault == "post-refused" && r.Header.Get("Prefer") == "" {
			w.WriteHeader(405)
			return
		}
		node := f.nodes[path]
		status := 204
		if f.fault != "post-not-stored" || f.honored(r) == nil || f.honored(r).value != "minimal" {
			node, status = f.applyPUT(path, payload, r.Header.Get("Content-Type"))
		}
		f.respond(w, r, path, node, status, nil)
	case "PROPPATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		marker := strictXMLDescendant(root, testNamespace, "marker")
		if marker != nil {
			node.props["marker"] = strictXMLText(marker)
		}
		f.respond(w, r, path, node, 204, nil)
	case "COPY", "MOVE":
		source := f.nodes[path]
		if source == nil {
			w.WriteHeader(404)
			return
		}
		destinationURL, _ := url.Parse(r.Header.Get("Destination"))
		destination := strictReturnFakePath(destinationURL.Path)
		clone := strictReturnFakeClone(source)
		f.seq++
		clone.etag = fmt.Sprintf("\"return-%d\"", f.seq)
		clone.lastModified = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
		f.nodes[destination] = clone
		if r.Method == "MOVE" {
			delete(f.nodes, path)
		}
		f.respond(w, r, path, clone, 201, nil)
	case "PATCH":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		f.respond(w, r, path, node, 204, nil)
	case "LOCK":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		f.seq++
		node.lockToken = fmt.Sprintf("urn:uuid:return-%d", f.seq)
		f.respond(w, r, path, node, 200, nil)
	case "UNLOCK":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		token := strings.Trim(strings.TrimSpace(r.Header.Get("Lock-Token")), "<>")
		if node.lockToken != "" && token != node.lockToken {
			w.WriteHeader(412)
			return
		}
		node.lockToken = ""
		f.respond(w, r, path, node, 204, nil)
	case "DELETE":
		if strings.Contains(path, "col-19b-11") && !strings.Contains(path, "/delete-") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-11") && !strings.Contains(path, "/delete-") && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(204)
			return
		}
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		lastBody := append([]byte(nil), node.body...)
		for candidate := range f.nodes {
			if candidate == path || strings.HasPrefix(candidate, path+"/") {
				delete(f.nodes, candidate)
			}
		}
		f.respond(w, r, path, nil, 204, lastBody)
	case "ACL":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		node.aclRead = true
		f.respond(w, r, path, node, 204, nil)
	case "GET":
		f.writeGET(w, path, f.nodes[path])
	case "PROPFIND":
		f.writePropfind(w, r, path)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictReturnPreferencesFake) snapshot() strictReturnFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictReturnFakeCounters{total: len(f.requests)}
	for _, request := range f.requests {
		switch request.method {
		case "OPTIONS":
			counters.options++
		case "PUT":
			counters.put++
		case "POST":
			counters.post++
		case "PROPPATCH":
			counters.proppatch++
		case "COPY":
			counters.copy++
		case "MOVE":
			counters.move++
		case "PATCH":
			counters.patch++
		case "LOCK":
			counters.lock++
		case "UNLOCK":
			counters.unlock++
		case "DELETE":
			counters.delete++
		case "MKCOL":
			counters.mkcol++
		case "ACL":
			counters.acl++
		case "GET":
			counters.get++
		case "PROPFIND":
			counters.propfind++
		}
	}
	nodes, locks := 0, 0
	for path, node := range f.nodes {
		if path != "/dav" && path != "/dav/unrelated.txt" {
			nodes++
		}
		if node.lockToken != "" {
			locks++
		}
	}
	baseline := false
	if current := f.nodes["/dav/unrelated.txt"]; current != nil {
		baseline = reflect.DeepEqual(current, f.baseline)
	}
	return strictReturnFakeSnapshot{counters: counters, nodes: nodes, locks: locks, lockErrors: f.lockErrors, baseline: baseline}
}
