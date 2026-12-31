package groups

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	pathpkg "path"
	"sort"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictBindFailureFakeLock struct {
	token      string
	path       string
	identifier string
	depth      string
}

type strictBindFailureFakeRequest struct {
	method string
	path   string
	header http.Header
	body   string
}

type strictBindFailureFake struct {
	base        *strictParentFake
	fault       string
	locks       map[string]strictBindFailureFakeLock
	markers     map[string]string
	nextLock    int
	crossOrigin string
	requests    []strictBindFailureFakeRequest
}

func newStrictBindFailureFake(fault string) *strictBindFailureFake {
	return &strictBindFailureFake{
		base: newStrictParentFake(""), fault: fault, locks: map[string]strictBindFailureFakeLock{},
		markers: map[string]string{}, crossOrigin: "http://127.0.0.1:1",
	}
}

func strictBindFailureFakeMethod(path string) string {
	for _, method := range []string{"BIND", "UNBIND", "REBIND"} {
		if strings.Contains(path, "/"+strings.ToLower(method)+"-") {
			return method
		}
	}
	return ""
}

func strictBindFailureFakeCandidate(r *http.Request, path, segment string) bool {
	if r.Method != strictBindFailureFakeMethod(path) {
		return false
	}
	return segment != "control.txt" && segment != "control-alias.txt" && segment != "ancestor-alias"
}

func strictBindFailureFakeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if precondition == "" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:`+precondition+`/></D:error>`)
}

func strictBindFailureFakeDecode(body []byte, method string) (string, string, string, bool) {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != strings.ToLower(method) {
		return "", "", "", false
	}
	segments := strictXMLChildren(root, davNamespace, "segment")
	hrefs := strictXMLChildren(root, davNamespace, "href")
	if len(root.Children) != len(segments)+len(hrefs) {
		return "", "", "", false
	}
	if method == "UNBIND" {
		if len(segments) != 1 || len(hrefs) != 0 {
			return "", "", "", false
		}
		return strictXMLText(segments[0]), "", "UNBIND", true
	}
	if len(segments) != 1 || len(hrefs) != 1 {
		return "", "", "", false
	}
	return strictXMLText(segments[0]), strictXMLText(hrefs[0]), method, true
}

func (f *strictBindFailureFake) tokenSubmitted(r *http.Request, lock strictBindFailureFakeLock) bool {
	return strings.Contains(r.Header.Get("If"), lock.token)
}

func (f *strictBindFailureFake) locked(path string) (strictBindFailureFakeLock, bool) {
	lock, ok := f.locks[path]
	return lock, ok
}

func (f *strictBindFailureFake) descendant(identifier, ancestor string) bool {
	if identifier == ancestor {
		return true
	}
	visited := map[string]bool{}
	current := identifier
	for current != "" && !visited[current] {
		visited[current] = true
		parent := ""
		for path, boundID := range f.base.bindings {
			if boundID == current {
				parent = f.base.parents[path]
				break
			}
		}
		if parent == ancestor {
			return true
		}
		current = parent
	}
	return false
}

func (f *strictBindFailureFake) apply(method, collection, segment, source string) int {
	destination := strictParentFakePath(collection + "/" + segment)
	sourceID, _, ok := f.base.resolve(source)
	if method != "UNBIND" && !ok {
		return http.StatusNotFound
	}
	existing := false
	if method != "UNBIND" {
		_, existing = f.base.bindings[destination]
	}
	switch method {
	case "BIND":
		if existing {
			f.base.remove(destination)
		}
		f.base.bindings[destination] = sourceID
		f.base.parents[destination] = f.base.bindings[collection]
	case "REBIND":
		delete(f.base.bindings, source)
		delete(f.base.parents, source)
		if existing {
			f.base.remove(destination)
		}
		f.base.bindings[destination] = sourceID
		f.base.parents[destination] = f.base.bindings[collection]
	case "UNBIND":
		f.base.remove(destination)
	}
	if method == "UNBIND" {
		return http.StatusNoContent
	}
	if existing {
		return http.StatusOK
	}
	return http.StatusCreated
}

func (f *strictBindFailureFake) serveBinding(w http.ResponseWriter, r *http.Request, body []byte) {
	method := r.Method
	segment, href, _, valid := strictBindFailureFakeDecode(body, method)
	collection := strictParentFakePath(r.URL.Path)
	candidate := valid && strictBindFailureFakeCandidate(r, collection, segment)
	if !valid {
		strictBindFailureFakeError(w, http.StatusBadRequest, "")
		return
	}
	collectionID, _, ok := f.base.resolve(collection)
	precondition := ""
	status := http.StatusConflict
	if !ok || f.base.resources[collectionID] == nil || !f.base.resources[collectionID].collection {
		precondition = strings.ToLower(method) + "-into-collection"
		if method == "UNBIND" {
			precondition = "unbind-from-collection"
		}
	} else if method == "UNBIND" {
		target := collection + "/" + segment
		if _, exists := f.base.bindings[target]; !exists {
			precondition = "unbind-source-exists"
			status = http.StatusNotFound
		}
		if precondition == "" {
			for _, check := range []struct {
				path         string
				precondition string
			}{{collection, "locked-update-allowed"}, {target, "protected-url-deletion-allowed"}} {
				lock, locked := f.locked(check.path)
				if locked && !f.tokenSubmitted(r, lock) {
					precondition = check.precondition
					status = http.StatusLocked
					break
				}
			}
		}
	} else {
		parsed, err := url.Parse(href)
		cross := err == nil && parsed.IsAbs() && parsed.Host != "" && parsed.Host != r.Host
		source := strictParentFakePath(href)
		sourceID, _, sourceOK := f.base.resolve(source)
		switch {
		case cross && f.fault != "cross-accept":
			precondition = "cross-server-binding"
			status = http.StatusForbidden
		case !sourceOK && !cross:
			precondition = strings.ToLower(method) + "-source-exists"
			status = http.StatusNotFound
		case segment == "" || strings.Contains(segment, "/"):
			precondition = "name-allowed"
			status = http.StatusForbidden
		case strings.Contains(collection, "/bind-binding-allowed/") && candidate && f.fault != "binding-accept" && f.fault != "adaptive-wrong-response":
			precondition = "binding-allowed"
			status = http.StatusForbidden
		}
		destination := collection + "/" + segment
		_, destinationExists := f.base.bindings[destination]
		if precondition == "" && destinationExists && r.Header.Get("Overwrite") != "" && r.Header.Get("Overwrite") != "T" {
			precondition = "can-overwrite"
			status = http.StatusPreconditionFailed
		}
		if precondition == "" && f.base.resources[sourceID] != nil && f.base.resources[sourceID].collection && f.descendant(collectionID, sourceID) && f.fault == "cycle-refused" {
			precondition = "cycle-allowed"
			status = http.StatusForbidden
		}
		if precondition == "" {
			lockChecks := []struct {
				path         string
				precondition string
			}{}
			if method == "BIND" || method == "REBIND" {
				lockChecks = append(lockChecks, struct {
					path         string
					precondition string
				}{collection, "locked-update-allowed"})
			}
			if method == "BIND" && destinationExists {
				lockChecks = append(lockChecks, struct {
					path         string
					precondition string
				}{destination, "locked-overwrite-allowed"})
			}
			if method == "REBIND" {
				if destinationExists {
					lockChecks = append(lockChecks, struct {
						path         string
						precondition string
					}{destination, "protected-url-modification-allowed"})
				}
				lockChecks = append(lockChecks,
					struct {
						path         string
						precondition string
					}{pathpkg.Dir(source), "locked-source-collection-update-allowed"},
					struct {
						path         string
						precondition string
					}{source, "protected-source-url-deletion-allowed"})
			}
			for _, check := range lockChecks {
				lock, locked := f.locked(check.path)
				if locked && !f.tokenSubmitted(r, lock) {
					precondition = check.precondition
					status = http.StatusLocked
					break
				}
			}
		}
	}
	control := r.Method == strictBindFailureFakeMethod(collection) && (segment == "control.txt" || segment == "control-alias.txt")
	if f.fault == "control-refused" && control || f.fault == "control-mutation" && control {
		if f.fault == "control-mutation" {
			f.apply(method, collection, segment, strictParentFakePath(href))
		}
		strictBindFailureFakeError(w, http.StatusForbidden, "")
		return
	}
	if precondition != "" || f.fault == "mutation" && candidate {
		if f.fault == "accept-invalid" && candidate {
			w.WriteHeader(http.StatusCreated)
			return
		}
		if f.fault == "mutation" && candidate {
			f.apply(method, collection, segment, strictParentFakePath(href))
		}
		if f.fault == "sentinel-mutation" && candidate {
			for path, identifier := range f.base.bindings {
				if strings.Contains(path, "col-19g-4") && strings.HasSuffix(path, "/sentinel.txt") {
					f.base.resources[identifier].body = []byte("mutated-sentinel")
					f.markers[identifier] = "mutated-sentinel"
				}
			}
		}
		if f.fault == "wrong-precondition" && candidate && precondition != "" {
			precondition = "wrong"
		}
		if f.fault == "wrong-412" && candidate {
			status = http.StatusPreconditionFailed
		}
		if f.fault == "overwrite-403" && precondition == "can-overwrite" {
			status = http.StatusForbidden
		}
		strictBindFailureFakeError(w, status, precondition)
		return
	}
	if f.fault == "adaptive-wrong-response" && candidate {
		f.apply(method, collection, segment, strictParentFakePath(href))
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `<D:wrong xmlns:D="DAV:"/>`)
		return
	}
	applyMethod := method
	if method == "REBIND" && f.fault == "cross-accept" {
		if parsed, err := url.Parse(href); err == nil && parsed.IsAbs() {
			applyMethod = "BIND"
		}
	}
	status = f.apply(applyMethod, collection, segment, strictParentFakePath(href))
	w.WriteHeader(status)
}

func strictBindFailureFakePropstat(property string, status int) string {
	return `<D:propstat><D:prop>` + property + `</D:prop><D:status>HTTP/1.1 ` + fmt.Sprintf("%d %s", status, http.StatusText(status)) + `</D:status></D:propstat>`
}

func (f *strictBindFailureFake) propfindOne(w io.Writer, path string, body []byte, depth string) bool {
	identifier, _, ok := f.base.resolve(path)
	if !ok || f.base.resources[identifier] == nil {
		return false
	}
	resource := f.base.resources[identifier]
	resourceType := `<D:resourcetype/>`
	if resource.collection {
		resourceType = `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	properties := strictBindFailureFakePropstat(resourceType, http.StatusOK)
	if bytes.Contains(body, []byte("marker")) {
		if marker, ok := f.markers[identifier]; ok {
			properties += strictBindFailureFakePropstat(`<X:marker xmlns:X="`+testNamespace+`">`+strictBindXMLEscape(marker)+`</X:marker>`, http.StatusOK)
		} else {
			properties += strictBindFailureFakePropstat(`<X:marker xmlns:X="`+testNamespace+`"/>`, http.StatusNotFound)
		}
	}
	if bytes.Contains(body, []byte("resource-id")) {
		if f.fault == "missing-resource-id" {
			properties += strictBindFailureFakePropstat(`<D:resource-id/>`, http.StatusNotFound)
		} else {
			properties += strictBindFailureFakePropstat(`<D:resource-id><D:href>`+identifier+`</D:href></D:resource-id>`, http.StatusOK)
		}
	}
	if bytes.Contains(body, []byte("lockdiscovery")) {
		discovery := `<D:lockdiscovery/>`
		if lock, ok := f.locks[path]; ok && f.fault != "missing-lock-readback" {
			discovery = `<D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>` + lock.depth + `</D:depth><D:locktoken><D:href>` + lock.token + `</D:href></D:locktoken><D:lockroot><D:href>` + lock.path + `</D:href></D:lockroot></D:activelock></D:lockdiscovery>`
		}
		properties += strictBindFailureFakePropstat(discovery, http.StatusOK)
	}
	_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictBindXMLEscape(path)+`</D:href>`+properties+`</D:response>`)
	if depth == "1" && resource.collection {
		members := map[string]string{}
		for candidate, parentID := range f.base.parents {
			if parentID != identifier {
				continue
			}
			segment := pathpkg.Base(candidate)
			if previous, ok := members[segment]; !ok || candidate < previous {
				members[segment] = candidate
			}
		}
		segments := make([]string, 0, len(members))
		for segment := range members {
			segments = append(segments, segment)
		}
		sort.Strings(segments)
		for _, segment := range segments {
			candidate := members[segment]
			boundID := f.base.bindings[candidate]
			member := f.base.resources[boundID]
			memberType := `<D:resourcetype/>`
			if member != nil && member.collection {
				memberType = `<D:resourcetype><D:collection/></D:resourcetype>`
			}
			href := strings.TrimSuffix(path, "/") + "/" + segment
			_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictBindXMLEscape(href)+`</D:href>`+strictBindFailureFakePropstat(memberType, http.StatusOK)+`</D:response>`)
		}
	}
	return true
}

func (f *strictBindFailureFake) serveLoop(w http.ResponseWriter, r *http.Request, path string) {
	if f.fault == "aware-508" || r.Header.Get("DAV") != "bind" && f.fault != "nonaware-208" && f.fault != "cross-origin-loop" && f.fault != "loop-200" && f.fault != "loop-descendant" {
		w.WriteHeader(http.StatusLoopDetected)
		return
	}
	identifier, _, _ := f.base.resolve(path)
	child := path + "/child"
	childID, _, _ := f.base.resolve(child)
	href := func(value string) string { return value }
	if f.fault == "cross-origin-loop" {
		href = func(value string) string { return f.crossOrigin + value }
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
	response := func(path, id string, status int) {
		property := `<D:resource-id><D:href>` + id + `</D:href></D:resource-id>`
		if status == http.StatusAlreadyReported && f.fault == "loop-malformed-208" {
			property = `<D:resourcetype/>`
		}
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictBindXMLEscape(href(path))+`</D:href><D:propstat><D:prop>`+property+`</D:prop><D:status>HTTP/1.1 `+fmt.Sprintf("%d %s", status, http.StatusText(status))+`</D:status></D:propstat></D:response>`)
	}
	response(path, identifier, http.StatusOK)
	response(child, childID, http.StatusOK)
	if f.fault != "loop-200" {
		response(child+"/cycle", identifier, http.StatusAlreadyReported)
	}
	if f.fault == "loop-descendant" {
		response(child+"/cycle/child", childID, http.StatusOK)
	}
	if f.fault == "cross-origin-loop" {
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictBindXMLEscape(path+"/status")+`</D:href><D:status>HTTP/1.1 508 Loop Detected</D:status></D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictBindFailureFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strictParentFakePath(r.URL.Path)
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	f.requests = append(f.requests, strictBindFailureFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: string(body)})
	switch r.Method {
	case "MKCOL":
		if f.fault == "root-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.base.bindings[path] != "" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parentID := f.base.parentCollection(path)
		if parentID == "" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		identifier := f.base.newID()
		f.base.resources[identifier] = &strictParentFakeResource{id: identifier, collection: true}
		f.base.bindings[path] = identifier
		f.base.parents[path] = parentID
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		if f.fault == "sentinel-refused" && strings.HasSuffix(path, "/sentinel.txt") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parentID := f.base.parentCollection(path)
		if parentID == "" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if identifier, exists := f.base.bindings[path]; exists {
			f.base.resources[identifier].body = append([]byte(nil), body...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		identifier := f.base.newID()
		f.base.resources[identifier] = &strictParentFakeResource{id: identifier, body: append([]byte(nil), body...)}
		f.base.bindings[path] = identifier
		f.base.parents[path] = parentID
		w.WriteHeader(http.StatusCreated)
	case "GET":
		identifier, _, ok := f.base.resolve(path)
		if !ok || f.base.resources[identifier] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		if !f.base.resources[identifier].collection {
			_, _ = w.Write(f.base.resources[identifier].body)
		}
	case "PROPFIND":
		if r.Header.Get("Depth") == "infinity" {
			f.serveLoop(w, r, path)
			return
		}
		var output bytes.Buffer
		if !f.propfindOne(&output, path, body, r.Header.Get("Depth")) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`)
		_, _ = w.Write(output.Bytes())
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "PROPPATCH":
		identifier, _, ok := f.base.resolve(path)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		root, err := strictParseXML(body)
		marker := strictXMLDescendant(root, testNamespace, "marker")
		if err != nil || marker == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.markers[identifier] = strictXMLText(marker)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+path+`</D:href>`+strictBindFailureFakePropstat(`<X:marker/>`, http.StatusOK)+`</D:response></D:multistatus>`)
	case "LOCK":
		identifier, _, ok := f.base.resolve(path)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "lock-refused" {
			strictBindFailureFakeError(w, http.StatusForbidden, "")
			return
		}
		f.nextLock++
		token := fmt.Sprintf("urn:uuid:00000000-0000-0000-0000-%012d", f.nextLock+1000)
		lock := strictBindFailureFakeLock{token: token, path: path, identifier: identifier, depth: r.Header.Get("Depth")}
		f.locks[path] = lock
		if f.fault == "lock-mutation" {
			strictBindFailureFakeError(w, http.StatusLocked, "")
			return
		}
		w.Header().Set("Lock-Token", "<"+token+">")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktoken><D:href>`+token+`</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`)
	case "UNLOCK":
		token := strictClass2HeaderToken(r.Header.Get("Lock-Token"))
		lock, ok := f.locks[path]
		if !ok || lock.token != token {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.locks, path)
		w.WriteHeader(http.StatusNoContent)
	case "BIND", "REBIND", "UNBIND":
		f.serveBinding(w, r, body)
	case "DELETE":
		if f.fault == "cleanup-refused" {
			w.WriteHeader(http.StatusLocked)
			return
		}
		if !f.base.remove(path) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func runStrictBindFailureFakeCase(t *testing.T, fake *strictBindFailureFake, selected map[string]bool, bind bool) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"bind": bind}, HasBind: bind, PlainHome: "/dav/"}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 17, FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second})
	runner.Register(harness.Group{Name: "strict-bind-failure", Cases: []harness.Case{{
		ID: strictBindFailureCaseID, Group: "strict-bind-failure", Kind: harness.Negative,
		Requires: []string{"bind"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasBind },
		SkipDetail: "bind is not advertised",
		Run: func(ctx context.Context, harnessT *harness.T) error {
			return strictBindFailureRunProfiles(ctx, harnessT, selected)
		},
	}}})
	items := runner.RunSelected(context.Background(), []string{strictBindFailureCaseID}).Snapshot()
	if len(items) != 1 {
		t.Fatalf("results = %+v, want one", items)
	}
	return items[0]
}

func strictBindFailureFakeSnapshot(fake *strictBindFailureFake) (map[string]int, int, int, int) {
	fake.base.mu.Lock()
	defer fake.base.mu.Unlock()
	counters := map[string]int{"total": len(fake.requests)}
	for _, request := range fake.requests {
		counters[request.method]++
	}
	return counters, len(fake.base.bindings), len(fake.base.resources), len(fake.base.parents)
}
