package groups

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictDeployedTestPort(t *testing.T, rawURL string) uint16 {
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

func strictDeployedTestTransport(t *testing.T, rawURL string, roots *x509.CertPool) *http.Transport {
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

func strictDeployedTestFeatures(scheme string, port uint16) *discovery.Features {
	service := "caldav"
	if scheme == "https" {
		service = "caldavs"
	}
	endpoint := discovery.ServiceEndpoint{
		Kind: discovery.ServiceCalDAV, Service: service, Scheme: scheme, Target: "localhost.",
		Port: port, Records: 1, URL: fmt.Sprintf("%s://localhost:%d", scheme, port),
	}
	return &discovery.Features{
		ServiceDomain: "example.test", HasRealDNS: true, HasTLS: scheme == "https",
		HasCalendar: true, CalDAVService: &endpoint,
	}
}

func strictDeployedTestMultistatus() []byte {
	return []byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:current-user-principal><D:href>/principal/</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func strictRunDeployedTestCase(t *testing.T, features *discovery.Features, testCase harness.Case, user string) []harness.Result {
	t.Helper()
	clientValue, err := client.New(config.ClientConfig{Server: "http://127.0.0.1", User: user, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: clientValue, Features: features, Results: results, Seed: 45})
	runner.Register(harness.Group{Name: testCase.Group, Cases: []harness.Case{testCase}})
	runner.RunSelected(context.Background(), []string{testCase.ID})
	return results.Snapshot()
}

func TestStrictServiceDiscoveryDeployedTLS(t *testing.T) {
	certificate, roots := strictDeployedSRVCertificate(t, "example.test")
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		user, _, _ := r.BasicAuth()
		body, _ := io.ReadAll(r.Body)
		if r.Method != "PROPFIND" || r.Header.Get("Depth") != "0" || user != "alice@example.test" || !strings.Contains(string(body), "current-user-principal") {
			t.Errorf("unexpected deployed request")
		}
		if r.URL.Path != "/.well-known/caldav" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictDeployedTestMultistatus())
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	defer server.Close()
	features := strictDeployedTestFeatures("https", strictDeployedTestPort(t, server.URL))
	testCase := strictServiceDiscoveryCase(&strictServiceDiscoveryOptions{Transport: strictDeployedTestTransport(t, server.URL, roots)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusPass || requests.Load() != 1 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
	if !strings.Contains(items[0].Detail, "19f.16 deployed caldav service=caldavs scheme=https") || !strings.Contains(items[0].Detail, "principal=true") {
		t.Errorf("detail = %s", items[0].Detail)
	}
}

func TestStrictServiceDiscoverySkipsWithoutRealDNS(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("https", strictDeployedTestPort(t, server.URL))
	features.HasRealDNS = false
	testCase := strictServiceDiscoveryCase(&strictServiceDiscoveryOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusSkip || items[0].Detail != "real DNS with TLS is not available" || requests.Load() != 0 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
}

func TestStrictServiceDiscoverySkipsWithoutTLS(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer server.Close()
	features := strictDeployedTestFeatures("http", strictDeployedTestPort(t, server.URL))
	testCase := strictServiceDiscoveryCase(&strictServiceDiscoveryOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusSkip || items[0].Detail != "real DNS with TLS is not available" || requests.Load() != 0 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
}

func TestStrictDeployedEndpointsHTTPSOnly(t *testing.T) {
	plain := discovery.ServiceEndpoint{Kind: discovery.ServiceCalDAV, Scheme: "http"}
	secure := discovery.ServiceEndpoint{Kind: discovery.ServiceCardDAV, Scheme: "https"}
	features := &discovery.Features{CalDAVService: &plain, CardDAVService: &secure}
	endpoints := strictDeployedEndpoints(features, true)
	if len(endpoints) != 1 || endpoints[0].kind != discovery.ServiceCardDAV {
		t.Errorf("endpoints = %+v", endpoints)
	}
}
