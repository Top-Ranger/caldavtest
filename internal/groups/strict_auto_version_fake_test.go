package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type strictAutoVersionFakeOptions struct {
	fault            string
	relative         bool
	noClass2         bool
	noCollection     bool
	responseBodies   bool
	status200        bool
	autoRefused      string
	lockRefused      bool
	timeoutOverride  int
	mutation         string
	copyAutoVC       bool
	noVersionHistory bool
}

type strictAutoVersionFake struct {
	*strictVersionLifecycleFake
	options        strictAutoVersionFakeOptions
	mu             sync.Mutex
	lockCalls      int
	deleteCalls    int
	expirations    map[string]time.Time
	autoCheckedOut map[string]bool
	lockAssociated map[string]bool
}

func newStrictAutoVersionFake(options strictAutoVersionFakeOptions) *strictAutoVersionFake {
	base := newStrictVersionWrongStateFake(strictVersionWrongStateFakeOptions{fault: options.fault, relative: options.relative, noClass2: options.noClass2, noCollection: options.noCollection})
	base.responseBody = options.responseBodies
	return &strictAutoVersionFake{
		strictVersionLifecycleFake: base, options: options,
		expirations: map[string]time.Time{}, autoCheckedOut: map[string]bool{}, lockAssociated: map[string]bool{},
	}
}

func (f *strictAutoVersionFake) record(r *http.Request, path string, body []byte) {
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictVersionLifecycleFakeExchange{method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
}

func (f *strictAutoVersionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.EscapedPath()
	if path == "/home" {
		path = "/home/"
	}
	body, _ := io.ReadAll(r.Body)
	f.record(r, path, body)
	f.expireLocks()
	switch r.Method {
	case "OPTIONS":
		f.serveOPTIONS(w, r)
	case "PROPFIND":
		f.servePROPFIND(w, r, path, body)
	case "MKCOL":
		f.serveMKCOL(w, path)
	case "PUT":
		f.servePUT(w, r, path, body)
	case "PROPPATCH":
		f.servePROPPATCH(w, r, path, body)
	case "GET":
		f.serveGET(w, path)
	case "VERSION-CONTROL":
		f.strictVersionLifecycleFake.serveVersionControl(w, r, path)
		f.recomputeGraph()
	case "CHECKOUT":
		f.strictVersionLifecycleFake.serveCheckout(w, r, path)
		delete(f.autoCheckedOut, path)
		delete(f.lockAssociated, path)
		f.recomputeGraph()
	case "CHECKIN":
		f.strictVersionLifecycleFake.serveCheckin(w, r, path)
		delete(f.autoCheckedOut, path)
		delete(f.lockAssociated, path)
		f.recomputeGraph()
	case "COPY":
		f.serveCOPY(w, r, path)
	case "MOVE":
		f.serveMOVE(w, r, path)
	case "DELETE":
		f.serveDELETE(w, r, path)
	case "LOCK":
		f.serveLOCK(w, r, path)
	case "UNLOCK":
		f.serveUNLOCK(w, r, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictAutoVersionFake) writeError(w http.ResponseWriter, status int, precondition string) {
	if status == 0 {
		status = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<D:error xmlns:D="DAV:"><D:`+precondition+`/></D:error>`)
}

func (f *strictAutoVersionFake) validLock(resource *strictVersionLifecycleFakeResource, path, header string) bool {
	if f.options.mutation == "lock-not-enforced" && resource != nil && header != "" {
		return true
	}
	if resource == nil || !strings.Contains(header, "<"+path+">") {
		return false
	}
	for token := range resource.locks {
		if strings.Contains(header, "<"+token+">") {
			if expiry, ok := f.expirations[token]; ok && !time.Now().Before(expiry) {
				return false
			}
			return true
		}
	}
	return false
}

func (f *strictAutoVersionFake) recomputeGraph() {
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
	for path, resource := range f.objects {
		if !resource.controlled || resource.version || !resource.checkedOut {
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

func (f *strictAutoVersionFake) syncCollection(path string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || !resource.collection {
		return
	}
	bindings := map[string]string{}
	parent := strings.TrimSuffix(path, "/") + "/"
	for candidate, child := range f.objects {
		if child.controlled && !child.version && child.historyPath != "" && strictVersionLifecycleFakeDirectChild(candidate, parent) {
			bindings[candidate[strings.LastIndex(candidate, "/")+1:]] = child.historyPath
		}
	}
	resource.bindingHistories = bindings
}

func (f *strictAutoVersionFake) autoCheckout(path string, lockAssociated bool) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || resource.checkedOut {
		return
	}
	resource.checkedOut = true
	resource.predecessors = []string{resource.current}
	f.autoCheckedOut[path] = true
	f.lockAssociated[path] = lockAssociated
	f.recomputeGraph()
}

func (f *strictAutoVersionFake) autoCheckin(path string) string {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || !resource.checkedOut {
		return ""
	}
	if resource.collection && f.options.mutation != "collection-no-binding-update" {
		f.syncCollection(path)
	}
	history := f.objects[resource.historyPath]
	if history == nil {
		return ""
	}
	number := strconv.Itoa(len(history.versions) + 1)
	newPath := resource.historyPath + "/" + number
	version := &strictVersionLifecycleFakeResource{
		body: resource.body, color: resource.color, typeInner: resource.typeInner, version: true,
		historyPath: resource.historyPath, name: number, predecessors: append([]string(nil), resource.predecessors...),
		checkoutFork: resource.checkoutFork, checkinFork: resource.checkinFork,
		collection: resource.collection, bindingHistories: strictVersionLifecycleFakeBindings(resource.bindingHistories), locks: map[string]bool{},
	}
	if f.options.mutation == "new-version-content" {
		version.body = "mutated-version"
	}
	f.objects[newPath] = version
	history.versions = append(history.versions, newPath)
	resource.current = newPath
	resource.checkedOut = false
	resource.predecessors = nil
	delete(f.autoCheckedOut, path)
	delete(f.lockAssociated, path)
	f.recomputeGraph()
	return newPath
}

func (f *strictAutoVersionFake) beginModification(path string, header string) (bool, string) {
	resource := f.objects[path]
	if f.options.mutation == "no-auto-checkout" && resource != nil && resource.controlled && !resource.checkedOut {
		return resource.autoVersion == "checkout-checkin" || resource.autoVersion == "checkout-unlocked-checkin", ""
	}
	if resource == nil || !resource.controlled || resource.checkedOut {
		if resource != nil && len(resource.locks) != 0 && !f.validLock(resource, path, header) {
			return false, "cannot-modify-version-controlled-content"
		}
		return false, ""
	}
	locked := f.validLock(resource, path, header)
	if len(resource.locks) != 0 && !locked {
		return false, "cannot-modify-version-controlled-content"
	}
	switch resource.autoVersion {
	case "checkout-checkin":
		f.autoCheckout(path, locked)
		return true, ""
	case "checkout-unlocked-checkin":
		f.autoCheckout(path, locked)
		return !locked, ""
	case "checkout":
		f.autoCheckout(path, locked)
		return false, ""
	case "locked-checkout":
		if !locked && f.options.mutation != "locked-checkout-allowed" {
			return false, "cannot-modify-version-controlled-content"
		}
		f.autoCheckout(path, locked)
		return false, ""
	default:
		return false, "cannot-modify-version-controlled-content"
	}
}

func (f *strictAutoVersionFake) finishModification(path string, immediate bool) {
	if f.options.mutation == "immediate-checkin-ignored" {
		return
	}
	if immediate && f.autoCheckedOut[path] {
		f.autoCheckin(path)
	}
}

func (f *strictAutoVersionFake) parent(path string) (string, *strictVersionLifecycleFakeResource) {
	parentPath := strictVersionLifecycleFakeParent(path)
	if parent := f.objects[parentPath]; parent != nil {
		return parentPath, parent
	}
	parentPath = strings.TrimSuffix(parentPath, "/")
	return parentPath, f.objects[parentPath]
}

func (f *strictAutoVersionFake) beginParent(path, header, precondition string) (string, bool, string) {
	parentPath, parent := f.parent(path)
	if parent == nil || !parent.controlled || !parent.collection || parent.checkedOut {
		return "", false, ""
	}
	if f.options.mutation == "collection-no-auto-checkout" {
		return "", false, ""
	}
	if f.options.mutation == "collection-refusal-allowed" && parent.autoVersion == "locked-checkout" {
		f.autoCheckout(parentPath, false)
		return parentPath, false, ""
	}
	immediate, failure := f.beginModification(parentPath, header)
	if failure != "" {
		return "", false, precondition
	}
	return parentPath, immediate, ""
}

func (f *strictAutoVersionFake) finishParent(path string, immediate bool) {
	if path == "" {
		return
	}
	if f.options.mutation != "collection-no-binding-update" {
		f.syncCollection(path)
	}
	f.finishModification(path, immediate)
}

func (f *strictAutoVersionFake) expireLocks() {
	now := time.Now()
	for token, expiry := range f.expirations {
		if now.Before(expiry) {
			continue
		}
		for path, resource := range f.objects {
			if !resource.locks[token] {
				continue
			}
			if f.options.mutation != "timeout-no-auto-checkin" && resource.controlled && resource.checkedOut && f.autoCheckedOut[path] && f.lockAssociated[path] {
				f.autoCheckin(path)
			}
			delete(resource.locks, token)
			delete(f.expirations, token)
		}
		delete(f.expirations, token)
	}
}

func (f *strictAutoVersionFake) serveOPTIONS(w http.ResponseWriter, r *http.Request) {
	recorder := httptest.NewRecorder()
	f.strictVersionLifecycleFake.serveOptions(recorder, r)
	if f.options.noVersionHistory {
		var tokens []string
		for _, value := range recorder.Header().Values("DAV") {
			for _, token := range strings.Split(value, ",") {
				if strings.TrimSpace(token) != "version-history" {
					tokens = append(tokens, strings.TrimSpace(token))
				}
			}
		}
		recorder.Header().Set("DAV", strings.Join(tokens, ", "))
	}
	for key, values := range recorder.Header() {
		w.Header()[key] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = io.Copy(w, recorder.Body)
}

func (f *strictAutoVersionFake) servePROPFIND(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if r.Header.Get("Depth") != "1" || resource == nil || !resource.collection || strings.HasSuffix(path, "/") {
		f.strictVersionLifecycleFake.servePropfind(w, r, path, body)
		return
	}
	requested := strictVersionLifecycleFakeRequested(body)
	paths := []string{path}
	parent := path + "/"
	for candidate := range f.objects {
		if strictVersionLifecycleFakeDirectChild(candidate, parent) {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	responses := make([]string, 0, len(paths))
	for _, candidate := range paths {
		responses = append(responses, strictVersionLifecycleFakeResponse(f.strictVersionLifecycleFake, r, candidate, f.objects[candidate], requested))
	}
	strictVersionLifecycleFakeWriteMultistatus(w, responses)
}

func (f *strictAutoVersionFake) serveMKCOL(w http.ResponseWriter, path string) {
	if f.options.fault == "mkcol-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.objects[path] != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parent := strictVersionLifecycleFakeParent(path)
	if parent != "/" && f.objects[parent] == nil && f.objects[strings.TrimSuffix(parent, "/")] == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	f.objects[path] = f.newResource(path, true)
	w.WriteHeader(http.StatusCreated)
}

func (f *strictAutoVersionFake) servePUT(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	if f.options.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource != nil && resource.version {
		f.writeError(w, http.StatusConflict, "cannot-modify-version")
		return
	}
	parentPath, parentImmediate, parentFailure := "", false, ""
	if resource != nil && resource.controlled {
		parentPath, parentImmediate, parentFailure = f.beginParent(path, r.Header.Get("If"), "cannot-modify-checked-in-parent")
		if parentFailure != "" {
			f.writeError(w, http.StatusConflict, parentFailure)
			return
		}
	}
	immediate, failure := f.beginModification(path, r.Header.Get("If"))
	if failure != "" {
		if f.options.mutation == "refusal-mutation" && resource != nil {
			resource.body = "mutated-refusal"
		}
		if f.options.mutation == "wrong-precondition" {
			failure = "wrong-precondition"
		}
		f.writeError(w, http.StatusConflict, failure)
		return
	}
	if resource == nil {
		resource = f.newResource(path, false)
		f.objects[path] = resource
	}
	resource.body = string(body)
	if f.options.mutation == "content" && resource.controlled {
		resource.body = "mutated-content"
	}
	f.finishModification(path, immediate)
	f.finishParent(parentPath, parentImmediate)
	if f.options.mutation == "sentinel" && !strings.HasSuffix(path, "/sentinel.txt") {
		for candidate, item := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				item.body = "mutated-sentinel"
				item.color = "red"
			}
		}
	}
	status := http.StatusCreated
	if f.options.status200 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
}

func (f *strictAutoVersionFake) servePROPPATCH(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	property, value, _ := strictVersionLifecycleFakePatchValue(body)
	if resource.version {
		f.writeError(w, http.StatusConflict, "cannot-modify-version")
		return
	}
	immediate := false
	if property == "color" {
		var failure string
		immediate, failure = f.beginModification(path, r.Header.Get("If"))
		if failure != "" {
			if f.options.mutation == "refusal-mutation" {
				resource.color = "mutated-refusal"
			}
			if f.options.mutation == "wrong-precondition" {
				f.writeError(w, http.StatusConflict, "wrong-precondition")
				return
			}
			f.writeError(w, http.StatusConflict, "cannot-modify-version-controlled-property")
			return
		}
	} else if property == "auto-version" && (f.options.autoRefused == "*" || f.options.autoRefused == value) {
		f.writeError(w, http.StatusForbidden, "supported-live-property")
		return
	}
	switch property {
	case "color":
		resource.color = value
	case "auto-version":
		resource.autoVersion = value
	default:
		f.writeError(w, http.StatusConflict, "cannot-modify-protected-property")
		return
	}
	if f.options.mutation == "auto-setup-mutation" && property == "auto-version" {
		resource.color = "mutated-auto-setup"
	}
	f.finishModification(path, immediate)
	response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path)) + `</D:href><D:propstat><D:prop>` + strictVersionLifecycleFakePropertyXML(property, "", http.StatusOK) + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
}

func (f *strictAutoVersionFake) serveGET(w http.ResponseWriter, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	value := resource.body
	if f.options.mutation == "old-version-content" && resource.version && resource.name == "1" {
		value = "mutated-old-version"
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, value)
}

func (f *strictAutoVersionFake) serveLOCK(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.options.noClass2 || f.options.lockRefused {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.lockCalls++
	token := fmt.Sprintf("urn:uuid:strict-auto-version-%d", f.lockCalls)
	seconds := f.options.timeoutOverride
	if seconds == 0 {
		seconds, _ = strconv.Atoi(strings.TrimPrefix(r.Header.Get("Timeout"), "Second-"))
	}
	if seconds <= 0 {
		seconds = 300
	}
	if resource.locks == nil {
		resource.locks = map[string]bool{}
	}
	resource.locks[token] = true
	f.expirations[token] = time.Now().Add(time.Duration(seconds) * time.Second)
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`+token+`</D:href></D:locktoken><D:lockroot><D:href>`+strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path))+`</D:href></D:lockroot><D:timeout>Second-`+strconv.Itoa(seconds)+`</D:timeout></D:activelock></D:lockdiscovery></D:prop>`)
}

func (f *strictAutoVersionFake) serveUNLOCK(w http.ResponseWriter, r *http.Request, path string) {
	if f.options.mutation == "unlock-cleanup-refused" && f.lockCalls >= 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
	if token == "" || !resource.locks[token] {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.options.mutation != "unlock-no-auto-checkin" && resource.controlled && resource.checkedOut && f.autoCheckedOut[path] && f.lockAssociated[path] {
		f.autoCheckin(path)
	}
	delete(resource.locks, token)
	delete(f.expirations, token)
	w.WriteHeader(http.StatusOK)
}

func (f *strictAutoVersionFake) serveDELETE(w http.ResponseWriter, r *http.Request, path string) {
	f.deleteCalls++
	if f.options.mutation == "cleanup-refused" && f.deleteCalls > 4 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if resource.version {
		f.writeError(w, http.StatusConflict, "no-version-delete")
		return
	}
	if f.options.mutation == "delete-auto-checkin" && resource.controlled && !resource.checkedOut {
		f.autoCheckout(path, false)
		f.autoCheckin(path)
	}
	parentPath, parentImmediate, parentFailure := "", false, ""
	if resource.controlled {
		parentPath, parentImmediate, parentFailure = f.beginParent(path, r.Header.Get("If"), "cannot-modify-checked-in-parent")
		if parentFailure != "" {
			f.writeError(w, http.StatusConflict, parentFailure)
			return
		}
	}
	if f.options.fault == "cleanup-residual-sentinel" && resource.collection {
		delete(f.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	recorder := newStrictAutoVersionResponseRecorder()
	f.strictVersionLifecycleFake.serveDeleteBase(recorder, path)
	if recorder.status < 200 || recorder.status >= 300 {
		w.WriteHeader(recorder.status)
		return
	}
	prefix := strings.TrimSuffix(path, "/") + "/"
	for candidate := range f.autoCheckedOut {
		if candidate == path || strings.HasPrefix(candidate, prefix) {
			delete(f.autoCheckedOut, candidate)
		}
	}
	for candidate := range f.lockAssociated {
		if candidate == path || strings.HasPrefix(candidate, prefix) {
			delete(f.lockAssociated, candidate)
		}
	}
	f.finishParent(parentPath, parentImmediate)
	f.recomputeGraph()
	w.WriteHeader(recorder.status)
}

type strictAutoVersionResponseRecorder struct {
	header http.Header
	status int
}

func newStrictAutoVersionResponseRecorder() *strictAutoVersionResponseRecorder {
	return &strictAutoVersionResponseRecorder{header: http.Header{}, status: http.StatusOK}
}

func (r *strictAutoVersionResponseRecorder) Header() http.Header {
	return r.header
}

func (r *strictAutoVersionResponseRecorder) WriteHeader(status int) {
	r.status = status
}

func (r *strictAutoVersionResponseRecorder) Write(value []byte) (int, error) {
	return len(value), nil
}

func (f *strictAutoVersionFake) serveCOPY(w http.ResponseWriter, r *http.Request, path string) {
	source := f.objects[path]
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if source.version && source.collection {
		f.writeError(w, http.StatusConflict, "cannot-copy-collection-version")
		return
	}
	if f.options.mutation == "copy-source-mutation" {
		source.body = "mutated-source"
		source.color = "red"
	}
	destination := strictVersionLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	target := f.objects[destination]
	existed := target != nil
	if existed && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	parentPath, parentImmediate, parentFailure := "", false, ""
	if target != nil && target.controlled {
		parentPath, parentImmediate, parentFailure = f.beginParent(destination, r.Header.Get("If"), "cannot-modify-destination-checked-in-parent")
		if parentFailure != "" {
			f.writeError(w, http.StatusConflict, parentFailure)
			return
		}
	}
	immediate := false
	if target != nil {
		if target.version {
			f.writeError(w, http.StatusConflict, "cannot-modify-version")
			return
		}
		var failure string
		immediate, failure = f.beginModification(destination, r.Header.Get("If"))
		if failure != "" {
			f.writeError(w, http.StatusConflict, failure)
			return
		}
	} else {
		target = &strictVersionLifecycleFakeResource{collection: source.collection, locks: map[string]bool{}}
		f.objects[destination] = target
	}
	target.body = source.body
	target.color = source.color
	target.typeInner = source.typeInner
	target.collection = source.collection
	if f.options.mutation == "copy-versioning-properties" {
		target.controlled = source.controlled
		target.current = source.current
		target.historyPath = source.historyPath
		target.autoVersion = source.autoVersion
	}
	if f.options.copyAutoVC && !existed {
		f.strictVersionLifecycleFake.newVersionLocked(destination, "1")
	}
	if f.options.mutation != "copy-no-auto-checkin" {
		f.finishModification(destination, immediate)
	}
	f.finishParent(parentPath, parentImmediate)
	f.recomputeGraph()
	if existed {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictAutoVersionFake) serveMOVE(w http.ResponseWriter, r *http.Request, path string) {
	source := f.objects[path]
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if source.version {
		f.writeError(w, http.StatusConflict, "cannot-rename-version")
		return
	}
	destination := strictVersionLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.objects[destination] != nil && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	sourceParent, sourceImmediate, sourceFailure := "", false, ""
	destinationParent, destinationImmediate, destinationFailure := "", false, ""
	if source.controlled {
		sourceParent, sourceImmediate, sourceFailure = f.beginParent(path, r.Header.Get("If"), "cannot-modify-checked-in-parent")
		if sourceFailure != "" {
			f.writeError(w, http.StatusConflict, sourceFailure)
			return
		}
		destinationParent, destinationImmediate, destinationFailure = f.beginParent(destination, r.Header.Get("If"), "cannot-modify-destination-checked-in-parent")
		if destinationFailure != "" {
			f.writeError(w, http.StatusConflict, destinationFailure)
			return
		}
	}
	delete(f.objects, path)
	if f.options.mutation == "move-drops-versioning" {
		f.objects[destination] = &strictVersionLifecycleFakeResource{body: source.body, color: source.color, typeInner: source.typeInner, collection: source.collection, locks: map[string]bool{}}
	} else {
		f.objects[destination] = source
	}
	if f.autoCheckedOut[path] {
		f.autoCheckedOut[destination] = true
		delete(f.autoCheckedOut, path)
	}
	if f.lockAssociated[path] {
		f.lockAssociated[destination] = true
		delete(f.lockAssociated, path)
	}
	if destinationParent == sourceParent {
		destinationImmediate = destinationImmediate || sourceImmediate
		sourceParent = ""
	}
	f.finishParent(sourceParent, sourceImmediate)
	f.finishParent(destinationParent, destinationImmediate)
	f.recomputeGraph()
	w.WriteHeader(http.StatusCreated)
}

func (f *strictAutoVersionFake) counters() map[string]int {
	return f.strictVersionLifecycleFake.counters()
}

func (f *strictAutoVersionFake) reset() {
	f.strictVersionLifecycleFake.reset()
	f.expirations = map[string]time.Time{}
	f.autoCheckedOut = map[string]bool{}
	f.lockAssociated = map[string]bool{}
	f.lockCalls = 0
	f.deleteCalls = 0
}

func strictAutoVersionFakeClean(t *testing.T, fake *strictAutoVersionFake) {
	t.Helper()
	strictVersionLifecycleFakeClean(t, fake.strictVersionLifecycleFake)
	if len(fake.expirations) != 0 || len(fake.autoCheckedOut) != 0 || len(fake.lockAssociated) != 0 {
		t.Errorf("automatic versioning state was not cleaned: expirations=%v auto=%v associated=%v", fake.expirations, fake.autoCheckedOut, fake.lockAssociated)
	}
	for path, resource := range fake.objects {
		if len(resource.locks) != 0 {
			t.Errorf("locks remain on %s: %v", path, resource.locks)
		}
	}
}
