package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

type strictForkRollbackFakeOptions struct {
	fault                string
	profile              string
	mutation             string
	relative             bool
	responseBodies       bool
	status200            bool
	noWorking            bool
	noClass2             bool
	lockRefused          bool
	predecessorReadonly  bool
	timeoutOverride      int
	explicitUnlockRemove bool
	topLevelMixed        bool
	errorStatus          int
}

type strictForkRollbackFake struct {
	*strictVersionLifecycleFake
	options        strictForkRollbackFakeOptions
	working        map[string]bool
	autoCheckedOut map[string]bool
	lockAssociated map[string]bool
	expirations    map[string]time.Time
	workingCalls   int
}

type strictForkRollbackFakeSnapshot struct {
	profile        string
	objects        map[string]*strictVersionLifecycleFakeResource
	working        map[string]bool
	autoCheckedOut map[string]bool
	lockAssociated map[string]bool
	expirations    map[string]time.Time
	versionCalls   int
	historyCalls   int
	lockCalls      int
	workingCalls   int
}

func newStrictForkRollbackFake(options strictForkRollbackFakeOptions) *strictForkRollbackFake {
	base := newStrictVersionWrongStateFake(strictVersionWrongStateFakeOptions{relative: options.relative, noClass2: options.noClass2, lockRefused: options.lockRefused, predecessorReadonly: options.predecessorReadonly, errorStatus: options.errorStatus})
	base.responseBody = options.responseBodies
	switch options.fault {
	case "options-refused", "no-version-control-token", "no-checkout-in-place", "no-history-collection", "options-cross-origin", "home-refused", "mkcol-refused", "put-refused", "cleanup-refused", "history-delete-refused", "residual-version", "cleanup-residual-sentinel", "version-control-500":
		base.fault = options.fault
	}
	if options.noClass2 {
		base.class2 = false
	}
	return &strictForkRollbackFake{
		strictVersionLifecycleFake: base,
		options:                    options,
		working:                    map[string]bool{},
		autoCheckedOut:             map[string]bool{},
		lockAssociated:             map[string]bool{},
		expirations:                map[string]time.Time{},
	}
}

func strictForkRollbackFakeProfilePath(path string) string {
	for _, segment := range strings.Split(path, "/") {
		if index := strings.Index(segment, "-fork-rollback-"); index >= 0 {
			return segment[index+len("-fork-rollback-"):]
		}
	}
	return ""
}

func (f *strictForkRollbackFake) profile(path string) string {
	if resource := f.objects[path]; resource != nil && resource.profile != "" {
		return resource.profile
	}
	return strictForkRollbackFakeProfilePath(path)
}

func (f *strictForkRollbackFake) targeted(path string) bool {
	return f.options.profile != "" && f.profile(path) == f.options.profile
}

func (f *strictForkRollbackFake) mutation(path, mutation string) bool {
	return f.targeted(path) && f.options.mutation == mutation
}

func (f *strictForkRollbackFake) record(r *http.Request, path string, body []byte) {
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictVersionLifecycleFakeExchange{method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
}

func (f *strictForkRollbackFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		f.strictVersionLifecycleFake.servePropfind(w, r, path, body)
	case "MKCOL":
		f.serveMKCOL(w, path)
	case "PUT":
		f.servePUT(w, r, path, body)
	case "PROPPATCH":
		f.servePROPPATCH(w, r, path, body)
	case "GET":
		f.serveGET(w, path)
	case "VERSION-CONTROL":
		f.serveVersionControl(w, r, path)
	case "CHECKOUT":
		f.serveCHECKOUT(w, r, path, body)
	case "CHECKIN":
		f.serveCHECKIN(w, r, path, body)
	case "COPY":
		f.serveCOPY(w, r, path)
	case "LOCK":
		f.serveLOCK(w, r, path)
	case "UNLOCK":
		f.serveUNLOCK(w, r, path)
	case "UNCHECKOUT":
		f.serveUNCHECKOUT(w, r, path)
	case "DELETE":
		f.serveDELETE(w, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func strictForkRollbackFakeCloneResource(resource *strictVersionLifecycleFakeResource) *strictVersionLifecycleFakeResource {
	if resource == nil {
		return nil
	}
	cloned := *resource
	cloned.predecessors = append([]string(nil), resource.predecessors...)
	cloned.successors = append([]string(nil), resource.successors...)
	cloned.checkouts = append([]string(nil), resource.checkouts...)
	cloned.versions = append([]string(nil), resource.versions...)
	if resource.locks != nil {
		cloned.locks = map[string]bool{}
		for token, value := range resource.locks {
			cloned.locks[token] = value
		}
	}
	if resource.bindingHistories != nil {
		cloned.bindingHistories = map[string]string{}
		for name, value := range resource.bindingHistories {
			cloned.bindingHistories[name] = value
		}
	}
	return &cloned
}

func strictForkRollbackFakeCloneObjects(objects map[string]*strictVersionLifecycleFakeResource) map[string]*strictVersionLifecycleFakeResource {
	cloned := map[string]*strictVersionLifecycleFakeResource{}
	for path, resource := range objects {
		cloned[path] = strictForkRollbackFakeCloneResource(resource)
	}
	return cloned
}

func strictForkRollbackFakeCloneMap(values map[string]bool) map[string]bool {
	cloned := map[string]bool{}
	for path, value := range values {
		cloned[path] = value
	}
	return cloned
}

func (f *strictForkRollbackFake) ownsProfile(path, profile string) bool {
	if profile == "" {
		return true
	}
	if resource := f.objects[path]; resource != nil && resource.profile == profile {
		return true
	}
	return strictForkRollbackFakeProfilePath(path) == profile
}

func (f *strictForkRollbackFake) snapshot(path string) strictForkRollbackFakeSnapshot {
	profile := f.profile(path)
	objects := map[string]*strictVersionLifecycleFakeResource{}
	for candidate, resource := range f.objects {
		if f.ownsProfile(candidate, profile) {
			objects[candidate] = strictForkRollbackFakeCloneResource(resource)
		}
	}
	expirations := map[string]time.Time{}
	for token, expiry := range f.expirations {
		expirations[token] = expiry
	}
	return strictForkRollbackFakeSnapshot{
		profile: profile, objects: objects, working: strictForkRollbackFakeCloneMap(f.working),
		autoCheckedOut: strictForkRollbackFakeCloneMap(f.autoCheckedOut), lockAssociated: strictForkRollbackFakeCloneMap(f.lockAssociated),
		expirations: expirations, versionCalls: f.versionCalls, historyCalls: f.historyCalls, lockCalls: f.lockCalls, workingCalls: f.workingCalls,
	}
}

func (f *strictForkRollbackFake) restore(snapshot strictForkRollbackFakeSnapshot, path string) {
	if f.mutation(path, "partial-rollback") || f.mutation(path, "sentinel-mutation") || f.mutation(path, "setup-refusal-mutation") {
		return
	}
	if snapshot.profile == "" {
		f.objects = strictForkRollbackFakeCloneObjects(snapshot.objects)
	} else {
		for candidate := range f.objects {
			if f.ownsProfile(candidate, snapshot.profile) {
				delete(f.objects, candidate)
			}
		}
		for candidate, resource := range snapshot.objects {
			f.objects[candidate] = strictForkRollbackFakeCloneResource(resource)
		}
	}
	f.working = strictForkRollbackFakeCloneMap(snapshot.working)
	f.autoCheckedOut = strictForkRollbackFakeCloneMap(snapshot.autoCheckedOut)
	f.lockAssociated = strictForkRollbackFakeCloneMap(snapshot.lockAssociated)
	f.expirations = map[string]time.Time{}
	for token, expiry := range snapshot.expirations {
		f.expirations[token] = expiry
	}
	f.versionCalls = snapshot.versionCalls
	f.historyCalls = snapshot.historyCalls
	f.lockCalls = snapshot.lockCalls
	f.workingCalls = snapshot.workingCalls
}

func (f *strictForkRollbackFake) recomputeGraph() {
	for _, resource := range f.objects {
		if resource.version {
			resource.successors = nil
			resource.checkouts = nil
		}
	}
	for path, resource := range f.objects {
		if !resource.version {
			continue
		}
		for _, predecessor := range resource.predecessors {
			if container := f.objects[predecessor]; container != nil && container.version {
				container.successors = strictVersionLifecycleFakeUnique(append(container.successors, path))
			}
		}
	}
	for path, resource := range f.objects {
		if !resource.controlled || resource.version || !resource.checkedOut {
			continue
		}
		if source := f.objects[resource.current]; source != nil && source.version {
			source.checkouts = strictVersionLifecycleFakeUnique(append(source.checkouts, path))
		}
	}
	for _, resource := range f.objects {
		if resource.version {
			sort.Strings(resource.successors)
			sort.Strings(resource.checkouts)
		}
	}
}

func (f *strictForkRollbackFake) reject(path, precondition string) bool {
	return precondition != "" && !f.mutation(path, "accept")
}

func (f *strictForkRollbackFake) writeError(w http.ResponseWriter, path, precondition string) {
	status := f.options.errorStatus
	if status == 0 {
		status = http.StatusConflict
	}
	actual := precondition
	if f.mutation(path, "wrong-precondition") {
		actual = "wrong-precondition"
	}
	if f.mutation(path, "partial-rollback") || f.mutation(path, "setup-refusal-mutation") {
		if resource := f.objects[path]; resource != nil {
			resource.body = "mutated-partial"
			resource.color = "red"
		}
	}
	if f.mutation(path, "sentinel-mutation") {
		for candidate, resource := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				resource.body = "mutated-sentinel"
				resource.color = "red"
			}
		}
	}
	if f.mutation(path, "status-500") {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.mutation(path, "missing-error") {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.mutation(path, "malformed-error") {
		_, _ = io.WriteString(w, `<D:error`)
		return
	}
	if f.mutation(path, "wrong-root") {
		_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		return
	}
	_, _ = io.WriteString(w, `<D:error xmlns:D="DAV:"><D:`+actual+`/></D:error>`)
}

func (f *strictForkRollbackFake) checkoutPrecondition(sourcePath string, forkOK bool) string {
	source := f.objects[sourcePath]
	if source == nil || !source.version {
		return "must-be-checked-in"
	}
	if len(source.successors) != 0 {
		if strings.Contains(source.checkoutFork, "forbidden") {
			return "checkout-of-version-with-descendant-is-forbidden"
		}
		if strings.Contains(source.checkoutFork, "discouraged") && !forkOK {
			return "checkout-of-version-with-descendant-is-discouraged"
		}
	}
	if len(source.checkouts) != 0 {
		if strings.Contains(source.checkoutFork, "forbidden") {
			return "checkout-of-checked-out-version-is-forbidden"
		}
		if strings.Contains(source.checkoutFork, "discouraged") && !forkOK {
			return "checkout-of-checked-out-version-is-discouraged"
		}
	}
	return ""
}

func (f *strictForkRollbackFake) checkinPrecondition(resource *strictVersionLifecycleFakeResource, forkOK bool) string {
	predecessors := resource.predecessors
	if len(predecessors) == 0 {
		predecessors = []string{resource.current}
	}
	for _, path := range predecessors {
		predecessor := f.objects[path]
		if predecessor == nil || !predecessor.version || predecessor.historyPath != resource.historyPath {
			return "version-history-is-tree"
		}
	}
	for _, path := range predecessors {
		predecessor := f.objects[path]
		if len(predecessor.successors) == 0 {
			continue
		}
		if strings.Contains(predecessor.checkinFork, "forbidden") {
			return "checkin-fork-forbidden"
		}
		if strings.Contains(predecessor.checkinFork, "discouraged") && !forkOK {
			return "checkin-fork-discouraged"
		}
	}
	return ""
}

func (f *strictForkRollbackFake) autoCheckout(path string, locked bool) {
	resource := f.objects[path]
	resource.checkedOut = true
	resource.predecessors = []string{resource.current}
	source := f.objects[resource.current]
	if source != nil {
		resource.checkoutFork = source.checkoutFork
		resource.checkinFork = source.checkinFork
	}
	f.autoCheckedOut[path] = true
	f.lockAssociated[path] = locked
	f.recomputeGraph()
}

func (f *strictForkRollbackFake) createVersion(path string) string {
	resource := f.objects[path]
	history := f.objects[resource.historyPath]
	number := len(history.versions) + 1
	newPath := resource.historyPath + "/" + strconv.Itoa(number)
	for f.objects[newPath] != nil {
		number++
		newPath = resource.historyPath + "/" + strconv.Itoa(number)
	}
	predecessors := append([]string(nil), resource.predecessors...)
	if len(predecessors) == 0 {
		predecessors = []string{resource.current}
	}
	version := &strictVersionLifecycleFakeResource{
		body: resource.body, color: resource.color, typeInner: resource.typeInner, version: true,
		historyPath: resource.historyPath, name: strconv.Itoa(number), predecessors: predecessors,
		checkoutFork: resource.checkoutFork, checkinFork: resource.checkinFork,
		collection: resource.collection, profile: resource.profile,
		bindingHistories: strictVersionLifecycleFakeBindings(resource.bindingHistories), locks: map[string]bool{},
	}
	f.objects[newPath] = version
	history.versions = append(history.versions, newPath)
	if f.working[path] {
		delete(f.objects, path)
		delete(f.working, path)
	} else {
		resource.current = newPath
		resource.checkedOut = false
		resource.predecessors = nil
	}
	delete(f.autoCheckedOut, path)
	delete(f.lockAssociated, path)
	f.recomputeGraph()
	return newPath
}

func (f *strictForkRollbackFake) serveOPTIONS(w http.ResponseWriter, r *http.Request) {
	if f.options.fault == "lock-options-refused" && r.Header.Get("Content-Type") == "" && strings.Contains(r.URL.EscapedPath(), "unlock-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	recorder := httptest.NewRecorder()
	f.strictVersionLifecycleFake.serveOptions(recorder, r)
	values := recorder.Header().Values("DAV")
	var tokens []string
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			token = strings.TrimSpace(token)
			if token == "" || token == "working-resource" || f.options.noWorking && token == "working-resource" || f.options.fault == "no-working-resource" && token == "working-resource" || f.options.fault == "no-checkout-in-place" && token == "checkout-in-place" {
				continue
			}
			tokens = append(tokens, token)
		}
	}
	if !f.options.noWorking && f.options.fault != "no-working-resource" {
		tokens = append(tokens, "working-resource")
	}
	recorder.Header().Set("DAV", strings.Join(tokens, ", "))
	for key, values := range recorder.Header() {
		w.Header()[key] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = io.Copy(w, recorder.Body)
}

func (f *strictForkRollbackFake) serveMKCOL(w http.ResponseWriter, path string) {
	if f.fault == "mkcol-refused" {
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
	resource := f.newResource(path, true)
	resource.profile = f.profile(path)
	f.objects[path] = resource
	w.WriteHeader(http.StatusCreated)
}

func (f *strictForkRollbackFake) serveGET(w http.ResponseWriter, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, resource.body)
}

func (f *strictForkRollbackFake) serveVersionControl(w http.ResponseWriter, r *http.Request, path string) {
	f.strictVersionLifecycleFake.serveVersionControl(w, r, path)
	resource := f.objects[path]
	if resource == nil || !resource.controlled {
		return
	}
	resource.profile = f.profile(path)
	if version := f.objects[resource.current]; version != nil {
		version.profile = resource.profile
	}
	if history := f.objects[resource.historyPath]; history != nil {
		history.profile = resource.profile
	}
	f.recomputeGraph()
}

func strictForkRollbackFakeForkOK(body []byte, operation string) (bool, bool) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return false, true
	}
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != operation {
		return false, false
	}
	return strictXMLDescendant(root, davNamespace, "fork-ok") != nil, true
}

func (f *strictForkRollbackFake) location(r *http.Request, path string) string {
	if f.options.fault == "cross-origin-location" {
		return strictVersionLifecycleFakeExternal(path)
	}
	return "http://" + r.Host + path
}

func (f *strictForkRollbackFake) serveCHECKOUT(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	forkOK, valid := strictForkRollbackFakeForkOK(body, "checkout")
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	resource := f.objects[path]
	if resource == nil || !resource.version && (!resource.controlled || resource.checkedOut) {
		f.writeError(w, path, "must-be-checked-in")
		return
	}
	if resource.version && (f.options.fault == "working-checkout-refused" || f.mutation(path, "working-refusal-mutation")) {
		if f.mutation(path, "working-refusal-mutation") {
			resource.body = "mutated-partial"
			resource.color = "red"
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	snapshot := f.snapshot(path)
	sourcePath := path
	if !resource.version {
		sourcePath = resource.current
	}
	precondition := f.checkoutPrecondition(sourcePath, forkOK)
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	if resource.version {
		f.workingCalls++
		workingPath := fmt.Sprintf("/working/w%d", f.workingCalls)
		working := &strictVersionLifecycleFakeResource{
			body: resource.body, color: resource.color, typeInner: resource.typeInner,
			controlled: true, checkedOut: true, current: path, historyPath: resource.historyPath,
			predecessors: []string{path}, checkoutFork: resource.checkoutFork, checkinFork: resource.checkinFork,
			profile: resource.profile, locks: map[string]bool{},
		}
		f.objects[workingPath] = working
		f.working[workingPath] = true
		f.recomputeGraph()
		w.Header().Set("Location", f.location(r, workingPath))
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusCreated)
		if f.responseBody {
			_, _ = io.WriteString(w, `<D:checkout-response xmlns:D="DAV:"/>`)
		}
		return
	}
	source := f.objects[sourcePath]
	resource.checkedOut = true
	resource.predecessors = []string{sourcePath}
	resource.checkoutFork = source.checkoutFork
	resource.checkinFork = source.checkinFork
	f.recomputeGraph()
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if f.responseBody {
		_, _ = io.WriteString(w, `<D:checkout-response xmlns:D="DAV:"/>`)
	}
}

func (f *strictForkRollbackFake) serveCHECKIN(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	forkOK, valid := strictForkRollbackFakeForkOK(body, "checkin")
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	resource := f.objects[path]
	if resource == nil || !resource.controlled || !resource.checkedOut {
		f.writeError(w, path, "must-be-checked-out")
		return
	}
	snapshot := f.snapshot(path)
	precondition := f.checkinPrecondition(resource, forkOK)
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	newPath := f.createVersion(path)
	w.Header().Set("Location", f.location(r, newPath))
	w.Header().Set("Cache-Control", "no-cache")
	status := http.StatusCreated
	if f.options.status200 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if f.responseBody {
		_, _ = io.WriteString(w, `<D:checkin-response xmlns:D="DAV:"/>`)
	}
}

func (f *strictForkRollbackFake) validLock(resource *strictVersionLifecycleFakeResource, path, header string) bool {
	if resource == nil || !strings.Contains(header, "<"+path+">") {
		return false
	}
	for token := range resource.locks {
		if strings.Contains(header, "<"+token+">") {
			return true
		}
	}
	return false
}

func (f *strictForkRollbackFake) beginModification(path, header string) (bool, string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || resource.checkedOut {
		return false, ""
	}
	locked := f.validLock(resource, path, header)
	if len(resource.locks) != 0 && !locked {
		return false, "cannot-modify-version-controlled-content"
	}
	immediate := false
	switch resource.autoVersion {
	case "checkout-checkin":
		immediate = true
	case "checkout-unlocked-checkin":
		immediate = !locked
	case "checkout":
	case "locked-checkout":
		if !locked {
			return false, "cannot-modify-version-controlled-content"
		}
	default:
		return false, "cannot-modify-version-controlled-content"
	}
	precondition := f.checkoutPrecondition(resource.current, false)
	if f.reject(path, precondition) {
		return false, precondition
	}
	f.autoCheckout(path, locked)
	return immediate, ""
}

func (f *strictForkRollbackFake) finishModification(path string, immediate bool) string {
	if !immediate || !f.autoCheckedOut[path] {
		return ""
	}
	resource := f.objects[path]
	precondition := f.checkinPrecondition(resource, false)
	if f.reject(path, precondition) {
		return precondition
	}
	f.createVersion(path)
	return ""
}

func (f *strictForkRollbackFake) servePUT(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	if f.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource != nil && resource.version {
		f.writeError(w, path, "cannot-modify-version")
		return
	}
	snapshot := f.snapshot(path)
	immediate := false
	precondition := ""
	if resource != nil && resource.controlled {
		if resource.checkedOut && len(resource.locks) != 0 && !f.validLock(resource, path, r.Header.Get("If")) {
			precondition = "cannot-modify-version-controlled-content"
		} else {
			immediate, precondition = f.beginModification(path, r.Header.Get("If"))
		}
	}
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	if resource == nil {
		resource = f.newResource(path, false)
		resource.profile = f.profile(path)
		f.objects[path] = resource
	}
	resource.body = string(body)
	precondition = f.finishModification(path, immediate)
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	status := http.StatusCreated
	if f.options.status200 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
}

func (f *strictForkRollbackFake) serveCOPY(w http.ResponseWriter, r *http.Request, path string) {
	source := f.objects[path]
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destination := strictVersionLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	target := f.objects[destination]
	if target != nil && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	snapshot := f.snapshot(destination)
	immediate := false
	precondition := ""
	if target != nil && target.controlled {
		immediate, precondition = f.beginModification(destination, r.Header.Get("If"))
	}
	if f.reject(destination, precondition) {
		f.writeError(w, destination, precondition)
		f.restore(snapshot, destination)
		return
	}
	if target == nil {
		target = &strictVersionLifecycleFakeResource{profile: f.profile(destination), locks: map[string]bool{}}
		f.objects[destination] = target
	}
	target.body = source.body
	target.color = source.color
	target.typeInner = source.typeInner
	target.collection = source.collection
	precondition = f.finishModification(destination, immediate)
	if f.reject(destination, precondition) {
		f.writeError(w, destination, precondition)
		f.restore(snapshot, destination)
		return
	}
	if f.objects[destination] != nil && target.controlled {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type strictForkRollbackFakeProperty struct {
	space  string
	local  string
	value  string
	policy string
	hrefs  []string
}

func strictForkRollbackFakeProperties(body []byte) ([]strictForkRollbackFakeProperty, bool) {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "propertyupdate" {
		return nil, false
	}
	var properties []strictForkRollbackFakeProperty
	for _, instruction := range root.Children {
		if instruction.Name.Space != davNamespace || instruction.Name.Local != "set" {
			return nil, false
		}
		prop := strictXMLFirst(instruction, davNamespace, "prop")
		if prop == nil {
			return nil, false
		}
		for _, node := range prop.Children {
			property := strictForkRollbackFakeProperty{space: node.Name.Space, local: node.Name.Local, value: node.Text}
			switch node.Name.Local {
			case "auto-version", "checkout-fork", "checkin-fork":
				if len(node.Children) > 1 {
					return nil, false
				}
				if len(node.Children) == 1 {
					property.policy = node.Children[0].Name.Local
					property.value = node.Children[0].Name.Local
				}
			case "predecessor-set", "checked-in":
				for _, href := range strictXMLHrefs(node) {
					property.hrefs = append(property.hrefs, strictHrefPath(href))
				}
			}
			properties = append(properties, property)
		}
	}
	return properties, len(properties) != 0
}

func (f *strictForkRollbackFake) writePatchSuccess(w http.ResponseWriter, r *http.Request, path, local string) {
	response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path)) + `</D:href><D:propstat><D:prop>` + strictVersionLifecycleFakePropertyXML(local, "", http.StatusOK) + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
}

func (f *strictForkRollbackFake) writeMixedResponse(w http.ResponseWriter, r *http.Request, path string, colorStatus, protectedStatus int, precondition string) {
	color := `<X:color/>`
	if colorStatus == http.StatusOK {
		color = `<X:color>red</X:color>`
	}
	protected := `<D:checked-in/>`
	errorXML := ""
	if protectedStatus == http.StatusForbidden || protectedStatus == http.StatusConflict {
		errorXML = `<D:error xmlns:D="DAV:"><D:` + precondition + `/></D:error>`
	}
	response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path)) + `</D:href>` +
		`<D:propstat><D:prop>` + color + `</D:prop><D:status>HTTP/1.1 ` + strconv.Itoa(colorStatus) + ` Status</D:status></D:propstat>` +
		`<D:propstat><D:prop>` + protected + `</D:prop><D:status>HTTP/1.1 ` + strconv.Itoa(protectedStatus) + ` Status</D:status>` + errorXML + `</D:propstat></D:response>`
	strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
}

func (f *strictForkRollbackFake) setupRefused(path string, property strictForkRollbackFakeProperty) bool {
	if f.mutation(path, "setup-refusal-mutation") {
		return true
	}
	switch property.local {
	case "checkout-fork", "checkin-fork":
		return f.options.fault == "policy-refused"
	case "predecessor-set":
		return f.options.fault == "predecessor-refused" || f.options.predecessorReadonly
	case "auto-version":
		return f.options.fault == "auto-refused"
	}
	return false
}

func (f *strictForkRollbackFake) servePROPPATCH(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	properties, valid := strictForkRollbackFakeProperties(body)
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(properties) > 1 {
		f.serveMixedPROPPATCH(w, r, path, properties)
		return
	}
	property := properties[0]
	if property.local != "color" {
		snapshot := f.snapshot(path)
		if f.setupRefused(path, property) {
			f.writeError(w, path, "supported-live-property")
			f.restore(snapshot, path)
			return
		}
		switch property.local {
		case "auto-version":
			resource.autoVersion = property.value
		case "checkout-fork":
			if property.policy != "" {
				resource.checkoutFork = "<D:" + property.policy + "/>"
			} else {
				resource.checkoutFork = ""
			}
		case "checkin-fork":
			if property.policy != "" {
				resource.checkinFork = "<D:" + property.policy + "/>"
			} else {
				resource.checkinFork = ""
			}
		case "predecessor-set":
			if !resource.controlled || !resource.checkedOut {
				f.writeError(w, path, "cannot-modify-protected-property")
				f.restore(snapshot, path)
				return
			}
			resource.predecessors = append([]string(nil), property.hrefs...)
		default:
			f.writeError(w, path, "cannot-modify-protected-property")
			f.restore(snapshot, path)
			return
		}
		f.writePatchSuccess(w, r, path, property.local)
		return
	}
	if property.space != testNamespace || property.local != "color" {
		f.writeError(w, path, "cannot-modify-protected-property")
		return
	}
	if resource.version {
		f.writeError(w, path, "cannot-modify-version")
		return
	}
	snapshot := f.snapshot(path)
	immediate := false
	precondition := ""
	if resource.controlled {
		if resource.checkedOut && len(resource.locks) != 0 && !f.validLock(resource, path, r.Header.Get("If")) {
			precondition = "cannot-modify-version-controlled-property"
		} else {
			immediate, precondition = f.beginModification(path, r.Header.Get("If"))
		}
	}
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	resource.color = property.value
	precondition = f.finishModification(path, immediate)
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	f.writePatchSuccess(w, r, path, "color")
}

func (f *strictForkRollbackFake) serveMixedPROPPATCH(w http.ResponseWriter, r *http.Request, path string, properties []strictForkRollbackFakeProperty) {
	resource := f.objects[path]
	snapshot := f.snapshot(path)
	precondition := ""
	for _, property := range properties {
		if property.space == testNamespace && property.local == "color" && resource.controlled {
			if resource.checkedOut && len(resource.locks) != 0 && !f.validLock(resource, path, r.Header.Get("If")) {
				precondition = "cannot-modify-version-controlled-property"
			} else {
				_, precondition = f.beginModification(path, r.Header.Get("If"))
			}
		}
	}
	if f.reject(path, precondition) {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	for _, property := range properties {
		if property.space == testNamespace && property.local == "color" {
			resource.color = property.value
		}
	}
	precondition = "cannot-modify-protected-property"
	if f.mutation(path, "accept") {
		f.writeMixedResponse(w, r, path, http.StatusOK, http.StatusOK, "")
		return
	}
	if f.options.topLevelMixed || f.options.fault == "top-level-mixed" {
		f.writeError(w, path, precondition)
		f.restore(snapshot, path)
		return
	}
	colorStatus := http.StatusFailedDependency
	if f.mutation(path, "dependent-200") {
		colorStatus = http.StatusOK
	}
	if f.mutation(path, "dependent-409") {
		colorStatus = http.StatusConflict
	}
	f.writeMixedResponse(w, r, path, colorStatus, http.StatusForbidden, precondition)
	f.restore(snapshot, path)
}

func (f *strictForkRollbackFake) serveLOCK(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.options.lockRefused || f.options.fault == "lock-refused" || f.mutation(path, "setup-refusal-mutation") {
		f.writeError(w, path, "supported-lock")
		return
	}
	f.lockCalls++
	token := fmt.Sprintf("urn:uuid:strict-fork-rollback-%d", f.lockCalls)
	seconds := f.options.timeoutOverride
	if seconds == 0 && f.options.fault == "timeout-too-long" {
		seconds = 5
	}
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
	resource.lockTimeout = fmt.Sprintf("Second-%d", seconds)
	f.expirations[token] = time.Now().Add(time.Duration(seconds) * time.Second)
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`+token+`</D:href></D:locktoken><D:lockroot><D:href>`+strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f.strictVersionLifecycleFake, path))+`</D:href></D:lockroot><D:timeout>Second-`+strconv.Itoa(seconds)+`</D:timeout></D:activelock></D:lockdiscovery></D:prop>`)
}

func (f *strictForkRollbackFake) removeLock(path, token string) {
	resource := f.objects[path]
	delete(resource.locks, token)
	resource.lockTimeout = ""
	delete(f.expirations, token)
}

func (f *strictForkRollbackFake) serveUNLOCK(w http.ResponseWriter, r *http.Request, path string) {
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
	if f.autoCheckedOut[path] && f.lockAssociated[path] {
		snapshot := f.snapshot(path)
		precondition := f.checkinPrecondition(resource, false)
		if f.reject(path, precondition) {
			f.writeError(w, path, precondition)
			f.restore(snapshot, path)
			if f.options.explicitUnlockRemove || f.options.fault == "explicit-unlock-removes" {
				f.removeLock(path, token)
			}
			return
		}
		f.createVersion(path)
	}
	f.removeLock(path, token)
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictForkRollbackFake) serveUNCHECKOUT(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || resource.version || !resource.checkedOut {
		f.writeError(w, path, "must-be-checked-out-version-controlled-resource")
		return
	}
	if len(resource.locks) != 0 && !f.validLock(resource, path, r.Header.Get("If")) {
		w.WriteHeader(http.StatusConflict)
		return
	}
	source := f.objects[resource.current]
	if source != nil {
		resource.body = source.body
		resource.color = source.color
		resource.typeInner = source.typeInner
	}
	resource.checkedOut = false
	resource.predecessors = nil
	delete(f.autoCheckedOut, path)
	delete(f.lockAssociated, path)
	f.recomputeGraph()
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
}

func (f *strictForkRollbackFake) serveDELETE(w http.ResponseWriter, path string) {
	if f.mutation(path, "cleanup-refused") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if f.fault == "cleanup-residual-sentinel" && resource != nil && resource.collection {
		prefix := strings.TrimSuffix(path, "/") + "/"
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) && !strings.HasSuffix(candidate, "/sentinel.txt") {
				delete(f.objects, candidate)
			}
		}
		delete(f.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.strictVersionLifecycleFake.serveDeleteBase(w, path)
	delete(f.working, path)
	delete(f.autoCheckedOut, path)
	delete(f.lockAssociated, path)
}

func (f *strictForkRollbackFake) expireLocks() {
	now := time.Now()
	tokens := make([]string, 0, len(f.expirations))
	for token := range f.expirations {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	for _, token := range tokens {
		expiry := f.expirations[token]
		if now.Before(expiry) {
			continue
		}
		for path, resource := range f.objects {
			if !resource.locks[token] {
				continue
			}
			if f.autoCheckedOut[path] && f.lockAssociated[path] {
				precondition := f.checkinPrecondition(resource, false)
				if f.reject(path, precondition) {
					if f.mutation(path, "timeout-occurs") {
						f.removeLock(path, token)
						continue
					}
					delete(f.expirations, token)
					continue
				}
				f.createVersion(path)
			}
			f.removeLock(path, token)
		}
		delete(f.expirations, token)
	}
}

func (f *strictForkRollbackFake) counters() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := map[string]int{"total": len(f.requests)}
	for _, request := range f.requests {
		method, _, _ := strings.Cut(request, " ")
		counters[method]++
	}
	return counters
}

func strictForkRollbackFakeClean(t *testing.T, fake *strictForkRollbackFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.objects) != 2 || fake.objects["/home/"] == nil || fake.objects["/home/original.txt"] == nil || fake.objects["/home/original.txt"].body != "original" || fake.objects["/home/original.txt"].color != "original" {
		t.Errorf("fake baseline was not restored: %+v", fake.objects)
	}
	if len(fake.working) != 0 || len(fake.autoCheckedOut) != 0 || len(fake.lockAssociated) != 0 || len(fake.expirations) != 0 {
		t.Errorf("fake lifecycle bookkeeping was not cleaned: working=%v auto=%v associated=%v expirations=%v", fake.working, fake.autoCheckedOut, fake.lockAssociated, fake.expirations)
	}
}
