package discovery

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type serviceTestCertificate struct {
	leaf *x509.Certificate
	tls  tls.Certificate
}

func serviceTestDER(t *testing.T, class, tag int, compound bool, contents []byte) []byte {
	t.Helper()
	encoded, err := asn1.Marshal(asn1.RawValue{Class: class, Tag: tag, IsCompound: compound, Bytes: contents})
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func serviceTestSAN(t *testing.T, dnsNames []string, srvName string) pkix.Extension {
	t.Helper()
	var names []byte
	for _, name := range dnsNames {
		names = append(names, serviceTestDER(t, 2, 2, false, []byte(name))...)
	}
	if srvName != "" {
		oid, err := asn1.Marshal(serviceSRVNameOID)
		if err != nil {
			t.Fatal(err)
		}
		ia5 := serviceTestDER(t, 0, 22, false, []byte(srvName))
		value := serviceTestDER(t, 2, 0, true, ia5)
		other := serviceTestDER(t, 0, 16, true, append(oid, value...))
		names = append(names, serviceTestDER(t, 2, 0, true, other)...)
	}
	return pkix.Extension{Id: serviceSubjectAltNameOID, Value: serviceTestDER(t, 0, 16, true, names)}
}

func serviceTestCA(t *testing.T) (*x509.Certificate, *rsa.PrivateKey, *x509.CertPool) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "service test CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	return certificate, key, roots
}

func serviceTestLeaf(t *testing.T, ca *x509.Certificate, caKey *rsa.PrivateKey, dnsNames []string, srvName string) serviceTestCertificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "service test leaf"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if len(dnsNames) != 0 || srvName != "" {
		template.ExtraExtensions = []pkix.Extension{serviceTestSAN(t, dnsNames, srvName)}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return serviceTestCertificate{
		leaf: leaf,
		tls:  tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf},
	}
}

func TestVerifyServiceIdentity(t *testing.T) {
	ca, caKey, _ := serviceTestCA(t)
	for _, profile := range []struct {
		name     string
		target   string
		dnsNames []string
		srvName  string
		wantErr  bool
	}{
		{name: "derived target matching SRV ID", target: "dav.example.test.", srvName: "_caldavs.example.test"},
		{name: "case insensitive SRV ID", target: "dav.example.test.", srvName: "_CaLdAvS.ExAmPlE.TeSt"},
		{name: "derived target rejects DNS only", target: "dav.example.test.", dnsNames: []string{"dav.example.test"}, wantErr: true},
		{name: "derived target rejects wrong SRV ID", target: "dav.example.test.", srvName: "_caldavs.other.test", wantErr: true},
		{name: "same target DNS fallback", target: "example.test.", dnsNames: []string{"example.test"}},
		{name: "same target prefers SRV IDs over DNS", target: "example.test.", dnsNames: []string{"example.test"}, srvName: "_caldavs.other.test", wantErr: true},
		{name: "wrong service", target: "dav.example.test.", srvName: "_carddavs.example.test", wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			certificate := serviceTestLeaf(t, ca, caKey, profile.dnsNames, profile.srvName)
			endpoint := ServiceEndpoint{Service: "caldavs", Target: profile.target}
			err := verifyServiceIdentity(certificate.leaf, endpoint, "example.test")
			if (err != nil) != profile.wantErr {
				t.Fatalf("error = %v, want error %t", err, profile.wantErr)
			}
		})
	}
}

func TestVerifyServiceConnectionRejectsWrongRoot(t *testing.T) {
	ca, caKey, _ := serviceTestCA(t)
	certificate := serviceTestLeaf(t, ca, caKey, nil, "_caldavs.example.test")
	endpoint := ServiceEndpoint{Service: "caldavs", Target: "dav.example.test."}
	err := verifyServiceConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{certificate.leaf}}, endpoint, "example.test", x509.NewCertPool())
	if err == nil || !strings.Contains(err.Error(), "chain verification") {
		t.Fatalf("error = %v", err)
	}
}

func TestBootstrapServiceTLSLoopback(t *testing.T) {
	ca, caKey, roots := serviceTestCA(t)
	for _, profile := range []struct {
		name    string
		srvName string
		wantErr bool
	}{
		{name: "SRV ID verified", srvName: "_caldavs.example.test"},
		{name: "wrong SRV ID rejected", srvName: "_caldavs.other.test", wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			certificate := serviceTestLeaf(t, ca, caKey, nil, profile.srvName)
			var requests atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.TLS == nil || r.URL.Path != "/.well-known/caldav" {
					t.Errorf("unexpected request")
				}
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = w.Write(serviceMultistatus("/principal/"))
			}))
			server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate.tls}}
			server.StartTLS()
			defer server.Close()
			port := serviceServerPort(t, server.URL)
			resolver := serviceBootstrapDNS(ServiceCalDAV, "example.test", "caldavs", "dav.example.test.", port, "")
			result, err := BootstrapService(context.Background(), ServiceCalDAV, "mailto:alice@example.test", "secret", false, BootstrapOptions{
				Resolver: resolver, Transport: serviceLoopbackTransport(t, server.URL, roots),
				Random: func(int) int { return 0 }, Timeout: 2 * time.Second,
			})
			if profile.wantErr {
				if err == nil || !strings.Contains(err.Error(), "SRV identity") {
					t.Fatalf("error = %v", err)
				}
				if requests.Load() != 0 {
					t.Errorf("HTTP requests = %d, want 0", requests.Load())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Attempts != 1 || result.Endpoint.Scheme != "https" || requests.Load() != 1 {
				t.Errorf("result = %+v, requests = %d", result, requests.Load())
			}
		})
	}
}
