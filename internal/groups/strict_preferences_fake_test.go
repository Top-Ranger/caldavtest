package groups

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type strictPreferFakeNode struct {
	collection   bool
	body         []byte
	contentType  string
	props        map[string]string
	etag         string
	lastModified time.Time
}

type strictPreferFakeRequest struct {
	method       string
	path         string
	preferValues []string
}

type strictPreferFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	delete    int
}

type strictPreferFakeSnapshot struct {
	counters strictPreferFakeCounters
	nodes    int
	baseline bool
}

type strictPreferencesFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictPreferFakeNode
	requests []strictPreferFakeRequest
	seq      uint64
	fault    string
	baseline *strictPreferFakeNode
}

func strictPreferFakeClone(node *strictPreferFakeNode) *strictPreferFakeNode {
	clone := *node
	clone.body = append([]byte(nil), node.body...)
	clone.props = map[string]string{}
	for key, value := range node.props {
		clone.props[key] = value
	}
	return &clone
}

func newStrictPreferencesFake(fault string) *strictPreferencesFake {
	baseline := &strictPreferFakeNode{
		body: []byte("untouched"), contentType: "text/plain", props: map[string]string{"marker": "untouched"},
		etag: `"untouched"`, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	return &strictPreferencesFake{
		nodes: map[string]*strictPreferFakeNode{
			"/dav":               {collection: true, props: map[string]string{}, lastModified: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictPreferFakeClone(baseline),
	}
}

func strictPreferFakePath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictPreferFakePreferences(values []string) []strictPreferPreference {
	var preferences []strictPreferPreference
	for _, line := range values {
		for _, item := range strings.Split(line, ",") {
			parts := strings.SplitN(strings.TrimSpace(item), "=", 2)
			preference := strictPreferPreference{name: strings.ToLower(strings.TrimSpace(parts[0]))}
			if len(parts) == 2 {
				preference.value = strings.TrimSpace(parts[1])
				if unquoted, err := strconv.Unquote(preference.value); err == nil {
					preference.value = unquoted
				}
			}
			preferences = append(preferences, preference)
		}
	}
	return preferences
}

func (f *strictPreferencesFake) applyPUT(path string, payload []byte, contentType string) int {
	node := f.nodes[path]
	status := 204
	if node == nil {
		node = &strictPreferFakeNode{props: map[string]string{}}
		f.nodes[path] = node
		status = 201
	}
	f.seq++
	node.body = append([]byte(nil), payload...)
	node.contentType = contentType
	node.etag = fmt.Sprintf("\"prefer-%d\"", f.seq)
	node.lastModified = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	return status
}

func (f *strictPreferencesFake) writeGET(w http.ResponseWriter, path string, node *strictPreferFakeNode) {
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

func (f *strictPreferencesFake) matchesFault(path string, values []string) bool {
	if len(values) == 0 {
		return false
	}
	if f.fault == "unknown-not-stored" {
		return strings.Contains(path, "/unknown-only.txt")
	}
	if f.fault == "representation-mismatch" {
		joined := strings.Join(values, ",")
		return strings.Contains(path, "/support-representation.txt") && strings.Contains(joined, "return=")
	}
	if !strings.Contains(path, "/"+f.fault+".txt") {
		return false
	}
	if strings.HasPrefix(f.fault, "support-") || f.fault == "representation-mismatch" {
		joined := strings.Join(values, ",")
		return strings.Contains(joined, "return=") || strings.Contains(joined, "RETURN=")
	}
	return true
}

func (f *strictPreferencesFake) put(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	values := r.Header.Values("Prefer")
	if f.fault == "unknown-only" && f.matchesFault(path, values) {
		w.WriteHeader(400)
		return
	}
	if f.fault == "unknown-not-stored" && f.matchesFault(path, values) {
		w.WriteHeader(204)
		return
	}
	status := f.applyPUT(path, payload, r.Header.Get("Content-Type"))
	node := f.nodes[path]
	preferences := strictPreferFakePreferences(values)
	var honored *strictPreferPreference
	if f.fault != "ignore-preferences" {
		for index := range preferences {
			preference := &preferences[index]
			if preference.name != "return" || preference.value != "minimal" && preference.value != "representation" {
				continue
			}
			if f.fault == "duplicate-case-value" && f.matchesFault(path, values) && preference.value == "MINIMAL" {
				honored = preference
				continue
			}
			if preference.value != "MINIMAL" {
				if honored == nil || f.fault == "later-duplicate" {
					honored = preference
				}
			}
		}
	}
	if f.fault == "duplicate-case-value" && f.matchesFault(path, values) {
		for index := range preferences {
			if preferences[index].value == "MINIMAL" {
				honored = &preferences[index]
			}
		}
	}
	kind := "minimal"
	if honored != nil {
		kind = honored.value
	} else if f.fault == "default-representation" {
		kind = "representation"
	}
	if f.fault == "duplicate-case-value" && f.matchesFault(path, values) {
		kind = "representation"
	}
	if f.fault == "support-minimal" && f.matchesFault(path, values) {
		kind = "representation"
	}
	if f.fault == "support-representation" && f.matchesFault(path, values) {
		kind = "minimal"
	}
	if f.fault == "representation-mismatch" && f.matchesFault(path, values) {
		kind = "representation"
	}
	if f.fault != "no-vary" && f.fault != "ignore-preferences" {
		if f.fault == "vary-star" {
			w.Header().Set("Vary", "*")
		} else if f.fault != "no-vary-without-prefer" || len(values) > 0 {
			w.Header().Set("Vary", "Prefer")
		}
	}
	if f.fault == "duplicate-lines-representation" && f.matchesFault(path, values) {
		w.Header().Del("Vary")
	}
	if kind == "representation" {
		w.Header().Set("Content-Type", node.contentType)
	}
	if honored != nil && f.fault != "no-applied-header" {
		w.Header().Set("Preference-Applied", "return="+honored.value)
	}
	if f.fault == "unknown-reported" && strings.Contains(strings.Join(values, ","), "caldavtest-unknown") {
		w.Header().Add("Preference-Applied", "caldavtest-unknown")
	}
	switch f.fault {
	case "support-minimal":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=minimal")
		}
	case "support-representation", "representation-mismatch":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=representation")
		}
	case "duplicate-minimal-first":
		if f.matchesFault(path, values) {
			w.Header().Add("Preference-Applied", "return=representation")
		}
	case "duplicate-representation-first":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=minimal")
		}
	case "duplicate-lines-minimal":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=minimal; foo=bar")
		}
	case "duplicate-case-name":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=MINIMAL")
		}
	case "duplicate-case-value":
		if f.matchesFault(path, values) {
			w.Header().Set("Preference-Applied", "return=MINIMAL")
		}
	}
	if kind == "representation" && status == 204 {
		status = 200
	}
	w.WriteHeader(status)
	if kind == "representation" {
		if f.fault == "representation-mismatch" && f.matchesFault(path, values) {
			_, _ = w.Write([]byte("wrong"))
		} else {
			_, _ = w.Write(node.body)
		}
	}
}

func (f *strictPreferencesFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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

func (f *strictPreferencesFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictPreferFakePath(r.URL.Path)
	values := r.Header.Values("Prefer")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictPreferFakeRequest{method: r.Method, path: path, preferValues: append([]string(nil), values...)})
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" && strings.HasSuffix(path, "col-19b-10") {
			w.WriteHeader(403)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.seq++
		f.nodes[path] = &strictPreferFakeNode{collection: true, props: map[string]string{}, lastModified: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "put-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(403)
			return
		}
		f.put(w, r, path, payload)
	case "GET":
		f.writeGET(w, path, f.nodes[path])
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
		if strings.Contains(path, "col-19b-10") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-10") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictPreferencesFake) snapshot() strictPreferFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictPreferFakeCounters{total: len(f.requests)}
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
	return strictPreferFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
