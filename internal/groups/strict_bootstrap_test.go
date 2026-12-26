package groups

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictDeployedDER(t *testing.T, class, tag int, compound bool, contents []byte) []byte {
	t.Helper()
	encoded, err := asn1.Marshal(asn1.RawValue{Class: class, Tag: tag, IsCompound: compound, Bytes: contents})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func strictDeployedSRVCertificate(t *testing.T, domain string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	oid := asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 8, 7}
	oidDER, err := asn1.Marshal(oid)
	if err != nil {
		t.Fatal(err)
	}
	ia5 := strictDeployedDER(t, 0, 22, false, []byte("_caldavs."+domain))
	value := strictDeployedDER(t, 2, 0, true, ia5)
	other := strictDeployedDER(t, 0, 16, true, append(oidDER, value...))
	general := strictDeployedDER(t, 2, 0, true, other)
	san := strictDeployedDER(t, 0, 16, true, general)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "deployed test"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage:        x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		ExtraExtensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: san}},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, roots
}

func TestStrictBootstrapDeployedTLSAndIdentifierFallback(t *testing.T) {
	certificate, roots := strictDeployedSRVCertificate(t, "example.test")
	var mu sync.Mutex
	var users []string
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		mu.Lock()
		users = append(users, user)
		mu.Unlock()
		if r.URL.Path != "/.well-known/caldav" || r.Method != "PROPFIND" || r.Header.Get("Depth") != "0" {
			t.Errorf("unexpected deployed TLS request")
		}
		if user == "alice@example.test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if user != "alice" {
			t.Errorf("unexpected identifier")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write(strictDeployedTestMultistatus())
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	defer server.Close()
	features := strictDeployedTestFeatures("https", strictDeployedTestPort(t, server.URL))
	testCase := strictBootstrapCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, roots)})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(users, []string{"alice@example.test", "alice"}) {
		t.Errorf("users = %v", users)
	}
	if !strings.Contains(items[0].Detail, "tls=verified attempts=2 identifier-fallback=true principal=true") {
		t.Errorf("detail = %s", items[0].Detail)
	}
}

func TestStrictBootstrapFeatureGates(t *testing.T) {
	for _, profile := range []struct {
		name   string
		mutate func(*discovery.Features)
	}{
		{name: "no real DNS", mutate: func(features *discovery.Features) { features.HasRealDNS = false }},
		{name: "no TLS", mutate: func(features *discovery.Features) { features.HasTLS = false }},
		{name: "insecure configuration", mutate: func(features *discovery.Features) { features.AllowInsecure = true }},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusMultiStatus)
			}))
			defer server.Close()
			features := strictDeployedTestFeatures("https", strictDeployedTestPort(t, server.URL))
			profile.mutate(features)
			testCase := strictBootstrapCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, nil)})
			items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
			if len(items) != 1 || items[0].Status != harness.StatusSkip || items[0].Detail != "real DNS with verified TLS is not available" || requests.Load() != 0 {
				t.Fatalf("results = %+v, requests = %d", items, requests.Load())
			}
		})
	}
}

func TestStrictBootstrapRejectsUntrustedTLS(t *testing.T) {
	certificate, _ := strictDeployedSRVCertificate(t, "example.test")
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	defer server.Close()
	features := strictDeployedTestFeatures("https", strictDeployedTestPort(t, server.URL))
	testCase := strictBootstrapCase(&strictBootstrapOptions{Transport: strictDeployedTestTransport(t, server.URL, x509.NewCertPool())})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusError || requests.Load() != 0 {
		t.Fatalf("results = %+v, requests = %d", items, requests.Load())
	}
	if !strings.Contains(items[0].Detail, "chain verification") {
		t.Errorf("detail = %s", items[0].Detail)
	}
}

func TestStrictDeployedBootstrapAddress(t *testing.T) {
	for _, profile := range []struct {
		name       string
		user       string
		domain     string
		allowMail  bool
		wantDomain string
		wantUsers  []string
	}{
		{name: "matching mailbox", user: "alice@example.test", domain: "example.test", allowMail: true, wantDomain: "example.test", wantUsers: []string{"alice@example.test", "alice"}},
		{name: "different domain uses userinfo", user: "alice@example.test", domain: "other.test", allowMail: true, wantDomain: "other.test", wantUsers: []string{"alice@example.test"}},
		{name: "local user uses userinfo", user: "alice", domain: "example.test", allowMail: true, wantDomain: "example.test", wantUsers: []string{"alice"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			address := strictDeployedBootstrapAddress(profile.user, profile.domain, "https", profile.allowMail)
			domain, users, err := discovery.ServiceUserIdentifiers(address)
			if err != nil || domain != profile.wantDomain || !reflect.DeepEqual(users, profile.wantUsers) {
				t.Errorf("address identifiers = %q/%v/%v", domain, users, err)
			}
		})
	}
}

func TestStrictBootstrapDeployedRunRequiresEndpoint(t *testing.T) {
	features := strictDeployedTestFeatures("https", 443)
	features.CalDAVService = nil
	testCase := strictBootstrapCase(&strictBootstrapOptions{})
	items := strictRunDeployedTestCase(t, features, testCase, "alice@example.test")
	if len(items) != 1 || items[0].Status != harness.StatusError || !strings.Contains(items[0].Detail, "no real DNS TLS endpoints") {
		t.Fatalf("results = %+v", items)
	}
}
