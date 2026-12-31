package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

func strictPrivilegeFakeRequirements(fake *strictPrivilegeFake, r *http.Request, path string, resource *strictPrivilegeFakeResource, body []byte) []strictPrivilegeFakeViolation {
	user := strictPrivilegeFakeUser(r)
	requirements := []strictPrivilegeFakeViolation{}
	add := func(path, privilege string) {
		requirements = append(requirements, strictPrivilegeFakeViolation{path: path, privilege: privilege})
	}
	switch r.Method {
	case "GET", "HEAD", "OPTIONS":
		add(path, "read")
	case "PUT":
		if resource != nil {
			add(path, "write-content")
		} else {
			add(strictPrivilegeFakeParent(path), "bind")
		}
	case "PROPPATCH":
		add(path, "write-properties")
	case "ACL":
		add(path, "write-acl")
	case "PROPFIND":
		if resource != nil {
			add(path, "read")
			requested := strictPrivilegeFakeRequested(body)
			if requested["acl"] {
				add(path, "read-acl")
			}
			if requested["current-user-privilege-set"] {
				add(path, "read-current-user-privilege-set")
			}
		}
	case "COPY":
		if resource != nil {
			add(path, "read")
			destination := strictPrivilegeFakeDestination(r)
			if fake.objects[destination] != nil {
				add(destination, "write-content")
				add(destination, "write-properties")
			} else {
				add(strictPrivilegeFakeParent(destination), "bind")
			}
		}
	case "MOVE":
		if resource != nil {
			add(strictPrivilegeFakeParent(path), "unbind")
			destination := strictPrivilegeFakeDestination(r)
			add(strictPrivilegeFakeParent(destination), "bind")
			if fake.objects[destination] != nil {
				add(strictPrivilegeFakeParent(destination), "unbind")
			}
		}
	case "DELETE":
		if resource != nil {
			add(strictPrivilegeFakeParent(path), "unbind")
		}
	case "LOCK":
		if resource != nil {
			add(path, "write-content")
		} else {
			add(strictPrivilegeFakeParent(path), "bind")
		}
	case "MKCOL":
		add(strictPrivilegeFakeParent(path), "bind")
	case "UNLOCK":
		if resource != nil {
			token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
			if owner := resource.locks[token]; owner != "" && owner != user {
				add(path, "unlock")
			}
		}
	case "CHECKOUT", "CHECKIN", "VERSION-CONTROL":
		add(path, "write-properties")
	case "REPORT":
		if resource != nil {
			add(path, "read")
			for _, link := range resource.reportLinks {
				add(link, "read")
			}
		}
	case "MERGE":
		add(path, "write-content")
	case "MKWORKSPACE", "MKACTIVITY":
		add(strictPrivilegeFakeParent(path), "write-content")
	case "BASELINE-CONTROL":
		add(path, "write-properties")
		add(path, "write-content")
	}
	seen := map[string]bool{}
	violations := []strictPrivilegeFakeViolation{}
	for _, requirement := range requirements {
		pair := requirement.path + "\x00" + requirement.privilege
		if seen[pair] {
			continue
		}
		seen[pair] = true
		target := fake.objects[requirement.path]
		if target == nil || strictPrivilegeFakeEval(fake, target, user, requirement.privilege) {
			continue
		}
		violations = append(violations, requirement)
	}
	return violations
}

func strictPrivilegeFakeServePropfind(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource, body []byte) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	user := strictPrivilegeFakeUser(r)
	requested := strictPrivilegeFakeRequested(body)
	if r.Header.Get("Depth") == "1" {
		paths := []string{path}
		for candidate := range fake.objects {
			if strictPrivilegeFakeDirectChild(candidate, path) {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		responses := make([]string, 0, len(paths))
		for _, candidate := range paths {
			responses = append(responses, strictPrivilegeFakeResponse(fake, r, candidate, fake.objects[candidate], requested, user))
		}
		strictPrivilegeFakeWriteMultistatus(w, responses)
		return
	}
	strictPrivilegeFakeWriteMultistatus(w, []string{strictPrivilegeFakeResponse(fake, r, path, resource, requested, user)})
}

func strictPrivilegeFakeServeOptions(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, body []byte) {
	tokens := []string{"1", "2", "acl", "access-control", "version-control", "checkout-in-place", "version-history", "merge", "baseline", "workspace", "activity"}
	if fake.options.noClass2 {
		tokens = []string{"1", "acl", "access-control", "version-control", "checkout-in-place", "version-history", "merge", "baseline", "workspace", "activity"}
	}
	if fake.options.noDeltaV {
		tokens = []string{"1", "2", "acl", "access-control"}
		if !fake.options.noClass2 {
			tokens = append(tokens, "2")
		}
	}
	if fake.options.noMerge {
		tokens = strictPrivilegeFakeRemoveToken(tokens, "merge")
	}
	if fake.options.noBaseline {
		tokens = strictPrivilegeFakeRemoveToken(tokens, "baseline")
	}
	if fake.options.noWorkspace {
		tokens = strictPrivilegeFakeRemoveToken(tokens, "workspace")
	}
	if fake.options.noActivity {
		tokens = strictPrivilegeFakeRemoveToken(tokens, "activity")
	}
	w.Header().Set("DAV", strings.Join(tokens, ", "))
	w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, PROPPATCH, ACL, PROPFIND, COPY, MOVE, DELETE, LOCK, UNLOCK, MKCOL, CHECKOUT, CHECKIN, REPORT, VERSION-CONTROL, MERGE, MKWORKSPACE, BASELINE-CONTROL, MKACTIVITY")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var builder strings.Builder
	builder.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:options-response xmlns:D="DAV:">`)
	if strings.Contains(string(body), "workspace-collection-set") {
		builder.WriteString(`<D:workspace-collection-set><D:href>/home/</D:href></D:workspace-collection-set>`)
	}
	if strings.Contains(string(body), "activity-collection-set") {
		builder.WriteString(`<D:activity-collection-set><D:href>/home/</D:href></D:activity-collection-set>`)
	}
	builder.WriteString(`</D:options-response>`)
	_, _ = io.WriteString(w, builder.String())
}

func strictPrivilegeFakeRemoveToken(tokens []string, remove string) []string {
	result := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token != remove {
			result = append(result, token)
		}
	}
	return result
}

func strictPrivilegeFakeServePut(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource, body []byte) {
	status := http.StatusOK
	if resource == nil {
		resource = strictPrivilegeFakeNewResource(fake, strictPrivilegeFakeProfilePath(path), "/principals/alice/", false)
		fake.objects[path] = resource
		status = http.StatusCreated
	}
	resource.body = string(body)
	w.WriteHeader(status)
}

func strictPrivilegeFakeServeProppatch(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource, body []byte) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	local := "color"
	if node := strictXMLDescendant(root, testNamespace, "color"); node != nil {
		resource.color = node.Text
	} else if node := strictXMLDescendant(root, testNamespace, "report-link"); node != nil {
		local = "report-link"
		resource.reportLinks = nil
		for _, href := range strictXMLHrefs(node) {
			resource.reportLinks = append(resource.reportLinks, strictHrefPath(href))
		}
	}
	value, status := strictPrivilegeFakeProperty(fake, r, path, resource, local, strictPrivilegeFakeUser(r))
	response := `<D:response><D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, path)) + `</D:href><D:propstat><D:prop>` + strictPrivilegeFakePropertyXML(local, value, status) + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
	strictPrivilegeFakeWriteMultistatus(w, []string{response})
}

func strictPrivilegeFakeServeACL(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, resource *strictPrivilegeFakeResource, body []byte) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	aces, err := strictPrivilegeFakeParseACL(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if fake.options.grantOnly {
		for _, ace := range aces {
			if !ace.grant {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
	}
	resource.acl = aces
	w.WriteHeader(http.StatusOK)
}

func strictPrivilegeFakeServeCopy(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destination := strictPrivilegeFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status := http.StatusCreated
	if fake.objects[destination] != nil {
		status = http.StatusNoContent
	}
	copy := *resource
	copy.acl = strictPrivilegeFakeBaselineACL(fake, "/principals/alice/")
	copy.locks = map[string]string{}
	copy.checkedIn = ""
	copy.checkedOut = ""
	copy.versionHistory = ""
	copy.versionConfig = ""
	copy.versions = nil
	copy.rootVersion = ""
	fake.objects[destination] = &copy
	w.WriteHeader(status)
}

func strictPrivilegeFakeServeMove(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destination := strictPrivilegeFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status := http.StatusCreated
	if fake.objects[destination] != nil {
		status = http.StatusNoContent
	}
	fake.objects[destination] = resource
	delete(fake.objects, path)
	w.WriteHeader(status)
}

func strictPrivilegeFakeServeDelete(fake *strictPrivilegeFake, w http.ResponseWriter, path string, resource *strictPrivilegeFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if fake.options.fault == "cleanup-refused" || fake.options.fault == "history-delete-refused" && resource.history || fake.options.fault == "lock-cleanup-refused" && strings.Contains(path, "-privilege-denial-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if resource.history {
		if fake.options.fault != "residual-version" {
			for _, version := range resource.versions {
				delete(fake.objects, version)
			}
		}
		delete(fake.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	delete(fake.objects, path)
	if resource.collection {
		for candidate := range fake.objects {
			if strings.HasPrefix(candidate, strings.TrimSuffix(path, "/")+"/") {
				delete(fake.objects, candidate)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func strictPrivilegeFakeServeLock(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource) {
	status := http.StatusOK
	if resource == nil {
		resource = strictPrivilegeFakeNewResource(fake, strictPrivilegeFakeProfilePath(path), "/principals/alice/", false)
		fake.objects[path] = resource
		status = http.StatusCreated
	}
	fake.lockCalls++
	token := fmt.Sprintf("urn:uuid:privilege-denial-%d", fake.lockCalls)
	resource.locks[token] = strictPrivilegeFakeUser(r)
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`+strictPrivilegeFakeLockdiscovery(fake, r, resource)+`</D:lockdiscovery></D:prop>`)
}

func strictPrivilegeFakeServeUnlock(w http.ResponseWriter, r *http.Request, resource *strictPrivilegeFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
	if token == "" || resource.locks[token] == "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	delete(resource.locks, token)
	w.WriteHeader(http.StatusNoContent)
}

func strictPrivilegeFakeNewHistory(fake *strictPrivilegeFake, resource *strictPrivilegeFakeResource, body, color string) (string, string) {
	fake.historyCalls++
	historyPath := fmt.Sprintf("/history/h%d", fake.historyCalls)
	versionPath := historyPath + "/1"
	history := strictPrivilegeFakeNewResource(fake, resource.profile, "/principals/alice/", true)
	history.history = true
	history.versionHistory = historyPath
	history.versions = []string{versionPath}
	history.rootVersion = versionPath
	version := strictPrivilegeFakeNewResource(fake, resource.profile, "/principals/alice/", false)
	version.version = true
	version.versionHistory = historyPath
	version.body = body
	version.color = color
	fake.objects[historyPath] = history
	fake.objects[versionPath] = version
	return historyPath, versionPath
}

func strictPrivilegeFakeServeVersionControl(fake *strictPrivilegeFake, w http.ResponseWriter, path string, resource *strictPrivilegeFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	historyPath, versionPath := strictPrivilegeFakeNewHistory(fake, resource, resource.body, resource.color)
	resource.checkedIn = versionPath
	resource.checkedOut = ""
	resource.versionHistory = historyPath
	w.WriteHeader(http.StatusCreated)
}

func strictPrivilegeFakeServeCheckout(w http.ResponseWriter, resource *strictPrivilegeFakeResource) {
	if resource == nil || resource.checkedIn == "" || resource.checkedOut != "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	resource.checkedOut = resource.checkedIn
	resource.checkedIn = ""
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
}

func strictPrivilegeFakeServeCheckin(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, resource *strictPrivilegeFakeResource) {
	if resource == nil || resource.checkedOut == "" || resource.versionHistory == "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	history := fake.objects[resource.versionHistory]
	newPath := fmt.Sprintf("%s/%d", resource.versionHistory, len(history.versions)+1)
	version := strictPrivilegeFakeNewResource(fake, resource.profile, "/principals/alice/", false)
	version.version = true
	version.versionHistory = resource.versionHistory
	version.body = resource.body
	version.color = resource.color
	fake.objects[newPath] = version
	history.versions = append(history.versions, newPath)
	resource.checkedIn = newPath
	resource.checkedOut = ""
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Location", strictPrivilegeFakeHref(r, fake, newPath))
	w.WriteHeader(http.StatusCreated)
}

func strictPrivilegeFakeServeMerge(w http.ResponseWriter, resource *strictPrivilegeFakeResource, body []byte) {
	if resource == nil || resource.versionHistory == "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Local != "merge" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, href := range strictXMLHrefs(strictXMLFirst(root, davNamespace, "source")) {
		resource.mergeSet = append(resource.mergeSet, strictHrefPath(href))
	}
	w.Header().Set("Cache-Control", "no-cache")
	strictPrivilegeFakeWriteMultistatus(w, nil)
}

func strictPrivilegeFakeServeBaselineControl(fake *strictPrivilegeFake, w http.ResponseWriter, path string, resource *strictPrivilegeFakeResource) {
	if resource == nil || !resource.collection || resource.versionConfig != "" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	historyPath, _ := strictPrivilegeFakeNewHistory(fake, resource, "", "")
	resource.versionConfig = historyPath
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusCreated)
}

func strictPrivilegeFakeServeCreate(fake *strictPrivilegeFake, w http.ResponseWriter, path string, activity, workspace bool) {
	if fake.objects[path] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	resource := strictPrivilegeFakeNewResource(fake, strictPrivilegeFakeProfilePath(path), "/principals/alice/", true)
	resource.activity = activity
	resource.workspace = workspace
	fake.objects[path] = resource
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusCreated)
}

func strictPrivilegeFakeServeReport(w http.ResponseWriter) {
	strictPrivilegeFakeWriteMultistatus(w, nil)
}

func (f *strictPrivilegeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.EscapedPath()
	if path == "/home" {
		path = "/home/"
	}
	if path == "/principals/alice" {
		path = "/principals/alice/"
	}
	if path == "/principals/bob" {
		path = "/principals/bob/"
	}
	user := strictPrivilegeFakeUser(r)
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictPrivilegeFakeExchange{user: user, method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
	resource := f.objects[path]
	violations := strictPrivilegeFakeRequirements(f, r, path, resource, body)
	if len(violations) > 0 && strictPrivilegeFakeReject(f, w, r, path, resource, violations) {
		return
	}
	switch r.Method {
	case "OPTIONS":
		strictPrivilegeFakeServeOptions(f, w, r, body)
	case "PROPFIND":
		strictPrivilegeFakeServePropfind(f, w, r, path, resource, body)
	case "GET", "HEAD":
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == "GET" {
			_, _ = io.WriteString(w, resource.body)
		}
	case "PUT":
		strictPrivilegeFakeServePut(f, w, r, path, resource, body)
	case "PROPPATCH":
		strictPrivilegeFakeServeProppatch(f, w, r, path, resource, body)
	case "ACL":
		strictPrivilegeFakeServeACL(f, w, r, resource, body)
	case "COPY":
		strictPrivilegeFakeServeCopy(f, w, r, path, resource)
	case "MOVE":
		strictPrivilegeFakeServeMove(f, w, r, path, resource)
	case "DELETE":
		strictPrivilegeFakeServeDelete(f, w, path, resource)
	case "LOCK":
		strictPrivilegeFakeServeLock(f, w, r, path, resource)
	case "UNLOCK":
		if f.options.fault == "lock-cleanup-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		strictPrivilegeFakeServeUnlock(w, r, resource)
	case "MKCOL":
		if resource != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		created := strictPrivilegeFakeNewResource(f, strictPrivilegeFakeProfilePath(path), "/principals/alice/", true)
		f.objects[path] = created
		w.WriteHeader(http.StatusCreated)
	case "VERSION-CONTROL":
		strictPrivilegeFakeServeVersionControl(f, w, path, resource)
	case "CHECKOUT":
		strictPrivilegeFakeServeCheckout(w, resource)
	case "CHECKIN":
		strictPrivilegeFakeServeCheckin(f, w, r, resource)
	case "MERGE":
		strictPrivilegeFakeServeMerge(w, resource, body)
	case "BASELINE-CONTROL":
		strictPrivilegeFakeServeBaselineControl(f, w, path, resource)
	case "MKWORKSPACE":
		strictPrivilegeFakeServeCreate(f, w, path, false, true)
	case "MKACTIVITY":
		strictPrivilegeFakeServeCreate(f, w, path, true, false)
	case "REPORT":
		strictPrivilegeFakeServeReport(w)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
