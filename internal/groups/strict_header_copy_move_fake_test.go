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
)

type strictHeaderFakeNode struct {
	collection bool
	body       []byte
	props      map[string]string
	revision   int64
}

type strictHeaderFakeRequest struct {
	method           string
	path             string
	overwrite        string
	depth            string
	overwritePresent bool
	depthPresent     bool
}

type strictHeaderFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	copy      int
	move      int
	delete    int
}

type strictHeaderFakeSnapshot struct {
	counters strictHeaderFakeCounters
	nodes    int
	baseline bool
}

type strictHeaderCopyMoveFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictHeaderFakeNode
	requests []strictHeaderFakeRequest
	revision int64
	fault    string
	baseline *strictHeaderFakeNode
}

func strictHeaderFakeClone(node *strictHeaderFakeNode) *strictHeaderFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.props = map[string]string{}
	for key, value := range node.props {
		clone.props[key] = value
	}
	return &clone
}

func newStrictHeaderCopyMoveFake(fault string) *strictHeaderCopyMoveFake {
	baseline := &strictHeaderFakeNode{body: []byte("untouched"), props: map[string]string{"marker": "untouched"}, revision: 1}
	return &strictHeaderCopyMoveFake{
		nodes: map[string]*strictHeaderFakeNode{
			"/dav":               {collection: true, props: map[string]string{}, revision: 1},
			"/dav/unrelated.txt": baseline,
		},
		revision: 1,
		fault:    fault,
		baseline: strictHeaderFakeClone(baseline),
	}
}

func strictHeaderFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictHeaderFakeParent(path string) string {
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func strictHeaderFakeHeader(r *http.Request, name string) (string, bool) {
	values, present := r.Header[http.CanonicalHeaderKey(name)]
	if !present {
		return "", false
	}
	if len(values) == 0 {
		return "", true
	}
	return values[0], true
}

func (f *strictHeaderCopyMoveFake) deletePath(path string) {
	for candidate := range f.nodes {
		if candidate == path || strings.HasPrefix(candidate, path+"/") {
			delete(f.nodes, candidate)
		}
	}
}

func (f *strictHeaderFakeNode) etag() string {
	return fmt.Sprintf("\"header-%d\"", f.revision)
}

func (f *strictHeaderCopyMoveFake) reject(w http.ResponseWriter, source, destination string) {
	node := f.nodes[source]
	switch f.fault {
	case "source-body-mutated":
		if node != nil {
			f.revision++
			node.body = []byte("mutated-source")
			node.revision = f.revision
		}
	case "source-removed":
		f.deletePath(source)
	case "destination-created":
		if _, exists := f.nodes[destination]; !exists && node != nil {
			clone := strictHeaderFakeClone(node)
			f.revision++
			clone.revision = f.revision
			clone.body = []byte("unexpected-destination")
			f.nodes[destination] = clone
		}
	case "destination-mutated":
		if _, exists := f.nodes[destination]; exists && node != nil {
			clone := strictHeaderFakeClone(node)
			f.revision++
			clone.revision = f.revision
			clone.body = []byte("unexpected-destination")
			f.nodes[destination] = clone
		}
	case "property-mutated":
		if node != nil {
			node.props["marker"] = "mutated-marker"
		}
	case "namespace-mutated":
		parent := strictHeaderFakeParent(source)
		f.revision++
		f.nodes[parent+"/unexpected.txt"] = &strictHeaderFakeNode{body: []byte("unexpected"), props: map[string]string{}, revision: f.revision}
	}
	if f.fault == "alternate-status" {
		w.WriteHeader(403)
		return
	}
	w.WriteHeader(400)
}

func (f *strictHeaderCopyMoveFake) copyMove(w http.ResponseWriter, r *http.Request, source, destination string) {
	node := f.nodes[source]
	if node == nil {
		w.WriteHeader(404)
		return
	}
	overwrite, overwritePresent := strictHeaderFakeHeader(r, "Overwrite")
	if overwritePresent && overwrite != "T" && overwrite != "F" && f.fault != "accept-invalid-overwrite" {
		f.reject(w, source, destination)
		return
	}
	_, destinationExists := f.nodes[destination]
	if overwritePresent && overwrite == "F" && destinationExists {
		w.WriteHeader(412)
		return
	}
	depth, depthPresent := strictHeaderFakeHeader(r, "Depth")
	effectiveDepth := depth
	if !node.collection {
		if depthPresent && f.fault == "reject-noncollection-depth" {
			f.reject(w, source, destination)
			return
		}
		effectiveDepth = ""
	} else if r.Method == "COPY" {
		if !depthPresent {
			effectiveDepth = "infinity"
		}
		if depthPresent && depth != "0" && depth != "infinity" && f.fault != "accept-invalid-copy-depth" {
			f.reject(w, source, destination)
			return
		}
		if f.fault == "reject-valid-copy-zero" && depthPresent && depth == "0" || f.fault == "reject-valid-copy-infinity" && depthPresent && depth == "infinity" {
			f.reject(w, source, destination)
			return
		}
		if f.fault == "accept-invalid-copy-depth" && depthPresent && depth != "0" && depth != "infinity" {
			effectiveDepth = "infinity"
		}
	} else {
		if !depthPresent {
			effectiveDepth = "infinity"
		}
		if depthPresent && depth != "infinity" && f.fault != "accept-invalid-move-depth" {
			f.reject(w, source, destination)
			return
		}
		if f.fault == "reject-valid-move-infinity" && depthPresent && depth == "infinity" {
			f.reject(w, source, destination)
			return
		}
	}
	paths := []string{source}
	if node.collection && effectiveDepth == "infinity" {
		for candidate := range f.nodes {
			if candidate != source && strings.HasPrefix(candidate, source+"/") {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
	}
	if destinationExists {
		f.deletePath(destination)
	}
	type mapping struct {
		source      string
		destination string
	}
	mappings := []mapping{}
	for _, path := range paths {
		current := f.nodes[path]
		if current == nil {
			continue
		}
		target := destination + strings.TrimPrefix(path, source)
		clone := strictHeaderFakeClone(current)
		if r.Method == "COPY" {
			f.revision++
			clone.revision = f.revision
		}
		f.nodes[target] = clone
		mappings = append(mappings, mapping{source: path, destination: target})
	}
	if r.Method == "MOVE" {
		for _, mapping := range mappings {
			delete(f.nodes, mapping.source)
		}
	}
	if destinationExists {
		w.WriteHeader(204)
		return
	}
	w.WriteHeader(201)
}

func (f *strictHeaderCopyMoveFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
		if _, ok := current.props["marker"]; !ok {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
		}
		_, _ = fmt.Fprint(w, `</D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictHeaderCopyMoveFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strictHeaderFakePath(r.URL.Path)
	overwrite, overwritePresent := strictHeaderFakeHeader(r, "Overwrite")
	depth, depthPresent := strictHeaderFakeHeader(r, "Depth")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictHeaderFakeRequest{
		method: r.Method, path: path, overwrite: overwrite, depth: depth,
		overwritePresent: overwritePresent, depthPresent: depthPresent,
	})
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-4") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.revision++
		f.nodes[path] = &strictHeaderFakeNode{collection: true, props: map[string]string{}, revision: f.revision}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = &strictHeaderFakeNode{props: map[string]string{}}
			f.nodes[path] = node
			status = 201
		}
		if node.collection {
			w.WriteHeader(405)
			return
		}
		f.revision++
		node.body = append([]byte(nil), body...)
		node.revision = f.revision
		w.WriteHeader(status)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("ETag", node.etag())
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
		marker := strictXMLFirst(prop, testNamespace, "marker")
		if marker != nil {
			node.props["marker"] = strictXMLText(marker)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "COPY", "MOVE":
		destinationURL, err := url.Parse(r.Header.Get("Destination"))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		f.copyMove(w, r, path, strictHeaderFakePath(destinationURL.Path))
	case "DELETE":
		if strings.Contains(path, "col-19b-4") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-4") && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(204)
			return
		}
		if f.nodes[path] == nil {
			w.WriteHeader(404)
			return
		}
		f.deletePath(path)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictHeaderCopyMoveFake) snapshot() strictHeaderFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictHeaderFakeCounters{total: len(f.requests)}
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
	return strictHeaderFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
