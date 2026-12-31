package groups

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictServiceFallbackDeployedTXTPath(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var users []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		mu.Lock()
		paths = append(paths, r.URL.Path)
		users = append(users, user)
		mu.Unlock()
		if r.URL.Path == "/txt/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path != "/.well-known/caldav" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictDeployedTestMultistatus())
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
	features.CalDAVService.Path = "/txt/"
	features.CalDAVService.PathFound = true
	testCase := strictServiceFallbackCase(&strictServiceDiscoveryOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	if !strings.Contains(items[0].Detail, "path-fallback=true") || !strings.Contains(items[0].Detail, "requests=2") {
		t.Errorf("detail = %s", items[0].Detail)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(paths, []string{"/txt/", "/.well-known/caldav"}) {
		t.Fatalf("paths = %v", paths)
	}
	for _, user := range users {
		if user != "alice@example.test" {
			t.Errorf("users = %v", users)
		}
	}
}

func TestStrictServiceFallbackSkipsWithoutApplicableDeployment(t *testing.T) {
	for _, profile := range []struct {
		name       string
		realDNS    bool
		pathFound  bool
		wantDetail string
	}{
		{name: "no real DNS", realDNS: false, pathFound: true, wantDetail: "real DNS service endpoints are not available"},
		{name: "no TXT path", realDNS: true, pathFound: false, wantDetail: "no deployed TXT context path is available"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusMultiStatus)
			}))
			defer server.Close()
			features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
			features.HasRealDNS = profile.realDNS
			features.CalDAVService.PathFound = profile.pathFound
			testCase := strictServiceFallbackCase(&strictServiceDiscoveryOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
			items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
			if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, profile.wantDetail) || requests.Load() != 0 {
				t.Fatalf("results = %+v, requests = %d", items, requests.Load())
			}
		})
	}
}

func TestStrictBootstrapCacheDeployedRootFallbackAndHit(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var users []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		mu.Lock()
		paths = append(paths, r.URL.Path)
		users = append(users, user)
		mu.Unlock()
		if r.URL.Path != "/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictDeployedTestMultistatus())
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
	features.CalDAVService.Path = "/dav/"
	features.CalDAVService.PathFound = true
	testCase := strictBootstrapCacheCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	if !strings.Contains(items[0].Detail, "cache-hit=true") || !strings.Contains(items[0].Detail, "root-fallback=true") || !strings.Contains(items[0].Detail, "requests=4") {
		t.Errorf("detail = %s", items[0].Detail)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"/dav/", "/.well-known/caldav", "/", "/"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	for _, user := range users {
		if user != "alice@example.test" {
			t.Errorf("users = %v", users)
		}
	}
}

func TestStrictBootstrapCacheSkipsWhenRootFallbackIsUnavailable(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
	features.CalDAVService.Path = "/dav/"
	features.CalDAVService.PathFound = true
	testCase := strictBootstrapCacheCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "deployed root fallback is not available") || requests.Load() != 3 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
}

func TestStrictBootstrapCacheSkipsWithoutDeployment(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
	features.CalDAVService = nil
	testCase := strictBootstrapCacheCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusSkip || items[0].Detail != "real DNS service endpoints are not available" || requests.Load() != 0 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
}
