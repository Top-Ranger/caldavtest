package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictOrderFakeCollection struct {
	ordering string
	members  []string
	patches  int
}

type strictOrderFakePosition struct {
	First  *string `xml:"first"`
	Last   *string `xml:"last"`
	Before *string `xml:"before"`
	After  *string `xml:"after"`
}

type strictOrderFakeInstruction struct {
	Segment  string                  `xml:"segment"`
	Position strictOrderFakePosition `xml:"position"`
}

type strictOrderFakePatch struct {
	XMLName      xml.Name                     `xml:"orderpatch"`
	Instructions []strictOrderFakeInstruction `xml:"order-member"`
}

type strictOrderFake struct {
	mu          sync.Mutex
	collections map[string]*strictOrderFakeCollection
	objects     map[string][]byte
	fault       string
	requests    []string
	unexpected  []string
	history     map[string][]string
}

type strictOrderFakeSnapshot struct {
	requests    []string
	unexpected  []string
	history     map[string][]string
	collections int
	objects     int
	rootMembers int
}

func newStrictOrderFake(fault string) *strictOrderFake {
	return &strictOrderFake{
		collections: map[string]*strictOrderFakeCollection{"/dav": {ordering: "DAV:unordered"}},
		objects:     map[string][]byte{},
		fault:       fault,
		history:     map[string][]string{},
	}
}

func strictOrderFakeIndex(members []string, segment string) int {
	for index, candidate := range members {
		if candidate == segment {
			return index
		}
	}
	return -1
}

func strictOrderFakeRemove(members []string, index int) []string {
	out := make([]string, 0, len(members)-1)
	out = append(out, members[:index]...)
	out = append(out, members[index+1:]...)
	return out
}

func strictOrderFakeInsert(members []string, index int, segment string) []string {
	members = append(members, "")
	copy(members[index+1:], members[index:])
	members[index] = segment
	return members
}

func strictOrderFakeEqual(left, right []string) bool {
	return strings.Join(left, "\x00") == strings.Join(right, "\x00")
}

func (f *strictOrderFake) applyInstruction(collection *strictOrderFakeCollection, instruction strictOrderFakeInstruction) error {
	position := instruction.Position
	kind := ""
	reference := ""
	count := 0
	for _, candidate := range []struct {
		name  string
		value *string
	}{{"first", position.First}, {"last", position.Last}, {"before", position.Before}, {"after", position.After}} {
		if candidate.value != nil {
			count++
			kind = candidate.name
			reference = *candidate.value
		}
	}
	if count != 1 || strictOrderFakeIndex(collection.members, instruction.Segment) < 0 {
		return fmt.Errorf("invalid position or member")
	}
	if kind == "before" || kind == "after" {
		if reference == "" || reference == instruction.Segment || strictOrderFakeIndex(collection.members, reference) < 0 {
			return fmt.Errorf("invalid reference member")
		}
	}
	switch f.fault {
	case "wrong-last":
		if kind == "last" {
			kind = "first"
		}
	case "wrong-before":
		if kind == "before" {
			kind = "after"
		}
	case "wrong-after":
		if kind == "after" {
			kind = "before"
		}
	}
	index := strictOrderFakeIndex(collection.members, instruction.Segment)
	collection.members = strictOrderFakeRemove(collection.members, index)
	insertAt := 0
	switch kind {
	case "first":
		insertAt = 0
	case "last":
		insertAt = len(collection.members)
	case "before", "after":
		insertAt = strictOrderFakeIndex(collection.members, reference)
		if insertAt < 0 {
			return fmt.Errorf("reference disappeared")
		}
		if kind == "after" {
			insertAt++
		}
	default:
		return fmt.Errorf("unknown position")
	}
	collection.members = strictOrderFakeInsert(collection.members, insertAt, instruction.Segment)
	return nil
}

func strictOrderFakeError(w http.ResponseWriter, collection string, status int) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if status == http.StatusMultiStatus {
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictOrderXMLEscape(collection) + `</D:href><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:segment-must-identify-member/></D:error></D:response></D:multistatus>`))
		return
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><D:error xmlns:D="DAV:"><D:segment-must-identify-member/></D:error>`))
}

func (f *strictOrderFake) orderpatch(w http.ResponseWriter, r *http.Request, body []byte) {
	collectionPath := r.URL.Path
	collection := f.collections[collectionPath]
	if collection == nil {
		strictOrderFakeError(w, collectionPath, http.StatusConflict)
		return
	}
	var patch strictOrderFakePatch
	if err := xml.Unmarshal(body, &patch); err != nil || patch.XMLName.Space != davNamespace || patch.XMLName.Local != "orderpatch" {
		f.unexpected = append(f.unexpected, "invalid ORDERPATCH body")
		strictOrderFakeError(w, collectionPath, http.StatusBadRequest)
		return
	}
	originalMembers := append([]string(nil), collection.members...)
	originalOrdering := collection.ordering
	instructions := append([]strictOrderFakeInstruction(nil), patch.Instructions...)
	if f.fault == "reverse-instructions" {
		for left, right := 0, len(instructions)-1; left < right; left, right = left+1, right-1 {
			instructions[left], instructions[right] = instructions[right], instructions[left]
		}
	}
	if f.fault != "ignore-instructions" {
		for index, instruction := range instructions {
			if f.fault == "reject-consecutive-repeat" && index > 0 && instruction.Segment == instructions[index-1].Segment {
				collection.members = originalMembers
				collection.ordering = originalOrdering
				strictOrderFakeError(w, collectionPath, http.StatusForbidden)
				return
			}
			working := *collection
			working.members = append([]string(nil), collection.members...)
			if err := f.applyInstruction(&working, instruction); err != nil {
				collection.members = originalMembers
				collection.ordering = originalOrdering
				strictOrderFakeError(w, collectionPath, http.StatusMultiStatus)
				return
			}
			if f.fault == "reject-noop" && strictOrderFakeEqual(collection.members, working.members) {
				collection.members = originalMembers
				collection.ordering = originalOrdering
				strictOrderFakeError(w, collectionPath, http.StatusForbidden)
				return
			}
			collection.members = working.members
		}
	}
	if f.fault == "sort-unspecified" && strings.Contains(collectionPath, "unspecified") {
		sort.Strings(collection.members)
	}
	if f.fault == "ordering-change" {
		collection.ordering = "DAV:unordered"
	}
	collection.patches++
	f.history[collectionPath] = append([]string(nil), collection.members...)
	switch f.fault {
	case "http-500":
		strictOrderFakeError(w, collectionPath, http.StatusInternalServerError)
		return
	case "http-207-error":
		strictOrderFakeError(w, collectionPath, http.StatusMultiStatus)
		return
	case "http-200-wrong-root":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"></D:multistatus>`))
		return
	case "no-content-success":
		w.WriteHeader(http.StatusNoContent)
		return
	case "multistatus-success":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + strictOrderXMLEscape(collectionPath) + `</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		return
	default:
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:orderpatch-response xmlns:D="DAV:"/>`))
	}
}

func strictOrderFakeCollectionResponse(collectionPath string, collection *strictOrderFakeCollection) string {
	return `<D:response><D:href>` + strictOrderXMLEscape(collectionPath) + `</D:href><D:propstat><D:prop><D:ordering-type><D:href>` + strictOrderXMLEscape(collection.ordering) + `</D:href></D:ordering-type><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
}

func strictOrderFakeMemberResponse(collectionPath, segment string) string {
	memberPath := collectionPath + "/" + segment
	resourceType := `<D:resourcetype/>`
	if strings.HasSuffix(segment, "/") {
		resourceType = `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	return `<D:response><D:href>` + strictOrderXMLEscape(memberPath) + `</D:href><D:propstat><D:prop>` + resourceType + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><D:ordering-type/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response>`
}

func (f *strictOrderFake) propfind(w http.ResponseWriter, r *http.Request) {
	collectionPath := r.URL.Path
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
	members := append([]string(nil), collection.members...)
	if collection.patches > 0 && f.fault == "reverse-final" {
		for left, right := 0, len(members)-1; left < right; left, right = left+1, right-1 {
			members[left], members[right] = members[right], members[left]
		}
	}
	if collection.patches > 0 && f.fault == "omit-final-member" && len(members) > 0 {
		members = members[1:]
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">`)
	body.WriteString(strictOrderFakeCollectionResponse(collectionPath, collection))
	if depth == "1" {
		for _, segment := range members {
			body.WriteString(strictOrderFakeMemberResponse(collectionPath, segment))
		}
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictOrderFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	requestPath := path.Clean(r.URL.Path)
	f.requests = append(f.requests, r.Method+" "+requestPath)
	switch r.Method {
	case "MKCOL":
		if f.fault == "mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.collections[requestPath] != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := f.collections[path.Dir(requestPath)]
		if parent == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		ordering := r.Header.Get("Ordering-Type")
		if ordering == "" {
			ordering = "DAV:unordered"
		}
		if f.fault == "wrong-mkcol-ordering" {
			ordering = "DAV:unordered"
		}
		f.collections[requestPath] = &strictOrderFakeCollection{ordering: ordering}
		parent.members = append(parent.members, path.Base(requestPath))
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		if f.fault == "put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parent := f.collections[path.Dir(requestPath)]
		if parent == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if _, exists := f.objects[requestPath]; exists {
			f.objects[requestPath] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.objects[requestPath] = append([]byte(nil), body...)
		parent.members = append(parent.members, path.Base(requestPath))
		w.WriteHeader(http.StatusCreated)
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
	case "ORDERPATCH":
		f.orderpatch(w, r, body)
	case http.MethodDelete:
		if _, ok := f.objects[requestPath]; ok {
			delete(f.objects, requestPath)
			if parent := f.collections[path.Dir(requestPath)]; parent != nil {
				index := strictOrderFakeIndex(parent.members, path.Base(requestPath))
				if index >= 0 {
					parent.members = strictOrderFakeRemove(parent.members, index)
				}
			}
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

func (f *strictOrderFake) snapshot() strictOrderFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	history := make(map[string][]string, len(f.history))
	for collection, members := range f.history {
		history[collection] = append([]string(nil), members...)
	}
	return strictOrderFakeSnapshot{
		requests:    append([]string(nil), f.requests...),
		unexpected:  append([]string(nil), f.unexpected...),
		history:     history,
		collections: len(f.collections),
		objects:     len(f.objects),
		rootMembers: len(f.collections["/dav"].members),
	}
}

func runStrictOrderFakeCase(t *testing.T, fake *strictOrderFake, features *discovery.Features) []harness.Result {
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
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 13, FixturePrefixes: []string{"/dav/"}})
	registerStrictOrdering(runner)
	return runner.RunSelected(context.Background(), []string{"19g.5-orderpatch-positions"}).Snapshot()
}

func strictOrderOneResult(t *testing.T, results []harness.Result) harness.Result {
	t.Helper()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictOrderIndependentHistory() map[string][]string {
	return map[string][]string{
		"first":                   {"two.html", "three.html", "four.html", "one.html"},
		"last":                    {"four.html", "one.html", "two.html", "three.html"},
		"before":                  {"three.html", "two.html", "four.html", "one.html"},
		"after":                   {"four.html", "one.html", "three.html", "two.html"},
		"no-op":                   {"three.html", "four.html", "one.html", "two.html"},
		"repeated-document-order": {"one.html", "three.html", "four.html", "two.html"},
		"repeated-same-member":    {"four.html", "one.html", "three.html", "two.html"},
		"unspecified":             {"three.html", "one.html", "two.html", "four.html"},
	}
}

func TestStrictOrderPositions(t *testing.T) {
	fake := newStrictOrderFake("")
	result := strictOrderOneResult(t, runStrictOrderFakeCase(t, fake, nil))
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Fatalf("unexpected fake requests: %v", snapshot.unexpected)
	}
	profiles := strictOrderPositionProfiles()
	if len(snapshot.requests) <= len(profiles)*8 {
		t.Fatalf("got %d requests, want more than %d", len(snapshot.requests), len(profiles)*8)
	}
	initial := strictOrderInitialMembers()
	for index, profile := range profiles {
		block := snapshot.requests[index*8 : (index+1)*8]
		collection := strings.SplitN(block[0], " ", 2)[1]
		if !strings.Contains(collection, "strict-order-"+profile.name) {
			t.Errorf("profile %s collection = %q", profile.name, collection)
		}
		methods := []string{"MKCOL", "PUT", "PUT", "PUT", "PUT", "PROPFIND", "ORDERPATCH", "PROPFIND"}
		for offset, method := range methods {
			if got := strings.SplitN(block[offset], " ", 2)[0]; got != method {
				t.Errorf("profile %s request %d method = %s, want %s", profile.name, offset, got, method)
			}
		}
		for offset, segment := range initial {
			if !strings.HasSuffix(block[offset+1], "/"+segment) {
				t.Errorf("profile %s PUT %d = %q, want segment %s", profile.name, offset, block[offset+1], segment)
			}
		}
		for _, offset := range []int{0, 5, 6, 7} {
			if got := strings.SplitN(block[offset], " ", 2)[1]; got != collection {
				t.Errorf("profile %s request %d path = %q, want %q", profile.name, offset, got, collection)
			}
		}
	}
	if !strings.HasPrefix(snapshot.requests[len(profiles)*8], "DELETE ") {
		t.Errorf("request after 64-operation sequence = %q, want cleanup DELETE", snapshot.requests[len(profiles)*8])
	}
	independent := strictOrderIndependentHistory()
	if len(snapshot.history) != len(independent) {
		t.Errorf("history has %d collections, want %d", len(snapshot.history), len(independent))
	}
	for name, want := range independent {
		found := false
		for collection, got := range snapshot.history {
			if strings.Contains(collection, "strict-order-"+name) {
				found = true
				if !strictOrderFakeEqual(got, want) {
					t.Errorf("%s history = %v, want %v", name, got, want)
				}
			}
		}
		if !found {
			t.Errorf("missing history for %s", name)
		}
	}
	if snapshot.collections != 1 || snapshot.objects != 0 || snapshot.rootMembers != 0 {
		t.Errorf("residual state: collections=%d objects=%d rootMembers=%d", snapshot.collections, snapshot.objects, snapshot.rootMembers)
	}
}

func TestStrictOrderPositionsFaults(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "no content success", fault: "no-content-success", status: harness.StatusPass, detail: "204"},
		{name: "successful multistatus", fault: "multistatus-success", status: harness.StatusPass, detail: "207"},
		{name: "ordered collection refusal", fault: "mkcol-refused", status: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "wrong initial ordering type", fault: "wrong-mkcol-ordering", status: harness.StatusFail, detail: "initial ordering-type"},
		{name: "ignored instructions", fault: "ignore-instructions", status: harness.StatusFail, detail: "first final order"},
		{name: "wrong last position", fault: "wrong-last", status: harness.StatusFail, detail: "last final order"},
		{name: "wrong before position", fault: "wrong-before", status: harness.StatusFail, detail: "before final order"},
		{name: "wrong after position", fault: "wrong-after", status: harness.StatusFail, detail: "after final order"},
		{name: "noop rejected", fault: "reject-noop", status: harness.StatusFail, detail: "no-op ORDERPATCH returned HTTP 403"},
		{name: "document order reversed", fault: "reverse-instructions", status: harness.StatusFail, detail: "repeated-document-order final order"},
		{name: "consecutive repeat rejected", fault: "reject-consecutive-repeat", status: harness.StatusFail, detail: "repeated-same-member ORDERPATCH returned HTTP 403"},
		{name: "unspecified members sorted", fault: "sort-unspecified", status: harness.StatusFail, detail: "unspecified final order"},
		{name: "final response reversed", fault: "reverse-final", status: harness.StatusFail, detail: "first final order"},
		{name: "final member omitted", fault: "omit-final-member", status: harness.StatusFail, detail: "first final order"},
		{name: "ordering semantics changed", fault: "ordering-change", status: harness.StatusFail, detail: "changed ordering semantics"},
		{name: "error multistatus", fault: "http-207-error", status: harness.StatusFail, detail: "DAV:error"},
		{name: "wrong success root", fault: "http-200-wrong-root", status: harness.StatusFail, detail: "wrong success document root"},
		{name: "server error", fault: "http-500", status: harness.StatusFail, detail: "returned HTTP 500"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictOrderFake(test.fault)
			result := strictOrderOneResult(t, runStrictOrderFakeCase(t, fake, nil))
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

func TestStrictOrderPositionsFeatureGate(t *testing.T) {
	fake := newStrictOrderFake("")
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/"}
	result := strictOrderOneResult(t, runStrictOrderFakeCase(t, fake, features))
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "ordered-collections is not advertised") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if len(snapshot.requests) != 0 || len(snapshot.unexpected) != 0 {
		t.Fatalf("feature-gated case made requests: %v %v", snapshot.requests, snapshot.unexpected)
	}
}
