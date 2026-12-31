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

type strictExtendedMKCOLFailureFake struct {
	mu       sync.Mutex
	nodes    map[string]*strictExtendedMKCOLInvalidNode
	requests []strictExtendedMKCOLInvalidRequest
	fault    string
	baseline *strictExtendedMKCOLInvalidNode
}

type strictExtendedMKCOLFailurePropstat struct {
	properties   []strictExtendedMKCOLProperty
	status       int
	precondition string
}

func newStrictExtendedMKCOLFailureFake(fault string) *strictExtendedMKCOLFailureFake {
	baseline := &strictExtendedMKCOLInvalidNode{body: []byte("untouched"), contentType: "text/plain", marker: "untouched"}
	clone := *baseline
	clone.body = append([]byte(nil), baseline.body...)
	return &strictExtendedMKCOLFailureFake{
		nodes: map[string]*strictExtendedMKCOLInvalidNode{
			"/dav":               {collection: true},
			"/dav/unrelated.txt": baseline,
		},
		fault:    fault,
		baseline: &clone,
	}
}

func strictExtendedMKCOLFailureProfileName(path string) string {
	for _, profile := range strictExtendedMKCOLFailureProfiles() {
		if strings.HasSuffix(path, "/"+profile.name) {
			return profile.name
		}
	}
	return ""
}

func strictExtendedMKCOLFailureControl(path string) bool {
	return strings.Contains(path, "col-19b-15a") && strings.HasSuffix(path, "/control")
}

func strictExtendedMKCOLFailureFinalCleanupPath(path string) bool {
	return strings.Contains(path, "col-19b-15a") && strictExtendedMKCOLFailureProfileName(path) == ""
}

func strictExtendedMKCOLFailurePropertyXML(property strictExtendedMKCOLProperty) string {
	if property.space == davNamespace {
		return "<D:" + property.local + "/>"
	}
	if property.space == testNamespace {
		return "<X:" + property.local + "/>"
	}
	return ""
}

func strictExtendedMKCOLFailurePropstatXML(propstat strictExtendedMKCOLFailurePropstat) string {
	out := "<D:propstat><D:prop>"
	for _, property := range propstat.properties {
		out += strictExtendedMKCOLFailurePropertyXML(property)
	}
	out += "</D:prop><D:status>" + fmt.Sprintf("HTTP/1.1 %d %s", propstat.status, http.StatusText(propstat.status)) + "</D:status>"
	if propstat.precondition != "" {
		out += "<D:error><D:" + propstat.precondition + "/></D:error>"
	}
	return out + "</D:propstat>"
}

func (f *strictExtendedMKCOLFailureFake) writeFailureResponse(w http.ResponseWriter, profile strictExtendedMKCOLFailureProfile) {
	status := 403
	if f.fault == "top-207" {
		status = 207
	}
	if f.fault == "alternate-status" {
		status = 422
	}
	switch f.fault {
	case "unsupported-accepted":
		if profile.name == "unsupported-resourcetype" {
			status = 201
		}
	case "protected-accepted":
		if profile.name == "protected-getetag" {
			status = 201
		}
	case "redirect-status":
		if profile.name == "unsupported-resourcetype" {
			w.Header().Set("Location", "/elsewhere")
			status = 302
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.fault == "malformed-response" && profile.name == "unsupported-resourcetype" {
		_, _ = fmt.Fprint(w, `<D:mkcol-response xmlns:D="DAV:">`)
		return
	}
	if f.fault == "wrong-response-root" && profile.name == "protected-getetag" {
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	targetStatus, dependentStatus := 403, 424
	if f.fault == "alternate-status" {
		targetStatus, dependentStatus = 409, 409
	}
	targetPrecondition := profile.precondition
	if f.fault == "missing-valid-resourcetype" && profile.name == "unsupported-resourcetype" {
		targetPrecondition = ""
	}
	if f.fault == "protected-precondition-omitted" && profile.name == "protected-getetag" {
		targetPrecondition = ""
	}
	target := strictExtendedMKCOLFailurePropstat{properties: []strictExtendedMKCOLProperty{profile.failing}, status: targetStatus, precondition: targetPrecondition}
	var dependents []strictExtendedMKCOLFailurePropstat
	var combined []strictExtendedMKCOLProperty
	for _, property := range profile.properties {
		if property == profile.failing {
			continue
		}
		if f.fault == "missing-propstat" && profile.name == "unsupported-resourcetype" && property.space == testNamespace && property.local == "order" {
			continue
		}
		propertyStatus := dependentStatus
		if f.fault == "successful-propstat" && profile.name == "protected-getetag" && property.space == davNamespace && property.local == "displayname" {
			propertyStatus = 200
		}
		if f.fault == "dependent-redirect" && profile.name == "unsupported-resourcetype" && property.space == testNamespace && property.local == "order" {
			propertyStatus = 302
		}
		combined = append(combined, property)
		dependents = append(dependents, strictExtendedMKCOLFailurePropstat{properties: []strictExtendedMKCOLProperty{property}, status: propertyStatus})
	}
	propstats := append([]strictExtendedMKCOLFailurePropstat{target}, dependents...)
	if f.fault == "combined-propstats" {
		for index := range dependents {
			dependents[index].status = dependentStatus
		}
		propstats = []strictExtendedMKCOLFailurePropstat{{properties: combined, status: dependentStatus}, target}
	}
	_, _ = fmt.Fprint(w, `<D:mkcol-response xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
	for _, propstat := range propstats {
		_, _ = fmt.Fprint(w, strictExtendedMKCOLFailurePropstatXML(propstat))
	}
	_, _ = fmt.Fprint(w, `</D:mkcol-response>`)
}

func (f *strictExtendedMKCOLFailureFake) serveControl(w http.ResponseWriter, path string, payload []byte) {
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

func (f *strictExtendedMKCOLFailureFake) serveFailure(w http.ResponseWriter, path string, profile strictExtendedMKCOLFailureProfile) {
	switch f.fault {
	case "unsupported-residual":
		if profile.name == "unsupported-resourcetype" {
			f.nodes[path] = &strictExtendedMKCOLInvalidNode{collection: true, marker: "partial"}
		}
	case "protected-residual":
		if profile.name == "protected-getetag" {
			f.nodes[path] = &strictExtendedMKCOLInvalidNode{collection: true, marker: "partial"}
		}
	case "sentinel-mutated":
		if profile.name == "protected-getetag" {
			sentinel := strings.TrimSuffix(path, "/"+profile.name) + "/sentinel.txt"
			if node := f.nodes[sentinel]; node != nil {
				node.body = []byte("mutated")
				node.marker = "mutated"
			}
		}
	}
	f.writeFailureResponse(w, profile)
}

func (f *strictExtendedMKCOLFailureFake) writePropfind(w http.ResponseWriter, r *http.Request, path string) {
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
	if f.fault == "control-readback" && strictExtendedMKCOLFailureControl(path) {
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

func (f *strictExtendedMKCOLFailureFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	payload, _ := io.ReadAll(r.Body)
	path := strictExtendedMKCOLInvalidPath(r.URL.Path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictExtendedMKCOLInvalidRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "OPTIONS":
		if strings.Contains(path, "col-19b-15a") && f.fault == "options-refused" {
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
		if len(payload) == 0 && strings.Contains(path, "col-19b-15a") {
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
		if strictExtendedMKCOLFailureControl(path) {
			f.serveControl(w, path, payload)
			return
		}
		for _, profile := range strictExtendedMKCOLFailureProfiles() {
			if strings.HasSuffix(path, "/"+profile.name) {
				f.serveFailure(w, path, profile)
				return
			}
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
		if strictExtendedMKCOLFailureFinalCleanupPath(path) && f.fault == "cleanup-refused" {
			w.WriteHeader(423)
			return
		}
		if strictExtendedMKCOLFailureFinalCleanupPath(path) && f.fault == "cleanup-hidden-residual" {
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

func (f *strictExtendedMKCOLFailureFake) snapshot() strictExtendedMKCOLInvalidSnapshot {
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
