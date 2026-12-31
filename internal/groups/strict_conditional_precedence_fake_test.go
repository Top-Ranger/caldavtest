package groups

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

type strictPrecedenceFakeNode struct {
	collection   bool
	body         []byte
	contentType  string
	props        map[string]string
	etag         string
	lastModified time.Time
}

type strictPrecedenceFakeRequest struct {
	method      string
	path        string
	conditional bool
}

type strictPrecedenceFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	head      int
	propfind  int
	proppatch int
	delete    int
	post      int
	options   int
}

type strictPrecedenceFakeSnapshot struct {
	counters strictPrecedenceFakeCounters
	nodes    int
	baseline bool
}

type strictConditionalPrecedenceFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictPrecedenceFakeNode
	requests []strictPrecedenceFakeRequest
	seq      uint64
	fault    string
	baseline *strictPrecedenceFakeNode
}

func strictPrecedenceFakeClone(node *strictPrecedenceFakeNode) *strictPrecedenceFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.props = map[string]string{}
	for key, value := range node.props {
		clone.props[key] = value
	}
	return &clone
}

func newStrictConditionalPrecedenceFake(fault string) *strictConditionalPrecedenceFake {
	baseline := &strictPrecedenceFakeNode{
		body: []byte("untouched"), contentType: "text/plain", props: map[string]string{"marker": "untouched"},
		etag: `"untouched"`, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	return &strictConditionalPrecedenceFake{
		nodes: map[string]*strictPrecedenceFakeNode{
			"/dav":               {collection: true, props: map[string]string{}, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictPrecedenceFakeClone(baseline),
	}
}

func strictPrecedenceFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictPrecedenceFakeDate() time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

func strictPrecedenceFakeHeader(r *http.Request, name string) (string, bool) {
	values, present := r.Header[http.CanonicalHeaderKey(name)]
	if !present {
		return "", false
	}
	if len(values) == 0 {
		return "", true
	}
	return values[0], true
}

func strictPrecedenceFakeConditional(r *http.Request) bool {
	for _, name := range []string{"If-Match", "If-Unmodified-Since", "If-None-Match", "If-Modified-Since", "If-Range", "Range"} {
		if _, present := strictPrecedenceFakeHeader(r, name); present {
			return true
		}
	}
	return false
}

func strictPrecedenceFakeStrongEqual(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" || strings.HasPrefix(left, "W/") || strings.HasPrefix(right, "W/") {
		return false
	}
	return strictAlreadyOpaqueETag(left) == strictAlreadyOpaqueETag(right)
}

func strictPrecedenceFakeWeakEqual(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" {
		return false
	}
	return strictAlreadyOpaqueETag(left) == strictAlreadyOpaqueETag(right)
}

func (f *strictConditionalPrecedenceFake) applyPUT(path string, payload []byte, contentType string) int {
	node := f.nodes[path]
	status := 204
	if node == nil {
		node = &strictPrecedenceFakeNode{props: map[string]string{}}
		f.nodes[path] = node
		status = 201
	}
	f.seq++
	node.body = append([]byte(nil), payload...)
	node.contentType = contentType
	node.etag = fmt.Sprintf("\"precedence-%d\"", f.seq)
	node.lastModified = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	return status
}

func (f *strictConditionalPrecedenceFake) applyDELETE(path string) {
	for candidate := range f.nodes {
		if candidate == path || strings.HasPrefix(candidate, path+"/") {
			delete(f.nodes, candidate)
		}
	}
}

func (f *strictConditionalPrecedenceFake) writeEntityHeaders(w http.ResponseWriter, path string, node *strictPrecedenceFakeNode) {
	if node == nil {
		return
	}
	w.Header().Set("Date", strictPrecedenceFakeDate().Format(http.TimeFormat))
	if node.contentType != "" {
		w.Header().Set("Content-Type", node.contentType)
	}
	hideETag := f.fault == "no-etag" || f.fault == "no-validators" || strings.Contains(path, "if-range-date-")
	if !hideETag && node.etag != "" {
		w.Header().Set("ETag", node.etag)
	}
	if f.fault != "no-lastmodified" && f.fault != "no-validators" && !node.lastModified.IsZero() {
		w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
	}
}

func (f *strictConditionalPrecedenceFake) writeFull(w http.ResponseWriter, r *http.Request, path string, node *strictPrecedenceFakeNode, status int) {
	f.writeEntityHeaders(w, path, node)
	w.WriteHeader(status)
	if r.Method == "GET" && status == 200 && node != nil {
		_, _ = w.Write(node.body)
	}
}

func (f *strictConditionalPrecedenceFake) writeRange(w http.ResponseWriter, r *http.Request, path string, node *strictPrecedenceFakeNode) {
	f.writeEntityHeaders(w, path, node)
	w.Header().Set("Content-Range", "bytes 2-5/16")
	w.WriteHeader(206)
	if r.Method == "GET" && node != nil && len(node.body) >= 6 {
		_, _ = w.Write(node.body[2:6])
	}
}

func (f *strictConditionalPrecedenceFake) ifRangeMatch(r *http.Request, path string, node *strictPrecedenceFakeNode) bool {
	value, _ := strictPrecedenceFakeHeader(r, "If-Range")
	if strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "W/") {
		return strictPrecedenceFakeStrongEqual(value, node.etag)
	}
	date, err := http.ParseTime(value)
	return err == nil && date.Equal(node.lastModified) && strictPrecedenceFakeDate().Sub(node.lastModified) >= 60*time.Second
}

func (f *strictConditionalPrecedenceFake) alreadyFinal(r *http.Request, node *strictPrecedenceFakeNode, payload []byte) bool {
	return r.Method == "PUT" && node != nil && string(node.body) == string(payload) && node.contentType == r.Header.Get("Content-Type")
}

func (f *strictConditionalPrecedenceFake) falseLostUpdate(w http.ResponseWriter, r *http.Request, path string, node *strictPrecedenceFakeNode, payload []byte) {
	if f.alreadyFinal(r, node, payload) {
		if f.fault == "exceptions-412" {
			w.WriteHeader(412)
			return
		}
		w.WriteHeader(204)
		return
	}
	w.WriteHeader(412)
}

func (f *strictConditionalPrecedenceFake) evaluate(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	node := f.nodes[path]
	if r.Method == "OPTIONS" {
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, DELETE, MKCOL, PROPFIND, PROPPATCH")
		w.WriteHeader(200)
		return
	}
	if r.Method == "POST" {
		w.WriteHeader(405)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD" || r.Method == "DELETE") && node == nil {
		w.WriteHeader(404)
		return
	}
	if match, present := strictPrecedenceFakeHeader(r, "If-Match"); present {
		matched := false
		if match == "*" {
			matched = node != nil
		} else if node != nil {
			for _, candidate := range strings.Split(match, ",") {
				if strictPrecedenceFakeStrongEqual(candidate, node.etag) {
					matched = true
				}
			}
		}
		if !matched {
			f.falseLostUpdate(w, r, path, node, payload)
			return
		}
	} else if value, present := strictPrecedenceFakeHeader(r, "If-Unmodified-Since"); present {
		date, err := http.ParseTime(value)
		if err == nil && node != nil && node.lastModified.After(date) {
			f.falseLostUpdate(w, r, path, node, payload)
			return
		}
	}
	if value, present := strictPrecedenceFakeHeader(r, "If-None-Match"); present {
		matched := false
		if value == "*" {
			matched = node != nil
		} else if node != nil {
			for _, candidate := range strings.Split(value, ",") {
				if strictPrecedenceFakeWeakEqual(candidate, node.etag) {
					matched = true
				}
			}
		}
		if matched {
			if r.Method == "GET" || r.Method == "HEAD" {
				w.WriteHeader(304)
			} else {
				w.WriteHeader(412)
			}
			return
		}
	} else if r.Method == "GET" || r.Method == "HEAD" {
		if value, present := strictPrecedenceFakeHeader(r, "If-Modified-Since"); present {
			date, err := http.ParseTime(value)
			if err == nil && node != nil && !node.lastModified.After(date) {
				if f.fault == "ims-200" {
					f.writeFull(w, r, path, node, 200)
				} else {
					w.WriteHeader(304)
				}
				return
			}
		}
	}
	if r.Method == "GET" {
		_, rangePresent := strictPrecedenceFakeHeader(r, "Range")
		_, ifRangePresent := strictPrecedenceFakeHeader(r, "If-Range")
		if rangePresent && node != nil {
			if !ifRangePresent || f.ifRangeMatch(r, path, node) {
				if f.fault != "range-ignored" {
					f.writeRange(w, r, path, node)
					return
				}
			}
		}
	}
	switch r.Method {
	case "GET", "HEAD":
		f.writeFull(w, r, path, node, 200)
	case "PUT":
		status := f.applyPUT(path, payload, r.Header.Get("Content-Type"))
		w.WriteHeader(status)
	case "DELETE":
		f.applyDELETE(path)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictConditionalPrecedenceFake) matchesFault(path string) bool {
	return f.fault != "" && strings.Contains(path, "/"+f.fault+".txt")
}

func (f *strictConditionalPrecedenceFake) faultResponse(w http.ResponseWriter, r *http.Request, path string, payload []byte) bool {
	if !f.matchesFault(path) || !strictPrecedenceFakeConditional(r) {
		return false
	}
	node := f.nodes[path]
	switch f.fault {
	case "ius-false-put", "precedence-match-false-stops", "precedence-inm-false-put":
		f.applyPUT(path, payload, r.Header.Get("Content-Type"))
		w.WriteHeader(204)
	case "ius-false-delete":
		f.applyDELETE(path)
		w.WriteHeader(204)
	case "ius-false-get", "precedence-ius-false-stops-get":
		f.writeFull(w, r, path, node, 200)
	case "ius-false-head", "precedence-inm-false-head":
		f.writeFull(w, r, path, node, 200)
	case "ius-true-exact-put", "ius-invalid-put", "ims-ignored-put", "ims-ignored-delete", "precedence-match-true-skips-ius", "ims-false-equal-get", "ims-false-equal-head":
		w.WriteHeader(412)
	case "ims-invalid-get", "ims-invalid-head", "precedence-inm-true-skips-ims-if-range":
		w.WriteHeader(304)
	case "if-range-strong", "if-range-date-match", "precedence-ims-true-if-range":
		w.WriteHeader(304)
	case "if-range-weak", "if-range-stale", "if-range-without-range", "if-range-head", "if-range-date-stale", "precedence-inm-false-stops-if-range", "precedence-ims-false-stops-if-range":
		f.writeRange(w, r, path, node)
	case "precedence-ius-true-inm-false", "precedence-inm-false-get":
		f.writeFull(w, r, path, node, 200)
	case "precedence-match-exception":
		w.Header().Set("ETag", node.etag)
		w.WriteHeader(204)
	case "precedence-ius-exception":
		w.Header().Set("Last-Modified", node.lastModified.UTC().Format(http.TimeFormat))
		w.WriteHeader(204)
	case "normal-missing-get", "normal-unsupported-post", "normal-options":
		w.WriteHeader(412)
	default:
		return false
	}
	return true
}

func (f *strictConditionalPrecedenceFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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

func (f *strictConditionalPrecedenceFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictPrecedenceFakePath(r.URL.Path)
	conditional := strictPrecedenceFakeConditional(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictPrecedenceFakeRequest{method: r.Method, path: path, conditional: conditional})
	if f.faultResponse(w, r, path, payload) {
		return
	}
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-9") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictPrecedenceFakeNode{collection: true, props: map[string]string{}, lastModified: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)}
		w.WriteHeader(201)
	case "PROPFIND":
		f.writePropfind(w, r, path)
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
		set := strictXMLDescendant(root, davNamespace, "set")
		prop := strictXMLFirst(set, davNamespace, "prop")
		marker := strictXMLFirst(prop, testNamespace, "marker")
		if marker != nil {
			node.props["marker"] = strictXMLText(marker)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "DELETE":
		if strings.Contains(path, "col-19b-9") && !conditional && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-9") && !conditional && f.fault == "cleanup-hidden-residual" {
			w.WriteHeader(204)
			return
		}
		if conditional {
			f.evaluate(w, r, path, payload)
			return
		}
		if f.nodes[path] == nil {
			w.WriteHeader(404)
			return
		}
		f.applyDELETE(path)
		w.WriteHeader(204)
	default:
		if f.fault == "put-refused" && r.Method == "PUT" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		if conditional {
			f.evaluate(w, r, path, payload)
			return
		}
		switch r.Method {
		case "PUT":
			status := f.applyPUT(path, payload, r.Header.Get("Content-Type"))
			w.WriteHeader(status)
		case "GET", "HEAD":
			if f.nodes[path] == nil {
				w.WriteHeader(404)
				return
			}
			f.writeFull(w, r, path, f.nodes[path], 200)
		default:
			f.evaluate(w, r, path, payload)
		}
	}
}

func (f *strictConditionalPrecedenceFake) snapshot() strictPrecedenceFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictPrecedenceFakeCounters{total: len(f.requests)}
	for _, request := range f.requests {
		switch request.method {
		case "MKCOL":
			counters.mkcol++
		case "PUT":
			counters.put++
		case "GET":
			counters.get++
		case "HEAD":
			counters.head++
		case "PROPFIND":
			counters.propfind++
		case "PROPPATCH":
			counters.proppatch++
		case "DELETE":
			counters.delete++
		case "POST":
			counters.post++
		case "OPTIONS":
			counters.options++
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
	return strictPrecedenceFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
