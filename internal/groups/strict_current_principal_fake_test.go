package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

type strictCurrentPrincipalFakeNode struct {
	body       []byte
	collection bool
	principal  string
	aliceAlias bool
}

type strictCurrentPrincipalFakeRequest struct {
	method      string
	host        string
	path        string
	depth       string
	destination string
	overwrite   string
	user        string
	body        string
}

type strictCurrentPrincipalFake struct {
	mu            sync.Mutex
	nodes         map[string]strictCurrentPrincipalFakeNode
	fault         string
	faultProfile  string
	absoluteHrefs bool
	crossOrigin   string
	requests      []strictCurrentPrincipalFakeRequest
}

func strictCurrentPrincipalFakePath(path string) string {
	if path == "" || path == "/" {
		return "/"
	}
	return strings.TrimSuffix(path, "/")
}

func newStrictCurrentPrincipalFake() *strictCurrentPrincipalFake {
	return &strictCurrentPrincipalFake{
		nodes: map[string]strictCurrentPrincipalFakeNode{
			"/":                 {collection: true},
			"/dav":              {collection: true},
			"/dav/existing.txt": {body: []byte("preexisting-sentinel")},
		},
		crossOrigin: "http://127.0.0.1:1",
	}
}

func (f *strictCurrentPrincipalFake) matches(path string) bool {
	return f.faultProfile == "" || strings.Contains(path, f.faultProfile)
}

func strictCurrentPrincipalFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if user != "alice" && user != "bob" {
		return ""
	}
	return user
}

func (f *strictCurrentPrincipalFake) principalHref(r *http.Request, user string) string {
	if f.fault == "cross-origin-principal" {
		return f.crossOrigin + "/principals/" + user + "/"
	}
	return "http://" + r.Host + "/principals/" + user + "/"
}

func (f *strictCurrentPrincipalFake) nodePrincipal(r *http.Request, node strictCurrentPrincipalFakeNode) string {
	user := strictCurrentPrincipalFakeUser(r)
	if user == "" {
		return ""
	}
	if node.principal != "" {
		return node.principal
	}
	if user == "alice" && node.aliceAlias {
		return "alice-alias"
	}
	if f.fault == "same-principal" {
		return "alice"
	}
	return user
}

func (f *strictCurrentPrincipalFake) writeHref(w http.ResponseWriter, r *http.Request, path string) {
	href := path
	if f.absoluteHrefs {
		href = "http://" + r.Host + path
	}
	_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, xmlEsc(href))
}

func (f *strictCurrentPrincipalFake) writeProperty(w http.ResponseWriter, r *http.Request, path, body string, node strictCurrentPrincipalFakeNode) {
	if strings.Contains(body, "current-user-principal") {
		user := f.nodePrincipal(r, node)
		if user == "" {
			if f.fault == "unauth-href" && f.matches(path) {
				_, _ = fmt.Fprintf(w, `<D:current-user-principal><D:href>%s</D:href></D:current-user-principal>`, xmlEsc(f.principalHref(r, "alice")))
			} else {
				_, _ = fmt.Fprint(w, `<D:current-user-principal><D:unauthenticated/></D:current-user-principal>`)
			}
		} else {
			_, _ = fmt.Fprintf(w, `<D:current-user-principal><D:href>%s</D:href></D:current-user-principal>`, xmlEsc(f.principalHref(r, user)))
		}
	}
	if strings.Contains(body, "principal-URL") {
		user := strictCurrentPrincipalFakeUser(r)
		if user == "" {
			user = "alice"
		}
		if f.fault == "same-principal" {
			user = "alice"
		}
		_, _ = fmt.Fprintf(w, `<D:principal-URL><D:href>%s</D:href></D:principal-URL>`, xmlEsc(f.principalHref(r, user)))
		_, _ = fmt.Fprintf(w, `<D:alternate-URI-set><D:href>%s</D:href></D:alternate-URI-set>`, xmlEsc(f.principalHref(r, user+"-alias")))
	}
	if strings.Contains(body, "resourcetype") {
		if node.collection {
			_, _ = fmt.Fprint(w, `<D:resourcetype><D:collection/></D:resourcetype>`)
		} else {
			_, _ = fmt.Fprint(w, `<D:resourcetype/>`)
		}
	}
}

func (f *strictCurrentPrincipalFake) writeResponse(w http.ResponseWriter, r *http.Request, path, body string, node strictCurrentPrincipalFakeNode) {
	_, _ = fmt.Fprint(w, `<D:response>`)
	f.writeHref(w, r, path)
	_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`)
	f.writeProperty(w, r, path, body, node)
	_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func strictCurrentPrincipalFakeParent(path string) string {
	path = strictCurrentPrincipalFakePath(path)
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func (f *strictCurrentPrincipalFake) servePROPFIND(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	user := strictCurrentPrincipalFakeUser(r)
	if f.fault == "bob-denied" && user == "bob" && strings.Contains(path, "caldavtest-") {
		w.WriteHeader(403)
		return
	}
	if f.fault == "unauth-denied" && user == "" && f.matches(path) {
		w.WriteHeader(403)
		return
	}
	if strings.HasPrefix(path, "/principals/") {
		node := strictCurrentPrincipalFakeNode{}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
		f.writeResponse(w, r, path, string(body), node)
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
		return
	}
	node, exists := f.nodes[path]
	if !exists {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
	if r.Header.Get("Depth") == "1" && node.collection {
		paths := []string{path}
		for candidate, candidateNode := range f.nodes {
			if candidate != path && strictCurrentPrincipalFakeParent(candidate) == path {
				_ = candidateNode
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		for _, candidate := range paths {
			f.writeResponse(w, r, candidate, string(body), f.nodes[candidate])
		}
	} else {
		f.writeResponse(w, r, path, string(body), node)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictCurrentPrincipalFake) servePROPPATCH(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	node, exists := f.nodes[path]
	if !exists {
		w.WriteHeader(404)
		return
	}
	if f.fault == "patch-high-level" && f.matches(path) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(403)
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:cannot-modify-protected-property/></D:error>`)
		return
	}
	if f.fault == "patch-malformed" && f.matches(path) {
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `not-xml`)
		return
	}
	status := "403 Forbidden"
	code := 403
	if f.fault == "patch-accept" && f.matches(path) {
		status = "200 OK"
		code = 200
		node.principal = "bob"
		f.nodes[path] = node
	}
	if f.fault == "patch-mutate" && f.matches(path) {
		node.principal = "bob"
		f.nodes[path] = node
	}
	if f.fault == "patch-wrong-status" && f.matches(path) {
		status = "409 Conflict"
		code = 409
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response>`)
	f.writeHref(w, r, path)
	_, _ = fmt.Fprintf(w, `<D:propstat><D:prop><D:current-user-principal/></D:prop><D:status>HTTP/1.1 %s</D:status>`, status)
	if f.fault != "patch-missing-precondition" || !f.matches(path) {
		_, _ = fmt.Fprint(w, `<D:error><D:cannot-modify-protected-property/></D:error>`)
	}
	_, _ = fmt.Fprint(w, `</D:propstat></D:response></D:multistatus>`)
	_ = code
}

func (f *strictCurrentPrincipalFake) copySubtree(source, destination string, move bool) {
	paths := []string{}
	for path := range f.nodes {
		if path == source || strings.HasPrefix(path, source+"/") {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		node := f.nodes[path]
		node.body = append([]byte(nil), node.body...)
		relative := strings.TrimPrefix(path, source)
		target := destination + relative
		if f.fault == "copy-alice-value" && f.matches(path) {
			node.principal = "alice"
		}
		if f.fault == "alternate-alias" && f.matches(path) {
			node.aliceAlias = true
		}
		if f.fault == "content-mutation" && f.matches(path) && !node.collection {
			node.body = []byte("mutated-destination-body")
		}
		f.nodes[target] = node
	}
	if move && f.fault != "move-source-remains" {
		for _, path := range paths {
			delete(f.nodes, path)
		}
	}
}

func (f *strictCurrentPrincipalFake) serveCopyMove(w http.ResponseWriter, r *http.Request, source string) {
	node, exists := f.nodes[source]
	if !exists {
		w.WriteHeader(404)
		return
	}
	_ = node
	if f.fault == "transfer-refused" && f.matches(source) {
		w.WriteHeader(403)
		return
	}
	if f.fault == "transfer-status" && f.matches(source) {
		w.WriteHeader(500)
		return
	}
	rawDestination := r.Header.Get("Destination")
	parsed, err := url.Parse(rawDestination)
	if err != nil || parsed.Host != r.Host || parsed.Scheme != "http" {
		w.WriteHeader(403)
		return
	}
	destination := strictCurrentPrincipalFakePath(parsed.EscapedPath())
	if _, exists := f.nodes[destination]; exists && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(409)
		return
	}
	f.copySubtree(source, destination, r.Method == "MOVE")
	w.Header().Set("Location", "http://"+r.Host+destination)
	if f.fault == "cross-origin-location" && f.matches(source) {
		w.Header().Set("Location", f.crossOrigin+destination)
	}
	w.WriteHeader(201)
}

func (f *strictCurrentPrincipalFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictCurrentPrincipalFakePath(r.URL.Path)
	f.requests = append(f.requests, strictCurrentPrincipalFakeRequest{
		method: r.Method, host: r.Host, path: path, depth: r.Header.Get("Depth"), destination: r.Header.Get("Destination"),
		overwrite: r.Header.Get("Overwrite"), user: strictCurrentPrincipalFakeUser(r), body: string(body),
	})
	switch r.Method {
	case "MKCOL":
		if f.fault == "fixture-refused" && f.matches(path) {
			w.WriteHeader(403)
			return
		}
		f.nodes[path] = strictCurrentPrincipalFakeNode{collection: true}
		w.WriteHeader(201)
	case "PUT":
		if f.fault == "fixture-refused" && f.matches(path) {
			w.WriteHeader(403)
			return
		}
		_, exists := f.nodes[path]
		f.nodes[path] = strictCurrentPrincipalFakeNode{body: append([]byte(nil), body...)}
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "PROPFIND":
		f.servePROPFIND(w, r, path, body)
	case "PROPPATCH":
		f.servePROPPATCH(w, r, path, body)
	case "COPY", "MOVE":
		f.serveCopyMove(w, r, path)
	case "GET":
		node, exists := f.nodes[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		if node.collection {
			w.WriteHeader(405)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(node.body)
	case "DELETE":
		if f.fault == "cleanup-refused" {
			w.WriteHeader(403)
			return
		}
		paths := []string{}
		for candidate := range f.nodes {
			if candidate == path || strings.HasPrefix(candidate, path+"/") {
				paths = append(paths, candidate)
			}
		}
		if len(paths) == 0 {
			w.WriteHeader(404)
			return
		}
		for _, candidate := range paths {
			delete(f.nodes, candidate)
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func (f *strictCurrentPrincipalFake) counters() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := map[string]int{"total": len(f.requests)}
	for _, request := range f.requests {
		counters[request.method]++
	}
	return counters
}

func runStrictCurrentPrincipalFakeCase(t *testing.T, setup func(*strictCurrentPrincipalFake), featureGate ...bool) (*strictCurrentPrincipalFake, []harness.Result) {
	t.Helper()
	fake := newStrictCurrentPrincipalFake()
	if setup != nil {
		setup(fake)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	alice, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	secondUser := true
	if len(featureGate) != 0 {
		secondUser = featureGate[0]
	}
	features := &discovery.Features{
		DavBase: "/", PlainHome: "/dav/", CurrentPrincipal: "/principals/alice/", HasSecondUser: secondUser,
		DAVTokens: map[string]bool{"1": true},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: alice, Client2: bob, Features: features, Results: results, Seed: 52,
		FixturePrefixes: []string{"/dav/"},
	})
	registerStrictCurrentPrincipal(runner)
	runner.RunSelected(context.Background(), []string{strictCurrentPrincipalCaseID})
	return fake, results.Snapshot()
}

func TestStrictCurrentPrincipalEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name        string
		setup       func(*strictCurrentPrincipalFake)
		featureGate []bool
		want        harness.Status
		wantDetail  string
	}{
		{name: "compliant", want: harness.StatusPass, wantDetail: "verified 4 protected-patch and 4 transfer profiles with 0 reduced"},
		{name: "absolute hrefs", setup: func(fake *strictCurrentPrincipalFake) {
			fake.absoluteHrefs = true
		}, want: harness.StatusPass, wantDetail: "verified 4 protected-patch and 4 transfer profiles"},
		{name: "alternate alias", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "alternate-alias"
		}, want: harness.StatusPass, wantDetail: "SHOULD:"},
		{name: "patch wrong status", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-wrong-status"
		}, want: harness.StatusPass, wantDetail: "instead of the usual 403"},
		{name: "patch missing precondition", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-missing-precondition"
		}, want: harness.StatusPass, wantDetail: "SHOULD:"},
		{name: "patch high level", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-high-level"
		}, want: harness.StatusPass, wantDetail: "verified 4 protected-patch and 4 transfer profiles"},
		{name: "patch accept", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-accept"
			fake.faultProfile = "patch-file-set"
		}, want: harness.StatusFail, wantDetail: "successful propstat"},
		{name: "patch mutate", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-mutate"
			fake.faultProfile = "patch-file-set"
		}, want: harness.StatusFail, wantDetail: "another principal"},
		{name: "patch malformed", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "patch-malformed"
			fake.faultProfile = "patch-file-set"
		}, want: harness.StatusFail, wantDetail: "malformed"},
		{name: "copy alice value", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "copy-alice-value"
			fake.faultProfile = "copy-file"
		}, want: harness.StatusFail, wantDetail: "another principal"},
		{name: "content mutation", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "content-mutation"
			fake.faultProfile = "copy-file"
		}, want: harness.StatusFail, wantDetail: "content changed"},
		{name: "move source remains", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "move-source-remains"
			fake.faultProfile = "move-file"
		}, want: harness.StatusFail, wantDetail: "want 404"},
		{name: "transfer refused", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "transfer-refused"
		}, want: harness.StatusSkip, wantDetail: "no complete two-user"},
		{name: "transfer status", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "transfer-status"
			fake.faultProfile = "copy-file"
		}, want: harness.StatusFail, wantDetail: "HTTP 500"},
		{name: "bob denied", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "bob-denied"
		}, want: harness.StatusSkip, wantDetail: "second user cannot read"},
		{name: "unauth denied", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "unauth-denied"
		}, want: harness.StatusSkip, wantDetail: "no complete two-user"},
		{name: "unauth href", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "unauth-href"
			fake.faultProfile = "copy-file"
		}, want: harness.StatusFail, wantDetail: "leaked an authenticated principal"},
		{name: "same principal", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "same-principal"
		}, want: harness.StatusSkip, wantDetail: "same principal aliases"},
		{name: "cross-origin principal", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "cross-origin-principal"
		}, want: harness.StatusSkip, wantDetail: "not dereferenced"},
		{name: "cleanup refused", setup: func(fake *strictCurrentPrincipalFake) {
			fake.fault = "cleanup-refused"
		}, want: harness.StatusError, wantDetail: "explicit cleanup"},
		{name: "registration gate", featureGate: []bool{false}, want: harness.StatusSkip, wantDetail: "not advertised"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictCurrentPrincipalFakeCase(t, profile.setup, profile.featureGate...)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("current-principal result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			strictCurrentPrincipalCheckCounters(t, fake, profile.name)
			strictCurrentPrincipalCheckResidual(t, fake, profile.want != harness.StatusError)
		})
	}
}

func TestStrictCurrentPrincipalCrossOriginLocationNotDereferenced(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(500)
	}))
	defer external.Close()
	fake, items := runStrictCurrentPrincipalFakeCase(t, func(fake *strictCurrentPrincipalFake) {
		fake.fault = "cross-origin-location"
		fake.crossOrigin = external.URL
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("cross-origin Location result = %+v", items)
	}
	if got := externalRequests.Load(); got != 0 {
		t.Errorf("cross-origin Location was dereferenced %d times", got)
	}
	strictCurrentPrincipalCheckCounters(t, fake, "cross-origin location")
	strictCurrentPrincipalCheckResidual(t, fake, true)
}
