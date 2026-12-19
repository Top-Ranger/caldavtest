package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictAllowMethods(t *testing.T) {
	allowed := strictAllowMethods([]string{" GET, put ,PROPFIND", "COPY,\tMOVE "})
	for _, method := range []string{"GET", "HEAD", "PUT", "PROPFIND", "COPY", "MOVE"} {
		if !allowed[method] {
			t.Errorf("method %s was not parsed from repeated Allow values: %v", method, allowed)
		}
	}
	for _, method := range []string{"", "DELETE", "PATCH"} {
		if allowed[method] {
			t.Errorf("unexpected method %q in %v", method, allowed)
		}
	}
	if strictAllowMethods([]string{"PUT"})["HEAD"] {
		t.Fatal("HEAD was inferred without GET")
	}
}

func TestStrictWildcardPreconditions(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	collections := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, exists := objects[r.URL.Path]
		switch r.Method {
		case "OPTIONS":
			resourceExists := exists || collections[r.URL.Path]
			if r.Header.Get("If-Match") == "*" && !resourceExists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && resourceExists {
				w.WriteHeader(412)
				return
			}
			w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCOL, PROPFIND, REPORT")
			w.WriteHeader(200)
		case "MKCOL":
			resourceExists := exists || collections[r.URL.Path]
			if r.Header.Get("If-Match") == "*" && !resourceExists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && resourceExists {
				w.WriteHeader(412)
				return
			}
			if resourceExists {
				w.WriteHeader(405)
				return
			}
			collections[r.URL.Path] = true
			w.WriteHeader(201)
		case "PROPFIND":
			path := strings.TrimSuffix(r.URL.Path, "/")
			_, objectExists := objects[path]
			collectionExists := collections[path] || collections[r.URL.Path]
			resourceExists := objectExists || collectionExists
			if r.Header.Get("If-Match") == "*" && !resourceExists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && resourceExists {
				w.WriteHeader(412)
				return
			}
			if !objectExists && !collectionExists {
				w.WriteHeader(404)
				return
			}
			paths := []string{path}
			if r.Header.Get("Depth") == "1" && collectionExists {
				prefix := path + "/"
				for candidate := range objects {
					if strings.HasPrefix(candidate, prefix) && !strings.Contains(strings.TrimPrefix(candidate, prefix), "/") {
						paths = append(paths, candidate)
					}
				}
				for candidate := range collections {
					if candidate != path && strings.HasPrefix(candidate, prefix) && !strings.Contains(strings.TrimPrefix(candidate, prefix), "/") {
						paths = append(paths, candidate)
					}
				}
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test">`)
			for _, candidate := range paths {
				_, childObject := objects[candidate]
				childCollection := collections[candidate]
				_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype>`, candidate)
				if childCollection || candidate == path && collectionExists && !childObject {
					_, _ = fmt.Fprint(w, `<D:collection/>`)
				}
				_, _ = fmt.Fprint(w, `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop><X:conditional/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat><D:propstat><D:prop><D:sync-token>urn:uuid:conditional-sync-v1</D:sync-token></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
			}
			_, _ = fmt.Fprint(w, `</D:multistatus>`)
		case "REPORT":
			resourceExists := exists || collections[r.URL.Path]
			if r.Header.Get("If-Match") == "*" && !resourceExists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && resourceExists {
				w.WriteHeader(412)
				return
			}
			if !resourceExists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:sync-token>urn:uuid:conditional-sync-v1</D:sync-token></D:multistatus>`)
		case "PUT":
			payload, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			if r.Header.Get("If-Match") == "*" && !exists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && exists {
				w.WriteHeader(412)
				return
			}
			objects[r.URL.Path] = payload
			if exists {
				w.WriteHeader(204)
			} else {
				w.WriteHeader(201)
			}
		case "GET", "HEAD":
			if r.Header.Get("If-Match") == "*" && !exists {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && exists {
				w.WriteHeader(304)
				return
			}
			if !exists {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("ETag", `"wildcard-v1"`)
			w.WriteHeader(200)
			if r.Method == "GET" {
				_, _ = w.Write(body)
			}
		case "DELETE":
			if r.Header.Get("If-Match") == "*" && !exists && !collections[r.URL.Path] {
				w.WriteHeader(412)
				return
			}
			if r.Header.Get("If-None-Match") == "*" && (exists || collections[r.URL.Path]) {
				w.WriteHeader(412)
				return
			}
			if !exists && !collections[r.URL.Path] {
				w.WriteHeader(404)
				return
			}
			delete(objects, r.URL.Path)
			delete(collections, r.URL.Path)
			w.WriteHeader(204)
		default:
			w.WriteHeader(405)
		}
	}))
	defer srv.Close()
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		PlainHome: "/dav/",
		HasSync:   true,
		Allow: map[string]bool{
			"OPTIONS":  true,
			"GET":      true,
			"HEAD":     true,
			"PUT":      true,
			"DELETE":   true,
			"MKCOL":    true,
			"PROPFIND": true,
			"REPORT":   true,
		},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client:          cl,
		Features:        features,
		Results:         results,
		Seed:            19,
		FixturePrefixes: []string{"/dav/"},
	})
	registerStrictConditionals(runner)
	runner.RunSelected(context.Background(), []string{"19b.8-true-wildcard-preconditions", "19b.8a-false-wildcard-preconditions"})
	items := results.Snapshot()
	if len(items) != 2 {
		t.Fatalf("wildcard case results = %+v, want 2", items)
	}
	for _, item := range items {
		if item.Status != harness.StatusPass {
			t.Errorf("wildcard case %s = %s: %s", item.Case.ID, item.Status, item.Detail)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(objects) != 0 || len(collections) != 0 {
		t.Fatalf("fixtures leaked: objects=%v collections=%v", objects, collections)
	}
}
