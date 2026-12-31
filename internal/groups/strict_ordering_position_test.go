package groups

import (
	"context"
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

type strictPositionMutation struct {
	method     string
	collection string
	members    []string
}

type strictPositionFake struct {
	mu                   sync.Mutex
	collections          map[string]*strictOrderFakeCollection
	objects              map[string][]byte
	fault                string
	sameParentMoveAppend bool
	requests             []string
	unexpected           []string
	mutations            []strictPositionMutation
}

type strictPositionSnapshot struct {
	requests    []string
	unexpected  []string
	mutations   []strictPositionMutation
	collections int
	objects     int
	rootMembers int
}

func newStrictPositionFake(fault string) *strictPositionFake {
	return &strictPositionFake{
		collections: map[string]*strictOrderFakeCollection{"/dav": {ordering: "DAV:unordered"}},
		objects:     map[string][]byte{},
		fault:       fault,
	}
}

func (f *strictPositionFake) recordMutation(method, collectionPath string) {
	collection := f.collections[collectionPath]
	if collection == nil {
		return
	}
	f.mutations = append(f.mutations, strictPositionMutation{method: method, collection: collectionPath, members: append([]string(nil), collection.members...)})
}

func (f *strictPositionFake) removeObject(requestPath string) {
	delete(f.objects, requestPath)
	parent := f.collections[path.Dir(requestPath)]
	if parent == nil {
		return
	}
	index := strictOrderFakeIndex(parent.members, path.Base(requestPath))
	if index >= 0 {
		parent.members = strictOrderFakeRemove(parent.members, index)
	}
}

func strictPositionFakeDestination(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.IsAbs() {
		raw = parsed.Path
	}
	if raw == "" {
		return ""
	}
	return path.Clean(raw)
}

func strictPositionFakePosition(raw string) (string, string, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return "", "", nil
	}
	switch fields[0] {
	case "first", "last":
		if len(fields) != 1 {
			return "", "", fmt.Errorf("invalid Position header")
		}
		return fields[0], "", nil
	case "before", "after":
		if len(fields) != 2 || fields[1] == "" {
			return "", "", fmt.Errorf("invalid Position header")
		}
		return fields[0], fields[1], nil
	default:
		return "", "", fmt.Errorf("invalid Position header")
	}
}

func (f *strictPositionFake) effectivePosition(method, kind string, targetExists bool, fault string) string {
	if kind != "" {
		switch fault {
		case "position-ignore":
			return ""
		case "position-first":
			return "first"
		}
		return kind
	}
	if targetExists {
		switch fault {
		case "default-reorder":
			return "last"
		case "copy-default-reorder":
			if method == "COPY" {
				return "last"
			}
		case "move-default-reorder":
			if method == "MOVE" {
				return "last"
			}
		}
		return ""
	}
	switch fault {
	case "put-default-first":
		if method == "PUT" {
			return "first"
		}
	case "mkcol-default-first":
		if method == "MKCOL" {
			return "first"
		}
	}
	return ""
}

func (f *strictPositionFake) insertPosition(collection *strictOrderFakeCollection, target, kind, reference, method, fault string) error {
	targetExists := strictOrderFakeIndex(collection.members, target) >= 0
	effective := f.effectivePosition(method, kind, targetExists, fault)
	if effective == "" {
		if !targetExists {
			collection.members = append(collection.members, target)
		}
		return nil
	}
	if (effective == "before" || effective == "after") && (reference == "" || reference == target || strictOrderFakeIndex(collection.members, reference) < 0) {
		return fmt.Errorf("invalid position reference")
	}
	if targetExists {
		collection.members = strictOrderFakeRemove(collection.members, strictOrderFakeIndex(collection.members, target))
	}
	insertAt := 0
	switch effective {
	case "first":
		insertAt = 0
	case "last":
		insertAt = len(collection.members)
	case "before", "after":
		insertAt = strictOrderFakeIndex(collection.members, reference)
		if insertAt < 0 {
			return fmt.Errorf("position reference disappeared")
		}
		if effective == "after" {
			insertAt++
		}
	default:
		return fmt.Errorf("unknown position")
	}
	collection.members = strictOrderFakeInsert(collection.members, insertAt, target)
	return nil
}

func (f *strictPositionFake) put(w http.ResponseWriter, r *http.Request, body []byte) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parentPath := path.Dir(requestPath)
	parent := f.collections[parentPath]
	if parent == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.collections[requestPath] != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	kind, reference, err := strictPositionFakePosition(r.Header.Get("Position"))
	if err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, exists := f.objects[requestPath]
	operation := strings.HasPrefix(string(body), "position-") && string(body) != "position-source\n"
	fault := f.fault
	if !operation && (fault == "put-default-first" || fault == "wrong-new-status") {
		fault = ""
	}
	working := *parent
	working.members = append([]string(nil), parent.members...)
	if err := f.insertPosition(&working, path.Base(requestPath), kind, reference, "PUT", fault); err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	parent.members = working.members
	f.objects[requestPath] = append([]byte(nil), body...)
	status := http.StatusCreated
	if exists {
		status = http.StatusNoContent
	} else if fault == "wrong-new-status" {
		status = http.StatusOK
	}
	f.recordMutation("PUT", parentPath)
	w.WriteHeader(status)
}

func (f *strictPositionFake) mkcol(w http.ResponseWriter, r *http.Request) {
	requestPath := path.Clean(r.URL.Path)
	if f.fault == "mkcol-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.collections[requestPath] != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parentPath := path.Dir(requestPath)
	parent := f.collections[parentPath]
	if parent == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	kind, reference, err := strictPositionFakePosition(r.Header.Get("Position"))
	if err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	working := *parent
	working.members = append([]string(nil), parent.members...)
	if err := f.insertPosition(&working, path.Base(requestPath), kind, reference, "MKCOL", f.fault); err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ordering := r.Header.Get("Ordering-Type")
	if ordering == "" {
		ordering = "DAV:unordered"
	}
	parent.members = working.members
	f.collections[requestPath] = &strictOrderFakeCollection{ordering: ordering}
	f.recordMutation("MKCOL", parentPath)
	if f.fault == "wrong-new-status" && r.Header.Get("Ordering-Type") == "" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictPositionFake) copyMove(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	source := path.Clean(r.URL.Path)
	destination := strictPositionFakeDestination(r.Header.Get("Destination"))
	if destination == "" {
		f.unexpected = append(f.unexpected, "missing Destination")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	sourceBody, ok := f.objects[source]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if source == destination {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	destinationParentPath := path.Dir(destination)
	destinationParent := f.collections[destinationParentPath]
	sourceParent := f.collections[path.Dir(source)]
	if destinationParent == nil || sourceParent == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	_, targetExists := f.objects[destination]
	if f.collections[destination] != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if targetExists && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	kind, reference, err := strictPositionFakePosition(r.Header.Get("Position"))
	if err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	target := path.Base(destination)
	working := *destinationParent
	working.members = append([]string(nil), destinationParent.members...)
	sameParent := path.Dir(source) == path.Dir(destination)
	if method == "MOVE" && sameParent {
		if targetExists {
			f.unexpected = append(f.unexpected, "unexpected same-parent replacement")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		sourceIndex := strictOrderFakeIndex(working.members, path.Base(source))
		if sourceIndex < 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "same-parent-ignore-position" && kind != "" {
			kind = ""
		}
		working.members = strictOrderFakeRemove(working.members, sourceIndex)
		if kind == "" {
			if f.sameParentMoveAppend {
				working.members = append(working.members, target)
			} else {
				working.members = strictOrderFakeInsert(working.members, sourceIndex, target)
			}
		} else if err := f.insertPosition(&working, target, kind, reference, method, f.fault); err != nil {
			f.unexpected = append(f.unexpected, err.Error())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	} else if err := f.insertPosition(&working, target, kind, reference, method, f.fault); err != nil {
		f.unexpected = append(f.unexpected, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	destinationParent.members = working.members
	f.objects[destination] = append([]byte(nil), sourceBody...)
	if method == "MOVE" {
		if f.fault != "move-preserves-source" {
			f.removeObject(source)
		}
	} else if f.fault == "copy-deletes-source" {
		f.removeObject(source)
	}
	f.recordMutation(method, destinationParentPath)
	status := http.StatusCreated
	if targetExists {
		status = http.StatusNoContent
	} else if f.fault == "wrong-new-status" {
		status = http.StatusOK
	}
	w.WriteHeader(status)
}

func (f *strictPositionFake) propfind(w http.ResponseWriter, r *http.Request) {
	collectionPath := path.Clean(r.URL.Path)
	depth := r.Header.Get("Depth")
	if depth != "0" && depth != "1" {
		f.unexpected = append(f.unexpected, "invalid PROPFIND depth")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	collection := f.collections[collectionPath]
	if collection == nil {
		if _, ok := f.objects[collectionPath]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictOrderXMLEscape(collectionPath) + `</D:href><D:propstat><D:prop><D:resourcetype/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		return
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">`)
	body.WriteString(strictOrderFakeCollectionResponse(collectionPath, collection))
	if depth == "1" {
		for _, segment := range collection.members {
			body.WriteString(strictOrderFakeMemberResponse(collectionPath, segment))
		}
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictPositionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := path.Clean(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	switch r.Method {
	case "MKCOL":
		f.mkcol(w, r)
	case http.MethodPut:
		f.put(w, r, body)
	case "COPY", "MOVE":
		f.copyMove(w, r)
	case http.MethodGet:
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
	case "PROPFIND":
		f.propfind(w, r)
	case http.MethodDelete:
		if _, ok := f.objects[requestPath]; ok {
			f.removeObject(requestPath)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if collection := f.collections[requestPath]; collection != nil && requestPath != "/dav" {
			for _, segment := range collection.members {
				delete(f.objects, requestPath+"/"+segment)
			}
			delete(f.collections, requestPath)
			if parent := f.collections[path.Dir(requestPath)]; parent != nil {
				index := strictOrderFakeIndex(parent.members, path.Base(requestPath))
				if index >= 0 {
					parent.members = strictOrderFakeRemove(parent.members, index)
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+requestPath)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPositionFake) snapshot() strictPositionSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	mutations := make([]strictPositionMutation, 0, len(f.mutations))
	for _, mutation := range f.mutations {
		mutations = append(mutations, strictPositionMutation{method: mutation.method, collection: mutation.collection, members: append([]string(nil), mutation.members...)})
	}
	return strictPositionSnapshot{
		requests:    append([]string(nil), f.requests...),
		unexpected:  append([]string(nil), f.unexpected...),
		mutations:   mutations,
		collections: len(f.collections),
		objects:     len(f.objects),
		rootMembers: len(f.collections["/dav"].members),
	}
}

func runStrictPositionFakeCase(t *testing.T, fake *strictPositionFake, features *discovery.Features) []harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = &discovery.Features{DAVTokens: map[string]bool{"ordered-collections": true}, HasOrdered: true, PlainHome: "/dav/"}
	}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 17, FixturePrefixes: []string{"/dav/"}})
	registerStrictOrderingPosition(runner)
	return runner.RunSelected(context.Background(), []string{"19g.5a-position-headers"}).Snapshot()
}

func strictPositionOneResult(t *testing.T, results []harness.Result) harness.Result {
	t.Helper()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPositionTestInitialMembers() []string {
	return []string{"three.html", "four.html", "one.html", "two.html"}
}

func strictPositionIndependentOrder(profile strictPositionProfile, appendSameParent bool) []string {
	members := strictPositionTestInitialMembers()
	if profile.replacement && profile.position == "" {
		return members
	}
	sourceIndex := -1
	if profile.sameParent {
		sourceIndex = strictOrderFakeIndex(members, "three.html")
		members = strictOrderFakeRemove(members, sourceIndex)
	}
	if profile.replacement {
		members = strictOrderFakeRemove(members, strictOrderFakeIndex(members, profile.target))
	}
	if profile.position == "" {
		if profile.sameParent {
			if appendSameParent {
				return append(members, profile.target)
			}
			return strictOrderFakeInsert(members, sourceIndex, profile.target)
		}
		return append(members, profile.target)
	}
	insertAt := 0
	switch profile.position {
	case "first":
		insertAt = 0
	case "last":
		insertAt = len(members)
	case "before", "after":
		insertAt = strictOrderFakeIndex(members, profile.reference)
		if profile.position == "after" {
			insertAt++
		}
	}
	return strictOrderFakeInsert(members, insertAt, profile.target)
}

func strictPositionBlockLength(profile strictPositionProfile) int {
	if profile.sameParent {
		return 10
	}
	if profile.method == "COPY" || profile.method == "MOVE" {
		return 12
	}
	return 9
}

func TestStrictPositionHeaders(t *testing.T) {
	fake := newStrictPositionFake("")
	result := strictPositionOneResult(t, runStrictPositionFakeCase(t, fake, nil))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "same-parent MOVE chose preserve/rename") {
		t.Errorf("same-parent choice was not recorded: %q", result.Detail)
	}
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Fatalf("unexpected fake requests: %v", snapshot.unexpected)
	}
	profiles := strictPositionProfiles()
	if len(profiles) != 37 {
		t.Fatalf("got %d profiles, want 37", len(profiles))
	}
	lastMutations := map[string]strictPositionMutation{}
	for _, mutation := range snapshot.mutations {
		lastMutations[mutation.collection] = mutation
	}
	offset := 0
	initial := strictPositionTestInitialMembers()
	for _, profile := range profiles {
		length := strictPositionBlockLength(profile)
		block := snapshot.requests[offset : offset+length]
		collection := strings.SplitN(block[0], " ", 2)[1]
		if !strings.Contains(collection, "strict-position-"+profile.name) {
			t.Errorf("profile %s collection = %q", profile.name, collection)
		}
		methods := []string{"MKCOL", "PUT", "PUT", "PUT", "PUT", "PROPFIND"}
		if profile.method == "COPY" || profile.method == "MOVE" && !profile.sameParent {
			methods = append(methods, "MKCOL", "PUT")
		}
		methods = append(methods, profile.method, "PROPFIND", "GET")
		if profile.method == "COPY" || profile.method == "MOVE" {
			methods = append(methods, "GET")
		}
		if len(methods) != length {
			t.Fatalf("profile %s has %d expected methods, block length %d", profile.name, len(methods), length)
		}
		for index, method := range methods {
			if got := strings.SplitN(block[index], " ", 2)[0]; got != method {
				t.Errorf("profile %s request %d method = %s, want %s", profile.name, index, got, method)
			}
		}
		for index, segment := range initial {
			if !strings.HasSuffix(block[index+1], "/"+segment) {
				t.Errorf("profile %s initial PUT %d = %q, want %s", profile.name, index, block[index+1], segment)
			}
		}
		mutation, ok := lastMutations[collection]
		if !ok {
			t.Errorf("profile %s has no destination mutation", profile.name)
		} else {
			want := strictPositionIndependentOrder(profile, false)
			if !strictOrderFakeEqual(mutation.members, want) {
				t.Errorf("profile %s mutation order = %v, want %v", profile.name, mutation.members, want)
			}
		}
		offset += length
	}
	if offset != 395 {
		t.Fatalf("operation sequence length = %d, want 395", offset)
	}
	if len(snapshot.requests) <= offset || !strings.HasPrefix(snapshot.requests[offset], "DELETE ") {
		t.Errorf("request after operation sequence is not cleanup DELETE")
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 {
		t.Errorf("residual state: collections=%d objects=%d rootMembers=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers)
	}
}

func TestStrictPositionHeadersSameParentAppend(t *testing.T) {
	fake := newStrictPositionFake("")
	fake.sameParentMoveAppend = true
	result := strictPositionOneResult(t, runStrictPositionFakeCase(t, fake, nil))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "same-parent MOVE chose remove/add (append)") {
		t.Errorf("same-parent append choice was not recorded: %q", result.Detail)
	}
	snapshot := fake.snapshot()
	for _, mutation := range snapshot.mutations {
		if mutation.method == "MOVE" && strings.Contains(mutation.collection, "same-parent-default") {
			profile := strictPositionMakeProfile("same-parent-default", "MOVE", "", false, true)
			want := strictPositionIndependentOrder(profile, true)
			if !strictOrderFakeEqual(mutation.members, want) {
				t.Errorf("same-parent append order = %v, want %v", mutation.members, want)
			}
		}
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 {
		t.Errorf("residual state: collections=%d objects=%d rootMembers=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers)
	}
}

func TestStrictPositionHeadersFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "ordered collection refusal", fault: "mkcol-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "member fixture refusal", fault: "put-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "wrong new status", fault: "wrong-new-status", status: harness.StatusFail, detail: "put-new-default PUT operation returned HTTP 200"},
		{name: "ignored explicit position", fault: "position-ignore", status: harness.StatusFail, detail: "put-new-first final order"},
		{name: "every position becomes first", fault: "position-first", status: harness.StatusFail, detail: "put-new-last final order"},
		{name: "PUT default replacement reordered", fault: "default-reorder", status: harness.StatusFail, detail: "put-replacement-default final order"},
		{name: "PUT default new prepended", fault: "put-default-first", status: harness.StatusFail, detail: "put-new-default final order"},
		{name: "MKCOL default new prepended", fault: "mkcol-default-first", status: harness.StatusFail, detail: "mkcol-new-default final order"},
		{name: "COPY default replacement reordered", fault: "copy-default-reorder", status: harness.StatusFail, detail: "copy-replacement-default final order"},
		{name: "MOVE default replacement reordered", fault: "move-default-reorder", status: harness.StatusFail, detail: "move-replacement-default final order"},
		{name: "COPY deletes source", fault: "copy-deletes-source", status: harness.StatusFail, detail: "copy-new-default COPY source preservation"},
		{name: "MOVE preserves source", fault: "move-preserves-source", status: harness.StatusFail, detail: "move-new-default MOVE source removal"},
		{name: "same parent explicit position ignored", fault: "same-parent-ignore-position", status: harness.StatusFail, detail: "same-parent-after final order"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPositionFake(test.fault)
			result := strictPositionOneResult(t, runStrictPositionFakeCase(t, fake, nil))
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if len(snapshot.unexpected) != 0 {
				t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
			}
			if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 {
				t.Errorf("residual state: collections=%d objects=%d rootMembers=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers)
			}
		})
	}
}

func TestStrictPositionHeadersFeatureGate(t *testing.T) {
	fake := newStrictPositionFake("")
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
	result := strictPositionOneResult(t, runStrictPositionFakeCase(t, fake, features))
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "ordered-collections is not advertised") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if len(snapshot.requests) != 0 || len(snapshot.unexpected) != 0 {
		t.Fatalf("feature-gated case made requests: %v %v", snapshot.requests, snapshot.unexpected)
	}
}
