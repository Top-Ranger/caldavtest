package groups

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictQuotaMethodFakeRequest struct {
	method string
	path   string
	header http.Header
	body   int
}

type strictQuotaMethodFake struct {
	base            *strictHeaderCopyMoveFake
	fault           string
	total           int64
	extraUsed       int64
	reportAvailable bool
	reportUsed      bool
	crossOrigin     string
	mu              sync.Mutex
	requests        []strictQuotaMethodFakeRequest
}

func newStrictQuotaMethodFake(fault string) *strictQuotaMethodFake {
	return &strictQuotaMethodFake{
		base:            newStrictHeaderCopyMoveFake("default"),
		fault:           fault,
		total:           262144,
		reportAvailable: true,
		reportUsed:      true,
		crossOrigin:     "http://127.0.0.1:1",
	}
}

func strictQuotaMethodFakeUsed(f *strictQuotaMethodFake) int64 {
	used := f.extraUsed
	for path, node := range f.base.nodes {
		if path != "/dav" && !strings.HasPrefix(path, "/dav/") {
			continue
		}
		accounted := int64(-1)
		if value, ok := node.props["accounted"]; ok {
			accounted, _ = strconv.ParseInt(value, 10, 64)
		}
		if accounted >= 0 {
			used += accounted
			continue
		}
		if node.collection {
			used += 64
		} else {
			used += int64(len(node.body))
		}
		for key, value := range node.props {
			if key != "accounted" {
				used += int64(len(key) + len(value))
			}
		}
	}
	return used
}

func strictQuotaMethodFakeQuota(w http.ResponseWriter, f *strictQuotaMethodFake, path string) {
	if f.base.nodes[path] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	used := strictQuotaMethodFakeUsed(f)
	available := f.total - used
	if available < 0 {
		available = 0
	}
	usedProp := `<D:propstat><D:prop><D:quota-used-bytes/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
	if f.reportUsed {
		usedProp = `<D:propstat><D:prop><D:quota-used-bytes>` + strconv.FormatInt(used, 10) + `</D:quota-used-bytes></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	}
	availableProp := `<D:propstat><D:prop><D:quota-available-bytes/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
	if f.reportAvailable {
		availableProp = `<D:propstat><D:prop><D:quota-available-bytes>` + strconv.FormatInt(available, 10) + `</D:quota-available-bytes></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>`+strictLiveEscape(path)+`</D:href>`+usedProp+availableProp+`</D:response></D:multistatus>`)
}

func strictQuotaMethodFakeAdded(w http.ResponseWriter, f *strictQuotaMethodFake, path string) {
	node := f.base.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href>`)
	if value, ok := node.props["added"]; ok {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:added>`+strictLiveEscape(value)+`</X:added></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	} else {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:added/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func strictQuotaMethodFakeError(w http.ResponseWriter, f *strictQuotaMethodFake, status int) {
	if f.fault == "non507" {
		status = http.StatusForbidden
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if status == http.StatusInsufficientStorage && f.fault != "no-precondition" && f.fault != "non507" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:quota-not-exceeded/></D:error>`)
	}
}

func strictQuotaMethodFakeStore(f *strictQuotaMethodFake, path string, body []byte, accounted bool) int {
	node := f.base.nodes[path]
	status := http.StatusCreated
	if node == nil {
		node = &strictHeaderFakeNode{props: map[string]string{}}
		f.base.nodes[path] = node
	} else {
		status = http.StatusNoContent
	}
	f.base.revision++
	node.body = append([]byte(nil), body...)
	node.revision = f.base.revision
	if accounted {
		node.props["accounted"] = "0"
	}
	return status
}

func strictQuotaMethodFakeProppatch(w http.ResponseWriter, f *strictQuotaMethodFake, r *http.Request, path string, body []byte) {
	node := f.base.nodes[path]
	if node == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	candidate := strings.Contains(path, "/proppatch/") && bytes.Contains(body, []byte("added"))
	if candidate {
		switch f.fault {
		case "proppatch-high-level", "non507":
			strictQuotaMethodFakeError(w, f, http.StatusForbidden)
			return
		case "proppatch-partial":
			node.props["marker"] = "changed"
			node.props["added"] = "value"
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><X:added/></D:prop><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:propstat></D:response></D:multistatus>`)
			return
		case "proppatch-missing-status":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href><D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 424 Failed Dependency</D:status></D:propstat></D:response></D:multistatus>`)
			return
		case "default", "no-precondition", "over-allocation", "sentinel-mutation", "cleanup-refused", "cross-origin":
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
			return
		}
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	marker := strictXMLDescendant(root, testNamespace, "marker")
	added := strictXMLDescendant(root, testNamespace, "added")
	if marker != nil {
		node.props["marker"] = strictXMLText(marker)
	}
	if added != nil {
		node.props["added"] = strictXMLText(added)
		node.props["accounted"] = "0"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`"><D:response><D:href>`+strictLiveEscape(path)+`</D:href>`)
	if marker != nil {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:marker/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	if added != nil {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop><X:added/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func strictQuotaMethodFakeDestination(r *http.Request) string {
	parsed, err := url.Parse(r.Header.Get("Destination"))
	if err != nil {
		return ""
	}
	return strictHeaderFakePath(parsed.Path)
}

func strictQuotaMethodFakeCloneTree(f *strictQuotaMethodFake, source, destination string, move, skipFailed bool) {
	paths := []string{source}
	for path := range f.base.nodes {
		if path != source && strings.HasPrefix(path, source+"/") {
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		relative := strings.TrimPrefix(path, source)
		if skipFailed && (relative == "/failed" || strings.HasPrefix(relative, "/failed/")) {
			continue
		}
		node := f.base.nodes[path]
		if node == nil {
			continue
		}
		clone := strictHeaderFakeClone(node)
		clone.props["accounted"] = "0"
		f.base.nodes[destination+relative] = clone
		if move && !(skipFailed && path == source) {
			delete(f.base.nodes, path)
		}
	}
}

func strictQuotaMethodFakeMultistatus(w http.ResponseWriter, f *strictQuotaMethodFake, href string, status int) {
	if f.fault == "non507" {
		status = http.StatusForbidden
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>`+strictLiveEscape(href)+`</D:href><D:status>HTTP/1.1 `+strconv.Itoa(status)+` Status</D:status>`)
	if status == http.StatusInsufficientStorage && f.fault != "no-precondition" && f.fault != "non507" {
		_, _ = fmt.Fprint(w, `<D:error><D:quota-not-exceeded/></D:error>`)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func strictQuotaMethodFakeCopyMove(w http.ResponseWriter, f *strictQuotaMethodFake, r *http.Request, path string) {
	destination := strictQuotaMethodFakeDestination(r)
	collection := strings.HasSuffix(path, "/source") && strings.HasSuffix(destination, "/destination")
	if collection {
		switch f.fault {
		case "root-refusal", "non507-root":
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
			return
		}
		move := r.Method == "MOVE"
		if f.fault == "accept" || f.fault == "accept-all" {
			strictQuotaMethodFakeCloneTree(f, path, destination, move, false)
			w.WriteHeader(http.StatusCreated)
			return
		}
		strictQuotaMethodFakeCloneTree(f, path, destination, move && f.fault != "move-duplicate", true)
		if f.fault == "failed-subtree-leak" {
			strictQuotaMethodFakeCloneTree(f, path+"/failed", destination+"/failed", false, false)
		}
		if f.fault == "missing-207" {
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
			return
		}
		href := path + "/failed"
		if f.fault == "cross-origin" {
			href = f.crossOrigin + href
		}
		strictQuotaMethodFakeMultistatus(w, f, href, http.StatusInsufficientStorage)
		return
	}
	switch f.fault {
	case "accept", "accept-all":
		strictQuotaMethodFakeCloneTree(f, path, destination, r.Method == "MOVE", false)
		w.WriteHeader(http.StatusCreated)
		return
	case "copy-partial":
		strictQuotaMethodFakeCloneTree(f, path, destination, false, false)
		strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		return
	case "copy-partial-body":
		strictQuotaMethodFakeCloneTree(f, path, destination, false, false)
		node := f.base.nodes[destination]
		node.body = node.body[:len(node.body)/2]
		strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		return
	case "move-duplicate":
		strictQuotaMethodFakeCloneTree(f, path, destination, false, false)
		strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		return
	default:
		strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
	}
}

func strictQuotaMethodFakeCandidate(f *strictQuotaMethodFake, r *http.Request, path string, bodyLength int) bool {
	if !strings.Contains(path, "col-19g-2") {
		return false
	}
	if r.Method == "PUT" {
		return bodyLength > 1024 && (strings.HasSuffix(path, "/put-create/target.txt") || strings.HasSuffix(path, "/put-overwrite/target.txt"))
	}
	if r.Method == "PROPPATCH" {
		return bodyLength > 1024 && strings.Contains(path, "/proppatch/")
	}
	if r.Method == "MKCOL" {
		return strings.HasSuffix(path, "/mkcol/target")
	}
	if r.Method == "COPY" || r.Method == "MOVE" {
		destination := strictQuotaMethodFakeDestination(r)
		return strings.HasSuffix(destination, "/destination") || strings.HasSuffix(destination, "/destination.txt")
	}
	return false
}

func (f *strictQuotaMethodFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strictHeaderFakePath(r.URL.Path)
	f.base.mu.Lock()
	f.requests = append(f.requests, strictQuotaMethodFakeRequest{method: r.Method, path: path, header: r.Header.Clone(), body: len(body)})
	candidate := strictQuotaMethodFakeCandidate(f, r, path, len(body))
	if r.Method == "PROPFIND" && bytes.Contains(body, []byte("quota-used-bytes")) {
		strictQuotaMethodFakeQuota(w, f, path)
		f.base.mu.Unlock()
		return
	}
	if r.Method == "PROPFIND" && bytes.Contains(body, []byte("added")) {
		strictQuotaMethodFakeAdded(w, f, path)
		f.base.mu.Unlock()
		return
	}
	if strings.Contains(path, "col-19g-2") && r.Method == "PROPPATCH" {
		strictQuotaMethodFakeProppatch(w, f, r, path, body)
		f.base.mu.Unlock()
		return
	}
	if candidate && r.Method == "PUT" {
		switch f.fault {
		case "over-allocation":
			f.extraUsed = f.total + 1
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		case "put-partial":
			strictQuotaMethodFakeStore(f, path, body[:len(body)/2], false)
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		case "accept", "accept-all":
			status := strictQuotaMethodFakeStore(f, path, body, true)
			w.WriteHeader(status)
		case "sentinel-mutation":
			for candidatePath, node := range f.base.nodes {
				if strings.Contains(candidatePath, "col-19g-2") && strings.HasSuffix(candidatePath, "/sentinel.txt") {
					node.body = []byte("mutated-sentinel")
				}
			}
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		default:
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		}
		f.base.mu.Unlock()
		return
	}
	if candidate && r.Method == "MKCOL" {
		if f.fault == "accept" || f.fault == "accept-all" || f.fault == "mkcol-partial" {
			f.base.revision++
			f.base.nodes[path] = &strictHeaderFakeNode{collection: true, props: map[string]string{"accounted": "0"}, revision: f.base.revision}
			if f.fault == "mkcol-partial" {
				strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
			} else {
				w.WriteHeader(http.StatusCreated)
			}
		} else {
			strictQuotaMethodFakeError(w, f, http.StatusInsufficientStorage)
		}
		f.base.mu.Unlock()
		return
	}
	if candidate && (r.Method == "COPY" || r.Method == "MOVE") {
		strictQuotaMethodFakeCopyMove(w, f, r, path)
		f.base.mu.Unlock()
		return
	}
	if (f.fault == "root-mkcol-refused" || f.fault == "root-mkcol-mutation") && r.Method == "MKCOL" && strings.HasSuffix(path, "col-19g-2") {
		if f.fault == "root-mkcol-mutation" {
			f.base.revision++
			f.base.nodes[path] = &strictHeaderFakeNode{collection: true, props: map[string]string{}, revision: f.base.revision}
		}
		w.WriteHeader(http.StatusForbidden)
		f.base.mu.Unlock()
		return
	}
	if (f.fault == "sentinel-refused" || f.fault == "sentinel-refusal-mutation") && r.Method == "PUT" && strings.Contains(path, "col-19g-2") && strings.HasSuffix(path, "/sentinel.txt") {
		if f.fault == "sentinel-refusal-mutation" {
			strictQuotaMethodFakeStore(f, path, body, false)
		}
		w.WriteHeader(http.StatusForbidden)
		f.base.mu.Unlock()
		return
	}
	if (f.fault == "control-refusal" || f.fault == "control-refusal-mutation") && r.Method == "PUT" && strings.HasSuffix(path, "/put-create/control.txt") {
		if f.fault == "control-refusal-mutation" {
			strictQuotaMethodFakeStore(f, path, body, false)
		}
		w.WriteHeader(http.StatusForbidden)
		f.base.mu.Unlock()
		return
	}
	if f.fault == "cleanup-refused" && r.Method == "DELETE" && strings.Contains(path, "col-19g-2") {
		w.WriteHeader(http.StatusLocked)
		f.base.mu.Unlock()
		return
	}
	f.base.mu.Unlock()
	r.Body = io.NopCloser(bytes.NewReader(body))
	f.base.ServeHTTP(w, r)
}

func runStrictQuotaMethodFakeCase(t *testing.T, fake *strictQuotaMethodFake, selected map[string]bool, quota bool) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"quota": quota}, HasQuota: quota, PlainHome: "/dav/", Allow: map[string]bool{}}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 91, FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second})
	runner.Register(harness.Group{Name: "strict-quota-method", Cases: []harness.Case{{
		ID: strictQuotaMethodCaseID, Group: "strict-quota-method", Kind: harness.Negative,
		Requires: []string{"quota"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasQuota },
		Run: func(ctx context.Context, harnessT *harness.T) error {
			return strictQuotaMethodRunProfiles(ctx, harnessT, selected)
		},
	}}})
	items := runner.RunSelected(context.Background(), []string{strictQuotaMethodCaseID}).Snapshot()
	if len(items) != 1 {
		t.Fatalf("results = %+v, want one", items)
	}
	return items[0]
}

func strictQuotaMethodFakeSnapshot(f *strictQuotaMethodFake) (map[string]int, int, bool) {
	f.base.mu.Lock()
	defer f.base.mu.Unlock()
	counters := map[string]int{"total": len(f.requests)}
	for _, request := range f.requests {
		counters[request.method]++
	}
	nodes := 0
	for path := range f.base.nodes {
		if path != "/dav" && path != "/dav/unrelated.txt" {
			nodes++
		}
	}
	baseline := false
	if current := f.base.nodes["/dav/unrelated.txt"]; current != nil {
		baseline = reflect.DeepEqual(current, f.base.baseline)
	}
	return counters, nodes, baseline
}
