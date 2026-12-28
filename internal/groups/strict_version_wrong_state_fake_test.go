package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

type strictVersionWrongStateFakeOptions struct {
	fault               string
	profileFaultName    string
	profileFault        string
	relative            bool
	deleteAccepted      bool
	noCollection        bool
	noClass2            bool
	autoCheckout        bool
	predecessorReadonly bool
	lockRefused         bool
	lockedPutRefused    bool
	autoRefused         bool
	topLevelErrors      bool
	errorStatus         int
}

func newStrictVersionWrongStateFake(options strictVersionWrongStateFakeOptions) *strictVersionLifecycleFake {
	fake := newStrictVersionLifecycleFake("")
	fake.fault = options.fault
	fake.profileFaultName = options.profileFaultName
	fake.profileFault = options.profileFault
	fake.relative = options.relative
	fake.deleteAccepted = options.deleteAccepted
	fake.collectionToken = !options.noCollection
	fake.class2 = !options.noClass2
	fake.autoCheckout = options.autoCheckout
	fake.predecessorReadonly = options.predecessorReadonly
	fake.lockRefused = options.lockRefused
	fake.lockedPutRefused = options.lockedPutRefused
	fake.autoRefused = options.autoRefused
	fake.topLevelErrors = options.topLevelErrors
	fake.errorStatus = options.errorStatus
	if fake.errorStatus == 0 {
		fake.errorStatus = http.StatusConflict
	}
	return fake
}

func strictVersionLifecycleFakeProfilePath(path string) string {
	for _, segment := range strings.Split(path, "/") {
		if index := strings.Index(segment, "-wrong-state-"); index >= 0 {
			return segment[index+len("-wrong-state-"):]
		}
	}
	return ""
}

func (f *strictVersionLifecycleFake) profile(path string) string {
	if resource := f.objects[path]; resource != nil && resource.profile != "" {
		return resource.profile
	}
	return strictVersionLifecycleFakeProfilePath(path)
}

func (f *strictVersionLifecycleFake) newResource(path string, collection bool) *strictVersionLifecycleFakeResource {
	resource := &strictVersionLifecycleFakeResource{collection: collection, profile: strictVersionLifecycleFakeProfilePath(path), locks: map[string]bool{}}
	if f.autoCheckout {
		resource.autoVersion = "checkout"
	}
	return resource
}

func (f *strictVersionLifecycleFake) parent(path string) *strictVersionLifecycleFakeResource {
	parent := strictVersionLifecycleFakeParent(path)
	if resource := f.objects[parent]; resource != nil {
		return resource
	}
	return f.objects[strings.TrimSuffix(parent, "/")]
}

func (f *strictVersionLifecycleFake) parentBlocks(path string) bool {
	parent := f.parent(path)
	return parent != nil && parent.controlled && parent.collection && !parent.checkedOut && !strictWrongStateAutoAllowsUnlocked(parent.autoVersion)
}

func (f *strictVersionLifecycleFake) nonTree(resource *strictVersionLifecycleFakeResource) bool {
	if resource == nil || !resource.controlled || !resource.checkedOut {
		return false
	}
	predecessors := resource.predecessors
	if len(predecessors) == 0 {
		predecessors = []string{resource.current}
	}
	for _, predecessor := range predecessors {
		if !strings.HasPrefix(predecessor, strings.TrimSuffix(resource.historyPath, "/")+"/") {
			return true
		}
	}
	return false
}

func (f *strictVersionLifecycleFake) reject(w http.ResponseWriter, r *http.Request, path, property, precondition string) bool {
	profile := f.profile(path)
	fault := ""
	if f.profileFaultName == profile {
		fault = f.profileFault
	}
	if fault == "accept" || fault == "accept-mutate" {
		return false
	}
	if fault == "sentinel-mutation" {
		for candidate, resource := range f.objects {
			if strings.HasSuffix(candidate, "/sentinel.txt") {
				resource.body = "mutated"
				resource.color = "red"
			}
		}
	}
	status := f.errorStatus
	if status == 0 {
		status = http.StatusConflict
	}
	if fault == "status-200" {
		w.WriteHeader(http.StatusOK)
		return true
	}
	actual := precondition
	switch fault {
	case "wrong-precondition":
		actual = "wrong-precondition"
	case "missing-error":
		w.WriteHeader(status)
		return true
	case "malformed":
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<D:error`)
		return true
	case "wrong-root":
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		return true
	}
	if property != "" && !f.topLevelErrors {
		if fault == "propstat-200" {
			response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f, path)) + `</D:href><D:propstat><D:prop>` + strictVersionLifecycleFakePropertyXML(property, "", http.StatusOK) + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
			strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
			return true
		}
		errorXML := `<D:error xmlns:D="DAV:"><D:` + actual + `/></D:error>`
		switch fault {
		case "duplicate-error":
			errorXML = `<D:error xmlns:D="DAV:"><D:` + actual + `/><D:` + actual + `/></D:error>`
		case "nested-error":
			errorXML = `<D:error xmlns:D="DAV:"><D:description><D:` + actual + `/></D:description></D:error>`
		}
		propertyXML := strictVersionLifecycleFakePropertyXML(property, "", status)
		response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f, path)) + `</D:href><D:propstat><D:prop>` + propertyXML + `</D:prop><D:status>HTTP/1.1 ` + fmt.Sprintf("%d", status) + ` Status</D:status>` + errorXML + `</D:propstat></D:response>`
		strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
		return true
	}
	errorXML := `<D:error xmlns:D="DAV:"><D:` + actual + `/></D:error>`
	switch fault {
	case "duplicate-error":
		errorXML = `<D:error xmlns:D="DAV:"><D:` + actual + `/><D:` + actual + `/></D:error>`
	case "nested-error":
		errorXML = `<D:error xmlns:D="DAV:"><D:description><D:` + actual + `/></D:description></D:error>`
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, errorXML)
	return true
}

func (f *strictVersionLifecycleFake) servePut(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	if f.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.lockedPutRefused && f.profile(path) == "unlock-non-tree" && r.Header.Get("If") != "" {
		if f.profileFaultName == f.profile(path) && f.profileFault == "sentinel-mutation" {
			f.reject(w, r, path, "", "cannot-modify-version-controlled-content")
			return
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.objects[path]
	if resource != nil && resource.version {
		if f.reject(w, r, path, "", "cannot-modify-version") {
			return
		}
	}
	if resource != nil && resource.controlled && !resource.checkedOut {
		lockedAuto := resource.autoVersion == "locked-checkout" && strings.Contains(r.Header.Get("If"), "<") && f.validLock(resource, r.Header.Get("If"))
		if resource.autoVersion == "locked-checkout" && lockedAuto {
			old := f.objects[resource.current]
			resource.checkedOut = true
			resource.predecessors = []string{resource.current}
			old.checkouts = []string{path}
		} else if !strictWrongStateAutoAllowsUnlocked(resource.autoVersion) {
			if f.reject(w, r, path, "", "cannot-modify-version-controlled-content") {
				return
			}
		}
	}
	if resource != nil && resource.controlled && f.parentBlocks(path) {
		if f.reject(w, r, path, "", "cannot-modify-checked-in-parent") {
			return
		}
	}
	if resource == nil {
		resource = f.newResource(path, false)
		f.objects[path] = resource
	}
	resource.body = string(body)
	w.WriteHeader(http.StatusCreated)
}

func (f *strictVersionLifecycleFake) validLock(resource *strictVersionLifecycleFakeResource, header string) bool {
	for token := range resource.locks {
		if strings.Contains(header, "<"+token+">") {
			return true
		}
	}
	return false
}

func (f *strictVersionLifecycleFake) serveProppatch(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	property, value, hrefs := strictVersionLifecycleFakePatchValue(body)
	if property == "color" && resource.version {
		if f.reject(w, r, path, property, "cannot-modify-version") {
			return
		}
	}
	if property == "color" && resource.controlled && !resource.checkedOut && !strictWrongStateAutoAllowsUnlocked(resource.autoVersion) {
		if f.reject(w, r, path, property, "cannot-modify-version-controlled-property") {
			return
		}
	}
	if property == "checked-in" || property == "predecessor-set" && resource.version {
		if f.reject(w, r, path, property, "cannot-modify-protected-property") {
			return
		}
	}
	if property == "predecessor-set" && f.predecessorReadonly || property == "auto-version" && f.autoRefused {
		if f.reject(w, r, path, property, "supported-live-property") {
			return
		}
	}
	if property == "predecessor-set" && resource.autoVersion == "locked-checkout" && len(hrefs) == 1 && hrefs[0] == resource.current && f.profileFaultName == f.profile(path) && f.profileFault == "cleanup-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch property {
	case "color":
		resource.color = value
	case "auto-version":
		resource.autoVersion = value
	case "predecessor-set":
		resource.predecessors = hrefs
	case "checked-in":
		if len(hrefs) == 1 {
			resource.current = hrefs[0]
		}
	}
	response := `<D:response><D:href>` + strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f, path)) + `</D:href><D:propstat><D:prop>` + strictVersionLifecycleFakePropertyXML(property, "", http.StatusOK) + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	strictVersionLifecycleFakeWriteMultistatus(w, []string{response})
}

func strictVersionLifecycleFakePatchValue(body []byte) (string, string, []string) {
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return "color", "", nil
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local == "propertyupdate" || start.Name.Local == "set" || start.Name.Local == "prop" {
			continue
		}
		property := start.Name.Local
		if property == "color" {
			var value string
			_ = decoder.DecodeElement(&value, &start)
			return property, value, nil
		}
		if property == "auto-version" {
			for {
				token, err := decoder.Token()
				if err != nil {
					return property, "", nil
				}
				if child, ok := token.(xml.StartElement); ok {
					return property, child.Name.Local, nil
				}
				if end, ok := token.(xml.EndElement); ok && end.Name.Local == property {
					return property, "", nil
				}
			}
		}
		var hrefs []string
		for {
			token, err := decoder.Token()
			if err != nil {
				return property, "", hrefs
			}
			switch value := token.(type) {
			case xml.StartElement:
				if value.Name.Local == "href" {
					var href string
					_ = decoder.DecodeElement(&href, &value)
					hrefs = append(hrefs, strictHrefPath(href))
				}
			case xml.EndElement:
				if value.Name.Local == property {
					return property, "", hrefs
				}
			}
		}
	}
}

func (f *strictVersionLifecycleFake) serveUncheckout(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || !resource.checkedOut {
		if f.reject(w, r, path, "", "must-be-checked-out-version-controlled-resource") {
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	old := f.objects[resource.current]
	resource.body = old.body
	resource.color = old.color
	resource.typeInner = old.typeInner
	resource.checkedOut = false
	resource.predecessors = nil
	old.checkouts = nil
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
}

func strictVersionLifecycleFakeDestination(r *http.Request) string {
	parsed, err := url.Parse(r.Header.Get("Destination"))
	if err != nil {
		return ""
	}
	return strictHrefPath(parsed.EscapedPath())
}

func (f *strictVersionLifecycleFake) serveCopy(w http.ResponseWriter, r *http.Request, path string) {
	source := f.objects[path]
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if source.version && source.collection {
		if f.reject(w, r, path, "", "cannot-copy-collection-version") {
			return
		}
	}
	destination := strictVersionLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	copy := *source
	copy.version = false
	copy.controlled = false
	copy.checkedOut = false
	copy.current = ""
	copy.historyPath = ""
	copy.predecessors = nil
	copy.successors = nil
	copy.checkouts = nil
	copy.versions = nil
	copy.root = ""
	copy.locks = map[string]bool{}
	f.objects[destination] = &copy
	w.WriteHeader(http.StatusCreated)
}

func (f *strictVersionLifecycleFake) serveMove(w http.ResponseWriter, r *http.Request, path string) {
	source := f.objects[path]
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if source.version {
		if f.reject(w, r, path, "", "cannot-rename-version") {
			return
		}
	}
	destination := strictVersionLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if source.controlled && f.parentBlocks(path) {
		if f.reject(w, r, path, "", "cannot-modify-checked-in-parent") {
			return
		}
	}
	if source.controlled && f.parentBlocks(destination) {
		if f.reject(w, r, path, "", "cannot-modify-destination-checked-in-parent") {
			return
		}
	}
	f.objects[destination] = source
	delete(f.objects, path)
	w.WriteHeader(http.StatusCreated)
}

func (f *strictVersionLifecycleFake) serveLock(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.lockRefused {
		if f.profileFaultName == f.profile(path) && f.profileFault == "sentinel-mutation" {
			f.reject(w, r, path, "", "supported-lock")
			return
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.lockCalls++
	token := fmt.Sprintf("urn:uuid:strict-wrong-state-%d", f.lockCalls)
	if resource.locks == nil {
		resource.locks = map[string]bool{}
	}
	resource.locks[token] = true
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`+token+`</D:href></D:locktoken><D:lockroot><D:href>`+strictVersionLifecycleFakeEscape(strictVersionLifecycleFakeHref(r, f, path))+`</D:href></D:lockroot><D:timeout>Second-300</D:timeout></D:activelock></D:lockdiscovery></D:prop>`)
}

func (f *strictVersionLifecycleFake) serveUnlock(w http.ResponseWriter, r *http.Request, path string) {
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
	if resource.autoVersion == "locked-checkout" && f.nonTree(resource) {
		if f.reject(w, r, path, "", "version-history-is-tree") {
			return
		}
	}
	if resource.autoVersion == "locked-checkout" && resource.checkedOut {
		old := f.objects[resource.current]
		resource.checkedOut = false
		resource.predecessors = nil
		old.checkouts = nil
	}
	delete(resource.locks, token)
	w.WriteHeader(http.StatusOK)
}

func (f *strictVersionLifecycleFake) repairVersionDelete(path string) {
	resource := f.objects[path]
	if resource == nil || !resource.version {
		return
	}
	history := f.objects[resource.historyPath]
	if history == nil {
		return
	}
	for _, candidatePath := range history.versions {
		candidate := f.objects[candidatePath]
		if candidate == nil || candidatePath == path {
			continue
		}
		predecessors := []string{}
		for _, predecessor := range candidate.predecessors {
			if predecessor == path {
				predecessors = append(predecessors, resource.predecessors...)
			} else {
				predecessors = append(predecessors, predecessor)
			}
		}
		candidate.predecessors = strictVersionLifecycleFakeUnique(predecessors)
	}
	versions := []string{}
	for _, candidate := range history.versions {
		if candidate != path {
			versions = append(versions, candidate)
		}
	}
	history.versions = versions
	for _, candidatePath := range versions {
		candidate := f.objects[candidatePath]
		candidate.successors = nil
	}
	for _, candidatePath := range versions {
		candidate := f.objects[candidatePath]
		for _, predecessor := range candidate.predecessors {
			if parent := f.objects[predecessor]; parent != nil {
				parent.successors = strictVersionLifecycleFakeUnique(append(parent.successors, candidatePath))
			}
		}
	}
	if history.root == path && len(versions) > 0 {
		history.root = versions[0]
	}
}

func strictVersionLifecycleFakeUnique(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func (f *strictVersionLifecycleFake) serveCheckout(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || resource.checkedOut {
		if f.reject(w, r, path, "", "must-be-checked-in") {
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	f.serveCheckoutBase(w, r, path)
}

func (f *strictVersionLifecycleFake) serveCheckin(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil || !resource.controlled || !resource.checkedOut {
		if f.reject(w, r, path, "", "must-be-checked-out") {
			return
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	if f.nonTree(resource) {
		if f.reject(w, r, path, "", "version-history-is-tree") {
			return
		}
	}
	f.serveCheckinBase(w, r, path)
}

func (f *strictVersionLifecycleFake) serveDelete(w http.ResponseWriter, r *http.Request, path string) {
	resource := f.objects[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if resource.version {
		if f.deleteAccepted && f.profile(path) == "delete-version" {
			f.repairVersionDelete(path)
			if f.profileFaultName == f.profile(path) && f.profileFault == "bad-repair" {
				history := f.objects[resource.historyPath]
				latest := f.objects[history.versions[len(history.versions)-1]]
				latest.predecessors = []string{path}
			}
		} else if f.reject(w, r, path, "", "no-version-delete") {
			return
		}
	}
	if resource.controlled && f.parentBlocks(path) {
		if f.reject(w, r, path, "", "cannot-modify-checked-in-parent") {
			return
		}
	}
	f.serveDeleteBase(w, path)
}
