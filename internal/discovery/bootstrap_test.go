package discovery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/dav"
)

func serviceBootstrapDNS(kind ServiceKind, domain, selectedService, target string, port uint16, path string) *serviceTestResolver {
	resolver := &serviceTestResolver{
		srv: map[string]serviceTestSRVResult{},
		txt: map[string]serviceTestTXTResult{},
	}
	for _, service := range []string{string(kind), string(kind) + "s"} {
		result := serviceTestSRVResult{err: serviceTestNotFound(domain)}
		txtResult := serviceTestTXTResult{err: serviceTestNotFound(domain)}
		if service == selectedService {
			result = serviceTestSRVResult{records: []*net.SRV{serviceTestSRV(0, 0, port, target)}}
			if path != "" {
				txtResult = serviceTestTXTResult{records: []string{"path=" + path}}
			}
		}
		resolver.srv[serviceTestKey(service, "tcp", domain)] = result
		resolver.txt[serviceTestKey("_"+service+"._tcp."+domain)] = txtResult
	}
	return resolver
}

func serviceServerPort(t *testing.T, rawURL string) uint16 {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	return uint16(port)
}

func serviceLoopbackTransport(t *testing.T, rawURL string, roots *x509.CertPool) *http.Transport {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, parsed.Host)
		},
		TLSClientConfig: &tls.Config{RootCAs: roots},
	}
}

func serviceMultistatus(href string) []byte {
	return []byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:current-user-principal><D:href>` + href + `</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func TestServiceUserIdentifiers(t *testing.T) {
	for _, profile := range []struct {
		name       string
		address    string
		wantDomain string
		wantUsers  []string
		wantErr    bool
	}{
		{name: "mailto", address: "mailto:alice@example.com", wantDomain: "example.com", wantUsers: []string{"alice@example.com", "alice"}},
		{name: "mailto case and headers", address: "MAILTO:alice@example.com?subject=ignored", wantDomain: "example.com", wantUsers: []string{"alice@example.com", "alice"}},
		{name: "mailto escapes", address: "mailto:alice%20smith@example.com?subject=ignored", wantDomain: "example.com", wantUsers: []string{"alice smith@example.com", "alice smith"}},
		{name: "bare mailbox", address: "bob@example.org", wantDomain: "example.org", wantUsers: []string{"bob@example.org", "bob"}},
		{name: "HTTP userinfo", address: "http://bob@example.com/dav", wantDomain: "example.com", wantUsers: []string{"bob"}},
		{name: "HTTP scheme case", address: "HTTP://bob@example.com/dav", wantDomain: "example.com", wantUsers: []string{"bob"}},
		{name: "HTTPS userinfo escapes", address: "https://bob%20smith@example.com/dav", wantDomain: "example.com", wantUsers: []string{"bob smith"}},
		{name: "missing userinfo", address: "https://example.com/dav", wantErr: true},
		{name: "unsupported scheme", address: "ftp://bob@example.com", wantErr: true},
		{name: "missing mailbox domain", address: "mailto:alice", wantErr: true},
		{name: "bad mailbox escape", address: "mailto:alice%zz@example.com", wantErr: true},
		{name: "invalid domain", address: "mailto:alice@example .com", wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			domain, users, err := ServiceUserIdentifiers(profile.address)
			if (err != nil) != profile.wantErr || domain != profile.wantDomain || !reflect.DeepEqual(users, profile.wantUsers) {
				t.Fatalf(" identifiers = %q/%v/%v, want %q/%v/error=%t", domain, users, err, profile.wantDomain, profile.wantUsers, profile.wantErr)
			}
		})
	}
}

func TestServiceInitialPath(t *testing.T) {
	for _, profile := range []struct {
		endpoint ServiceEndpoint
		want     string
	}{
		{endpoint: ServiceEndpoint{Kind: ServiceCalDAV}, want: "/.well-known/caldav"},
		{endpoint: ServiceEndpoint{Kind: ServiceCardDAV}, want: "/.well-known/carddav"},
		{endpoint: ServiceEndpoint{Kind: ServiceCalDAV, Path: "/dav/%7Ealice/", PathFound: true}, want: "/dav/%7Ealice/"},
	} {
		if got := ServiceInitialPath(profile.endpoint); got != profile.want {
			t.Errorf("ServiceInitialPath() = %q, want %q", got, profile.want)
		}
	}
}

func TestBootstrapServiceMailboxFallbackAndRedirect(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		mu.Lock()
		requests = append(requests, user+" "+r.Method+" "+r.URL.EscapedPath())
		mu.Unlock()
		if r.Method != "PROPFIND" || r.Header.Get("Depth") != "0" {
			t.Errorf("unexpected request method/depth")
		}
		if r.URL.Path == "/.well-known/caldav" {
			if user == "alice@example.test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if user != "alice" {
				t.Errorf("unexpected fallback identifier")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Location", "/dav/")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path != "/dav/" || user != "alice" {
			t.Errorf("unexpected redirected request")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != string(dav.PropfindBody(false, "<D:current-user-principal/>")) {
			t.Errorf("unexpected PROPFIND body")
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(serviceMultistatus("/principals/alice/"))
	}))
	defer server.Close()
	port := serviceServerPort(t, server.URL)
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
	result, err := BootstrapService(context.Background(), ServiceCalDAV, "mailto:alice@example.test", "secret", true, BootstrapOptions{
		Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Timeout: 5 * time.Second,
		Random: func(int) int { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	wantURL := fmt.Sprintf("http://dav.example.test:%d/.well-known/caldav", port)
	if result.InitialURL != wantURL || result.ResolvedURL != wantURL || result.UserIdentifier != "alice" || result.Attempts != 2 || result.Domain != "example.test" || result.Requests != 2 {
		t.Errorf("result = %+v", result)
	}
	wantPrincipal := fmt.Sprintf("http://dav.example.test:%d/principals/alice/", port)
	if result.Principal != wantPrincipal {
		t.Errorf("principal = %q, want %q", result.Principal, wantPrincipal)
	}
	wantRequests := []string{
		"alice@example.test PROPFIND /.well-known/caldav",
		"alice PROPFIND /.well-known/caldav",
		"alice PROPFIND /dav/",
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(requests, wantRequests) {
		t.Errorf("requests = %v, want %v", requests, wantRequests)
	}
}

func TestBootstrapServiceTXTPathAndAuthorizationFaults(t *testing.T) {
	t.Run("exact TXT path", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() != "/dav/%7Ealice/" {
				t.Errorf("path = %q", r.URL.EscapedPath())
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(serviceMultistatus("/principal/"))
		}))
		defer server.Close()
		port := serviceServerPort(t, server.URL)
		resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "/dav/%7Ealice/")
		result, err := BootstrapService(context.Background(), ServiceCalDAV, "mailto:alice@example.test", "secret", true, BootstrapOptions{
			Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
		})
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("http://dav.example.test:%d/dav/%%7Ealice/", port)
		if result.InitialURL != want || result.Attempts != 1 {
			t.Errorf("result = %+v, want URL %q", result, want)
		}
	})
	for _, profile := range []struct {
		name      string
		address   string
		status    int
		wantCalls int
		wantErr   string
	}{
		{name: "HTTP userinfo has no mailbox fallback", address: "http://bob@example.test/", status: http.StatusUnauthorized, wantCalls: 1, wantErr: "authentication failed"},
		{name: "authorization failure does not fall back", address: "mailto:alice@example.test", status: http.StatusForbidden, wantCalls: 1, wantErr: "HTTP 403"},
		{name: "mailto identifiers exhausted", address: "mailto:alice@example.test", status: http.StatusUnauthorized, wantCalls: 2, wantErr: "authentication failed"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var calls int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(profile.status)
			}))
			defer server.Close()
			port := serviceServerPort(t, server.URL)
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
			_, err := BootstrapService(context.Background(), ServiceCalDAV, profile.address, "secret", true, BootstrapOptions{
				Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
			})
			if err == nil || !strings.Contains(err.Error(), profile.wantErr) || calls != profile.wantCalls {
				t.Errorf("error = %v, calls = %d, want %d", err, calls, profile.wantCalls)
			}
		})
	}
}

func TestBootstrapServiceHTTPSAddressDoesNotDowngrade(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer server.Close()
	port := serviceServerPort(t, server.URL)
	resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldav", "dav.example.test.", port, "")
	_, err := BootstrapService(context.Background(), ServiceCalDAV, "https://bob@example.test/", "secret", true, BootstrapOptions{
		Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, nil), Random: func(int) int { return 0 },
	})
	if !errors.Is(err, ErrNoServiceRecords) || calls != 0 {
		t.Errorf("error = %v, calls = %d, want no records and zero requests", err, calls)
	}
}
