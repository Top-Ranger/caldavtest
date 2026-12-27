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

type strictXMLExtensionFakeNode struct {
	body           string
	contentType    string
	marker         string
	deadXML        string
	displayname    string
	hasDisplayname bool
	collection     bool
	revision       int
}

type strictXMLExtensionFakeRequest struct {
	method string
	path   string
	header http.Header
	body   string
}

type strictXMLExtensionFakeCounters struct {
	total     int
	mkcol     int
	put       int
	get       int
	propfind  int
	proppatch int
	delete    int
}

type strictXMLExtensionFakeSnapshot struct {
	counters strictXMLExtensionFakeCounters
	nodes    int
	baseline bool
}

type strictXMLExtensionFake struct {
	mu                 sync.Mutex
	nodes              map[string]*strictXMLExtensionFakeNode
	requests           []strictXMLExtensionFakeRequest
	fault              string
	baseline           *strictXMLExtensionFakeNode
	dtdResponses       int
	extensionResponses int
}

func newStrictXMLExtensionFakeNode() *strictXMLExtensionFakeNode {
	return &strictXMLExtensionFakeNode{}
}

func strictXMLExtensionFakeClone(node *strictXMLExtensionFakeNode) *strictXMLExtensionFakeNode {
	clone := *node
	return &clone
}

func newStrictXMLExtensionFake(fault string) *strictXMLExtensionFake {
	baseline := newStrictXMLExtensionFakeNode()
	baseline.body = "untouched"
	baseline.contentType = "text/plain"
	baseline.marker = "untouched"
	baseline.revision = 1
	root := newStrictXMLExtensionFakeNode()
	root.collection = true
	return &strictXMLExtensionFake{
		nodes: map[string]*strictXMLExtensionFakeNode{
			"/dav":               root,
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: strictXMLExtensionFakeClone(baseline),
	}
}

func strictXMLExtensionFakeProbe(body string) string {
	const marker = `X:probe="`
	start := strings.Index(body, marker)
	if start < 0 {
		return ""
	}
	value := body[start+len(marker):]
	end := strings.Index(value, `"`)
	if end < 0 {
		return ""
	}
	return value[:end]
}

func strictXMLExtensionFakeDeadXML(body string) string {
	start := strings.Index(body, "<X:dead")
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</X:dead>")
	if end < 0 {
		return ""
	}
	end += start + len("</X:dead>")
	return body[start:end]
}

func (f *strictXMLExtensionFake) writeXML(w http.ResponseWriter, body string) {
	if f.fault == "response-dtd" {
		f.dtdResponses++
		body = `<!DOCTYPE D:multistatus [<!ELEMENT D:multistatus EMPTY>]>` + body
	}
	if f.fault == "response-extensions" {
		f.extensionResponses++
		body = strings.Replace(body, "<D:multistatus ", `<D:multistatus X:response-attr="ignore" `, 1)
		body = strings.Replace(body, "</D:multistatus>", `<X:response-extension><D:response><D:href>/unexpected</D:href></D:response></X:response-extension></D:multistatus>`, 1)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, body)
}

func (f *strictXMLExtensionFake) displaynameXML(node *strictXMLExtensionFakeNode, request string) string {
	if !node.hasDisplayname {
		return ""
	}
	value := node.displayname
	if f.fault == "response-value-contaminated" && strings.Contains(request, `X:probe="response-value-final"`) {
		value = "contaminated"
	}
	if f.fault == "response-extensions" {
		return `<D:displayname>` + xmlEsc(value) + `<X:value-extension>contaminate</X:value-extension></D:displayname>`
	}
	return `<D:displayname>` + xmlEsc(value) + `</D:displayname>`
}

func (f *strictXMLExtensionFake) propertyXML(path string, node *strictXMLExtensionFakeNode, space, local, request string, empty bool) string {
	if empty {
		switch space + " " + local {
		case testNamespace + " marker":
			return `<X:marker/>`
		case davNamespace + " resourcetype":
			return `<D:resourcetype/>`
		case davNamespace + " displayname":
			if node.hasDisplayname {
				return `<D:displayname/>`
			}
		case testNamespace + " dead":
			if node.deadXML != "" {
				return `<X:dead/>`
			}
		}
		return ""
	}
	switch space + " " + local {
	case testNamespace + " marker":
		if node.marker != "" {
			return `<X:marker>` + xmlEsc(node.marker) + `</X:marker>`
		}
	case davNamespace + " resourcetype":
		value := ""
		if node.collection {
			value = "<D:collection/>"
		}
		return `<D:resourcetype>` + value + `</D:resourcetype>`
	case davNamespace + " displayname":
		return f.displaynameXML(node, request)
	case testNamespace + " dead":
		return node.deadXML
	}
	return ""
}

func (f *strictXMLExtensionFake) writePropertyResponse(w http.ResponseWriter, r *http.Request, path string, properties []string, propname bool, requestBody string) {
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
	var out strings.Builder
	out.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:X="` + testNamespace + `" xmlns:Y="urn:caldavtest:xml-extension">`)
	for _, candidate := range paths {
		current := f.nodes[candidate]
		out.WriteString(`<D:response><D:href>` + candidate + `</D:href><D:propstat><D:prop>`)
		if propname {
			out.WriteString(`<D:resourcetype/>`)
			if current.marker != "" && f.fault != "propname-filtered" {
				out.WriteString(`<X:marker/>`)
			}
			if current.hasDisplayname {
				out.WriteString(`<D:displayname/>`)
			}
			if current.deadXML != "" {
				out.WriteString(`<X:dead/>`)
			}
		} else {
			for _, property := range properties {
				parts := strings.SplitN(property, " ", 2)
				if len(parts) != 2 {
					continue
				}
				out.WriteString(f.propertyXML(candidate, current, parts[0], parts[1], requestBody, false))
			}
		}
		out.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	out.WriteString(`</D:multistatus>`)
	f.writeXML(w, out.String())
}

func (f *strictXMLExtensionFake) requestedProperties(root *strictXMLNode) []string {
	prop := strictXMLFirst(root, davNamespace, "prop")
	if prop == nil {
		return nil
	}
	var properties []string
	for _, child := range prop.Children {
		if child.Name.Space == davNamespace && child.Name.Local == "allprop" {
			continue
		}
		properties = append(properties, child.Name.Space+" "+child.Name.Local)
	}
	return properties
}

func (f *strictXMLExtensionFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	probe := strictXMLExtensionFakeProbe(string(payload))
	switch {
	case f.fault == "propfind-hard-dtd" && probe == "propfind-extensions":
		w.WriteHeader(http.StatusBadRequest)
		return
	case f.fault == "empty-extension-accepted" && probe == "empty-after-extension":
		f.writePropertyResponse(w, r, path, nil, true, string(payload))
		return
	case f.fault == "rejection-mutates" && probe == "empty-after-extension":
		f.nodes[path].marker = "mutated"
		f.nodes[path].revision++
		w.WriteHeader(http.StatusBadRequest)
		return
	case f.fault == "pi-rejected" && probe == "processing-instruction":
		w.WriteHeader(http.StatusBadRequest)
		return
	case f.fault == "dynamic-dtd-refused" && probe == "dynamic-dtd":
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictParseXML(payload)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "propfind" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if strictXMLFirst(root, davNamespace, "propname") != nil {
		f.writePropertyResponse(w, r, path, nil, true, string(payload))
		return
	}
	properties := f.requestedProperties(root)
	if properties == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.fault == "propfind-extension-processed" && probe == "propfind-extensions" {
		properties = append(properties, davNamespace+" displayname")
	}
	f.writePropertyResponse(w, r, path, properties, false, string(payload))
}

func (f *strictXMLExtensionFake) serveProppatch(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	node := f.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	probe := strictXMLExtensionFakeProbe(string(payload))
	if probe == "illegal-displayname" {
		switch f.fault {
		case "illegal-displayname-accepted":
			node.displayname = "badname"
			node.hasDisplayname = true
			node.revision++
		case "illegal-displayname-mutates":
			node.displayname = "mutated"
			node.hasDisplayname = true
			w.WriteHeader(http.StatusForbidden)
			return
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	root, err := strictParseXML(payload)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "propertyupdate" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, set := range strictXMLChildren(root, davNamespace, "set") {
		prop := strictXMLFirst(set, davNamespace, "prop")
		for _, property := range strictXMLChildren(prop, testNamespace, "marker") {
			node.marker = strictXMLText(property)
			node.revision++
		}
		for _, property := range strictXMLChildren(prop, davNamespace, "displayname") {
			node.displayname = strictXMLText(property)
			node.hasDisplayname = true
			node.revision++
		}
	}
	node.deadXML = strictXMLExtensionFakeDeadXML(string(payload))
	if f.fault == "dead-attribute-dropped" {
		node.deadXML = strings.Replace(node.deadXML, `X:attr="root"`, `X:attr="changed"`, 1)
	}
	if f.fault == "dead-xml-dropped-child" {
		node.deadXML = strings.Replace(node.deadXML, `<Y:grandchild>grand</Y:grandchild>`, "", 1)
	}
	if f.fault == "command-extension-processed" && probe == "command-extensions" {
		node.marker = "contaminated"
		node.revision++
	}
	properties := []string{testNamespace + " marker", testNamespace + " dead", davNamespace + " displayname"}
	f.writePropertyResponse(w, r, path, properties, false, string(payload))
}

func (f *strictXMLExtensionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictHrefPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	request := strictXMLExtensionFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: string(payload)}
	f.requests = append(f.requests, request)
	switch r.Method {
	case "MKCOL":
		if f.nodes[path] == nil && strings.Contains(path, "col-19b-21") && f.fault == "root-mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.nodes[path] != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		node := newStrictXMLExtensionFakeNode()
		node.collection = true
		f.nodes[path] = node
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		if strings.HasSuffix(path, "/sentinel.txt") && f.fault == "sentinel-put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if strings.HasSuffix(path, "/entity.xml") && f.fault == "entity-xml-refused" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		node := f.nodes[path]
		created := node == nil
		if created {
			node = newStrictXMLExtensionFakeNode()
			f.nodes[path] = node
		}
		node.body = string(payload)
		node.contentType = r.Header.Get("Content-Type")
		node.revision++
		if strings.HasSuffix(path, "/target.txt") {
			node.displayname = "fixture-name"
			node.hasDisplayname = true
		}
		if created {
			w.WriteHeader(http.StatusCreated)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	case "GET":
		node := f.nodes[path]
		if node == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if node.contentType != "" {
			w.Header().Set("Content-Type", node.contentType)
		}
		w.Header().Set("ETag", fmt.Sprintf("\"xml-%d\"", node.revision))
		w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
		w.WriteHeader(http.StatusOK)
		body := node.body
		if f.fault == "entity-child-stripped" && strings.HasSuffix(path, "/entity.xml") {
			body = strings.Replace(body, `<D:propfind><D:allprop/></D:propfind>`, "", 1)
		}
		_, _ = io.WriteString(w, body)
	case "PROPFIND":
		f.servePropfind(w, r, path, payload)
	case "PROPPATCH":
		f.serveProppatch(w, r, path, payload)
	case "DELETE":
		if strings.Contains(path, "col-19b-21") && f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if strings.Contains(path, "col-19b-21") && f.fault == "cleanup-hidden-residual" {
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

func (f *strictXMLExtensionFake) snapshot() strictXMLExtensionFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := strictXMLExtensionFakeCounters{total: len(f.requests)}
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
	return strictXMLExtensionFakeSnapshot{counters: counters, nodes: nodes, baseline: baseline}
}
