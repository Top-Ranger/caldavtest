package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
)

func serviceRunTestPrincipal(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(serviceMultistatus("/principal/"))
}

func TestBootstrapServiceInvalidEndpointsAreNotContacted(t *testing.T) {
	t.Run("invalid record is skipped", func(t *testing.T) {
		var mu sync.Mutex
		var dials []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			serviceRunTestPrincipal(w)
		}))
		defer server.Close()
		port := serviceServerPort(t, server.URL)
		resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
		resolver.srv[serviceTestKey("caldav", "tcp", "example.test")] = serviceTestSRVResult{records: []*net.SRV{
			serviceTestSRV(0, 0, port, "bad host."),
			serviceTestSRV(0, 0, port, "dav.example.test."),
		}}
		transport := serviceLoopbackTransport(t, server.URL, nil)
		dial := transport.DialContext
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			mu.Lock()
			dials = append(dials, address)
			mu.Unlock()
			return dial(ctx, network, address)
		}
		result, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, BootstrapOptions{
			Resolver: resolver, Transport: transport, Random: func(int) int { return 0 },
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Endpoint.Target != "dav.example.test." {
			t.Fatalf("target = %q", result.Endpoint.Target)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(dials) != 1 || dials[0] != fmt.Sprintf("dav.example.test:%d", port) {
			t.Fatalf("dials = %v", dials)
		}
	})
	for _, profile := range []struct {
		name      string
		target    string
		txt       string
		wantError string
	}{
		{name: "invalid target", target: "bad host.", wantError: "invalid service endpoint"},
		{name: "whitespace target", target: " dav.example.test.", wantError: "invalid service endpoint"},
		{name: "invalid TXT path", target: "dav.example.test.", txt: "path=//other.invalid/", wantError: "invalid service context path"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				serviceRunTestPrincipal(w)
			}))
			defer server.Close()
			port := serviceServerPort(t, server.URL)
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", profile.target, port, profile.txt)
			_, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, BootstrapOptions{
				Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
			})
			if err == nil || !strings.Contains(err.Error(), profile.wantError) || requests.Load() != 0 {
				t.Fatalf("error = %v, requests = %d", err, requests.Load())
			}
		})
	}
}

func TestBootstrapServicePathAndRootFallback(t *testing.T) {
	for _, profile := range []struct {
		name             string
		path             string
		wellKnownStatus  int
		wantPaths        []string
		wantPathFallback bool
		wantRootFallback bool
	}{
		{name: "TXT path success", path: "/txt/", wellKnownStatus: http.StatusMultiStatus, wantPaths: []string{"/txt/"}},
		{name: "TXT path falls back", path: "/txt/", wellKnownStatus: http.StatusMultiStatus, wantPaths: []string{"/txt/", "/.well-known/caldav"}, wantPathFallback: true},
		{name: "TXT and well-known fall back to root", path: "/txt/", wellKnownStatus: http.StatusNotFound, wantPaths: []string{"/txt/", "/.well-known/caldav", "/"}, wantPathFallback: true, wantRootFallback: true},
		{name: "well-known falls back to root", wellKnownStatus: http.StatusNotFound, wantPaths: []string{"/.well-known/caldav", "/"}, wantRootFallback: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			var users []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				user, _, _ := r.BasicAuth()
				mu.Lock()
				paths = append(paths, r.URL.Path)
				users = append(users, user)
				mu.Unlock()
				if r.URL.Path == "/txt/" && profile.wantPathFallback {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if r.URL.Path == "/.well-known/caldav" && profile.wellKnownStatus != http.StatusMultiStatus {
					w.WriteHeader(profile.wellKnownStatus)
					return
				}
				serviceRunTestPrincipal(w)
			}))
			defer server.Close()
			port := serviceServerPort(t, server.URL)
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, profile.path)
			result, err := BootstrapService(context.Background(), ServiceCalDAV, "mailto:alice@example.test", "secret", true, BootstrapOptions{
				Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.PathFallback != profile.wantPathFallback || result.RootFallback != profile.wantRootFallback || result.Requests != len(profile.wantPaths) {
				t.Fatalf("result = %+v", result)
			}
			if result.ResolvedURL == "" || result.Principal == "" {
				t.Fatalf("result = %+v", result)
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(paths, profile.wantPaths) {
				t.Fatalf("paths = %v, want %v", paths, profile.wantPaths)
			}
			for _, user := range users {
				if user != "alice@example.test" {
					t.Errorf("users = %v", users)
				}
			}
		})
	}
}

func TestBootstrapServiceAuthenticationDoesNotUsePathFallback(t *testing.T) {
	for _, profile := range []struct {
		name      string
		status    int
		wantPaths []string
		wantError string
	}{
		{name: "unauthorized uses identifiers only", status: http.StatusUnauthorized, wantPaths: []string{"/txt/", "/txt/"}, wantError: "authentication failed"},
		{name: "forbidden does not fall back", status: http.StatusForbidden, wantPaths: []string{"/txt/"}, wantError: "HTTP 403"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				w.WriteHeader(profile.status)
			}))
			defer server.Close()
			port := serviceServerPort(t, server.URL)
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "/txt/")
			_, err := BootstrapService(context.Background(), ServiceCalDAV, "mailto:alice@example.test", "secret", true, BootstrapOptions{
				Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
			})
			if err == nil || !strings.Contains(err.Error(), profile.wantError) {
				t.Fatalf("error = %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(paths, profile.wantPaths) {
				t.Fatalf("paths = %v, want %v", paths, profile.wantPaths)
			}
		})
	}
}

func TestBootstrapServiceWellKnownSecureFirst(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		serviceRunTestPrincipal(w)
	}))
	defer server.Close()
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "", "", 0, "")
	var mu sync.Mutex
	var bases []string
	result, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, BootstrapOptions{
		Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
		Probe: func(ctx context.Context, cl *client.Client, request client.Request) (*client.Response, error) {
			mu.Lock()
			bases = append(bases, cl.Base())
			mu.Unlock()
			if strings.HasPrefix(cl.Base(), "https://") {
				return nil, errors.New("TLS unavailable")
			}
			return cl.Do(ctx, request)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Endpoint.Scheme != "http" || result.Endpoint.Port != 80 {
		t.Fatalf("endpoint = %+v", result.Endpoint)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"https://example.test:443/.well-known/caldav", "http://example.test:80/.well-known/caldav"}
	if !reflect.DeepEqual(bases, want) {
		t.Fatalf("bases = %v, want %v", bases, want)
	}
}

func TestBootstrapServiceDoesNotDowngradeAfterSecureHTTPFailure(t *testing.T) {
	for _, profile := range []struct {
		name     string
		response *client.Response
	}{
		{name: "HTTP error", response: &client.Response{Status: http.StatusInternalServerError, Headers: make(http.Header)}},
		{name: "malformed success", response: &client.Response{Status: http.StatusMultiStatus, Headers: make(http.Header), Body: []byte("not XML"), URL: &url.URL{Scheme: "https", Host: "example.test"}}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "", "", 0, "")
			var bases []string
			_, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, BootstrapOptions{
				Resolver: resolver,
				Probe: func(_ context.Context, cl *client.Client, _ client.Request) (*client.Response, error) {
					bases = append(bases, cl.Base())
					if strings.HasPrefix(cl.Base(), "http://") {
						t.Errorf("plain fallback followed secure failure")
					}
					return profile.response, nil
				},
			})
			if err == nil {
				t.Fatal("secure failure was hidden")
			}
			if !reflect.DeepEqual(bases, []string{"https://example.test:443/.well-known/caldav"}) {
				t.Fatalf("bases = %v", bases)
			}
		})
	}
}

func TestBootstrapServiceCacheHitAndRefresh(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var failures atomic.Int32
	var malformed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if failures.Load() > 0 {
			failures.Add(-1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if malformed.Load() {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte("not XML"))
			return
		}
		serviceRunTestPrincipal(w)
	}))
	defer server.Close()
	port := serviceServerPort(t, server.URL)
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "/dav/")
	cache := &BootstrapCache{}
	opts := BootstrapOptions{Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 }, Cache: cache}
	first, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	initialQueries := len(resolver.queries)
	second, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.CacheHit || !second.CacheHit || second.CacheRefresh || len(resolver.queries) != initialQueries {
		t.Fatalf("first = %+v, second = %+v, queries = %v", first, second, resolver.queries)
	}
	failures.Store(1)
	third, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !third.CacheRefresh || third.CacheHit || len(resolver.queries) != initialQueries*2 {
		t.Fatalf("third = %+v, queries = %v", third, resolver.queries)
	}
	refreshQueries := len(resolver.queries)
	malformed.Store(true)
	if _, err := BootstrapService(context.Background(), ServiceCalDAV, "http://alice@example.test/", "secret", true, opts); err == nil {
		t.Fatal("malformed cached response was accepted")
	}
	if len(resolver.queries) != refreshQueries {
		t.Fatalf("malformed response triggered refresh: %v", resolver.queries)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(paths, []string{"/dav/", "/dav/", "/dav/", "/dav/", "/dav/"}) {
		t.Fatalf("paths = %v", paths)
	}
}

func TestBootstrapServiceRejectsCrossOriginCacheURL(t *testing.T) {
	endpoint := ServiceEndpoint{Kind: ServiceCalDAV, Scheme: "http", Target: "dav.example.test.", URL: "http://dav.example.test:8080"}
	if _, err := serviceBootstrapInitialURL(endpoint, "http://other.invalid/"); err == nil {
		t.Fatal("cross-origin initial URL was accepted")
	}
	if _, err := serviceOriginURL(ServiceEndpoint{URL: "http://dav.example.test:8080/?query=1"}); err == nil {
		t.Fatal("endpoint query was accepted")
	}
}
