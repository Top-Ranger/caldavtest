package groups

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestStrictTrueWildcardPreconditions(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	collections := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, exists := objects[r.URL.Path]
		switch r.Method {
		case "OPTIONS":
			w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCOL")
			w.WriteHeader(200)
		case "MKCOL":
			collections[r.URL.Path] = true
			w.WriteHeader(201)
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
		Allow: map[string]bool{
			"OPTIONS": true,
			"GET":     true,
			"HEAD":    true,
			"PUT":     true,
			"DELETE":  true,
			"MKCOL":   true,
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
	runner.RunSelected(context.Background(), []string{"19b.8-true-wildcard-preconditions"})
	items := results.Snapshot()
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("wildcard case result = %+v", items)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(objects) != 0 || len(collections) != 0 {
		t.Fatalf("fixtures leaked: objects=%v collections=%v", objects, collections)
	}
}
