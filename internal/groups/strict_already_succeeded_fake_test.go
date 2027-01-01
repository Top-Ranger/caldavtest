package groups

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

type strictAlreadyFakeNode struct {
	collection      bool
	body            []byte
	contentType     string
	props           map[string]string
	etag            string
	lastModified    time.Time
	lastChange      uint64
	lastKind        string
	lastBody        []byte
	lastContentType string
	lastAgent       string
}

type strictAlreadyFakeRequest struct {
	method    string
	path      string
	family    string
	condition string
}

type strictAlreadyFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	delete    int
}

type strictAlreadyFakeSnapshot struct {
	counters                       strictAlreadyFakeCounters
	nodes                          int
	baseline                       bool
	duplicateValidatorResponses    int
	nonduplicateValidatorResponses int
}

type strictAlreadySucceededFake struct {
	mu                             sync.Mutex
	nodes                          map[string]*strictAlreadyFakeNode
	requests                       []strictAlreadyFakeRequest
	seq                            uint64
	fault                          string
	baseline                       *strictAlreadyFakeNode
	duplicateValidatorResponses    int
	nonduplicateValidatorResponses int
}

func strictAlreadyFakeClone(node *strictAlreadyFakeNode) *strictAlreadyFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.lastBody = append([]byte(nil), node.lastBody...)
	clone.props = map[string]string{}
	for key, value := range node.props {
		clone.props[key] = value
	}
	return &clone
}

func newStrictAlreadySucceededFake(fault string) *strictAlreadySucceededFake {
	baseline := &strictAlreadyFakeNode{
		body: []byte("untouched"), contentType: "text/plain", props: map[string]string{"marker": "untouched"},
		etag: `"untouched"`, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	return &strictAlreadySucceededFake{
		nodes: map[string]*strictAlreadyFakeNode{
			"/dav":               {collection: true, props: map[string]string{}, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictAlreadyFakeClone(baseline),
	}
}

func strictAlreadyFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictAlreadyFamilySlug(family string) string {
	if family == "If-Match" {
		return "if-match"
	}
	return "ius"
}

func strictAlreadyRequestHeader(r *http.Request, name string) (string, bool) {
	values, present := r.Header[http.CanonicalHeaderKey(name)]
	if !present {
		return "", false
	}
	if len(values) == 0 {
		return "", true
	}
	return values[0], true
}

func strictAlreadyStrongETagEqual(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if strings.HasPrefix(left, "W/") || strings.HasPrefix(right, "W/") {
		return false
	}
	return strictAlreadyOpaqueETag(left) == strictAlreadyOpaqueETag(right)
}

func (f *strictAlreadySucceededFake) condition(r *http.Request, node *strictAlreadyFakeNode) (string, bool, bool) {
	if value, present := strictAlreadyRequestHeader(r, "If-Match"); present {
		if value == "*" {
			return "If-Match", true, node == nil
		}
		if node == nil || node.etag == "" {
			return "If-Match", true, true
		}
		for _, candidate := range strings.Split(value, ",") {
			if strictAlreadyStrongETagEqual(candidate, node.etag) {
				return "If-Match", true, false
			}
		}
		return "If-Match", true, true
	}
	if value, present := strictAlreadyRequestHeader(r, "If-Unmodified-Since"); present {
		date, err := http.ParseTime(value)
		if err != nil || node == nil {
			return "If-Unmodified-Since", true, false
		}
		return "If-Unmodified-Since", true, node.lastModified.After(date)
	}
	return "", false, false
}

func (f *strictAlreadySucceededFake) applyPUT(path string, payload []byte, contentType string) (*strictAlreadyFakeNode, int) {
	node := f.nodes[path]
	status := 204
	if node == nil {
		node = &strictAlreadyFakeNode{props: map[string]string{}}
		f.nodes[path] = node
		status = 201
	}
	f.seq++
	node.body = append([]byte(nil), payload...)
	node.contentType = contentType
	node.etag = fmt.Sprintf("\"already-%d\"", f.seq)
	node.lastModified = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	node.lastChange = f.seq
	node.lastKind = "PUT"
	node.lastBody = append([]byte(nil), payload...)
	node.lastContentType = contentType
	node.lastAgent = "loopback"
	return node, status
}

func (f *strictAlreadySucceededFake) immediateDuplicate(node *strictAlreadyFakeNode, payload []byte, contentType string) bool {
	return node != nil && node.lastChange == f.seq && node.lastKind == "PUT" && node.lastAgent == "loopback" && bytes.Equal(node.lastBody, payload) && node.lastContentType == contentType
}

func (f *strictAlreadySucceededFake) conditionalPUT(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	node := f.nodes[path]
	family, present, falseCondition := f.condition(r, node)
	slug := strictAlreadyFamilySlug(family)
	contentType := r.Header.Get("Content-Type")
	if present && !falseCondition && f.fault == "true-control-refused-"+slug {
		w.WriteHeader(412)
		return
	}
	if !present || !falseCondition {
		_, status := f.applyPUT(path, payload, contentType)
		w.WriteHeader(status)
		return
	}
	finalExists := node != nil && bytes.Equal(node.body, payload) && node.contentType == contentType
	if !finalExists {
		if f.fault == "generic2xx-"+slug {
			_, _ = f.applyPUT(path, payload, contentType)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(412)
		return
	}
	if f.fault == "precondition-412" {
		w.WriteHeader(412)
		return
	}
	if f.fault == "exception-mutates-"+slug {
		f.seq++
		node.props["marker"] = "mutated"
		node.lastChange = f.seq
		node.lastKind = "FAULT"
		w.WriteHeader(204)
		return
	}
	immediate := f.immediateDuplicate(node, payload, contentType)
	if !immediate {
		switch f.fault {
		case "nonduplicate-etag-" + slug:
			w.Header().Set("ETag", node.etag)
			f.nonduplicateValidatorResponses++
		case "nonduplicate-lastmodified-" + slug:
			w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
			f.nonduplicateValidatorResponses++
		}
		w.WriteHeader(204)
		return
	}
	switch f.fault {
	case "duplicate-validators":
		w.Header().Set("ETag", node.etag)
		w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
		f.duplicateValidatorResponses++
	case "duplicate-stale-etag-" + slug:
		w.Header().Set("ETag", `"stale"`)
		f.duplicateValidatorResponses++
	case "duplicate-stale-lastmodified-" + slug:
		w.Header().Set("Last-Modified", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Format(http.TimeFormat))
		f.duplicateValidatorResponses++
	}
	w.WriteHeader(204)
}

func (f *strictAlreadySucceededFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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

func (f *strictAlreadySucceededFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictAlreadyFakePath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	family, present, _ := f.condition(r, f.nodes[path])
	condition := ""
	if present {
		condition = r.Header.Get(family)
	}
	f.requests = append(f.requests, strictAlreadyFakeRequest{method: r.Method, path: path, family: family, condition: condition})
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-7") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictAlreadyFakeNode{collection: true, props: map[string]string{}, lastModified: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second), lastChange: f.seq, lastKind: "MKCOL", lastAgent: "loopback"}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		if _, present, _ := f.condition(r, f.nodes[path]); present {
			f.conditionalPUT(w, r, path, payload)
			return
		}
		_, status := f.applyPUT(path, payload, r.Header.Get("Content-Type"))
		w.WriteHeader(status)
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", node.contentType)
		if f.fault != "no-etag" && f.fault != "no-validators" && node.etag != "" {
			w.Header().Set("ETag", node.etag)
		}
		if f.fault != "no-lastmodified" && f.fault != "no-validators" && !node.lastModified.IsZero() {
			w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
		}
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
		if f.fault == "marker-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat></D:response></D:multistatus>`)
			return
		}
		root, err := strictParseXML(payload)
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
		f.seq++
		node.lastChange = f.seq
		node.lastKind = "PROPPATCH"
		node.lastAgent = "loopback"
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "DELETE":
		if strings.Contains(path, "col-19b-7") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-7") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictAlreadySucceededFake) snapshot() strictAlreadyFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictAlreadyFakeCounters{total: len(f.requests)}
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
	return strictAlreadyFakeSnapshot{
		counters: counters, nodes: nodes, baseline: baseline,
		duplicateValidatorResponses: f.duplicateValidatorResponses, nonduplicateValidatorResponses: f.nonduplicateValidatorResponses,
	}
}
