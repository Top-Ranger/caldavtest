package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/dav"
)

func TestBootstrapServiceRedirectFinalURLCacheAndRefresh(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var failOnce atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "PROPFIND" || string(body) != string(dav.PropfindBody(false, "<D:current-user-principal/>")) {
			t.Errorf("request = %s %s body %q", r.Method, r.URL.Path, body)
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/.well-known/caldav":
			w.Header().Set("Location", "../dav/start")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/dav/start":
			w.Header().Set("Location", "final")
			w.WriteHeader(http.StatusPermanentRedirect)
		case "/dav/final":
			if failOnce.CompareAndSwap(true, false) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(serviceMultistatus("../principals/alice/"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	port := serviceServerPort(t, server.URL)
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
	cache := &BootstrapCache{}
	opts := BootstrapOptions{
		Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
		Cache: cache, SameOriginRedirect: true,
	}
	address := "http://alice@example.test/"
	first, err := BootstrapService(context.Background(), ServiceCalDAV, address, "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	initialQueries := len(resolver.queries)
	origin := fmt.Sprintf("http://dav.example.test:%d", port)
	if first.InitialURL != origin+"/.well-known/caldav" || first.ResolvedURL != origin+"/dav/final" || first.Principal != origin+"/principals/alice/" || first.Requests != 3 || len(first.Redirects) != 2 || first.CacheHit {
		t.Fatalf("first = %+v", first)
	}
	if first.Redirects[0].Location != "../dav/start" || !reflect.DeepEqual(first.Redirects[0].CacheControl, []string{"no-cache"}) || first.Redirects[1].Location != "final" || len(first.Redirects[1].CacheControl) != 0 {
		t.Errorf("redirect metadata = %+v", first.Redirects)
	}
	second, err := BootstrapService(context.Background(), ServiceCalDAV, address, "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !second.CacheHit || second.CacheRefresh || second.InitialURL != first.ResolvedURL || second.ResolvedURL != first.ResolvedURL || second.Principal != first.Principal || second.Requests != 1 || len(second.Redirects) != 0 || len(resolver.queries) != initialQueries {
		t.Fatalf("second = %+v, queries = %v", second, resolver.queries)
	}
	failOnce.Store(true)
	third, err := BootstrapService(context.Background(), ServiceCalDAV, address, "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !third.CacheRefresh || third.CacheHit || third.ResolvedURL != first.ResolvedURL || third.Requests != 3 || len(third.Redirects) != 2 || len(resolver.queries) != initialQueries*2 {
		t.Fatalf("third = %+v, queries = %v", third, resolver.queries)
	}
	mu.Lock()
	defer mu.Unlock()
	wantPaths := []string{"/.well-known/caldav", "/dav/start", "/dav/final", "/dav/final", "/dav/final", "/.well-known/caldav", "/dav/start", "/dav/final"}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Errorf("paths = %v, want %v", paths, wantPaths)
	}
}

func TestBootstrapServiceQueryRedirectCacheUsesInitialURL(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/.well-known/caldav":
			w.Header().Set("Location", "/dav/final?signature=secret#fragment")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/dav/final":
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(serviceMultistatus("/principals/alice/"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	port := serviceServerPort(t, server.URL)
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
	cache := &BootstrapCache{}
	opts := BootstrapOptions{
		Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
		Cache: cache, SameOriginRedirect: true,
	}
	address := "http://alice@example.test/"
	first, err := BootstrapService(context.Background(), ServiceCalDAV, address, "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Requests != 2 || len(first.Redirects) != 1 || !strings.Contains(first.ResolvedURL, "?signature=secret") || strings.Contains(first.ResolvedURL, "#fragment") {
		t.Fatal("unexpected initial query redirect result")
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "signature") {
		t.Fatal("serialized bootstrap result exposed query credentials")
	}
	initialQueries := len(resolver.queries)
	second, err := BootstrapService(context.Background(), ServiceCalDAV, address, "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !second.CacheHit || second.CacheRefresh || second.InitialURL != first.InitialURL || second.ResolvedURL != first.ResolvedURL || second.Requests != 2 || len(second.Redirects) != 1 || len(resolver.queries) != initialQueries {
		t.Fatal("query redirect did not reuse the original bootstrap URL")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"/.well-known/caldav", "/dav/final", "/.well-known/caldav", "/dav/final"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}
