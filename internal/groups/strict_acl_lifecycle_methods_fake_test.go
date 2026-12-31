package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

func strictACLLifecycleFakeMutableIndexes(resource *strictACLLifecycleFakeResource) []int {
	var indexes []int
	for index, ace := range resource.acl {
		if !ace.protected && ace.inherited == "" {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

func strictACLLifecycleFakeDropMutable(resource *strictACLLifecycleFakeResource) {
	indexes := strictACLLifecycleFakeMutableIndexes(resource)
	if len(indexes) == 0 {
		return
	}
	index := indexes[len(indexes)-1]
	resource.acl = append(resource.acl[:index], resource.acl[index+1:]...)
}

func strictACLLifecycleFakeReverseMutable(resource *strictACLLifecycleFakeResource) {
	indexes := strictACLLifecycleFakeMutableIndexes(resource)
	for left, right := 0, len(indexes)-1; left < right; left, right = left+1, right-1 {
		resource.acl[indexes[left]], resource.acl[indexes[right]] = resource.acl[indexes[right]], resource.acl[indexes[left]]
	}
}

func strictACLLifecycleFakeChangeMarkers(resource *strictACLLifecycleFakeResource) {
	for index := range resource.acl {
		if resource.acl[index].protected {
			resource.acl[index].protected = false
			resource.acl[index].inherited = "/home/"
		} else if resource.acl[index].inherited != "" {
			resource.acl[index].inherited = ""
			resource.acl[index].protected = true
		}
	}
}

func strictACLLifecycleFakeDestination(r *http.Request) string {
	parsed, err := url.Parse(r.Header.Get("Destination"))
	if err != nil {
		return ""
	}
	return strictACLLifecycleFakeLookupPath(parsed.EscapedPath())
}

func strictACLLifecycleFakeTreePaths(objects map[string]*strictACLLifecycleFakeResource, root string) []string {
	var paths []string
	prefix := strings.TrimSuffix(root, "/") + "/"
	for path := range objects {
		if path == root || strings.HasPrefix(path, prefix) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func strictACLLifecycleFakeMove(fake *strictACLLifecycleFake, w http.ResponseWriter, r *http.Request, path string, resource *strictACLLifecycleFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	fault := strictACLLifecycleFakeFault(fake, path)
	if fake.options.moveRefused || fault == "move-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fault == "move-status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if fault == "move-mutate-refused" {
		resource.body = "mutated-refused-move"
		w.WriteHeader(http.StatusForbidden)
		return
	}
	destination := strictACLLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status := http.StatusCreated
	if fake.objects[destination] != nil {
		status = http.StatusNoContent
	}
	for _, sourcePath := range strictACLLifecycleFakeTreePaths(fake.objects, path) {
		source := fake.objects[sourcePath]
		relative := strings.TrimPrefix(sourcePath, path)
		targetPath := destination + relative
		clone := strictACLLifecycleFakeCloneResource(source)
		clone.locks = map[string]string{}
		fake.objects[targetPath] = clone
		delete(fake.objects, sourcePath)
	}
	moved := fake.objects[destination]
	switch fault {
	case "move-drop-mutable":
		strictACLLifecycleFakeDropMutable(moved)
	case "move-reorder-mutable":
		strictACLLifecycleFakeReverseMutable(moved)
	case "move-undefined-markers", "move-undefined-marker":
		strictACLLifecycleFakeChangeMarkers(moved)
	case "move-mutate-success":
		moved.body = "mutated-success-move"
	}
	if fake.options.moveUndefinedMarker {
		strictACLLifecycleFakeChangeMarkers(moved)
	}
	w.WriteHeader(status)
}

func strictACLLifecycleFakeCopy(fake *strictACLLifecycleFake, w http.ResponseWriter, r *http.Request, path string, resource *strictACLLifecycleFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	fault := strictACLLifecycleFakeFault(fake, path)
	if fake.options.copyRefused || fault == "copy-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fault == "copy-status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	destination := strictACLLifecycleFakeDestination(r)
	if destination == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, sourcePath := range strictACLLifecycleFakeTreePaths(fake.objects, path) {
		source := fake.objects[sourcePath]
		relative := strings.TrimPrefix(sourcePath, path)
		targetPath := destination + relative
		clone := strictACLLifecycleFakeCloneResource(source)
		clone.acl = strictACLLifecycleFakeCreationACL(fake, targetPath, clone.owner)
		clone.locks = map[string]string{}
		fake.objects[targetPath] = clone
	}
	copied := fake.objects[destination]
	switch fault {
	case "copy-clone-source":
		copied.acl = strictACLLifecycleFakeCloneACL(resource.acl)
	case "copy-drop-mutable":
		strictACLLifecycleFakeDropMutable(copied)
	case "copy-change-markers":
		strictACLLifecycleFakeChangeMarkers(copied)
	case "copy-mutate-source":
		resource.body = "mutated-copy-source"
	}
	w.WriteHeader(http.StatusCreated)
}

func strictACLLifecycleFakeToken(resource *strictACLLifecycleFakeResource, header string) string {
	for token := range resource.locks {
		if strings.Contains(header, "<"+token+">") {
			return token
		}
	}
	return ""
}

func strictACLLifecycleFakeACL(fake *strictACLLifecycleFake, w http.ResponseWriter, r *http.Request, path string, resource *strictACLLifecycleFakeResource, body []byte) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	aces, err := strictACLLifecycleFakeParseACL(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	user := strictACLLifecycleFakeUser(r)
	fault := strictACLLifecycleFakeFault(fake, path)
	if fault == "owner-refused" && user == "alice" && len(resource.locks) != 0 {
		w.WriteHeader(http.StatusLocked)
		return
	}
	if fault == "precontrol-mutate" && user == "bob" && resource.secondControls == 0 && len(resource.locks) == 0 {
		resource.body = "mutated-precontrol"
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fault == "custom-acl-refused" && user == "alice" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fake.options.precontrolRefused && user == "bob" && resource.secondControls == 0 && len(resource.locks) == 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fault == "post-unlock-refused" && user == "bob" && resource.lockWasReleased {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if len(resource.locks) != 0 && !resource.lockWasReleased {
		token := strictACLLifecycleFakeToken(resource, r.Header.Get("If"))
		if token == "" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if resource.locks[token] != user && fault != "nonowner-accept" {
			if fault == "nonowner-mutate" {
				strictACLLifecycleFakeDropMutable(resource)
			}
			w.WriteHeader(fake.options.lockStatus)
			return
		}
	}
	if !strictACLLifecycleFakeEval(resource, user, "write-acl") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	preserved := []strictACLLifecycleFakeACE{}
	for _, ace := range resource.acl {
		if ace.protected || ace.inherited != "" {
			preserved = append(preserved, strictACLLifecycleFakeCloneACE(ace))
		}
	}
	resource.acl = append(preserved, aces...)
	if user == "bob" {
		resource.secondControls++
	}
	if fault == "owner-marker-mutation" && user == "alice" && len(resource.locks) != 0 {
		resource.acl = nil
	}
	w.WriteHeader(http.StatusOK)
}

func strictACLLifecycleFakeLock(fake *strictACLLifecycleFake, w http.ResponseWriter, r *http.Request, path string, resource *strictACLLifecycleFakeResource) {
	if fake.options.noClass2 {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if resource == nil {
		resource = strictACLLifecycleFakeNewResource(fake, path, "/principals/alice/", false)
		fake.objects[path] = resource
	}
	if len(resource.locks) != 0 {
		w.WriteHeader(http.StatusLocked)
		return
	}
	fault := strictACLLifecycleFakeFault(fake, path)
	if fault == "owner-lock-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fault == "lock-refused-mutate" {
		strictACLLifecycleFakeDropMutable(resource)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	fake.lockCalls++
	token := fmt.Sprintf("urn:uuid:acl-lifecycle-%d", fake.lockCalls)
	resource.locks[token] = strictACLLifecycleFakeUser(r)
	w.Header().Set("Lock-Token", "<"+token+">")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery>`+strictACLLifecycleFakeLockdiscovery(fake, r, path, resource)+`</D:lockdiscovery></D:prop>`)
}

func strictACLLifecycleFakeUnlock(fake *strictACLLifecycleFake, w http.ResponseWriter, r *http.Request, path string, resource *strictACLLifecycleFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if fake.options.fault == "lock-cleanup-refused" && resource.lockWasReleased && strings.Contains(path, "-acl-lifecycle-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
	owner := resource.locks[token]
	user := strictACLLifecycleFakeUser(r)
	if owner == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if owner != user && !strictACLLifecycleFakeEval(resource, user, "unlock") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	delete(resource.locks, token)
	if owner == "alice" {
		resource.lockWasReleased = true
		if fake.options.fault == "lock-cleanup-refused" {
			resource.locks[token] = owner
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func strictACLLifecycleFakeDelete(fake *strictACLLifecycleFake, w http.ResponseWriter, path string, resource *strictACLLifecycleFakeResource) {
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if fake.options.fault == "cleanup-refused" || fake.options.fault == "lock-cleanup-refused" && strings.Contains(path, "-acl-lifecycle-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	for _, candidate := range strictACLLifecycleFakeTreePaths(fake.objects, path) {
		delete(fake.objects, candidate)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictACLLifecycleFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictACLLifecycleFakeLookupPath(r.URL.EscapedPath())
	user := strictACLLifecycleFakeUser(r)
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, r.Method+" "+path)
	f.exchanges = append(f.exchanges, strictACLLifecycleFakeExchange{user: user, method: r.Method, path: path, body: append([]byte(nil), body...), header: r.Header.Clone()})
	if f.options.fault == "sentinel-mutation" && (r.Method == "ACL" || r.Method == "MOVE" || r.Method == "COPY") {
		for candidate, resource := range f.objects {
			if strings.HasSuffix(candidate, "acl-lifecycle-sentinel.txt") {
				resource.body = "mutated-sentinel"
			}
		}
	}
	resource := f.objects[path]
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2, acl")
		if f.options.noClass2 {
			w.Header().Set("DAV", "1, acl")
		}
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, MKCOL, PROPFIND, ACL, COPY, MOVE, DELETE, LOCK, UNLOCK")
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !strictACLLifecycleFakeEval(resource, user, "read") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		requested := strictACLLifecycleFakeRequested(body)
		responses := []string{strictACLLifecycleFakeResponse(f, r, path, resource, requested, user)}
		if r.Header.Get("Depth") == "1" && resource.collection {
			paths := []string{}
			for candidate := range f.objects {
				if strictACLLifecycleFakeDirectChild(candidate, path) {
					paths = append(paths, candidate)
				}
			}
			sort.Strings(paths)
			for _, candidate := range paths {
				responses = append(responses, strictACLLifecycleFakeResponse(f, r, candidate, f.objects[candidate], requested, user))
			}
		}
		strictACLLifecycleFakeWriteMultistatus(w, responses)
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
		status := http.StatusOK
		if resource == nil {
			resource = strictACLLifecycleFakeNewResource(f, path, "/principals/alice/", false)
			f.objects[path] = resource
			status = http.StatusCreated
		}
		resource.body = string(body)
		w.WriteHeader(status)
	case "MKCOL":
		if resource != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.objects[path] = strictACLLifecycleFakeNewResource(f, path, "/principals/alice/", true)
		w.WriteHeader(http.StatusCreated)
	case "ACL":
		strictACLLifecycleFakeACL(f, w, r, path, resource, body)
	case "MOVE":
		strictACLLifecycleFakeMove(f, w, r, path, resource)
	case "COPY":
		strictACLLifecycleFakeCopy(f, w, r, path, resource)
	case "LOCK":
		strictACLLifecycleFakeLock(f, w, r, path, resource)
	case "UNLOCK":
		strictACLLifecycleFakeUnlock(f, w, r, path, resource)
	case "DELETE":
		strictACLLifecycleFakeDelete(f, w, path, resource)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
