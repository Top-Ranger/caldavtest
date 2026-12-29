package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

type strictWorkingFakeOptions struct {
	fault                 string
	relative              bool
	responseBodies        bool
	status200             bool
	checkoutNoCache       bool
	checkinNoCache        bool
	applyForbidden        bool
	checkinForbidden      bool
	forkDiscouraged       bool
	secondCheckoutRefused bool
	staleAccept           bool
	staleErrorFault       string
	staleMutate           bool
	sentinelMutation      bool
	keepWorking           bool
	autoUpdateMissing     bool
	autoUpdateWrong       bool
	checkoutLocationFault string
	checkinLocationFault  string
	checkoutResponseFault string
	checkinResponseFault  string
	workingPropertyFault  string
	newVersionMutation    bool
	contentCopyMutation   bool
}

type strictWorkingFakeResponse struct {
	method string
	path   string
	status int
	header http.Header
}

type strictWorkingFake struct {
	*strictVersionLifecycleFake
	options      strictWorkingFakeOptions
	working      map[string]string
	workingCalls int
	applyCalls   int
	responses    []strictWorkingFakeResponse
}

func newStrictWorkingFake(options strictWorkingFakeOptions) *strictWorkingFake {
	base := newStrictVersionWrongStateFake(strictVersionWrongStateFakeOptions{fault: options.fault, relative: options.relative})
	base.responseBody = options.responseBodies
	return &strictWorkingFake{strictVersionLifecycleFake: base, options: options, working: map[string]string{}}
}

func (f *strictWorkingFake) record(r *http.Request, path string, body []byte) {
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictVersionLifecycleFakeExchange{method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
}

func (f *strictWorkingFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "OPTIONS", "PROPFIND", "VERSION-CONTROL", "CHECKOUT", "CHECKIN":
		f.mu.Lock()
		defer f.mu.Unlock()
		path := r.URL.EscapedPath()
		if path == "/home" {
			path = "/home/"
		}
		body, _ := io.ReadAll(r.Body)
		f.record(r, path, body)
		switch r.Method {
		case "OPTIONS":
			f.serveOptions(w, r)
		case "PROPFIND":
			f.servePropfind(w, r, path, body)
		case "VERSION-CONTROL":
			f.serveVersionControl(w, r, path)
			target := f.objects[path]
			if target != nil && target.controlled && target.current != "" {
				version := f.objects[target.current]
				if version != nil {
					if f.options.applyForbidden {
						version.checkoutFork = "<D:forbidden/>"
					}
					if f.options.checkinForbidden {
						version.checkinFork = "<D:forbidden/>"
					}
					if f.options.forkDiscouraged {
						version.checkoutFork = "<D:discouraged/>"
						version.checkinFork = "<D:discouraged/>"
					}
				}
			}
		case "CHECKOUT":
			f.serveCheckout(w, r, path, body)
		case "CHECKIN":
			f.serveCheckin(w, r, path)
		}
		return
	case "DELETE":
		path := r.URL.EscapedPath()
		f.mu.Lock()
		if _, ok := f.working[path]; ok {
			defer f.mu.Unlock()
			body, _ := io.ReadAll(r.Body)
			f.record(r, path, body)
			recorder := httptest.NewRecorder()
			f.strictVersionLifecycleFake.serveDelete(recorder, r, path)
			for key, values := range recorder.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(recorder.Code)
			_, _ = io.Copy(w, recorder.Body)
			if recorder.Code >= 200 && recorder.Code < 300 || recorder.Code == http.StatusNotFound {
				delete(f.working, path)
			}
			return
		}
		f.mu.Unlock()
	}
	f.strictVersionLifecycleFake.ServeHTTP(w, r)
}

func (f *strictWorkingFake) serveOptions(w http.ResponseWriter, r *http.Request) {
	if f.options.fault == "options-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	tokens := "1, 2, version-control, working-resource, version-history"
	if f.options.fault == "no-working-resource-token" {
		tokens = "1, 2, version-control, version-history"
	}
	if f.options.fault == "no-version-control-token" {
		tokens = "1, 2, working-resource, version-history"
	}
	w.Header().Set("DAV", tokens)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	set := "<D:href>/history/</D:href>"
	if f.options.fault == "no-history-collection" {
		set = ""
	}
	if f.options.fault == "options-cross-origin" {
		set = "<D:href>" + strictVersionLifecycleFakeExternal("/history/") + "</D:href>"
	}
	w.WriteHeader(http.StatusOK)
	if f.options.fault == "malformed-options" {
		_, _ = io.WriteString(w, `<D:options-response`)
		return
	}
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:options-response xmlns:D="DAV:"><D:version-history-collection-set>`+set+`</D:version-history-collection-set></D:options-response>`)
}

func (f *strictWorkingFake) workingProperty(r *http.Request, path string, resource *strictVersionLifecycleFakeResource, local string) (string, int) {
	if local == "auto-update" {
		value, ok := f.working[path]
		if f.options.workingPropertyFault == "direct-auto-update-present" && ok && value == "" {
			return strictVersionLifecycleFakeHrefs([]string{f.href(r, "/home/controlled")}), http.StatusOK
		}
		if f.options.workingPropertyFault == "apply-auto-update-missing" && ok && value != "" {
			return "", http.StatusNotFound
		}
		if f.options.workingPropertyFault == "wrong-auto-update" && ok && value != "" {
			value = "/home/wrong"
		}
		if !ok || value == "" {
			return "", http.StatusNotFound
		}
		return strictVersionLifecycleFakeHrefs([]string{f.href(r, value)}), http.StatusOK
	}
	if f.options.workingPropertyFault == "missing-fork" && (local == "checkout-fork" || local == "checkin-fork") {
		return "", http.StatusNotFound
	}
	if f.options.workingPropertyFault == "wrong-checked-out" && local == "checked-out" {
		return strictVersionLifecycleFakeHrefs([]string{f.href(r, "/history/h1/rogue")}), http.StatusOK
	}
	return strictVersionLifecycleFakeProperty(f.strictVersionLifecycleFake, r, path, resource, local)
}

func (f *strictWorkingFake) href(r *http.Request, path string) string {
	return strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path)
}

func (f *strictWorkingFake) workingResponse(r *http.Request, path string, resource *strictVersionLifecycleFakeResource, requested map[string]bool) string {
	var ok []string
	var missing []string
	locals := make([]string, 0, len(requested))
	for local := range requested {
		locals = append(locals, local)
	}
	sort.Strings(locals)
	for _, local := range locals {
		value, status := f.workingProperty(r, path, resource, local)
		item := strictVersionLifecycleFakePropertyXML(local, value, status)
		if status == http.StatusOK {
			ok = append(ok, item)
		} else {
			missing = append(missing, item)
		}
	}
	var builder strings.Builder
	builder.WriteString(`<D:response><D:href>`)
	builder.WriteString(strictVersionLifecycleFakeEscape(f.href(r, path)))
	builder.WriteString(`</D:href>`)
	if len(ok) != 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(ok, "") + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	if len(missing) != 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(missing, "") + `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
	}
	builder.WriteString(`</D:response>`)
	return builder.String()
}

func (f *strictWorkingFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if resource == nil && path == "/home" {
		path = "/home/"
		resource = f.objects[path]
	}
	if _, ok := f.working[path]; !ok {
		f.strictVersionLifecycleFake.servePropfind(w, r, path, body)
		return
	}
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	requested := strictVersionLifecycleFakeRequested(body)
	strictVersionLifecycleFakeWriteMultistatus(w, []string{f.workingResponse(r, path, resource, requested)})
}

func (f *strictWorkingFake) location(r *http.Request, path, fault string) string {
	switch fault {
	case "reused":
		return f.href(r, "/history/h1/1")
	case "cross-origin":
		return strictVersionLifecycleFakeExternal(path)
	case "outside-prefix":
		return "http://" + r.Host + "/outside" + path
	case "relative":
		return path
	default:
		return "http://" + r.Host + path
	}
}

func (f *strictWorkingFake) recordResponse(r *http.Request, path string, status int, header http.Header) {
	f.responses = append(f.responses, strictWorkingFakeResponse{method: r.Method, path: path, status: status, header: header.Clone()})
}

func (f *strictWorkingFake) serveCheckout(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "checkout" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	apply := strictXMLDescendant(root, davNamespace, "apply-to-version") != nil
	resource := f.objects[path]
	source := path
	autoUpdate := ""
	if apply {
		if resource == nil || !resource.controlled || resource.version || resource.checkedOut {
			w.WriteHeader(http.StatusConflict)
			return
		}
		source = resource.current
		autoUpdate = path
		if f.options.secondCheckoutRefused && f.applyCalls > 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	} else if resource == nil || !resource.version {
		w.WriteHeader(http.StatusConflict)
		return
	}
	version := f.objects[source]
	forbidden := strings.Contains(version.checkoutFork, "forbidden")
	discouraged := strings.Contains(version.checkoutFork, "discouraged")
	hasSuccessor := len(version.successors) != 0
	hasCheckout := len(version.checkouts) != 0
	forkOK := strictXMLDescendant(root, davNamespace, "fork-ok") != nil
	if forbidden && hasSuccessor || forbidden && hasCheckout || discouraged && (hasSuccessor || hasCheckout) && !forkOK {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<D:error xmlns:D="DAV:"><D:checkout-of-version-with-descendant-is-forbidden/></D:error>`)
		return
	}
	f.workingCalls++
	workingPath := fmt.Sprintf("/working/w%d", f.workingCalls)
	working := &strictVersionLifecycleFakeResource{
		body: version.body, color: version.color, typeInner: version.typeInner, controlled: true, checkedOut: true,
		current: source, historyPath: version.historyPath, predecessors: []string{source}, checkoutFork: version.checkoutFork,
		checkinFork: version.checkinFork, locks: map[string]bool{},
	}
	if f.options.contentCopyMutation {
		working.body = "mutated-copy"
		working.color = "black"
	}
	f.objects[workingPath] = working
	f.working[workingPath] = autoUpdate
	if apply {
		f.applyCalls++
	}
	version.checkouts = append(version.checkouts, workingPath)
	if !f.options.checkoutNoCache {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if f.options.checkoutLocationFault != "missing" {
		w.Header().Set("Location", f.location(r, workingPath, f.options.checkoutLocationFault))
	}
	status := http.StatusCreated
	if f.options.status200 {
		status = http.StatusOK
	}
	f.recordResponse(r, path, status, w.Header())
	w.WriteHeader(status)
	if f.options.responseBodies || f.options.checkoutResponseFault != "" {
		switch f.options.checkoutResponseFault {
		case "wrong-root":
			_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		case "malformed":
			_, _ = io.WriteString(w, `<D:checkout-response`)
		default:
			_, _ = io.WriteString(w, `<D:checkout-response xmlns:D="DAV:"/>`)
		}
	}
}

func (f *strictWorkingFake) descendant(candidate, ancestor string) bool {
	seen := map[string]bool{}
	for candidate != "" && !seen[candidate] {
		if candidate == ancestor {
			return true
		}
		seen[candidate] = true
		resource := f.objects[candidate]
		if resource == nil || len(resource.predecessors) == 0 {
			return false
		}
		candidate = resource.predecessors[0]
	}
	return false
}

func (f *strictWorkingFake) autoUpdateAllowed(working, target *strictVersionLifecycleFakeResource) bool {
	for _, predecessor := range working.predecessors {
		if f.descendant(predecessor, target.current) {
			return true
		}
	}
	return false
}

func (f *strictWorkingFake) recomputeGraph() {
	for _, resource := range f.objects {
		if resource.version {
			resource.successors = []string{}
			resource.checkouts = []string{}
		}
	}
	for path, resource := range f.objects {
		if !resource.version {
			continue
		}
		for _, predecessor := range resource.predecessors {
			if container := f.objects[predecessor]; container != nil && container.version {
				container.successors = append(container.successors, path)
			}
		}
	}
	for path := range f.working {
		resource := f.objects[path]
		if resource == nil || !resource.checkedOut {
			continue
		}
		if source := f.objects[resource.current]; source != nil && source.version {
			source.checkouts = append(source.checkouts, path)
		}
	}
	for _, resource := range f.objects {
		if resource.version {
			sort.Strings(resource.successors)
			sort.Strings(resource.checkouts)
		}
	}
}

func (f *strictWorkingFake) serveStaleError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	switch f.options.staleErrorFault {
	case "missing-error":
		w.WriteHeader(http.StatusForbidden)
		return
	case "malformed":
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<D:error`)
		return
	case "wrong-root":
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		return
	case "status-500":
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	precondition := "no-overwrite-by-auto-update"
	if f.options.staleErrorFault == "wrong-precondition" {
		precondition = "wrong-precondition"
	}
	errorXML := `<D:error xmlns:D="DAV:"><D:` + precondition + `/></D:error>`
	switch f.options.staleErrorFault {
	case "duplicate-error":
		errorXML = `<D:error xmlns:D="DAV:"><D:` + precondition + `/><D:` + precondition + `/></D:error>`
	case "nested-error":
		errorXML = `<D:error xmlns:D="DAV:"><D:description><D:` + precondition + `/></D:description></D:error>`
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, errorXML)
}

func (f *strictWorkingFake) serveCheckin(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	autoUpdate, ok := f.working[path]
	if !ok || resource == nil || !resource.checkedOut {
		w.WriteHeader(http.StatusConflict)
		return
	}
	source := f.objects[resource.current]
	if strings.Contains(source.checkinFork, "forbidden") && len(source.successors) != 0 {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<D:error xmlns:D="DAV:"><D:checkin-fork-forbidden/></D:error>`)
		return
	}
	if autoUpdate != "" {
		target := f.objects[autoUpdate]
		if target == nil || !f.autoUpdateAllowed(resource, target) {
			if f.options.staleMutate {
				resource.body = "mutated"
				if target != nil {
					target.body = "mutated"
				}
			}
			if !f.options.staleAccept {
				f.serveStaleError(w)
				return
			}
		}
	}
	history := f.objects[resource.historyPath]
	newPath := fmt.Sprintf("%s/%d", resource.historyPath, len(history.versions)+1)
	version := &strictVersionLifecycleFakeResource{
		body: resource.body, color: resource.color, typeInner: resource.typeInner, version: true, historyPath: resource.historyPath,
		name: fmt.Sprintf("%d", len(history.versions)+1), predecessors: append([]string(nil), resource.predecessors...),
		checkoutFork: resource.checkoutFork, checkinFork: resource.checkinFork, locks: map[string]bool{},
	}
	if f.options.newVersionMutation {
		version.body = "mutated-version"
		version.color = "black"
	}
	f.objects[newPath] = version
	history.versions = append(history.versions, newPath)
	if !f.options.keepWorking {
		delete(f.objects, path)
		delete(f.working, path)
	}
	if autoUpdate != "" && !f.options.autoUpdateMissing {
		target := f.objects[autoUpdate]
		target.body = version.body
		target.color = version.color
		target.typeInner = version.typeInner
		if f.options.autoUpdateWrong {
			target.current = resource.current
		} else {
			target.current = newPath
		}
		target.checkedOut = false
		target.predecessors = nil
	}
	if f.options.sentinelMutation {
		for candidate, item := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				item.body = "mutated"
				item.color = "red"
			}
		}
	}
	f.recomputeGraph()
	if !f.options.checkinNoCache {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if f.options.checkinLocationFault != "missing" {
		w.Header().Set("Location", f.location(r, newPath, f.options.checkinLocationFault))
	}
	status := http.StatusCreated
	if f.options.status200 {
		status = http.StatusOK
	}
	f.recordResponse(r, path, status, w.Header())
	w.WriteHeader(status)
	if f.options.responseBodies || f.options.checkinResponseFault != "" {
		switch f.options.checkinResponseFault {
		case "wrong-root":
			_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		case "malformed":
			_, _ = io.WriteString(w, `<D:checkin-response`)
		default:
			_, _ = io.WriteString(w, `<D:checkin-response xmlns:D="DAV:"/>`)
		}
	}
}

func (f *strictWorkingFake) responseSnapshot() []strictWorkingFakeResponse {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]strictWorkingFakeResponse, len(f.responses))
	for index, response := range f.responses {
		out[index] = strictWorkingFakeResponse{method: response.method, path: response.path, status: response.status, header: response.header.Clone()}
	}
	return out
}

func (f *strictWorkingFake) counters() map[string]int {
	return f.strictVersionLifecycleFake.counters()
}

func (f *strictWorkingFake) reset() {
	f.strictVersionLifecycleFake.reset()
	f.working = map[string]string{}
	f.workingCalls = 0
	f.applyCalls = 0
	f.responses = nil
}

func strictWorkingFakeClean(t *testing.T, fake *strictWorkingFake) {
	t.Helper()
	strictVersionLifecycleFakeClean(t, fake.strictVersionLifecycleFake)
	if len(fake.working) != 0 {
		t.Errorf("working registry was not cleaned: %v", fake.working)
	}
}
