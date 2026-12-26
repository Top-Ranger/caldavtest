package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictParentFakeResource struct {
	id         string
	body       []byte
	collection bool
}

type strictParentFakeRequest struct {
	XMLName xml.Name
	Segment string `xml:"segment"`
	Href    string `xml:"href"`
}

type strictParentFake struct {
	mu          sync.Mutex
	resources   map[string]*strictParentFakeResource
	bindings    map[string]string
	parents     map[string]string
	nextID      int
	fault       string
	crossOrigin string
	requests    []string
	unexpected  []string
}

func newStrictParentFake(fault string) *strictParentFake {
	rootID := "urn:uuid:00000000-0000-0000-0000-000000000000"
	return &strictParentFake{
		resources: map[string]*strictParentFakeResource{rootID: {id: rootID, collection: true}},
		bindings:  map[string]string{"/dav": rootID},
		parents:   map[string]string{"/dav": ""},
		fault:     fault,
	}
}

func strictParentFakePath(value string) string {
	if parsed, err := url.Parse(value); err == nil && parsed.Path != "" {
		value = parsed.Path
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return path.Clean(value)
}

func (f *strictParentFake) newID() string {
	f.nextID++
	return fmt.Sprintf("urn:uuid:00000000-0000-0000-0000-%012d", f.nextID)
}

func (f *strictParentFake) resolve(requestPath string) (string, string, bool) {
	if identifier, ok := f.bindings[requestPath]; ok {
		return identifier, requestPath, true
	}
	var prefixes []string
	for candidate, identifier := range f.bindings {
		resource := f.resources[identifier]
		if resource != nil && resource.collection && strings.HasPrefix(requestPath, candidate+"/") {
			prefixes = append(prefixes, candidate)
		}
	}
	sort.Slice(prefixes, func(left, right int) bool {
		if len(prefixes[left]) == len(prefixes[right]) {
			return prefixes[left] < prefixes[right]
		}
		return len(prefixes[left]) > len(prefixes[right])
	})
	for _, prefix := range prefixes {
		relative := strings.TrimPrefix(requestPath, prefix+"/")
		if relative == "" || strings.Contains(relative, "/") {
			continue
		}
		collectionID := f.bindings[prefix]
		var candidates []string
		for candidate, parentID := range f.parents {
			if parentID == collectionID && path.Base(candidate) == relative {
				if _, ok := f.bindings[candidate]; ok {
					candidates = append(candidates, candidate)
				}
			}
		}
		sort.Strings(candidates)
		if len(candidates) != 0 {
			canonical := candidates[0]
			return f.bindings[canonical], canonical, true
		}
	}
	return "", "", false
}

func (f *strictParentFake) parentCollection(requestPath string) string {
	identifier, _, ok := f.resolve(path.Dir(requestPath))
	if !ok {
		return ""
	}
	resource := f.resources[identifier]
	if resource == nil || !resource.collection {
		return ""
	}
	return identifier
}

func (f *strictParentFake) collectionPaths(identifier string) []string {
	var paths []string
	for candidate, boundID := range f.bindings {
		resource := f.resources[boundID]
		if boundID == identifier && resource != nil && resource.collection {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	return paths
}

func (f *strictParentFake) prune(identifier string) {
	for _, boundID := range f.bindings {
		if boundID == identifier {
			return
		}
	}
	delete(f.resources, identifier)
}

func (f *strictParentFake) remove(requestPath string) bool {
	identifier, canonical, ok := f.resolve(requestPath)
	if !ok {
		return false
	}
	requestPath = canonical
	identifier = f.bindings[requestPath]
	delete(f.bindings, requestPath)
	delete(f.parents, requestPath)
	resource := f.resources[identifier]
	if resource != nil && resource.collection {
		remaining := false
		for _, boundID := range f.bindings {
			if boundID == identifier {
				remaining = true
				break
			}
		}
		if !remaining {
			var children []string
			for candidate, parentID := range f.parents {
				if parentID == identifier {
					children = append(children, candidate)
				}
			}
			sort.Strings(children)
			for _, child := range children {
				f.remove(child)
			}
		}
	}
	f.prune(identifier)
	return true
}

func (f *strictParentFake) reportedID(requestPath, identifier string) string {
	switch f.fault {
	case "collection-id-mismatch":
		if strings.HasSuffix(requestPath, "/container-alias") {
			return "urn:uuid:ffffffff-ffff-ffff-ffff-fffffffffffe"
		}
	case "resource-id-mismatch":
		if strings.HasSuffix(requestPath, "/container-alias/x.txt") {
			return "urn:uuid:ffffffff-ffff-ffff-ffff-fffffffffffd"
		}
	case "distinct-collection-id":
		if strings.HasSuffix(requestPath, "/other") {
			for candidate, boundID := range f.bindings {
				if strings.HasSuffix(candidate, "/container") {
					return boundID
				}
			}
		}
	}
	return identifier
}

func strictParentFakePropstat(property string, status int) string {
	return `<D:propstat><D:prop>` + property + `</D:prop><D:status>HTTP/1.1 ` + fmt.Sprintf("%d %s", status, http.StatusText(status)) + `</D:status></D:propstat>`
}

func (f *strictParentFake) parentSet(identifier string) string {
	type parentEntry struct {
		parentID string
		href     string
		segment  string
	}
	var entries []parentEntry
	for candidate, boundID := range f.bindings {
		if boundID != identifier {
			continue
		}
		parentID := f.parents[candidate]
		paths := f.collectionPaths(parentID)
		if len(paths) == 0 {
			continue
		}
		entries = append(entries, parentEntry{parentID: parentID, href: paths[0], segment: path.Base(candidate)})
	}
	sort.Slice(entries, func(left, right int) bool {
		if entries[left].segment == entries[right].segment {
			return entries[left].href < entries[right].href
		}
		return entries[left].segment < entries[right].segment
	})
	if f.fault == "empty" {
		return `<D:parent-set/>`
	}
	if f.fault == "malformed" && len(entries) != 0 {
		return `<D:parent-set><D:parent><D:href>` + strictBindXMLEscape(entries[0].href) + `</D:href></D:parent></D:parent-set>`
	}
	var output []parentEntry
	for _, entry := range entries {
		paths := f.collectionPaths(entry.parentID)
		if f.fault == "duplicate-alias" {
			for _, href := range paths {
				output = append(output, parentEntry{parentID: entry.parentID, href: href, segment: entry.segment})
			}
			continue
		}
		if entry.segment == "y.txt" && len(paths) > 1 {
			entry.href = paths[len(paths)-1]
		}
		switch f.fault {
		case "missing-binding":
			if entry.segment == "y.txt" {
				continue
			}
		case "wrong-segment":
			if entry.segment == "y.txt" {
				entry.segment = "wrong.txt"
			}
		case "wrong-href":
			if entry.segment == "x.txt" {
				for candidate, boundID := range f.bindings {
					resource := f.resources[boundID]
					if boundID != entry.parentID && resource != nil && resource.collection && strings.HasSuffix(candidate, "/other") {
						entry.href = candidate
					}
				}
			}
		case "cross-origin":
			origin := f.crossOrigin
			if origin == "" {
				origin = "http://127.0.0.1:1"
			}
			entry.href = strings.TrimRight(origin, "/") + entry.href
		}
		output = append(output, entry)
	}
	sort.Slice(output, func(left, right int) bool {
		if output[left].segment == output[right].segment {
			return output[left].href < output[right].href
		}
		return output[left].segment < output[right].segment
	})
	var body strings.Builder
	body.WriteString(`<D:parent-set>`)
	for _, entry := range output {
		body.WriteString(`<D:parent><D:href>` + strictBindXMLEscape(entry.href) + `</D:href><D:segment>` + strictBindXMLEscape(entry.segment) + `</D:segment></D:parent>`)
	}
	body.WriteString(`</D:parent-set>`)
	return body.String()
}

func (f *strictParentFake) propfind(w http.ResponseWriter, requestPath string, body []byte) {
	identifier, _, ok := f.resolve(requestPath)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	resource := f.resources[identifier]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	allprop := bytes.Contains(body, []byte("allprop"))
	if allprop && f.fault == "allprop-status" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	wantResource := bytes.Contains(body, []byte("resource-id"))
	wantParent := bytes.Contains(body, []byte("parent-set"))
	includeResource := wantResource || allprop && (f.fault == "allprop-include" || f.fault == "allprop-resource")
	includeParent := wantParent || allprop && (f.fault == "allprop-include" || f.fault == "allprop-parent")
	resourceType := `<D:resourcetype/>`
	if resource.collection {
		resourceType = `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	properties := strictParentFakePropstat(resourceType, http.StatusOK)
	if includeResource {
		if f.fault == "missing-resource-id" && wantResource {
			properties += strictParentFakePropstat(`<D:resource-id/>`, http.StatusNotFound)
		} else {
			reported := f.reportedID(requestPath, identifier)
			properties += strictParentFakePropstat(`<D:resource-id><D:href>`+strictBindXMLEscape(reported)+`</D:href></D:resource-id>`, http.StatusOK)
		}
	}
	if includeParent {
		status := http.StatusOK
		property := f.parentSet(identifier)
		if wantParent && f.fault == "parent-absent" {
			status = http.StatusNotFound
			property = `<D:parent-set/>`
		} else if wantParent && f.fault == "parent-wrong-status" {
			status = http.StatusInternalServerError
			property = `<D:parent-set/>`
		}
		properties += strictParentFakePropstat(property, status)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictBindXMLEscape(requestPath) + `</D:href>` + properties + `</D:response></D:multistatus>`))
}

func (f *strictParentFake) bind(w http.ResponseWriter, r *http.Request, body []byte) {
	var request strictParentFakeRequest
	if err := xml.Unmarshal(body, &request); err != nil || request.XMLName.Space != davNamespace || request.XMLName.Local != "bind" || request.Segment == "" || strings.Contains(request.Segment, "/") || request.Href == "" {
		f.unexpected = append(f.unexpected, "invalid BIND body")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	collection := strictParentFakePath(r.URL.Path)
	collectionID, _, ok := f.resolve(collection)
	if !ok || f.resources[collectionID] == nil || !f.resources[collectionID].collection {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.fault == "bind-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	source := strictParentFakePath(request.Href)
	sourceID, _, ok := f.resolve(source)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destination := collection + "/" + request.Segment
	if _, exists := f.bindings[destination]; exists && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	f.bindings[destination] = sourceID
	f.parents[destination] = collectionID
	w.WriteHeader(http.StatusCreated)
}

func (f *strictParentFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := strictParentFakePath(r.URL.Path)
	entry := r.Method + " " + requestPath
	if r.Method == "PROPFIND" {
		switch {
		case bytes.Contains(body, []byte("allprop")):
			entry += " allprop"
		case bytes.Contains(body, []byte("parent-set")):
			entry += " parent-set"
		case bytes.Contains(body, []byte("resource-id")):
			entry += " resource-id"
		}
		if r.Header.Get("Depth") != "0" {
			f.unexpected = append(f.unexpected, "PROPFIND without Depth: 0")
		}
	}
	if r.Method == "BIND" && (r.Header.Get("DAV") != "bind" || r.Header.Get("Overwrite") != "F") {
		f.unexpected = append(f.unexpected, "BIND without DAV: bind or Overwrite: F")
	}
	f.requests = append(f.requests, entry)
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, exists := f.bindings[requestPath]; exists {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parentID := f.parentCollection(requestPath)
		if parentID == "" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		identifier := f.newID()
		f.resources[identifier] = &strictParentFakeResource{id: identifier, collection: true}
		f.bindings[requestPath] = identifier
		f.parents[requestPath] = parentID
		w.WriteHeader(http.StatusCreated)
	case "OPTIONS":
		if _, _, ok := f.resolve(requestPath); !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "options-refused" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		davHeader := "1, 2"
		if f.fault != "no-bind" {
			davHeader += ", bind"
		}
		w.Header().Set("DAV", davHeader)
		w.WriteHeader(http.StatusOK)
	case http.MethodPut:
		if f.fault == "put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parentID := f.parentCollection(requestPath)
		if parentID == "" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if identifier, exists := f.bindings[requestPath]; exists {
			f.resources[identifier].body = append([]byte(nil), body...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		identifier := f.newID()
		f.resources[identifier] = &strictParentFakeResource{id: identifier, body: append([]byte(nil), body...)}
		f.bindings[requestPath] = identifier
		f.parents[requestPath] = parentID
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		identifier, _, ok := f.resolve(requestPath)
		if !ok || f.resources[identifier] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		if !f.resources[identifier].collection {
			_, _ = w.Write(f.resources[identifier].body)
		}
	case "PROPFIND":
		f.propfind(w, requestPath, body)
	case "BIND":
		f.bind(w, r, body)
	case http.MethodDelete:
		if !f.remove(requestPath) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictParentFake) snapshot() ([]string, []string, int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...), append([]string(nil), f.unexpected...), len(f.bindings), len(f.resources), len(f.parents)
}

func runStrictParentFakeCase(t *testing.T, fake *strictParentFake, features *discovery.Features) []harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = &discovery.Features{DAVTokens: map[string]bool{"bind": true}, HasBind: true, PlainHome: "/dav/"}
	}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 11, FixturePrefixes: []string{"/dav/"}})
	registerStrictBindParent(runner)
	return runner.RunSelected(context.Background(), []string{"19g.3a-parent-set-discovery"}).Snapshot()
}

func strictParentOneResult(t *testing.T, results []harness.Result) harness.Result {
	t.Helper()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictParentExpectedRequests(root, container, other string) []string {
	alias := root + "/container-alias"
	resource := container + "/x.txt"
	aliasResource := alias + "/x.txt"
	y := container + "/y.txt"
	z := other + "/z.txt"
	return []string{
		"MKCOL " + root,
		"MKCOL " + container,
		"MKCOL " + other,
		"OPTIONS " + root,
		"OPTIONS " + container,
		"OPTIONS " + other,
		"BIND " + root,
		"PUT " + resource,
		"BIND " + container,
		"BIND " + other,
		"PROPFIND " + container + " resource-id",
		"PROPFIND " + alias + " resource-id",
		"PROPFIND " + other + " resource-id",
		"PROPFIND " + resource + " resource-id",
		"PROPFIND " + aliasResource + " resource-id",
		"PROPFIND " + y + " resource-id",
		"PROPFIND " + z + " resource-id",
		"PROPFIND " + resource + " allprop",
		"PROPFIND " + resource + " parent-set",
		"PROPFIND " + aliasResource + " parent-set",
	}
}

func TestStrictParentSetDiscovery(t *testing.T) {
	fake := newStrictParentFake("")
	result := strictParentOneResult(t, runStrictParentFakeCase(t, fake, nil))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	requests, unexpected, bindings, resources, parents := fake.snapshot()
	if len(unexpected) != 0 {
		t.Fatalf("unexpected fake requests: %v", unexpected)
	}
	if len(requests) < 3 {
		t.Fatalf("only %d requests recorded", len(requests))
	}
	root := strings.SplitN(requests[0], " ", 2)[1]
	container := strings.SplitN(requests[1], " ", 2)[1]
	other := strings.SplitN(requests[2], " ", 2)[1]
	expected := strictParentExpectedRequests(root, container, other)
	if len(requests) < len(expected) {
		t.Fatalf("got %d requests, want at least %d", len(requests), len(expected))
	}
	for index, want := range expected {
		if requests[index] != want {
			t.Errorf("request %d = %q, want %q", index, requests[index], want)
		}
	}
	if bindings != 1 || resources != 1 || parents != 1 {
		t.Errorf("residual state: bindings=%d resources=%d parents=%d", bindings, resources, parents)
	}
}

func TestStrictParentSetDiscoveryFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "allprop inclusion is should not", fault: "allprop-include", status: harness.StatusPass, detail: "SHOULD NOT"},
		{name: "optional parent set absent", fault: "parent-absent", status: harness.StatusSkip, detail: "optional DAV:parent-set is not maintained"},
		{name: "no resource bind advertisement", fault: "no-bind", status: harness.StatusSkip, detail: "does not advertise DAV: bind"},
		{name: "binding fixture refusal", fault: "bind-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "collection alias identity mismatch", fault: "collection-id-mismatch", status: harness.StatusFail, detail: "collection alias resource-id"},
		{name: "resource alias identity mismatch", fault: "resource-id-mismatch", status: harness.StatusFail, detail: "resource through collection alias resource-id"},
		{name: "distinct collection id reuse", fault: "distinct-collection-id", status: harness.StatusFail, detail: "distinct collections returned the same"},
		{name: "missing required resource id", fault: "missing-resource-id", status: harness.StatusFail, detail: "omitted one successful DAV:resource-id"},
		{name: "duplicate collection alias entry", fault: "duplicate-alias", status: harness.StatusFail, detail: "duplicate binding"},
		{name: "missing logical binding", fault: "missing-binding", status: harness.StatusFail, detail: "omitted binding"},
		{name: "wrong segment", fault: "wrong-segment", status: harness.StatusFail, detail: "unexpected binding"},
		{name: "wrong collection href", fault: "wrong-href", status: harness.StatusFail, detail: "unexpected binding"},
		{name: "present but empty parent set", fault: "empty", status: harness.StatusFail, detail: "omitted binding"},
		{name: "malformed parent", fault: "malformed", status: harness.StatusFail, detail: "invalid shape"},
		{name: "parent property error status", fault: "parent-wrong-status", status: harness.StatusFail, detail: "returned DAV:parent-set with HTTP 500"},
		{name: "allprop error status", fault: "allprop-status", status: harness.StatusFail, detail: "PROPFIND"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictParentFake(test.fault)
			result := strictParentOneResult(t, runStrictParentFakeCase(t, fake, nil))
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			requests, unexpected, bindings, resources, parents := fake.snapshot()
			if test.fault == "allprop-include" {
				for _, name := range []string{"DAV:resource-id", "DAV:parent-set"} {
					if !strings.Contains(result.Detail, name) {
						t.Errorf("allprop detail = %q, want notice for %s", result.Detail, name)
					}
				}
			}
			if test.fault == "parent-absent" {
				var allprop, parentSet bool
				for _, request := range requests {
					allprop = allprop || strings.HasSuffix(request, " allprop")
					parentSet = parentSet || strings.HasSuffix(request, " parent-set")
				}
				if !allprop || !parentSet {
					t.Errorf("optional-absence SKIP did not exercise allprop and parent-set: %v", requests)
				}
			}
			if len(unexpected) != 0 {
				t.Errorf("unexpected fake requests: %v", unexpected)
			}
			if bindings != 1 || resources != 1 || parents != 1 {
				t.Errorf("residual state: bindings=%d resources=%d parents=%d", bindings, resources, parents)
			}
		})
	}
}

func TestStrictParentSetDiscoveryCrossOriginHref(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(external.Close)
	fake := newStrictParentFake("cross-origin")
	fake.crossOrigin = external.URL
	result := strictParentOneResult(t, runStrictParentFakeCase(t, fake, nil))
	if result.Status != harness.StatusFail || !strings.Contains(result.Detail, "same-origin") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	if externalRequests.Load() != 0 {
		t.Fatalf("cross-origin href caused %d requests", externalRequests.Load())
	}
	_, unexpected, bindings, resources, parents := fake.snapshot()
	if len(unexpected) != 0 || bindings != 1 || resources != 1 || parents != 1 {
		t.Fatalf("unexpected residual state: %v bindings=%d resources=%d parents=%d", unexpected, bindings, resources, parents)
	}
}

func TestStrictParentSafeHref(t *testing.T) {
	for _, raw := range []string{"https://parent-user:parent-secret@example.test/dav", "https://example.test/dav?token=parent-secret", "://parent-secret"} {
		if got := strictParentSafeHref(raw); got != "<redacted-href>" || strings.Contains(got, "parent-secret") || strings.Contains(got, "parent-user") {
			t.Errorf("strictParentSafeHref(%q) = %q, want redacted value", raw, got)
		}
	}
	normal := "https://example.test/dav/collection"
	if got := strictParentSafeHref(normal); got != normal {
		t.Errorf("strictParentSafeHref(%q) = %q", normal, got)
	}
	_, err := strictParentResolveHref(&client.Response{URL: &url.URL{Scheme: "https", Host: "example.test"}}, "://parent-secret")
	if err == nil || strings.Contains(err.Error(), "parent-secret") {
		t.Errorf("resolver error leaked href text: %v", err)
	}
}

func TestStrictParentSetDiscoveryFeatureGate(t *testing.T) {
	fake := newStrictParentFake("")
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
	result := strictParentOneResult(t, runStrictParentFakeCase(t, fake, features))
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "bind is not advertised") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	requests, unexpected, _, _, _ := fake.snapshot()
	if len(requests) != 0 || len(unexpected) != 0 {
		t.Fatalf("feature-gated case made requests: %v %v", requests, unexpected)
	}
}
