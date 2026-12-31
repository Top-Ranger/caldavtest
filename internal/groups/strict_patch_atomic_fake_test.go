package groups

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type strictPatchAtomicNode struct {
	body        []byte
	contentType string
	marker      string
	collection  bool
	etag        string
}

type strictPatchAtomicRequest struct {
	method      string
	path        string
	contentType string
	ifMatch     string
	observer    bool
}

type strictPatchAtomicCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	patch     int
	proppatch int
	delete    int
}

type strictPatchAtomicSnapshot struct {
	counters strictPatchAtomicCounters
	nodes    int
	baseline bool
}

type strictPatchAtomicActive struct {
	remaining int
	done      chan struct{}
	baseline  []byte
	etag      string
	valid     bool
	kind      string
	completed bool
}

type strictPatchAtomicFake struct {
	mu       sync.Mutex
	cond     *sync.Cond
	active   *strictPatchAtomicActive
	nodes    map[string]*strictPatchAtomicNode
	requests []strictPatchAtomicRequest
	seq      int
	fault    string
	baseline *strictPatchAtomicNode
}

func strictPatchAtomicClone(node *strictPatchAtomicNode) *strictPatchAtomicNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	return &clone
}

func newStrictPatchAtomicFake(fault string) *strictPatchAtomicFake {
	baseline := &strictPatchAtomicNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched", etag: `"untouched"`}
	fake := &strictPatchAtomicFake{
		nodes: map[string]*strictPatchAtomicNode{
			"/dav":               {collection: true},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictPatchAtomicClone(baseline),
	}
	fake.cond = sync.NewCond(&fake.mu)
	return fake
}

func strictPatchAtomicPath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictPatchAtomicResource(path string) bool {
	return strings.Contains(path, "col-19b-13") && (strings.HasSuffix(path, "/primary.json") || strings.HasSuffix(path, "/secondary.json"))
}

func strictPatchAtomicPrimary(path string) bool {
	return strings.HasSuffix(path, "/primary.json")
}

func strictPatchAtomicKindFault(fault, kind, suffix string) bool {
	prefix := "json"
	if kind == "application/merge-patch+json" {
		prefix = "merge"
	}
	return fault == prefix+"-"+suffix
}

func (f *strictPatchAtomicFake) formats(path, method string) []string {
	const merge = "application/merge-patch+json"
	const jsonPatch = "application/json-patch+json"
	const mergeParameter = "application/merge-patch+json; charset=utf-8"
	const unknown = "application/x-caldavtest-patch"
	const xml = `application/xml; profile="DAV:"`
	if f.fault == "patch-unadvertised" || f.fault == "missing-accept-primary" && strictPatchAtomicPrimary(path) {
		return nil
	}
	if f.fault == "unknown-only" {
		return []string{unknown, xml}
	}
	if method == "PUT" || method == "PROPFIND" || method == "PROPPATCH" || method == "DELETE" {
		return nil
	}
	if f.fault == "malformed-accept-patch" && method == "OPTIONS" {
		return []string{`application/merge-patch+json; charset="unterminated`}
	}
	if strictPatchAtomicPrimary(path) {
		if method == "OPTIONS" || method == "PATCH" {
			return []string{merge}
		}
		return []string{merge, jsonPatch}
	}
	if method == "OPTIONS" || method == "PATCH" {
		return []string{jsonPatch, mergeParameter}
	}
	return []string{jsonPatch + ", " + mergeParameter, unknown, xml}
}

func (f *strictPatchAtomicFake) writeDiscoveryHeaders(w http.ResponseWriter, path, method string) {
	for _, value := range f.formats(path, method) {
		w.Header().Add("Accept-Patch", value)
	}
}

func strictPatchAtomicValidDocument(kind string, document []byte) bool {
	switch kind {
	case "application/json-patch+json":
		var operations []struct {
			Op string `json:"op"`
		}
		if json.Unmarshal(document, &operations) != nil {
			return false
		}
		for _, operation := range operations {
			if operation.Op == "test" {
				return false
			}
		}
		return true
	case "application/merge-patch+json":
		return json.Valid(document)
	default:
		return false
	}
}

func (f *strictPatchAtomicFake) mutate(node *strictPatchAtomicNode, kind string, document []byte, firstOnly bool) error {
	var target map[string]any
	if err := json.Unmarshal(node.body, &target); err != nil {
		return err
	}
	switch kind {
	case "application/json-patch+json":
		var operations []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		}
		if err := json.Unmarshal(document, &operations); err != nil {
			return err
		}
		for index, operation := range operations {
			if firstOnly && index > 0 {
				break
			}
			switch operation.Op {
			case "replace":
				if operation.Path != "/name" {
					return fmt.Errorf("unsupported replace path")
				}
				target["name"] = operation.Value
			case "remove":
				if operation.Path != "/count" {
					return fmt.Errorf("unsupported remove path")
				}
				delete(target, "count")
			case "add":
				if operation.Path != "/nested/added" {
					return fmt.Errorf("unsupported add path")
				}
				nested, ok := target["nested"].(map[string]any)
				if !ok {
					return fmt.Errorf("missing nested object")
				}
				nested["added"] = operation.Value
			case "test":
				return fmt.Errorf("test operation failed")
			default:
				return fmt.Errorf("unsupported operation")
			}
		}
	case "application/merge-patch+json":
		if firstOnly {
			target["name"] = "after"
		} else {
			var patch any
			if err := json.Unmarshal(document, &patch); err != nil {
				return err
			}
			merged, ok := strictPatchFakeMerge(target, patch).(map[string]any)
			if !ok {
				return fmt.Errorf("merge result is not an object")
			}
			target = merged
		}
	default:
		return fmt.Errorf("unsupported patch media type")
	}
	body, err := json.Marshal(target)
	if err != nil {
		return err
	}
	node.body = body
	f.seq++
	node.etag = fmt.Sprintf("\"atomic-%d\"", f.seq)
	return nil
}

func (f *strictPatchAtomicFake) serveObserverLocked(w http.ResponseWriter, r *http.Request, path string) {
	for f.active == nil {
		f.cond.Wait()
	}
	active := f.active
	status := 200
	var body []byte
	if node := f.nodes[path]; node == nil {
		status = 404
	} else {
		body = append([]byte(nil), node.body...)
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		if node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
	}
	f.writeDiscoveryHeaders(w, path, r.Method)
	if active.remaining > 0 {
		active.remaining--
		if active.remaining == 0 {
			close(active.done)
		}
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (f *strictPatchAtomicFake) servePatchLocked(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	kind = strings.ToLower(kind)
	node := f.nodes[path]
	active := &strictPatchAtomicActive{remaining: strictPatchAtomicObserverCount, done: make(chan struct{}), valid: strictPatchAtomicValidDocument(kind, payload), kind: kind}
	if node != nil {
		active.baseline = append([]byte(nil), node.body...)
		active.etag = node.etag
	}
	f.active = active
	mutationErr := error(nil)
	if node != nil {
		switch {
		case active.valid && f.fault == "partial-visible-success":
			mutationErr = f.mutate(node, kind, payload, true)
		case active.valid && (f.fault == "observe-before" || f.fault == "control-refused" || f.fault == "control-partial-final" || strictPatchAtomicKindFault(f.fault, kind, "control-unchanged")):
		case active.valid:
			mutationErr = f.mutate(node, kind, payload, false)
			active.completed = mutationErr == nil
		case !active.valid && strictPatchAtomicKindFault(f.fault, kind, "partial-visible"):
			mutationErr = f.mutate(node, kind, payload, true)
		}
	}
	f.cond.Broadcast()
	f.mu.Unlock()
	<-active.done
	f.mu.Lock()
	status := 204
	if active.valid {
		switch {
		case f.fault == "control-refused":
			status = 409
		case strictPatchAtomicKindFault(f.fault, kind, "control-unchanged"):
		case f.fault == "control-partial-final":
			if node != nil && mutationErr == nil {
				mutationErr = f.mutate(node, kind, payload, true)
			}
		default:
			if node != nil && !active.completed && mutationErr == nil {
				mutationErr = f.mutate(node, kind, payload, false)
			}
			if f.fault == "control-200" {
				status = 200
			}
		}
	} else {
		switch {
		case strictPatchAtomicKindFault(f.fault, kind, "partial-visible"):
			if node != nil {
				node.body = append([]byte(nil), active.baseline...)
				node.etag = active.etag
			}
			if kind == "application/merge-patch+json" {
				status = 400
			} else {
				status = 409
			}
		case strictPatchAtomicKindFault(f.fault, kind, "rollback"):
			if node != nil && mutationErr == nil {
				mutationErr = f.mutate(node, kind, payload, true)
			}
			if kind == "application/merge-patch+json" {
				status = 400
			} else {
				status = 409
			}
		case strictPatchAtomicKindFault(f.fault, kind, "accepted"):
			status = 204
		case f.fault == "alternate-status" && kind == "application/json-patch+json":
			status = 422
		case f.fault == "alternate-status":
			status = 409
		case kind == "application/merge-patch+json":
			status = 400
		default:
			status = 409
		}
	}
	if mutationErr != nil {
		status = 400
	}
	f.active = nil
	f.cond.Broadcast()
	if node != nil {
		if node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
		w.Header().Set("Content-Location", path)
	}
	f.writeDiscoveryHeaders(w, path, r.Method)
	w.WriteHeader(status)
}

func (f *strictPatchAtomicFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
			_, _ = fmt.Fprint(w, `<X:marker>`+current.marker+`</X:marker>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictPatchAtomicFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictPatchAtomicPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictPatchAtomicRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), ifMatch: r.Header.Get("If-Match"), observer: r.Header.Get(strictPatchAtomicObserverHeader) != ""})
	if r.Method == "GET" && r.Header.Get(strictPatchAtomicObserverHeader) != "" {
		f.serveObserverLocked(w, r, path)
		return
	}
	switch r.Method {
	case "OPTIONS":
		allow := "OPTIONS, GET, PUT, PATCH, DELETE, PROPFIND"
		if f.fault == "patch-unadvertised" {
			allow = "OPTIONS, GET, PUT, DELETE, PROPFIND"
		}
		w.Header().Set("Allow", allow)
		f.writeDiscoveryHeaders(w, path, r.Method)
		w.WriteHeader(200)
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-13") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictPatchAtomicNode{collection: true, etag: fmt.Sprintf("\"atomic-%d\"", f.seq)}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = &strictPatchAtomicNode{}
			f.nodes[path] = node
			status = 201
		}
		node.body = append([]byte(nil), payload...)
		node.contentType = r.Header.Get("Content-Type")
		f.seq++
		node.etag = fmt.Sprintf("\"atomic-%d\"", f.seq)
		w.Header().Set("ETag", node.etag)
		f.writeDiscoveryHeaders(w, path, r.Method)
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
		body := node.body
		if strictPatchAtomicResource(path) && f.fault == "baseline-invalid" {
			body = []byte("not-json")
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		if node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
		f.writeDiscoveryHeaders(w, path, r.Method)
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PATCH":
		f.servePatchLocked(w, r, path, payload)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "DELETE":
		if strings.Contains(path, "col-19b-13") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-13") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictPatchAtomicFake) snapshot() strictPatchAtomicSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictPatchAtomicCounters{total: len(f.requests)}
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
		case "PATCH":
			counters.patch++
		case "PROPPATCH":
			counters.proppatch++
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
	return strictPatchAtomicSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
