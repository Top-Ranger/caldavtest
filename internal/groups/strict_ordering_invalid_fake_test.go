package groups

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
)

type strictInvalidFake struct {
	*strictCapabilityFake
	fault             string
	refuseRootOrdered bool
	dead              map[string]string
}

type strictInvalidFakeSnapshot struct {
	strictCapabilityFakeSnapshot
	dead int
}

func newStrictInvalidFake(fault string) *strictInvalidFake {
	return &strictInvalidFake{strictCapabilityFake: newStrictCapabilityFake(""), fault: fault, dead: map[string]string{}}
}

func strictInvalidFakeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if precondition == "" {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:error xmlns:D="DAV:"/>`))
		return
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:error xmlns:D="DAV:"><D:` + precondition + `/></D:error>`))
}

func strictInvalidFakeMultistatusError(href string, status int, precondition string) []byte {
	statusText := "HTTP/1.1 403 Forbidden"
	if status == 400 {
		statusText = "HTTP/1.1 400 Bad Request"
	}
	if status == 409 {
		statusText = "HTTP/1.1 409 Conflict"
	}
	errorXML := ""
	if precondition != "" {
		errorXML = `<D:error><D:` + precondition + `/></D:error>`
	}
	return []byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictOrderXMLEscape(href) + `</D:href><D:status>` + statusText + `</D:status>` + errorXML + `</D:response></D:multistatus>`)
}

func (f *strictInvalidFake) copyBase(w http.ResponseWriter, r *http.Request) {
	source := path.Clean(r.URL.Path)
	destination := strictPositionFakeDestination(r.Header.Get("Destination"))
	content, ok := f.objects[source]
	destinationParent := f.collections[path.Dir(destination)]
	sourceParent := f.collections[path.Dir(source)]
	if !ok || destinationParent == nil || sourceParent == nil || destination == "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	_, exists := f.objects[destination]
	f.objects[destination] = append([]byte(nil), content...)
	if !exists {
		f.addMember(destinationParent, path.Base(destination))
	}
	if r.Method == "MOVE" {
		delete(f.objects, source)
		f.removeMember(path.Dir(source), path.Base(source))
	}
	if exists {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictInvalidFake) callBase(w http.ResponseWriter, r *http.Request, body []byte) {
	switch r.Method {
	case http.MethodPut:
		f.strictCapabilityFake.put(w, r, body)
	case "MKCOL":
		f.strictCapabilityFake.mkcol(w, r)
	case "COPY", "MOVE":
		f.copyBase(w, r)
	case http.MethodDelete:
		f.strictCapabilityFake.delete(w, r)
	}
}

func (f *strictInvalidFake) delegateInvalid(w http.ResponseWriter, r *http.Request, body []byte, stripPosition bool) *httptest.ResponseRecorder {
	clone := r.Clone(r.Context())
	clone.Header = r.Header.Clone()
	if stripPosition {
		clone.Header.Del("Position")
	}
	clone.Body = io.NopCloser(bytes.NewReader(body))
	recorder := httptest.NewRecorder()
	f.callBase(recorder, clone, body)
	return recorder
}

func strictInvalidFakeRelay(w http.ResponseWriter, recorder *httptest.ResponseRecorder) {
	for name, values := range recorder.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}

func (f *strictInvalidFake) servePosition(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if r.Method == http.MethodPut && strings.Contains(requestPath, "put-malformed-") && r.Header.Get("Position") == "first" && string(body) == "rejected\n" && f.fault != "position-method-refused" {
		f.callBase(w, r, body)
		return
	}
	if f.fault == "position-method-refused" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	targetPath := requestPath
	if r.Method == "COPY" || r.Method == "MOVE" {
		targetPath = strictPositionFakeDestination(r.Header.Get("Destination"))
	}
	collection := f.collections[path.Dir(targetPath)]
	position := r.Header.Get("Position")
	precondition := ""
	status := http.StatusBadRequest
	if collection != nil && (!collection.orderingPresent || collection.ordering == "DAV:unordered") && position == "first" {
		precondition = "collection-must-be-ordered"
		status = http.StatusConflict
	} else if strings.Contains(position, "missing.html") || strings.HasPrefix(position, "after ") && strings.TrimPrefix(position, "after ") == path.Base(targetPath) {
		precondition = "segment-must-identify-member"
		status = http.StatusConflict
	}
	if f.fault == "position-accept" || f.fault == "position-partial-change" {
		recorder := f.delegateInvalid(w, r, body, true)
		if f.fault == "position-accept" {
			strictInvalidFakeRelay(w, recorder)
			return
		}
	}
	if f.fault == "position-missing-precondition" {
		precondition = ""
	}
	strictInvalidFakeError(w, status, precondition)
}

func (f *strictInvalidFake) serveMKCOL(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	ordering := r.Header.Get("Ordering-Type")
	if strings.Contains(requestPath, "namespace-") {
		if ordering == "DAV:custom" && f.refuseRootOrdered && path.Dir(requestPath) == "/dav" {
			precondition := "ordered-collections-supported"
			if f.fault == "namespace-missing-precondition" {
				precondition = ""
			}
			strictInvalidFakeError(w, http.StatusForbidden, precondition)
			return
		}
		f.callBase(w, r, body)
		return
	}
	if f.fault == "mkcol-control-refused" && strings.Contains(requestPath, "control-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "mkcol-accept" {
		recorder := f.delegateInvalid(w, r, body, false)
		strictInvalidFakeRelay(w, recorder)
		return
	}
	strictInvalidFakeError(w, http.StatusBadRequest, "")
}

func (f *strictInvalidFake) serveOrderpatch(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "orderpatch-method-refused" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	collection := f.collections[requestPath]
	if collection == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		f.unexpected = append(f.unexpected, "invalid ORDERPATCH XML")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.fault == "orderpatch-partial" {
		instructions := strictXMLChildren(root, davNamespace, "order-member")
		if len(instructions) > 0 {
			if err := f.strictCapabilityFake.applyInstruction(collection, instructions[0]); err != nil {
				f.unexpected = append(f.unexpected, err.Error())
			}
		}
		if ordering := strictXMLFirst(root, davNamespace, "ordering-type"); ordering != nil {
			collection.ordering = strictXMLText(strictXMLFirst(ordering, davNamespace, "href"))
			collection.orderingPresent = true
		}
	}
	if f.fault == "orderpatch-accept" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if f.fault == "orderpatch-wrong-status" {
		strictInvalidFakeError(w, http.StatusForbidden, "segment-must-identify-member")
		return
	}
	instructions := strictXMLChildren(root, davNamespace, "order-member")
	orderingNode := strictXMLFirst(root, davNamespace, "ordering-type")
	if len(instructions) == 1 && orderingNode == nil {
		if f.fault == "orderpatch-control-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "" {
			if err := f.strictCapabilityFake.applyInstruction(collection, instructions[0]); err != nil {
				f.unexpected = append(f.unexpected, err.Error())
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	href := requestPath + "/two.html"
	status := http.StatusConflict
	precondition := "segment-must-identify-member"
	switch {
	case strings.Contains(requestPath, "malformed-position"):
		status = http.StatusBadRequest
		precondition = ""
	case strings.Contains(requestPath, "relative-ordering"):
		href = requestPath
		precondition = ""
	case strings.Contains(requestPath, "unordered-collection"):
		precondition = "collection-must-be-ordered"
	}
	if f.fault == "orderpatch-missing-precondition" {
		precondition = ""
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictInvalidFakeMultistatusError(href, status, precondition))
}

func strictInvalidFakePropstat(space, local, value string, status int) string {
	statusText := "HTTP/1.1 403 Forbidden"
	name := "D"
	if status == 200 {
		statusText = "HTTP/1.1 200 OK"
	}
	if status == 404 {
		statusText = "HTTP/1.1 404 Not Found"
	}
	if status == 424 {
		statusText = "HTTP/1.1 424 Failed Dependency"
	}
	if space == testNamespace {
		name = "X"
	}
	property := `<` + name + `:` + local + `/>`
	if value != "" {
		property = `<` + name + `:` + local + `>` + strictOrderXMLEscape(value) + `</` + name + `:` + local + `>`
	}
	return `<D:propstat><D:prop>` + property + `</D:prop><D:status>` + statusText + `</D:status></D:propstat>`
}

func (f *strictInvalidFake) serveProppatch(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "proppatch-high-level" && strings.Contains(string(body), "ordering-type") {
		strictInvalidFakeError(w, http.StatusForbidden, "cannot-modify-protected-property")
		return
	}
	collection := f.collections[requestPath]
	if collection == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if strings.Contains(string(body), "ordering-guard") && !strings.Contains(string(body), "ordering-type") {
		f.dead[requestPath] = "baseline"
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>` + strictOrderXMLEscape(requestPath) + `</D:href>` + strictInvalidFakePropstat(testNamespace, "ordering-guard", "", 200) + `</D:response></D:multistatus>`))
		return
	}
	mixed := strings.Contains(string(body), "ordering-guard")
	orderingStatus := 403
	deadStatus := 424
	if f.fault == "proppatch-accept" {
		orderingStatus = 200
		if root, err := strictParseXML(body); err == nil {
			if href := strictXMLDescendant(root, davNamespace, "href"); href != nil {
				collection.ordering = strictXMLText(href)
				collection.orderingPresent = true
			}
		}
	}
	if f.fault == "proppatch-partial" && mixed {
		deadStatus = 200
		f.dead[requestPath] = "changed"
	}
	var propstats strings.Builder
	propstats.WriteString(strictInvalidFakePropstat(davNamespace, "ordering-type", "", orderingStatus))
	if mixed {
		propstats.WriteString(strictInvalidFakePropstat(testNamespace, "ordering-guard", "", deadStatus))
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>` + strictOrderXMLEscape(requestPath) + `</D:href>` + propstats.String() + `</D:response></D:multistatus>`))
}

func (f *strictInvalidFake) serveDeadPropfind(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	value, ok := f.dead[requestPath]
	status := 404
	if ok {
		status = 200
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>` + strictOrderXMLEscape(requestPath) + `</D:href>` + strictInvalidFakePropstat(testNamespace, "ordering-guard", value, status) + `</D:response></D:multistatus>`))
}

func (f *strictInvalidFake) intercept(r *http.Request, body []byte) bool {
	method := r.Method
	requestPath := path.Clean(r.URL.Path)
	if method == "PROPPATCH" || method == "ORDERPATCH" || method == "COPY" || method == "MOVE" || method == http.MethodDelete {
		return true
	}
	if method == http.MethodPut && r.Header.Get("Position") != "" {
		return true
	}
	if method == "MKCOL" {
		ordering := r.Header.Get("Ordering-Type")
		return r.Header.Get("Position") != "" || strings.Contains(requestPath, "namespace-") || ordering == "relative-ordering" || ordering == "http://" || f.fault == "mkcol-control-refused" && strings.Contains(requestPath, "control-")
	}
	return method == "PROPFIND" && strings.Contains(string(body), "ordering-guard")
}

func (f *strictInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	if !f.intercept(r, body) {
		f.strictCapabilityFake.ServeHTTP(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := path.Clean(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	switch r.Method {
	case http.MethodPut, "MKCOL", "COPY", "MOVE":
		if r.Method == "MKCOL" && r.Header.Get("Position") == "" {
			f.serveMKCOL(w, r, body)
			return
		}
		f.servePosition(w, r, body)
	case "ORDERPATCH":
		f.serveOrderpatch(w, r, body)
	case "PROPPATCH":
		f.serveProppatch(w, r, body)
	case "PROPFIND":
		f.serveDeadPropfind(w, r)
	case http.MethodDelete:
		delete(f.dead, requestPath)
		f.callBase(w, r, body)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictInvalidFake) snapshot() strictInvalidFakeSnapshot {
	snapshot := f.strictCapabilityFake.snapshot()
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictInvalidFakeSnapshot{strictCapabilityFakeSnapshot: snapshot, dead: len(f.dead)}
}
