package fixtures_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type discoveredFakeObject struct {
	collection bool
	body       []byte
}

type discoveredFake struct {
	mu      sync.Mutex
	objects map[string]discoveredFakeObject
}

func discoveredFakePath(path string) string {
	if path != "/" {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func discoveredFakeParent(path string) string {
	path = discoveredFakePath(path)
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func newDiscoveredFake() *discoveredFake {
	fake := &discoveredFake{objects: map[string]discoveredFakeObject{}}
	for _, user := range []string{"alice", "bob"} {
		calendar := "/dav/calendars/" + user
		inbox := "/dav/inbox/" + user
		fake.objects[calendar] = discoveredFakeObject{collection: true}
		fake.objects[calendar+"/default"] = discoveredFakeObject{collection: true}
		fake.objects[calendar+"/default/sentinel.ics"] = discoveredFakeObject{body: []byte("calendar sentinel")}
		fake.objects[inbox] = discoveredFakeObject{collection: true}
		fake.objects[inbox+"/sentinel.ics"] = discoveredFakeObject{body: []byte("inbox sentinel")}
		fake.objects[inbox+"/no-prop-sentinel.ics"] = discoveredFakeObject{body: []byte("inbox sentinel")}
	}
	return fake
}

func (f *discoveredFake) has(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.objects[discoveredFakePath(path)]
	return ok
}

func (f *discoveredFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, _, _ := r.BasicAuth()
	path := discoveredFakePath(r.URL.Path)
	if user == "" || !strings.Contains(path, "/"+user) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if strings.HasPrefix(path, "/dav/private/") && r.Method == "PROPFIND" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	object, exists := f.objects[path]
	switch r.Method {
	case "PROPFIND":
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		paths := []string{path}
		for candidate := range f.objects {
			if candidate != path && discoveredFakeParent(candidate) == path {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:">`)
		for _, candidate := range paths {
			item := f.objects[candidate]
			href := candidate
			resourcetype := "<D:resourcetype/>"
			if item.collection {
				href += "/"
				resourcetype = "<D:resourcetype><D:collection/></D:resourcetype>"
			}
			status := "HTTP/1.1 200 OK"
			if strings.Contains(candidate, "no-prop") {
				status = "HTTP/1.1 404 Not Found"
				resourcetype = ""
			}
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>%s</D:status></D:propstat></D:response>`, href, resourcetype, status)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "PUT":
		parent := f.objects[discoveredFakeParent(path)]
		if !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.objects[path] = discoveredFakeObject{body: []byte("new")}
		w.WriteHeader(http.StatusCreated)
	case "MKCOL":
		parent := f.objects[discoveredFakeParent(path)]
		if !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.objects[path] = discoveredFakeObject{collection: true}
		w.WriteHeader(http.StatusCreated)
	case "DELETE":
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.Contains(path, "fail") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		prefix := path + "/"
		for candidate := range f.objects {
			if candidate == path || strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case "GET":
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(object.body)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newDiscoveredClient(t *testing.T, server *httptest.Server, user string) *client.Client {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: server.URL + "/dav/", User: user, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func discoveredTargets(first, second *client.Client) []fixtures.Target {
	return []fixtures.Target{
		{Client: first, Prefixes: []string{"/dav/calendars/alice/", "/dav/inbox/alice/"}},
		{Client: second, Prefixes: []string{"/dav/calendars/bob/", "/dav/inbox/bob/"}},
	}
}

func TestDiscoveredCleanupHarnessRemovesOnlyNewMembers(t *testing.T) {
	fake := newDiscoveredFake()
	server := httptest.NewServer(fake)
	defer server.Close()
	first := newDiscoveredClient(t, server, "alice")
	second := newDiscoveredClient(t, server, "bob")
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: first, Client2: second, Features: &discovery.Features{}, Parallel: 2, Results: results, FixtureTargets: discoveredTargets(first, second)})
	runner.Register(harness.Group{Name: "cleanup", Cases: []harness.Case{
		{ID: "alice", Group: "cleanup", Run: func(ctx context.Context, t *harness.T) error {
			for _, request := range []client.Request{
				{Method: "PUT", Path: "/dav/calendars/alice/default/new.ics", Body: []byte("new")},
				{Method: "PUT", Path: "/dav/inbox/alice/no-prop-new.ics", Body: []byte("new")},
				{Method: "MKCOL", Path: "/dav/calendars/alice/new-collection/"},
				{Method: "PUT", Path: "/dav/calendars/alice/new-collection/child.ics", Body: []byte("child")},
			} {
				response, err := t.Client.Do(ctx, request)
				if err != nil {
					return err
				}
				if response.Status >= 300 {
					return fmt.Errorf("%s returned HTTP %d", request.Method, response.Status)
				}
			}
			return nil
		}},
		{ID: "bob", Group: "cleanup", Run: func(ctx context.Context, t *harness.T) error {
			response, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/dav/inbox/bob/generated.ics", Body: []byte("generated")})
			if err != nil {
				return err
			}
			if response.Status >= 300 {
				return fmt.Errorf("PUT returned HTTP %d", response.Status)
			}
			return nil
		}},
	}})
	runner.Run(context.Background())
	if errors := results.CleanupErrors(); len(errors) != 0 {
		t.Fatalf("cleanup errors = %v", errors)
	}
	if results.HasFailures() {
		t.Fatalf("results = %+v", results.Snapshot())
	}
	for _, path := range []string{"/dav/calendars/alice/default/new.ics", "/dav/inbox/alice/no-prop-new.ics", "/dav/calendars/alice/new-collection", "/dav/calendars/alice/new-collection/child.ics", "/dav/inbox/bob/generated.ics"} {
		if fake.has(path) {
			t.Errorf("new fixture remains: %s", path)
		}
	}
	for _, path := range []string{"/dav/calendars/alice/default", "/dav/calendars/alice/default/sentinel.ics", "/dav/inbox/alice/sentinel.ics", "/dav/inbox/alice/no-prop-sentinel.ics", "/dav/inbox/bob/sentinel.ics"} {
		if !fake.has(path) {
			t.Errorf("preexisting fixture was deleted: %s", path)
		}
	}
}

func TestDiscoveredCleanupReportsFailures(t *testing.T) {
	fake := newDiscoveredFake()
	server := httptest.NewServer(fake)
	defer server.Close()
	first := newDiscoveredClient(t, server, "alice")
	second := newDiscoveredClient(t, server, "bob")
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: first, Client2: second, Features: &discovery.Features{}, Results: results, FixtureTargets: discoveredTargets(first, second)})
	runner.Register(harness.Group{Name: "cleanup", Cases: []harness.Case{{ID: "failure", Group: "cleanup", Run: func(ctx context.Context, t *harness.T) error {
		_, err := t.Client.Do(ctx, client.Request{Method: "PUT", Path: "/dav/inbox/alice/fail.ics", Body: []byte("new")})
		return err
	}}}})
	runner.Run(context.Background())
	errors := results.CleanupErrors()
	if len(errors) != 1 || !strings.Contains(errors[0], "fail.ics") || !results.HasFailures() {
		t.Fatalf("cleanup errors = %v, results = %+v", errors, results.Snapshot())
	}
	if !fake.has("/dav/inbox/alice/fail.ics") {
		t.Fatal("failed deletion removed the fixture")
	}
}

func TestDiscoveredCleanupUsesFreshContextAfterCancellation(t *testing.T) {
	fake := newDiscoveredFake()
	server := httptest.NewServer(fake)
	defer server.Close()
	first := newDiscoveredClient(t, server, "alice")
	second := newDiscoveredClient(t, server, "bob")
	results := &harness.Results{}
	ctx, cancel := context.WithCancel(context.Background())
	runner := harness.New(harness.Options{Client: first, Client2: second, Features: &discovery.Features{}, Results: results, FixtureTargets: discoveredTargets(first, second)})
	runner.Register(harness.Group{Name: "cleanup", Cases: []harness.Case{{ID: "cancel", Group: "cleanup", Run: func(ctx context.Context, t *harness.T) error {
		response, err := t.Client.Do(ctx, client.Request{Method: "PUT", Path: "/dav/inbox/alice/canceled.ics", Body: []byte("new")})
		if err != nil {
			return err
		}
		if response.Status != http.StatusCreated {
			return fmt.Errorf("PUT returned HTTP %d", response.Status)
		}
		cancel()
		return nil
	}}}})
	runner.Run(ctx)
	if errors := results.CleanupErrors(); len(errors) != 0 {
		t.Fatalf("cleanup errors = %v", errors)
	}
	if fake.has("/dav/inbox/alice/canceled.ics") {
		t.Fatal("new fixture remains after canceled run")
	}
	if !fake.has("/dav/inbox/alice/sentinel.ics") {
		t.Fatal("preexisting fixture was deleted after canceled run")
	}
}

func TestDiscoveredCleanupPreservesEscapedMemberPath(t *testing.T) {
	var afterPut atomic.Bool
	var deleted atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/inbox/alice/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
			if afterPut.Load() {
				_, _ = fmt.Fprint(w, `<D:response><D:href>/dav/inbox/alice/encoded%2Fname.ics</D:href><D:propstat><D:prop><D:resourcetype/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
			}
			_, _ = fmt.Fprint(w, `</D:multistatus>`)
		case "PUT":
			afterPut.Store(true)
			w.WriteHeader(http.StatusCreated)
		case "DELETE":
			deleted.Store(r.URL.EscapedPath())
			w.WriteHeader(http.StatusNoContent)
		case "GET":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	cl := newDiscoveredClient(t, server, "alice")
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: &discovery.Features{}, Results: results, FixtureTargets: []fixtures.Target{{Client: cl, Prefixes: []string{"/dav/inbox/alice/"}}}})
	runner.Register(harness.Group{Name: "cleanup", Cases: []harness.Case{{ID: "encoded", Group: "cleanup", Run: func(ctx context.Context, t *harness.T) error {
		response, err := t.Client.Do(ctx, client.Request{Method: "PUT", Path: "/dav/inbox/alice/trigger", Body: []byte("new")})
		if err != nil {
			return err
		}
		if response.Status != http.StatusCreated {
			return fmt.Errorf("PUT returned HTTP %d", response.Status)
		}
		return nil
	}}}})
	runner.Run(context.Background())
	if errors := results.CleanupErrors(); len(errors) != 0 {
		t.Fatalf("cleanup errors = %v", errors)
	}
	got := ""
	if value := deleted.Load(); value != nil {
		got = value.(string)
	}
	if want := "/dav/inbox/alice/encoded%2Fname.ics"; got != want {
		t.Fatalf("DELETE path = %q, want %q", got, want)
	}
}

func TestDiscoveredCleanupDoesNotAdoptUnreadableRoots(t *testing.T) {
	fake := newDiscoveredFake()
	fake.objects["/dav/private/alice"] = discoveredFakeObject{collection: true}
	fake.objects["/dav/private/alice/sentinel.ics"] = discoveredFakeObject{body: []byte("sentinel")}
	server := httptest.NewServer(fake)
	defer server.Close()
	cl := newDiscoveredClient(t, server, "alice")
	cleanup := fixtures.NewDiscoveredCleanup(context.Background(), []fixtures.Target{{Client: cl, Prefixes: []string{"/dav/private/alice/"}}})
	response, err := cl.Do(context.Background(), client.Request{Method: "PUT", Path: "/dav/private/alice/new.ics", Body: []byte("new")})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != http.StatusCreated {
		t.Fatalf("PUT status = %d", response.Status)
	}
	if errors := cleanup.Cleanup(context.Background()); len(errors) != 0 {
		t.Fatalf("cleanup errors = %v", errors)
	}
	if !fake.has("/dav/private/alice/new.ics") || !fake.has("/dav/private/alice/sentinel.ics") {
		t.Fatal("unreadable root was adopted or changed")
	}
}
