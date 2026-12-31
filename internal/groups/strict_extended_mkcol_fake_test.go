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

type strictExtendedMKCOLNode struct {
	body           []byte
	contentType    string
	marker         string
	collection     bool
	displayname    string
	hasDisplayname bool
	order          string
	hasOrder       bool
	dead           bool
	deadAttr       string
	deadChild      string
}

type strictExtendedMKCOLRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

type strictExtendedMKCOLCounters struct {
	total     int
	options   int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	delete    int
}

type strictExtendedMKCOLSnapshot struct {
	counters strictExtendedMKCOLCounters
	nodes    int
	baseline bool
}

type strictExtendedMKCOLFake struct {
	mu           sync.Mutex
	nodes        map[string]*strictExtendedMKCOLNode
	requests     []strictExtendedMKCOLRequest
	fault        string
	baseline     *strictExtendedMKCOLNode
	extendedPath string
}

func newStrictExtendedMKCOLFake(fault string) *strictExtendedMKCOLFake {
	baseline := &strictExtendedMKCOLNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched"}
	return &strictExtendedMKCOLFake{
		nodes: map[string]*strictExtendedMKCOLNode{
			"/dav":               {collection: true},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: &strictExtendedMKCOLNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched"},
	}
}

func strictExtendedMKCOLPath(path string) string {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictExtendedMKCOLTarget(path string) bool {
	return strings.Contains(path, "col-19b-14") && strings.HasSuffix(path, "/extended")
}

func strictExtendedMKCOLSuccessProperty(property strictExtendedMKCOLProperty, node *strictExtendedMKCOLNode) string {
	switch property.space + " " + property.local {
	case davNamespace + " resourcetype":
		value := ""
		if node.collection {
			value = "<D:collection/>"
		}
		return "<D:resourcetype>" + value + "</D:resourcetype>"
	case davNamespace + " displayname":
		return "<D:displayname>" + xmlEsc(node.displayname) + "</D:displayname>"
	case testNamespace + " order":
		return "<X:order>" + xmlEsc(node.order) + "</X:order>"
	case testNamespace + " dead":
		return `<X:dead attr="` + xmlEsc(node.deadAttr) + `"><X:child>` + xmlEsc(node.deadChild) + `</X:child></X:dead>`
	default:
		return ""
	}
}

func (f *strictExtendedMKCOLFake) writeSuccess(w http.ResponseWriter, node *strictExtendedMKCOLNode) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(201)
	switch f.fault {
	case "success-body-malformed":
		_, _ = fmt.Fprint(w, `<D:mkcol-response xmlns:D="DAV:">`)
		return
	case "success-body-wrong-root":
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	if f.fault != "success-body" && f.fault != "success-body-split" && f.fault != "success-body-missing-propstat" && f.fault != "success-body-failed-propstat" {
		return
	}
	_, _ = fmt.Fprint(w, `<D:mkcol-response xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
	if f.fault == "success-body" || f.fault == "success-body-missing-propstat" {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`)
		for _, property := range strictExtendedMKCOLRequestedProperties {
			if f.fault == "success-body-missing-propstat" && property.space == testNamespace && property.local == "order" {
				continue
			}
			_, _ = fmt.Fprint(w, strictExtendedMKCOLSuccessProperty(property, node))
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	} else {
		for _, index := range []int{3, 2, 1, 0} {
			property := strictExtendedMKCOLRequestedProperties[index]
			status := "HTTP/1.1 200 OK"
			if f.fault == "success-body-failed-propstat" && property.space == davNamespace && property.local == "displayname" {
				status = "HTTP/1.1 403 Forbidden"
			}
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`+strictExtendedMKCOLSuccessProperty(property, node)+`</D:prop><D:status>`+status+`</D:status></D:propstat>`)
		}
	}
	_, _ = fmt.Fprint(w, `</D:mkcol-response>`)
}

func (f *strictExtendedMKCOLFake) serveMKCOL(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if len(payload) == 0 && strings.Contains(path, "col-19b-14") && f.fault == "root-mkcol-refused" {
		w.WriteHeader(403)
		return
	}
	if !strictExtendedMKCOLTarget(path) {
		if f.nodes[path] != nil {
			w.WriteHeader(405)
			return
		}
		f.nodes[path] = &strictExtendedMKCOLNode{collection: true}
		w.WriteHeader(201)
		return
	}
	switch f.fault {
	case "status-400":
		w.WriteHeader(400)
		return
	case "status-415":
		w.WriteHeader(415)
		return
	case "creation-refused":
		w.WriteHeader(403)
		return
	}
	if f.nodes[path] != nil {
		w.WriteHeader(405)
		return
	}
	root, err := strictParseXML(payload)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" {
		w.WriteHeader(400)
		return
	}
	node := &strictExtendedMKCOLNode{collection: true}
	for _, set := range strictXMLChildren(root, davNamespace, "set") {
		prop := strictXMLFirst(set, davNamespace, "prop")
		for _, property := range prop.Children {
			switch property.Name.Space + " " + property.Name.Local {
			case davNamespace + " resourcetype":
				node.collection = strictXMLFirst(property, davNamespace, "collection") != nil
			case davNamespace + " displayname":
				node.displayname = strictXMLText(property)
				node.hasDisplayname = true
			case testNamespace + " order":
				node.order = strictXMLText(property)
				node.hasOrder = true
			case testNamespace + " dead":
				node.dead = true
				for _, attribute := range property.Attr {
					if attribute.Name.Local == "attr" {
						node.deadAttr = attribute.Value
					}
				}
				node.deadChild = strictXMLText(strictXMLFirst(property, testNamespace, "child"))
			}
		}
	}
	switch f.fault {
	case "readback-missing-displayname":
		node.hasDisplayname = false
	case "readback-wrong-displayname":
		node.displayname = "first-name"
	case "readback-wrong-order":
		node.order = "first"
	case "readback-missing-dead":
		node.dead = false
	case "readback-wrong-dead-xml":
		node.deadAttr = "changed"
		node.deadChild = "changed"
	case "readback-wrong-resourcetype":
		node.collection = false
	}
	f.nodes[path] = node
	f.extendedPath = path
	f.writeSuccess(w, node)
}

func (f *strictExtendedMKCOLFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
		if f.fault == "members-extra" && f.extendedPath != "" && strings.HasPrefix(f.extendedPath, path+"/") && f.nodes[f.extendedPath] != nil {
			paths = append(paths, path+"/phantom")
		}
	}
	status := 207
	if f.fault == "readback-status" && strictExtendedMKCOLTarget(path) {
		status = 200
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
	for _, candidate := range paths {
		current := f.nodes[candidate]
		if current == nil {
			current = &strictExtendedMKCOLNode{}
		}
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+candidate+`</D:href><D:propstat><D:prop><D:resourcetype>`)
		if current.collection {
			_, _ = fmt.Fprint(w, `<D:collection/>`)
		}
		_, _ = fmt.Fprint(w, `</D:resourcetype>`)
		if current.marker != "" {
			_, _ = fmt.Fprint(w, `<X:marker>`+xmlEsc(current.marker)+`</X:marker>`)
		}
		if current.hasDisplayname {
			_, _ = fmt.Fprint(w, `<D:displayname>`+xmlEsc(current.displayname)+`</D:displayname>`)
		}
		if current.hasOrder {
			_, _ = fmt.Fprint(w, `<X:order>`+xmlEsc(current.order)+`</X:order>`)
		}
		if current.dead {
			_, _ = fmt.Fprint(w, `<X:dead attr="`+xmlEsc(current.deadAttr)+`"><X:child>`+xmlEsc(current.deadChild)+`</X:child></X:dead>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictExtendedMKCOLFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictExtendedMKCOLRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if strings.Contains(path, "col-19b-14") && f.fault == "options-refused" {
			w.WriteHeader(405)
			return
		}
		w.Header().Set("DAV", "1, 2, extended-mkcol")
		if f.fault == "token-missing" {
			w.Header().Set("DAV", "1, 2")
		}
		allow := "OPTIONS, GET, PUT, MKCOL, DELETE, PROPFIND, PROPPATCH"
		if f.fault == "allow-omitted" {
			allow = "OPTIONS, GET, PUT, DELETE, PROPFIND, PROPPATCH"
		}
		w.Header().Set("Allow", allow)
		w.WriteHeader(200)
	case "MKCOL":
		f.serveMKCOL(w, r, path, payload)
	case "PUT":
		if strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
			w.WriteHeader(403)
			return
		}
		node := f.nodes[path]
		status := 204
		if node == nil {
			node = &strictExtendedMKCOLNode{}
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
		if strings.Contains(path, "col-19b-14") && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strings.Contains(path, "col-19b-14") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictExtendedMKCOLFake) snapshot() strictExtendedMKCOLSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictExtendedMKCOLCounters{total: len(f.requests)}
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
	return strictExtendedMKCOLSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
