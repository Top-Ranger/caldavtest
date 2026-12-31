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

type strictExtendedMKCOLInvalidNode struct {
	body        []byte
	contentType string
	marker      string
	collection  bool
}

type strictExtendedMKCOLInvalidRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

type strictExtendedMKCOLInvalidCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	delete    int
}

type strictExtendedMKCOLInvalidSnapshot struct {
	counters strictExtendedMKCOLInvalidCounters
	nodes    int
	baseline bool
}

type strictExtendedMKCOLInvalidFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictExtendedMKCOLInvalidNode
	requests []strictExtendedMKCOLInvalidRequest
	fault    string
	baseline *strictExtendedMKCOLInvalidNode
}

func newStrictExtendedMKCOLInvalidFake(fault string) *strictExtendedMKCOLInvalidFake {
	baseline := &strictExtendedMKCOLInvalidNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched"}
	clone := *baseline
	clone.body = append([]byte(nil), baseline.body...)
	return &strictExtendedMKCOLInvalidFake{
		nodes: map[string]*strictExtendedMKCOLInvalidNode{
			"/dav":               {collection: true},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: &clone,
	}
}

func strictExtendedMKCOLInvalidPath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictExtendedMKCOLInvalidProfileName(path string) string {
	for _, profile := range strictExtendedMKCOLInvalidProfiles() {
		if strings.HasSuffix(path, "/"+profile.name) {
			return profile.name
		}
	}
	return ""
}

func strictExtendedMKCOLInvalidControl(path string) bool {
	return strings.Contains(path, "col-19b-15") && strings.HasSuffix(path, "/control")
}

func strictExtendedMKCOLInvalidFinalCleanupPath(path string) bool {
	return strings.Contains(path, "col-19b-15") && strictExtendedMKCOLInvalidProfileName(path) == ""
}

func (f *strictExtendedMKCOLInvalidFake) invalidStatus(name string) int {
	if f.fault == "status-507" {
		return 507
	}
	if f.fault == "alternate-status" {
		switch name {
		case "malformed-truncated":
			return 403
		case "malformed-multiple-roots":
			return 422
		case "wrong-root-dav":
			return 409
		default:
			return 400
		}
	}
	if strings.HasPrefix(name, "wrong-root-") {
		return 415
	}
	return 400
}

func (f *strictExtendedMKCOLInvalidFake) serveControl(w http.ResponseWriter, path string, payload []byte) {
	switch f.fault {
	case "control-refused":
		w.WriteHeader(403)
		return
	case "control-media":
		w.WriteHeader(415)
		return
	case "control-property-refused":
		w.WriteHeader(422)
		return
	case "control-status-400":
		w.WriteHeader(400)
		return
	case "control-status-204":
		w.WriteHeader(204)
		return
	}
	root, err := strictParseXML(payload)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" || strictXMLDescendant(root, davNamespace, "collection") == nil {
		w.WriteHeader(400)
		return
	}
	f.nodes[path] = &strictExtendedMKCOLInvalidNode{collection: true}
	w.WriteHeader(201)
}

func (f *strictExtendedMKCOLInvalidFake) serveInvalid(w http.ResponseWriter, path, name string) {
	status := f.invalidStatus(name)
	switch f.fault {
	case "status-accepted":
		if name == "malformed-truncated" {
			status = 201
		}
	case "wrong-root-accepted":
		if name == "wrong-root-dav" {
			status = 201
		}
	case "namespace-root-accepted":
		if name == "wrong-root-namespace" {
			status = 201
		}
	case "redirect-status":
		if name == "malformed-multiple-roots" {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(302)
			return
		}
	case "malformed-residual":
		if name == "malformed-truncated" {
			f.nodes[path] = &strictExtendedMKCOLInvalidNode{collection: true, marker: "partial"}
		}
	case "wrong-root-residual":
		if name == "wrong-root-namespace" {
			f.nodes[path] = &strictExtendedMKCOLInvalidNode{marker: "partial"}
		}
	case "sentinel-mutated":
		if name == "wrong-root-namespace" {
			sentinel := strings.TrimSuffix(path, "/"+name) + "/sentinel.txt"
			if node := f.nodes[sentinel]; node != nil {
				node.body = []byte("mutated")
				node.marker = "mutated"
			}
		}
	}
	w.WriteHeader(status)
}

func (f *strictExtendedMKCOLInvalidFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
	status := 207
	if f.fault == "control-readback" && strictExtendedMKCOLInvalidControl(path) {
		status = 200
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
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
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictExtendedMKCOLInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLInvalidPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictExtendedMKCOLInvalidRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if strings.Contains(path, "col-19b-15") && f.fault == "options-refused" {
			w.WriteHeader(405)
			return
		}
		w.Header().Set("DAV", "1, 2, extended-mkcol")
		if f.fault == "token-missing" {
			w.Header().Set("DAV", "1, 2")
		}
		w.Header().Set("Allow", "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH")
		w.WriteHeader(200)
	case "MKCOL":
		if len(payload) == 0 && strings.Contains(path, "col-19b-15") {
			if f.fault == "root-mkcol-refused" {
				w.WriteHeader(403)
				return
			}
			if f.nodes[path] != nil {
				w.WriteHeader(405)
				return
			}
			f.nodes[path] = &strictExtendedMKCOLInvalidNode{collection: true}
			w.WriteHeader(201)
			return
		}
		if strictExtendedMKCOLInvalidControl(path) {
			f.serveControl(w, path, payload)
			return
		}
		if name := strictExtendedMKCOLInvalidProfileName(path); name != "" {
			f.serveInvalid(w, path, name)
			return
		}
		w.WriteHeader(405)
	case "PUT":
		if strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = &strictExtendedMKCOLInvalidNode{}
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
	case "DELETE":
		if strictExtendedMKCOLInvalidFinalCleanupPath(path) && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strictExtendedMKCOLInvalidFinalCleanupPath(path) && f.fault == "cleanup-hidden-residual" {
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

func (f *strictExtendedMKCOLInvalidFake) snapshot() strictExtendedMKCOLInvalidSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictExtendedMKCOLInvalidCounters{total: len(f.requests)}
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
	return strictExtendedMKCOLInvalidSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
