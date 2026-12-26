package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
)

type strictRedirectFakeRef struct {
	target      string
	redirectRef string
	lifetime    string
}

type strictRedirectFakeCollection struct {
	members []string
}

type strictRedirectFake struct {
	mu          sync.Mutex
	collections map[string]*strictRedirectFakeCollection
	objects     map[string][]byte
	refs        map[string]*strictRedirectFakeRef
	locks       map[string]string
	requests    []string
	unexpected  []string
	fault       string
}

type strictRedirectFakeSnapshot struct {
	requests    []string
	unexpected  []string
	collections int
	objects     int
	refs        int
	rootMembers int
	locks       int
}

func newStrictRedirectFake(fault string) *strictRedirectFake {
	return &strictRedirectFake{
		collections: map[string]*strictRedirectFakeCollection{"/dav": {}},
		objects:     map[string][]byte{},
		refs:        map[string]*strictRedirectFakeRef{},
		locks:       map[string]string{},
		fault:       fault,
	}
}

func strictRedirectFakeIndex(members []string, segment string) int {
	for index, member := range members {
		if member == segment {
			return index
		}
	}
	return -1
}

func (f *strictRedirectFake) addMember(collectionPath, segment string) {
	collection := f.collections[collectionPath]
	if collection == nil || strictRedirectFakeIndex(collection.members, segment) >= 0 {
		return
	}
	collection.members = append(collection.members, segment)
}

func (f *strictRedirectFake) removeMember(collectionPath, segment string) {
	collection := f.collections[collectionPath]
	if collection == nil {
		return
	}
	if index := strictRedirectFakeIndex(collection.members, segment); index >= 0 {
		collection.members = append(collection.members[:index], collection.members[index+1:]...)
	}
}

func (f *strictRedirectFake) leftmostRef(requestPath string) (string, *strictRedirectFakeRef) {
	current := ""
	for _, segment := range strings.Split(strings.Trim(path.Clean(requestPath), "/"), "/") {
		if segment == "" {
			continue
		}
		current += "/" + segment
		if reference := f.refs[current]; reference != nil {
			return current, reference
		}
	}
	return "", nil
}

func (f *strictRedirectFake) location(r *http.Request, requestPath, referencePath string, reference *strictRedirectFakeRef) string {
	base := &url.URL{Scheme: "http", Host: r.Host, Path: referencePath}
	target, err := base.Parse(reference.target)
	if err != nil {
		if f.fault == "failure-create-accept-illegal" || f.fault == "failure-update-accept-illegal" {
			return "/"
		}
		f.unexpected = append(f.unexpected, err.Error())
		return ""
	}
	remainder := strings.TrimPrefix(requestPath, referencePath)
	if remainder != "" {
		target.Path = strings.TrimSuffix(target.Path, "/") + remainder
		target.RawPath = ""
	}
	if f.fault == "wrong-location" {
		target.Path = "/wrong-location"
	}
	return target.String()
}

func (f *strictRedirectFake) writeRedirect(w http.ResponseWriter, r *http.Request, requestPath, referencePath string, reference *strictRedirectFakeRef) {
	status := http.StatusFound
	if reference.lifetime == "permanent" {
		status = http.StatusMovedPermanently
	}
	w.Header().Set("Location", f.location(r, requestPath, referencePath, reference))
	if f.fault != "missing-redirect-ref" {
		redirectRef := reference.redirectRef
		if f.fault == "update-redirect-ref-tracks-target" {
			redirectRef = reference.target
		}
		w.Header().Set("Redirect-Ref", redirectRef)
	}
	w.WriteHeader(status)
}

func strictRedirectFakeStatus(status int) string {
	switch status {
	case 200:
		return "HTTP/1.1 200 OK"
	case 201:
		return "HTTP/1.1 201 Created"
	case 301:
		return "HTTP/1.1 301 Moved Permanently"
	case 302:
		return "HTTP/1.1 302 Found"
	case 403:
		return "HTTP/1.1 403 Forbidden"
	case 404:
		return "HTTP/1.1 404 Not Found"
	case 424:
		return "HTTP/1.1 424 Failed Dependency"
	default:
		return fmt.Sprintf("HTTP/1.1 %d Status", status)
	}
}

func strictRedirectFakePropstat(properties string, status int) string {
	return `<D:propstat><D:prop>` + properties + `</D:prop><D:status>` + strictRedirectFakeStatus(status) + `</D:status></D:propstat>`
}

func strictRedirectFakePropResponse(href string, propstats ...string) string {
	return `<D:response><D:href>` + strictOrderXMLEscape(href) + `</D:href>` + strings.Join(propstats, "") + `</D:response>`
}

func strictRedirectFakeRedirectResponse(href string, status int, location string) string {
	return `<D:response><D:href>` + strictOrderXMLEscape(href) + `</D:href><D:status>` + strictRedirectFakeStatus(status) + `</D:status><D:location><D:href>` + strictOrderXMLEscape(location) + `</D:href></D:location></D:response>`
}

func (f *strictRedirectFake) resourceProps(requestPath string, body []byte) string {
	allprop := strings.Contains(string(body), "allprop")
	wants := func(name string) bool { return allprop || strings.Contains(string(body), name) }
	var success string
	var missing string
	if wants("resourcetype") {
		switch {
		case f.collections[requestPath] != nil:
			success += `<D:resourcetype><D:collection/></D:resourcetype>`
		case f.refs[requestPath] != nil:
			success += `<D:resourcetype><D:redirectref/></D:resourcetype>`
		default:
			success += `<D:resourcetype/>`
		}
	}
	reference := f.refs[requestPath]
	if reference != nil && wants("reftarget") && (!allprop || f.fault == "allprop-include") {
		success += `<D:reftarget><D:href>` + strictOrderXMLEscape(reference.target) + `</D:href></D:reftarget>`
	} else if !allprop && wants("reftarget") {
		missing += `<D:reftarget/>`
	}
	if reference != nil && wants("redirect-lifetime") && (!allprop || f.fault == "allprop-include") {
		success += `<D:redirect-lifetime><D:` + reference.lifetime + `/></D:redirect-lifetime>`
	} else if !allprop && wants("redirect-lifetime") {
		missing += `<D:redirect-lifetime/>`
	}
	if f.fault == "failure-method-property-advertised" && wants("supported-method-set") {
		success += `<D:supported-method-set><D:supported-method name="UPDATEREDIRECTREF"/></D:supported-method-set>`
	}
	if wants("supported-report-set") {
		if f.fault == "report-unsupported" {
			missing += `<D:supported-report-set/>`
		} else {
			success += `<D:supported-report-set><D:supported-report><D:report><D:expand-property/></D:report></D:supported-report></D:supported-report-set>`
		}
	}
	if wants("lockdiscovery") {
		if token := f.locks[requestPath]; token != "" {
			success += `<D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:locktoken><D:href>` + strictOrderXMLEscape(token) + `</D:href></D:locktoken><D:lockroot><D:href>` + strictOrderXMLEscape(requestPath) + `</D:href></D:lockroot></D:activelock></D:lockdiscovery>`
		} else {
			missing += `<D:lockdiscovery/>`
		}
	}
	var propstats []string
	if success != "" {
		propstats = append(propstats, strictRedirectFakePropstat(success, 200))
	}
	if missing != "" {
		propstats = append(propstats, strictRedirectFakePropstat(missing, 404))
	}
	return strings.Join(propstats, "")
}

func (f *strictRedirectFake) memberPaths(collectionPath, depth string) []string {
	collection := f.collections[collectionPath]
	if collection == nil || depth == "0" {
		return nil
	}
	var paths []string
	for _, segment := range collection.members {
		memberPath := collectionPath + "/" + segment
		paths = append(paths, memberPath)
		if depth == "infinity" && f.collections[memberPath] != nil {
			paths = append(paths, f.memberPaths(memberPath, depth)...)
		}
	}
	return paths
}

func (f *strictRedirectFake) propfind(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if f.collections[requestPath] == nil && f.objects[requestPath] == nil && f.refs[requestPath] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	apply := r.Header.Get("Apply-To-Redirect-Ref") == "T"
	if r.Method == "PROPFIND" && f.fault == "propfind-apply-ignored" && f.collections[requestPath] != nil {
		apply = false
	}
	if r.Method == "REPORT" && f.fault == "report-apply-ignored" {
		apply = false
	}
	var responses strings.Builder
	if reference := f.refs[requestPath]; reference != nil && !apply {
		status := http.StatusFound
		if reference.lifetime == "permanent" {
			status = http.StatusMovedPermanently
		}
		responses.WriteString(strictRedirectFakeRedirectResponse(requestPath, status, f.location(r, requestPath, requestPath, reference)))
	} else {
		responses.WriteString(strictRedirectFakePropResponse(requestPath, f.resourceProps(requestPath, body)))
	}
	if f.collections[requestPath] != nil {
		for _, memberPath := range f.memberPaths(requestPath, r.Header.Get("Depth")) {
			if reference := f.refs[memberPath]; reference != nil && !apply {
				status := http.StatusFound
				if reference.lifetime == "permanent" {
					status = http.StatusMovedPermanently
				}
				responses.WriteString(strictRedirectFakeRedirectResponse(memberPath, status, f.location(r, memberPath, memberPath, reference)))
			} else {
				responses.WriteString(strictRedirectFakePropResponse(memberPath, f.resourceProps(memberPath, body)))
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">` + responses.String() + `</D:multistatus>`))
}

func (f *strictRedirectFake) mkcol(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if f.collections[path.Dir(requestPath)] == nil || f.collections[requestPath] != nil || f.objects[requestPath] != nil || f.refs[requestPath] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	f.collections[requestPath] = &strictRedirectFakeCollection{}
	f.addMember(path.Dir(requestPath), path.Base(requestPath))
	w.WriteHeader(http.StatusCreated)
}

func (f *strictRedirectFake) mutateApplyTarget(requestPath string) {
	reference := f.refs[requestPath]
	if reference == nil {
		return
	}
	targetPath := path.Join(path.Dir(requestPath), reference.target)
	if _, ok := f.objects[targetPath]; ok {
		f.objects[targetPath] = []byte("mutated-target\n")
	}
}

func (f *strictRedirectFake) put(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if reference := f.refs[requestPath]; reference != nil {
		switch f.fault {
		case "apply-put-status":
			w.WriteHeader(http.StatusNoContent)
		case "apply-put-mutates-target":
			f.mutateApplyTarget(requestPath)
			w.WriteHeader(http.StatusForbidden)
		case "apply-put-mutates-reference":
			reference.target = "wrong.txt"
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
		return
	}
	if f.fault == "apply-control-refused" && r.Header.Get("Apply-To-Redirect-Ref") == "T" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.collections[path.Dir(requestPath)] == nil || f.collections[requestPath] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	_, exists := f.objects[requestPath]
	f.objects[requestPath] = append([]byte(nil), body...)
	if exists && f.fault == "target-write-mutates-ref" {
		for referencePath, reference := range f.refs {
			if path.Join(path.Dir(referencePath), reference.target) == requestPath {
				reference.target = "wrong.txt"
			}
		}
	}
	if !exists {
		f.addMember(path.Dir(requestPath), path.Base(requestPath))
	}
	if exists {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictRedirectFake) writeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if f.fault == "failure-no-cache" {
		w.Header().Del("Cache-Control")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(status)
	if precondition == "" {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:error xmlns:D="DAV:"/>`))
		return
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:error xmlns:D="DAV:"><D:` + precondition + `/></D:error>`))
}

func strictRedirectFakeLegalTarget(target string) bool {
	if target == "" {
		return false
	}
	_, err := url.Parse(target)
	return err == nil
}

func (f *strictRedirectFake) lockMissingToken(requestPath string, r *http.Request) bool {
	token := f.locks[requestPath]
	return token != "" && !strings.Contains(r.Header.Get("If"), token) && f.fault != "failure-lock-ignored"
}

func (f *strictRedirectFake) mkredirectref(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkredirectref" {
		f.writeError(w, http.StatusBadRequest, "")
		return
	}
	if f.fault == "apply-setup-refused" {
		f.writeError(w, http.StatusMethodNotAllowed, "")
		return
	}
	if f.fault == "failure-control-create-refused" && strings.Contains(requestPath, "create-control") {
		f.writeError(w, http.StatusForbidden, "")
		return
	}
	if f.collections[path.Dir(requestPath)] == nil {
		f.writeError(w, http.StatusConflict, "parent-resource-must-be-non-null")
		return
	}
	if f.collections[requestPath] != nil || f.objects[requestPath] != nil || f.refs[requestPath] != nil {
		if f.fault == "failure-create-mutate-existing" && f.refs[requestPath] != nil {
			f.refs[requestPath].target = "b.txt"
		}
		f.writeError(w, http.StatusConflict, "resource-must-be-null")
		return
	}
	if len(path.Base(requestPath)) > 255 && f.fault != "name-allowed-accepted" {
		f.writeError(w, http.StatusForbidden, "name-allowed")
		return
	}
	targetNode := strictXMLFirst(root, davNamespace, "reftarget")
	hrefNode := strictXMLFirst(targetNode, davNamespace, "href")
	if targetNode == nil || hrefNode == nil {
		f.writeError(w, http.StatusBadRequest, "")
		return
	}
	target := strictXMLText(hrefNode)
	if !strictRedirectFakeLegalTarget(target) && f.fault != "failure-create-accept-illegal" {
		precondition := "legal-reftarget"
		if f.fault == "failure-create-wrong-precondition" {
			precondition = "wrong-precondition"
		}
		f.writeError(w, http.StatusForbidden, precondition)
		return
	}
	lifetime := "temporary"
	if lifetimeNode := strictXMLFirst(root, davNamespace, "redirect-lifetime"); lifetimeNode != nil {
		switch {
		case strictXMLFirst(lifetimeNode, davNamespace, "temporary") != nil && strictXMLFirst(lifetimeNode, davNamespace, "permanent") == nil:
			lifetime = "temporary"
		case strictXMLFirst(lifetimeNode, davNamespace, "permanent") != nil && strictXMLFirst(lifetimeNode, davNamespace, "temporary") == nil:
			lifetime = "permanent"
		default:
			f.writeError(w, http.StatusForbidden, "redirect-lifetime-supported")
			return
		}
	}
	if lifetime == "permanent" && f.fault == "permanent-refused" {
		f.writeError(w, http.StatusForbidden, "redirect-lifetime-supported")
		return
	}
	if f.lockMissingToken(path.Dir(requestPath), r) {
		f.writeError(w, http.StatusForbidden, "locked-update-allowed")
		return
	}
	if f.fault == "wrong-target" {
		target = "wrong.txt"
	}
	if f.fault == "wrong-lifetime" {
		lifetime = "temporary"
	}
	f.refs[requestPath] = &strictRedirectFakeRef{target: target, redirectRef: target, lifetime: lifetime}
	f.addMember(path.Dir(requestPath), path.Base(requestPath))
	if f.fault != "missing-cache" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusCreated)
	if f.fault == "create-body-wrong" {
		_, _ = w.Write([]byte(`<D:wrong xmlns:D="DAV:"/>`))
	}
}

func (f *strictRedirectFake) updateredirectref(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	reference := f.refs[requestPath]
	if reference == nil {
		precondition := "must-be-redirectref"
		if f.fault == "failure-update-wrong-precondition" {
			precondition = "wrong-precondition"
		}
		f.writeError(w, http.StatusForbidden, precondition)
		return
	}
	if f.fault == "update-method-refused" {
		f.writeError(w, http.StatusMethodNotAllowed, "")
		return
	}
	if f.fault == "failure-control-update-refused" && strings.Contains(requestPath, "update-control") {
		f.writeError(w, http.StatusForbidden, "")
		return
	}
	if f.fault != "update-no-cache" && f.fault != "missing-cache" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("Apply-To-Redirect-Ref") != "T" || f.fault == "update-redirect" {
		f.writeRedirect(w, r, requestPath, requestPath, reference)
		return
	}
	if f.lockMissingToken(requestPath, r) {
		f.writeError(w, http.StatusForbidden, "locked-update-allowed")
		return
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "updateredirectref" {
		f.writeError(w, http.StatusBadRequest, "")
		return
	}
	targetNode := strictXMLFirst(root, davNamespace, "reftarget")
	target := ""
	if targetNode != nil {
		target = strictXMLText(strictXMLFirst(targetNode, davNamespace, "href"))
		if !strictRedirectFakeLegalTarget(target) && f.fault != "failure-update-accept-illegal" {
			if f.fault == "failure-update-header" {
				reference.redirectRef = "b.txt"
			}
			f.writeError(w, http.StatusForbidden, "legal-reftarget")
			return
		}
	}
	lifetimeNode := strictXMLFirst(root, davNamespace, "redirect-lifetime")
	lifetime := ""
	if lifetimeNode != nil {
		switch {
		case strictXMLFirst(lifetimeNode, davNamespace, "temporary") != nil && strictXMLFirst(lifetimeNode, davNamespace, "permanent") == nil:
			lifetime = "temporary"
		case strictXMLFirst(lifetimeNode, davNamespace, "permanent") != nil && strictXMLFirst(lifetimeNode, davNamespace, "temporary") == nil:
			lifetime = "permanent"
		default:
			if f.fault == "failure-update-partial" && targetNode != nil {
				reference.target = target
			}
			f.writeError(w, http.StatusForbidden, "redirect-lifetime-supported")
			return
		}
	}
	if lifetime == "permanent" && f.fault == "permanent-refused" {
		f.writeError(w, http.StatusForbidden, "redirect-lifetime-supported")
		return
	}
	if lifetime == "permanent" && f.fault == "lifetime-update-refused" {
		f.writeError(w, http.StatusForbidden, "redirect-lifetime-update-supported")
		return
	}
	if f.fault == "failure-update-accept-illegal" && targetNode != nil && !strictRedirectFakeLegalTarget(target) {
		reference.target = target
		w.WriteHeader(http.StatusOK)
		return
	}
	if f.fault != "update-ignored" {
		if targetNode != nil {
			reference.target = target
		}
		if lifetimeNode != nil {
			reference.lifetime = lifetime
		}
	}
	w.WriteHeader(http.StatusOK)
	if f.fault == "update-body-wrong" {
		_, _ = w.Write([]byte(`<D:wrong xmlns:D="DAV:"/>`))
	}
}

func (f *strictRedirectFake) copyResource(source, destination, depth string) bool {
	if collection := f.collections[source]; collection != nil {
		if f.collections[destination] != nil || f.objects[destination] != nil || f.refs[destination] != nil {
			return false
		}
		f.collections[destination] = &strictRedirectFakeCollection{}
		f.addMember(path.Dir(destination), path.Base(destination))
		for _, segment := range collection.members {
			if f.fault == "copy-drop-ref" && f.refs[source+"/"+segment] != nil {
				continue
			}
			if !f.copyResource(source+"/"+segment, destination+"/"+segment, depth) {
				return false
			}
		}
		return true
	}
	if content, ok := f.objects[source]; ok {
		f.objects[destination] = append([]byte(nil), content...)
		f.addMember(path.Dir(destination), path.Base(destination))
		return true
	}
	if reference := f.refs[source]; reference != nil {
		if f.fault == "copy-zero-drop-ref" && depth == "0" {
			return true
		}
		copy := *reference
		f.refs[destination] = &copy
		f.addMember(path.Dir(destination), path.Base(destination))
		return true
	}
	return false
}

func (f *strictRedirectFake) deleteResource(requestPath string) bool {
	if collection := f.collections[requestPath]; collection != nil {
		for _, segment := range append([]string(nil), collection.members...) {
			f.deleteResource(requestPath + "/" + segment)
		}
		delete(f.collections, requestPath)
	} else if f.objects[requestPath] != nil {
		delete(f.objects, requestPath)
	} else if f.refs[requestPath] != nil {
		delete(f.refs, requestPath)
	} else {
		return false
	}
	delete(f.locks, requestPath)
	f.removeMember(path.Dir(requestPath), path.Base(requestPath))
	return true
}

func (f *strictRedirectFake) copyMove(w http.ResponseWriter, r *http.Request) {
	if f.fault == "methods-refused" && r.Header.Get("Apply-To-Redirect-Ref") != "T" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	source := path.Clean(r.URL.Path)
	if f.fault == "method-redirect" && r.Header.Get("Apply-To-Redirect-Ref") != "T" && f.collections[source] != nil {
		for _, segment := range f.collections[source].members {
			if reference := f.refs[source+"/"+segment]; reference != nil {
				f.writeRedirect(w, r, source+"/"+segment, source+"/"+segment, reference)
				return
			}
		}
	}
	destination := strictPositionFakeDestination(r.Header.Get("Destination"))
	if f.collections[path.Dir(destination)] == nil || !f.copyResource(source, destination, r.Header.Get("Depth")) {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if r.Method == "MOVE" {
		f.deleteResource(source)
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictRedirectFake) delete(w http.ResponseWriter, r *http.Request) {
	if f.fault == "methods-refused" && r.Header.Get("Apply-To-Redirect-Ref") != "T" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "method-redirect" && r.Header.Get("Apply-To-Redirect-Ref") != "T" {
		if reference := f.refs[requestPath]; reference != nil {
			f.writeRedirect(w, r, requestPath, requestPath, reference)
			return
		}
		if collection := f.collections[requestPath]; collection != nil {
			for _, segment := range collection.members {
				if reference := f.refs[requestPath+"/"+segment]; reference != nil {
					f.writeRedirect(w, r, requestPath+"/"+segment, requestPath+"/"+segment, reference)
					return
				}
			}
		}
	}
	if !f.deleteResource(requestPath) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictRedirectFake) lock(w http.ResponseWriter, r *http.Request) {
	if f.fault == "methods-refused" && r.Header.Get("Apply-To-Redirect-Ref") != "T" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.fault == "failure-lock-refused" {
		f.writeError(w, http.StatusMethodNotAllowed, "")
		return
	}
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "method-redirect" && r.Header.Get("Apply-To-Redirect-Ref") != "T" {
		if collection := f.collections[requestPath]; collection != nil {
			for _, segment := range collection.members {
				if reference := f.refs[requestPath+"/"+segment]; reference != nil {
					f.writeRedirect(w, r, requestPath+"/"+segment, requestPath+"/"+segment, reference)
					return
				}
			}
		}
	}
	if f.collections[requestPath] == nil && f.objects[requestPath] == nil && f.refs[requestPath] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	const token = "urn:uuid:redirect-lock"
	f.locks[requestPath] = token
	if r.Header.Get("Depth") == "infinity" && f.fault != "lock-skip-ref" {
		for _, memberPath := range f.memberPaths(requestPath, "infinity") {
			f.locks[memberPath] = token
		}
	}
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:locktoken><D:href>` + token + `</D:href></D:locktoken><D:lockroot><D:href>` + strictOrderXMLEscape(requestPath) + `</D:href></D:lockroot></D:activelock></D:lockdiscovery></D:prop>`))
}

func (f *strictRedirectFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := path.Clean(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	if r.Method == "MKREDIRECTREF" {
		f.mkredirectref(w, r, body)
		return
	}
	if r.Method == "UPDATEREDIRECTREF" {
		f.updateredirectref(w, r, body)
		return
	}
	if f.fault == "lock-zero-apply-f" && r.Method == "LOCK" && r.Header.Get("Depth") == "0" && r.Header.Get("Apply-To-Redirect-Ref") != "T" && f.refs[requestPath] != nil {
		f.locks[requestPath] = "urn:uuid:redirect-lock"
	}
	forceRedirect := f.fault == "apply-get-redirect" && r.Method == http.MethodGet || f.fault == "apply-put-redirect" && r.Method == http.MethodPut
	if referencePath, reference := f.leftmostRef(requestPath); reference != nil && (r.Header.Get("Apply-To-Redirect-Ref") != "T" || forceRedirect) {
		if f.fault == "collection-404" && requestPath != referencePath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.writeRedirect(w, r, requestPath, referencePath, reference)
		return
	}
	switch r.Method {
	case "MKCOL":
		f.mkcol(w, r)
	case http.MethodPut:
		f.put(w, r, body)
	case http.MethodGet:
		if f.refs[requestPath] != nil {
			switch f.fault {
			case "apply-get-status":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("apply-target\n"))
			case "apply-get-mutates-target":
				f.mutateApplyTarget(requestPath)
				w.WriteHeader(http.StatusForbidden)
			default:
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		if content, ok := f.objects[requestPath]; ok {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		if f.collections[requestPath] != nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case http.MethodHead:
		w.WriteHeader(http.StatusOK)
	case http.MethodOptions:
		allow := "OPTIONS, GET, PROPFIND, REPORT, MKREDIRECTREF"
		if f.fault != "failure-method-unadvertised" && f.fault != "failure-method-property-advertised" {
			allow += ", UPDATEREDIRECTREF"
		}
		w.Header().Set("Allow", allow)
		w.Header().Set("DAV", "1, 2, redirectrefs")
		w.WriteHeader(http.StatusOK)
	case "PROPFIND", "REPORT":
		f.propfind(w, r, body)
	case "COPY", "MOVE":
		f.copyMove(w, r)
	case http.MethodDelete:
		f.delete(w, r)
	case "LOCK":
		f.lock(w, r)
	case "UNLOCK":
		f.locks = map[string]string{}
		w.WriteHeader(http.StatusNoContent)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictRedirectFake) snapshot() strictRedirectFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictRedirectFakeSnapshot{
		requests:    append([]string(nil), f.requests...),
		unexpected:  append([]string(nil), f.unexpected...),
		collections: len(f.collections),
		objects:     len(f.objects),
		refs:        len(f.refs),
		rootMembers: len(f.collections["/dav"].members),
		locks:       len(f.locks),
	}
}
