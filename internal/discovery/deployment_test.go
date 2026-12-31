package discovery

import (
	"context"
	"net"
	"reflect"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func TestDiscoverDeploymentServices(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "https://example.test/base", User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &serviceTestResolver{
		srv: map[string]serviceTestSRVResult{
			serviceTestKey("caldavs", "tcp", "example.test"):  {records: []*net.SRV{serviceTestSRV(0, 0, 443, "dav.example.test.")}},
			serviceTestKey("caldav", "tcp", "example.test"):   {records: []*net.SRV{serviceTestSRV(0, 0, 80, "plain.example.test.")}},
			serviceTestKey("carddavs", "tcp", "example.test"): {records: []*net.SRV{serviceTestSRV(0, 0, 8443, "cards.example.test.")}},
			serviceTestKey("carddav", "tcp", "example.test"):  {records: []*net.SRV{serviceTestSRV(0, 0, 8080, "plain.example.test.")}},
		},
		txt: map[string]serviceTestTXTResult{
			serviceTestKey("_caldavs._tcp.example.test"):  {records: []string{"path=/caldav/"}},
			serviceTestKey("_carddavs._tcp.example.test"): {err: serviceTestNotFound("example.test")},
		},
	}
	features := &Features{HasCalendar: true, HasAddressbook: true}
	discoverDeploymentServices(context.Background(), cl, features, resolver)
	if features.ServiceDomain != "example.test" || !features.HasRealDNS || !features.HasTLS || features.AllowInsecure {
		t.Fatalf("features = %+v", features)
	}
	if features.CalDAVService == nil || features.CalDAVService.URL != "https://dav.example.test:443/caldav/" || !features.CalDAVService.PathFound {
		t.Errorf("CalDAV service = %+v", features.CalDAVService)
	}
	if features.CardDAVService == nil || features.CardDAVService.URL != "https://cards.example.test:8443" || features.CardDAVService.PathFound {
		t.Errorf("CardDAV service = %+v", features.CardDAVService)
	}
	wantQueries := []string{
		"SRV caldavs|tcp|example.test", "TXT _caldavs._tcp.example.test.",
		"SRV carddavs|tcp|example.test", "TXT _carddavs._tcp.example.test.",
	}
	if !reflect.DeepEqual(resolver.queries, wantQueries) {
		t.Errorf("queries = %v, want %v", resolver.queries, wantQueries)
	}
}

func TestDiscoverDeploymentServicesApplicability(t *testing.T) {
	t.Run("IP literal", func(t *testing.T) {
		cl, err := client.New(config.ClientConfig{Server: "https://127.0.0.1"})
		if err != nil {
			t.Fatal(err)
		}
		resolver := &serviceTestResolver{}
		features := &Features{HasCalendar: true}
		discoverDeploymentServices(context.Background(), cl, features, resolver)
		if features.HasRealDNS || features.ServiceDomain != "127.0.0.1" || len(resolver.queries) != 0 {
			t.Errorf("features = %+v, queries = %v", features, resolver.queries)
		}
	})
	t.Run("no records", func(t *testing.T) {
		cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
		if err != nil {
			t.Fatal(err)
		}
		resolver := &serviceTestResolver{}
		features := &Features{HasCalendar: true}
		discoverDeploymentServices(context.Background(), cl, features, resolver)
		if features.HasRealDNS || features.HasTLS || len(resolver.queries) != 2 {
			t.Errorf("features = %+v, queries = %v", features, resolver.queries)
		}
	})
	t.Run("plain DNS without TLS", func(t *testing.T) {
		cl, err := client.New(config.ClientConfig{Server: "http://example.test", Insecure: true})
		if err != nil {
			t.Fatal(err)
		}
		resolver := &serviceTestResolver{
			srv: map[string]serviceTestSRVResult{
				serviceTestKey("caldavs", "tcp", "example.test"): {err: serviceTestNotFound("example.test")},
				serviceTestKey("caldav", "tcp", "example.test"):  {records: []*net.SRV{serviceTestSRV(0, 0, 8080, "localhost.")}},
			},
			txt: map[string]serviceTestTXTResult{serviceTestKey("_caldav._tcp.example.test"): {records: []string{"path=/plain/"}}},
		}
		features := &Features{HasCalendar: true}
		discoverDeploymentServices(context.Background(), cl, features, resolver)
		if !features.HasRealDNS || features.HasTLS || !features.AllowInsecure || features.CalDAVService == nil || features.CalDAVService.Scheme != "http" || features.CalDAVService.Path != "/plain/" {
			t.Errorf("features = %+v", features)
		}
	})
	t.Run("no advertised service", func(t *testing.T) {
		cl, err := client.New(config.ClientConfig{Server: "https://example.test"})
		if err != nil {
			t.Fatal(err)
		}
		resolver := &serviceTestResolver{}
		features := &Features{}
		discoverDeploymentServices(context.Background(), cl, features, resolver)
		if features.HasRealDNS || len(resolver.queries) != 0 {
			t.Errorf("features = %+v, queries = %v", features, resolver.queries)
		}
	})
}
