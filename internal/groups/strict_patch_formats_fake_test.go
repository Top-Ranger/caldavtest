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

type strictPatchFakeNode struct {
	body        []byte
	contentType string
	marker      string
	collection  bool
	etag        string
	gets        int
	patched     bool
}

type strictPatchFakeRequest struct {
	method      string
	path        string
	contentType string
	ifMatch     string
}

type strictPatchFakeCounters struct {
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

type strictPatchFakeSnapshot struct {
	counters strictPatchFakeCounters
	nodes    int
	baseline bool
}

type strictPatchFormatsFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictPatchFakeNode
	requests []strictPatchFakeRequest
	seq      int
	fault    string
	baseline *strictPatchFakeNode
}

func strictPatchFakeClone(node *strictPatchFakeNode) *strictPatchFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	return &clone
}

func newStrictPatchFormatsFake(fault string) *strictPatchFormatsFake {
	baseline := &strictPatchFakeNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched", etag: `"untouched"`}
	return &strictPatchFormatsFake{
		nodes: map[string]*strictPatchFakeNode{
			"/dav":               {collection: true},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictPatchFakeClone(baseline),
	}
}

func strictPatchFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictPatchFakeResource(path string) bool {
	return strings.Contains(path, "col-19b-12") && (strings.HasSuffix(path, "/primary.json") || strings.HasSuffix(path, "/secondary.json"))
}

func strictPatchFakePrimary(path string) bool {
	return strings.HasSuffix(path, "/primary.json")
}

func (f *strictPatchFormatsFake) formats(path, method string) []string {
	const merge = "application/merge-patch+json"
	const jsonPatch = "application/json-patch+json"
	const mergeParameter = "application/merge-patch+json; charset=utf-8"
	const unknown = "application/x-caldavtest-patch"
	const xml = `application/xml; profile="DAV:"`
	if f.fault == "patch-unadvertised" || f.fault == "missing-accept-primary" && strictPatchFakePrimary(path) {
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
	if f.fault == "patch-discovered" {
		if method == "PATCH" && strictPatchFakePrimary(path) {
			return []string{jsonPatch}
		}
		return []string{merge}
	}
	if strictPatchFakePrimary(path) {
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

func (f *strictPatchFormatsFake) writeDiscoveryHeaders(w http.ResponseWriter, path, method string) {
	for _, value := range f.formats(path, method) {
		w.Header().Add("Accept-Patch", value)
	}
}

func strictPatchFakeMerge(target, patch any) any {
	patchObject, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	targetObject, ok := target.(map[string]any)
	if !ok {
		targetObject = map[string]any{}
	}
	for name, value := range patchObject {
		if value == nil {
			delete(targetObject, name)
			continue
		}
		targetObject[name] = strictPatchFakeMerge(targetObject[name], value)
	}
	return targetObject
}

func (f *strictPatchFormatsFake) strictPatchFakeApply(node *strictPatchFakeNode, kind string, document []byte) error {
	var target map[string]any
	if err := json.Unmarshal(node.body, &target); err != nil {
		return err
	}
	switch kind {
	case "application/merge-patch+json":
		var patch any
		if err := json.Unmarshal(document, &patch); err != nil {
			return err
		}
		merged, ok := strictPatchFakeMerge(target, patch).(map[string]any)
		if !ok {
			return fmt.Errorf("merge result is not an object")
		}
		target = merged
	case "application/json-patch+json":
		var operations []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		}
		if err := json.Unmarshal(document, &operations); err != nil {
			return err
		}
		for _, operation := range operations {
			if operation.Op != "replace" || operation.Path != "/name" {
				return fmt.Errorf("unsupported JSON Patch operation")
			}
			target["name"] = operation.Value
		}
	default:
		return fmt.Errorf("unsupported patch media type")
	}
	if f.fault == "merge-drops-member" && kind == "application/merge-patch+json" || f.fault == "json-drops-member" && kind == "application/json-patch+json" {
		delete(target, "count")
	}
	body, err := json.Marshal(target)
	if err != nil {
		return err
	}
	node.body = body
	return nil
}

func (f *strictPatchFormatsFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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

func (f *strictPatchFormatsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictPatchFakePath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictPatchFakeRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), ifMatch: r.Header.Get("If-Match")})
	switch r.Method {
	case "OPTIONS":
		if f.fault == "options-refused" {
			w.WriteHeader(405)
			return
		}
		allow := "OPTIONS, GET, PUT, PATCH, DELETE, PROPFIND"
		if f.fault == "allow-omitted" || f.fault == "patch-unadvertised" {
			allow = "OPTIONS, GET, PUT, DELETE, PROPFIND"
		}
		w.Header().Set("Allow", allow)
		f.writeDiscoveryHeaders(w, path, r.Method)
		w.WriteHeader(200)
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-12") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictPatchFakeNode{collection: true, etag: fmt.Sprintf("\"patch-%d\"", f.seq)}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = &strictPatchFakeNode{}
			f.nodes[path] = node
			status = 201
		}
		node.body = append([]byte(nil), payload...)
		node.contentType = r.Header.Get("Content-Type")
		node.patched = false
		f.seq++
		node.etag = fmt.Sprintf("\"patch-%d\"", f.seq)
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
		if strictPatchFakeResource(path) && f.fault == "baseline-invalid" || strictPatchFakeResource(path) && f.fault == "secondary-baseline-invalid" && strings.HasSuffix(path, "/secondary.json") || strictPatchFakeResource(path) && f.fault == "readback-invalid-json" && node.patched {
			body = []byte("not-json")
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		if f.fault != "no-etag" && node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
		f.writeDiscoveryHeaders(w, path, r.Method)
		node.gets++
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PATCH":
		node := f.nodes[path]
		if node == nil || !strictPatchFakeResource(path) {
			w.WriteHeader(404)
			return
		}
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		kind = strings.ToLower(kind)
		if f.fault == "merge-refused" && kind == "application/merge-patch+json" || f.fault == "json-refused" && kind == "application/json-patch+json" {
			w.WriteHeader(415)
			return
		}
		if ifMatch := r.Header.Get("If-Match"); ifMatch != "" && ifMatch != node.etag {
			w.WriteHeader(412)
			return
		}
		unchanged := f.fault == "merge-unchanged" && kind == "application/merge-patch+json" || f.fault == "json-unchanged" && kind == "application/json-patch+json"
		if !unchanged {
			if err := f.strictPatchFakeApply(node, kind, payload); err != nil {
				w.WriteHeader(400)
				return
			}
			f.seq++
			node.etag = fmt.Sprintf("\"patch-%d\"", f.seq)
			node.patched = true
		}
		status := 204
		if f.fault == "success-200" {
			status = 200
		}
		if f.fault != "no-etag" {
			etag := node.etag
			if f.fault == "wrong-response-etag" {
				etag = `"stale"`
			}
			w.Header().Set("ETag", etag)
		}
		if f.fault == "wrong-content-location" {
			w.Header().Set("Content-Location", "http://"+r.Host+"/dav/unrelated.txt")
		} else if strictPatchFakePrimary(path) {
			w.Header().Set("Content-Location", path)
		} else {
			w.Header().Set("Content-Location", "http://"+r.Host+path)
		}
		f.writeDiscoveryHeaders(w, path, r.Method)
		w.WriteHeader(status)
	case "PROPFIND":
		f.writePropfind(w, r, path)
	case "DELETE":
		if strings.Contains(path, "col-19b-12") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-12") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictPatchFormatsFake) snapshot() strictPatchFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictPatchFakeCounters{total: len(f.requests)}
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
	return strictPatchFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
