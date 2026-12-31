package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictBindFakeResource struct {
	id   string
	body []byte
}

type strictBindFakeRequest struct {
	XMLName xml.Name
	Segment string `xml:"segment"`
	Href    string `xml:"href"`
}

type strictBindFake struct {
	mu                sync.Mutex
	collections       map[string]bool
	bindings          map[string]string
	resources         map[string]*strictBindFakeResource
	nextID            int
	firstID           string
	deletedID         string
	fault             string
	deleteRefusalDone bool
	requests          []string
	unexpected        []string
}

func newStrictBindFake(fault string) *strictBindFake {
	return &strictBindFake{
		collections: map[string]bool{"/dav": true},
		bindings:    map[string]string{},
		resources:   map[string]*strictBindFakeResource{},
		fault:       fault,
	}
}

func strictBindFakePath(value string) string {
	if parsed, err := url.Parse(value); err == nil && parsed.Path != "" {
		value = parsed.Path
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return path.Clean(value)
}

func strictBindFakeDecode(body []byte, method string) (strictBindFakeRequest, error) {
	var request strictBindFakeRequest
	if err := xml.Unmarshal(body, &request); err != nil {
		return request, err
	}
	if request.XMLName.Space != davNamespace || request.XMLName.Local != strings.ToLower(method) {
		return request, fmt.Errorf("unexpected %s request element %s", method, request.XMLName.Local)
	}
	if request.Segment == "" || strings.Contains(request.Segment, "/") {
		return request, fmt.Errorf("invalid segment %q", request.Segment)
	}
	if method != "UNBIND" && request.Href == "" {
		return request, fmt.Errorf("missing href")
	}
	return request, nil
}

func (f *strictBindFake) exists(path string) bool {
	return f.collections[path] || f.bindings[path] != ""
}

func (f *strictBindFake) prune(identifier string) {
	for _, boundID := range f.bindings {
		if boundID == identifier {
			return
		}
	}
	delete(f.resources, identifier)
}

func (f *strictBindFake) reportedID(path, identifier string, resource *strictBindFakeResource) string {
	switch f.fault {
	case "alias-id":
		if strings.HasSuffix(path, "/alias.txt") {
			return "urn:uuid:ffffffff-ffff-ffff-ffff-fffffffffffe"
		}
	case "update-id":
		if strings.Contains(string(resource.body), "v2") {
			return "urn:uuid:ffffffff-ffff-ffff-ffff-fffffffffffd"
		}
	case "rebind-id":
		if strings.HasSuffix(path, "/moved.txt") {
			return "urn:uuid:ffffffff-ffff-ffff-ffff-fffffffffffc"
		}
	case "fresh-id-reuse":
		if strings.HasSuffix(path, "/fresh.txt") {
			return f.firstID
		}
	case "deleted-id-reuse":
		if strings.HasSuffix(path, "/ephemeral.txt") && f.deletedID != "" {
			return f.deletedID
		}
	}
	return identifier
}

func (f *strictBindFake) propfind(w http.ResponseWriter, requestPath string) {
	identifier := ""
	resource := (*strictBindFakeResource)(nil)
	if boundID, ok := f.bindings[requestPath]; ok {
		resource = f.resources[boundID]
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		identifier = f.reportedID(requestPath, boundID, resource)
	} else if !f.collections[requestPath] {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	resourceType := `<D:resourcetype/>`
	if f.collections[requestPath] {
		resourceType = `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	property := `<D:propstat><D:prop>` + resourceType + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	if resource != nil {
		if f.fault == "missing-id" {
			property += `<D:propstat><D:prop><D:resource-id/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
		} else {
			property += `<D:propstat><D:prop><D:resource-id><D:href>` + strictBindXMLEscape(identifier) + `</D:href></D:resource-id></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
		}
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictBindXMLEscape(requestPath) + `</D:href>` + property + `</D:response></D:multistatus>`))
}

func (f *strictBindFake) serveBind(w http.ResponseWriter, r *http.Request, body []byte, method string) {
	request, err := strictBindFakeDecode(body, method)
	if err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	collection := strictBindFakePath(r.URL.Path)
	if !f.collections[collection] {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.fault == strings.ToLower(method)+"-refused" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	source := strictBindFakePath(request.Href)
	identifier, ok := f.bindings[source]
	if !ok || f.resources[identifier] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destination := collection + "/" + request.Segment
	_, exists := f.bindings[destination]
	if exists && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if method == "REBIND" {
		if f.fault != "rebind-old-remains" {
			delete(f.bindings, source)
		}
		if f.fault == "rebind-sibling" {
			for candidate := range f.bindings {
				if strings.HasSuffix(candidate, "/original.txt") {
					delete(f.bindings, candidate)
				}
			}
		}
	}
	f.bindings[destination] = identifier
	if exists {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictBindFake) serveUnbind(w http.ResponseWriter, r *http.Request, body []byte) {
	request, err := strictBindFakeDecode(body, "UNBIND")
	if err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	collection := strictBindFakePath(r.URL.Path)
	target := collection + "/" + request.Segment
	identifier, ok := f.bindings[target]
	if !f.collections[collection] || !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "unbind-refused" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.fault == "unbind-underlying" {
		for candidate, boundID := range f.bindings {
			if boundID == identifier {
				delete(f.bindings, candidate)
			}
		}
		delete(f.resources, identifier)
	} else {
		delete(f.bindings, target)
		f.prune(identifier)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictBindFake) serveDelete(w http.ResponseWriter, requestPath string) {
	if identifier, ok := f.bindings[requestPath]; ok {
		delete(f.bindings, requestPath)
		if f.fault == "deleted-id-reuse" {
			f.deletedID = identifier
		}
		f.prune(identifier)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if f.collections[requestPath] {
		delete(f.collections, requestPath)
		identifiers := map[string]bool{}
		for candidate, identifier := range f.bindings {
			if candidate == requestPath || strings.HasPrefix(candidate, requestPath+"/") {
				delete(f.bindings, candidate)
				identifiers[identifier] = true
			}
		}
		for candidate := range f.collections {
			if strings.HasPrefix(candidate, requestPath+"/") {
				delete(f.collections, candidate)
			}
		}
		for identifier := range identifiers {
			f.prune(identifier)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictBindFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := strictBindFakePath(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	if r.Method == "PROPFIND" && r.Header.Get("Depth") != "0" {
		f.unexpected = append(f.unexpected, "PROPFIND without Depth: 0")
	}
	if (r.Method == "BIND" || r.Method == "REBIND" || r.Method == "UNBIND") && r.Header.Get("DAV") != "bind" {
		f.unexpected = append(f.unexpected, r.Method+" without DAV: bind")
	}
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.collections[requestPath] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !f.collections[path.Dir(requestPath)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.collections[requestPath] = true
		w.WriteHeader(http.StatusCreated)
	case "OPTIONS":
		if !f.exists(requestPath) {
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
		w.Header().Set("Allow", "OPTIONS, MKCOL, PUT, GET, PROPFIND, BIND, REBIND, UNBIND, DELETE")
		w.WriteHeader(http.StatusOK)
	case http.MethodPut:
		if f.fault == "put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !f.collections[path.Dir(requestPath)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if identifier, ok := f.bindings[requestPath]; ok {
			resource := f.resources[identifier]
			if resource == nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			resource.body = append([]byte(nil), body...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.nextID++
		identifier := fmt.Sprintf("urn:uuid:00000000-0000-0000-0000-%012d", f.nextID)
		if f.firstID == "" {
			f.firstID = identifier
		}
		f.resources[identifier] = &strictBindFakeResource{id: identifier, body: append([]byte(nil), body...)}
		f.bindings[requestPath] = identifier
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		if identifier, ok := f.bindings[requestPath]; ok {
			resource := f.resources[identifier]
			if resource == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			content := resource.body
			if f.fault == "alias-content" && strings.HasSuffix(requestPath, "/alias.txt") {
				content = []byte("wrong-alias-content\n")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		if f.collections[requestPath] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "PROPFIND":
		f.propfind(w, requestPath)
	case "BIND", "REBIND":
		f.serveBind(w, r, body, r.Method)
	case "UNBIND":
		f.serveUnbind(w, r, body)
	case http.MethodDelete:
		if f.fault == "delete-refused" && !f.deleteRefusalDone {
			f.deleteRefusalDone = true
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.serveDelete(w, requestPath)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictBindFake) snapshot() ([]string, []string, int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...), append([]string(nil), f.unexpected...), len(f.bindings), len(f.resources), len(f.collections)
}

func runStrictBindFakeCase(t *testing.T, fake *strictBindFake, features *discovery.Features) []harness.Result {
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
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 7, FixturePrefixes: []string{"/dav/"}})
	registerStrictBind(runner)
	return runner.RunSelected(context.Background(), []string{"19g.3-bind-resource-identity"}).Snapshot()
}

func strictBindOneResult(t *testing.T, results []harness.Result) harness.Result {
	t.Helper()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictBindExpectedRequests(source, destination string) []string {
	original := source + "/original.txt"
	sibling := source + "/sibling.txt"
	alias := source + "/alias.txt"
	other := destination + "/other.txt"
	moved := destination + "/moved.txt"
	fresh := source + "/fresh.txt"
	ephemeral := source + "/ephemeral.txt"
	return []string{
		"MKCOL " + source,
		"MKCOL " + destination,
		"OPTIONS " + source,
		"OPTIONS " + destination,
		"PUT " + original,
		"PROPFIND " + original,
		"GET " + original,
		"PUT " + sibling,
		"PROPFIND " + sibling,
		"GET " + sibling,
		"BIND " + source,
		"PROPFIND " + alias,
		"GET " + alias,
		"BIND " + destination,
		"PROPFIND " + other,
		"GET " + other,
		"REBIND " + destination,
		"GET " + alias,
		"PROPFIND " + moved,
		"GET " + moved,
		"PROPFIND " + original,
		"GET " + original,
		"PROPFIND " + other,
		"GET " + other,
		"PROPFIND " + sibling,
		"GET " + sibling,
		"PUT " + moved,
		"PROPFIND " + moved,
		"GET " + moved,
		"PROPFIND " + original,
		"GET " + original,
		"PROPFIND " + other,
		"GET " + other,
		"PROPFIND " + sibling,
		"GET " + sibling,
		"UNBIND " + destination,
		"GET " + other,
		"PROPFIND " + original,
		"GET " + original,
		"PROPFIND " + moved,
		"GET " + moved,
		"PROPFIND " + sibling,
		"GET " + sibling,
		"PUT " + fresh,
		"PROPFIND " + fresh,
		"GET " + fresh,
		"PUT " + ephemeral,
		"PROPFIND " + ephemeral,
		"GET " + ephemeral,
		"DELETE " + ephemeral,
		"GET " + ephemeral,
		"PUT " + ephemeral,
		"PROPFIND " + ephemeral,
		"GET " + ephemeral,
	}
}

func TestStrictBindResourceIdentity(t *testing.T) {
	fake := newStrictBindFake("")
	result := strictBindOneResult(t, runStrictBindFakeCase(t, fake, nil))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	requests, unexpected, bindings, resources, collections := fake.snapshot()
	if len(unexpected) != 0 {
		t.Fatalf("unexpected fake requests: %v", unexpected)
	}
	if len(requests) < 4 {
		t.Fatalf("only %d requests recorded", len(requests))
	}
	source := strings.SplitN(requests[0], " ", 2)[1]
	destination := strings.SplitN(requests[1], " ", 2)[1]
	expected := strictBindExpectedRequests(source, destination)
	if len(requests) < len(expected) {
		t.Fatalf("got %d requests, want at least %d", len(requests), len(expected))
	}
	for index, want := range expected {
		if requests[index] != want {
			t.Errorf("request %d = %q, want %q", index, requests[index], want)
		}
	}
	if bindings != 0 || resources != 0 || collections != 1 {
		t.Errorf("residual state: bindings=%d resources=%d collections=%d", bindings, resources, collections)
	}
}

func TestStrictBindResourceIdentityFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "resource does not advertise bind", fault: "no-bind", status: harness.StatusSkip, detail: "does not advertise DAV: bind"},
		{name: "options refusal", fault: "options-refused", status: harness.StatusFail, detail: "OPTIONS"},
		{name: "control write refusal", fault: "put-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "missing resource id", fault: "missing-id", status: harness.StatusFail, detail: "omitted successful DAV:resource-id"},
		{name: "alias id mismatch", fault: "alias-id", status: harness.StatusFail, detail: "initial alias resource-id"},
		{name: "alias content mismatch", fault: "alias-content", status: harness.StatusFail, detail: "initial alias content differs"},
		{name: "bind refusal", fault: "bind-refused", status: harness.StatusFail, detail: "want 201"},
		{name: "rebind refusal", fault: "rebind-refused", status: harness.StatusFail, detail: "want 201"},
		{name: "rebind id change", fault: "rebind-id", status: harness.StatusFail, detail: "REBIND new alias resource-id"},
		{name: "rebind leaves old segment", fault: "rebind-old-remains", status: harness.StatusFail, detail: "REBIND old alias remains visible"},
		{name: "rebind removes original", fault: "rebind-sibling", status: harness.StatusFail, detail: "original after REBIND"},
		{name: "update changes id", fault: "update-id", status: harness.StatusFail, detail: "updated alias resource-id"},
		{name: "unbind refusal", fault: "unbind-refused", status: harness.StatusFail, detail: "want 200 or 204"},
		{name: "unbind destroys resource", fault: "unbind-underlying", status: harness.StatusFail, detail: "underlying resource after UNBIND"},
		{name: "fresh id reuse", fault: "fresh-id-reuse", status: harness.StatusFail, detail: "fresh resource with identical content reused"},
		{name: "deleted id reuse", fault: "deleted-id-reuse", status: harness.StatusFail, detail: "resource created after DELETE reused"},
		{name: "delete refusal", fault: "delete-refused", status: harness.StatusFail, detail: "DELETE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictBindFake(test.fault)
			result := strictBindOneResult(t, runStrictBindFakeCase(t, fake, nil))
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			_, unexpected, bindings, resources, collections := fake.snapshot()
			if len(unexpected) != 0 {
				t.Errorf("unexpected fake requests: %v", unexpected)
			}
			if bindings != 0 || resources != 0 || collections != 1 {
				t.Errorf("residual state: bindings=%d resources=%d collections=%d", bindings, resources, collections)
			}
		})
	}
}

func TestStrictBindResourceIdentityFeatureGate(t *testing.T) {
	fake := newStrictBindFake("")
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
	result := strictBindOneResult(t, runStrictBindFakeCase(t, fake, features))
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "bind is not advertised") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	requests, unexpected, _, _, _ := fake.snapshot()
	if len(requests) != 0 || len(unexpected) != 0 {
		t.Fatalf("feature-gated case made requests: %v %v", requests, unexpected)
	}
}
