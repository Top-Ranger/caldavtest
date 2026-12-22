package groups

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictServiceDiscoveryCase(t *testing.T, opts strictServiceDiscoveryOptions, features *discovery.Features) ([]harness.Result, int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	clientValue, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: clientValue, Features: features, Results: results, Seed: 45})
	runner.Register(harness.Group{
		Name:  "strict-service-discovery",
		Cases: []harness.Case{strictServiceDiscoveryCase(&opts)},
	})
	runner.RunSelected(context.Background(), []string{"19f.16-srv-txt-service-discovery"})
	return results.Snapshot(), requests.Load()
}

func strictServiceDiscoveryFeatures() *discovery.Features {
	return &discovery.Features{HasCalendar: true, HasAddressbook: true}
}

func TestStrictServiceDiscoveryControlledCompliant(t *testing.T) {
	items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{}, strictServiceDiscoveryFeatures())
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	if requests != 0 {
		t.Errorf("HTTP requests = %d, want 0", requests)
	}
	for _, want := range []string{
		"controlled profiles=4",
		"CalDAV TLS priority weight and TXT service=caldavs scheme=https port=7443 txt-path=true",
		"CalDAV plain fallback service=caldav scheme=http port=8080 txt-path=true",
		"CardDAV TLS preferred service=carddavs scheme=https port=9443 txt-path=true",
		"CardDAV plain fallback service=carddav scheme=http port=8008 txt-path=true",
		"live records not applicable",
	} {
		if !strings.Contains(items[0].Detail, want) {
			t.Errorf("detail missing %q: %s", want, items[0].Detail)
		}
	}
}

func TestStrictServiceDiscoveryControlledMutations(t *testing.T) {
	for _, profile := range []struct {
		name   string
		mutate func(*strictServiceDNS, []strictServiceProfile)
		want   harness.Status
	}{
		{
			name: "TXT case whitespace and record order remain semantic",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				key := strictServiceDNSKey("_caldavs._tcp." + profiles[0].domain)
				result := resolver.txt[key]
				result.txt = []string{"other=x", " PATH=/dav/%7Ecalendar/ ", "version=1"}
				resolver.txt[key] = result
			},
			want: harness.StatusPass,
		},
		{
			name: "selected target mutation",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				key := strictServiceDNSKey("caldavs", "tcp", profiles[0].domain)
				result := resolver.srv[key]
				result.records[3].Port = 7444
				resolver.srv[key] = result
			},
			want: harness.StatusFail,
		},
		{
			name: "TXT path mutation",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				key := strictServiceDNSKey("_caldavs._tcp." + profiles[0].domain)
				result := resolver.txt[key]
				result.txt = []string{"path=/mutated/"}
				resolver.txt[key] = result
			},
			want: harness.StatusFail,
		},
		{
			name: "priority mutation",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				key := strictServiceDNSKey("caldavs", "tcp", profiles[0].domain)
				result := resolver.srv[key]
				result.records[0].Priority = 5
				resolver.srv[key] = result
			},
			want: harness.StatusFail,
		},
		{
			name: "missing TXT record",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				delete(resolver.txt, strictServiceDNSKey("_caldavs._tcp."+profiles[0].domain))
			},
			want: harness.StatusFail,
		},
		{
			name: "secure record loss causes unexpected fallback",
			mutate: func(resolver *strictServiceDNS, profiles []strictServiceProfile) {
				key := strictServiceDNSKey("caldavs", "tcp", profiles[0].domain)
				result := resolver.srv[key]
				result.records = nil
				result.err = nil
				resolver.srv[key] = result
			},
			want: harness.StatusFail,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			profiles := strictServiceControlledProfiles()
			resolver := strictServiceControlledResolver(profiles)
			profile.mutate(resolver, profiles)
			items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{Controlled: resolver}, strictServiceDiscoveryFeatures())
			if len(items) != 1 || items[0].Status != profile.want {
				t.Fatalf("results = %+v, want %s", items, profile.want)
			}
			if requests != 0 {
				t.Errorf("HTTP requests = %d, want 0", requests)
			}
		})
	}
}

func strictServiceLiveResolver() *strictServiceDNS {
	return &strictServiceDNS{
		srv: map[string]strictServiceDNSResult{},
		txt: map[string]strictServiceDNSResult{},
	}
}

func TestStrictServiceDiscoveryLiveRecords(t *testing.T) {
	live := strictServiceLiveResolver()
	live.srv[strictServiceDNSKey("caldavs", "tcp", "live.invalid")] = strictServiceDNSResult{records: []*net.SRV{strictServiceSRV(0, 0, 443, "caldav.live.invalid.")}}
	live.txt[strictServiceDNSKey("_caldavs._tcp.live.invalid")] = strictServiceDNSResult{txt: []string{"path=/live-cal/"}}
	live.srv[strictServiceDNSKey("carddavs", "tcp", "live.invalid")] = strictServiceDNSResult{records: []*net.SRV{strictServiceSRV(0, 0, 8443, "carddav.live.invalid.")}}
	live.txt[strictServiceDNSKey("_carddavs._tcp.live.invalid")] = strictServiceDNSResult{txt: []string{"path=/live-card/"}}
	items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{
		Resolver: live, Random: func(int) int { return 0 }, LiveDomain: "live.invalid", AllowInsecure: true,
	}, strictServiceDiscoveryFeatures())
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	if requests != 0 {
		t.Errorf("HTTP requests = %d, want 0", requests)
	}
	for _, want := range []string{
		"live caldav service=caldavs scheme=https port=443 records=1 txt-path=true",
		"live carddav service=carddavs scheme=https port=8443 records=1 txt-path=true",
	} {
		if !strings.Contains(items[0].Detail, want) {
			t.Errorf("detail missing %q: %s", want, items[0].Detail)
		}
	}
	wantQueries := []string{
		"SRV caldavs|tcp|live.invalid", "TXT _caldavs._tcp.live.invalid.",
		"SRV carddavs|tcp|live.invalid", "TXT _carddavs._tcp.live.invalid.",
	}
	if !reflect.DeepEqual(live.queries, wantQueries) {
		t.Errorf("live queries = %v, want %v", live.queries, wantQueries)
	}
}

func TestStrictServiceDiscoveryLiveAbsentAndErrors(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		live := strictServiceLiveResolver()
		items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{
			Resolver: live, LiveDomain: "live.invalid", AllowInsecure: true,
		}, strictServiceDiscoveryFeatures())
		if len(items) != 1 || items[0].Status != harness.StatusPass || requests != 0 {
			t.Fatalf("results = %+v, requests = %d", items, requests)
		}
		if strings.Count(items[0].Detail, "no endpoint") != 2 || len(live.queries) != 4 {
			t.Errorf("detail = %s, queries = %v", items[0].Detail, live.queries)
		}
	})
	t.Run("temporary errors", func(t *testing.T) {
		live := strictServiceLiveResolver()
		temporary := errors.New("temporary resolver failure")
		live.srv[strictServiceDNSKey("caldavs", "tcp", "live.invalid")] = strictServiceDNSResult{err: temporary}
		live.srv[strictServiceDNSKey("carddavs", "tcp", "live.invalid")] = strictServiceDNSResult{err: temporary}
		items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{
			Resolver: live, LiveDomain: "live.invalid", AllowInsecure: true,
		}, strictServiceDiscoveryFeatures())
		if len(items) != 1 || items[0].Status != harness.StatusPass || requests != 0 {
			t.Fatalf("results = %+v, requests = %d", items, requests)
		}
		if strings.Count(items[0].Detail, "no endpoint") != 2 || len(live.queries) != 2 {
			t.Errorf("detail = %s, queries = %v", items[0].Detail, live.queries)
		}
	})
}

func TestStrictServiceDiscoveryLiveNoDowngradeAndUnadvertised(t *testing.T) {
	t.Run("explicit TLS", func(t *testing.T) {
		live := strictServiceLiveResolver()
		for _, kind := range []discovery.ServiceKind{discovery.ServiceCalDAV, discovery.ServiceCardDAV} {
			secure := string(kind) + "s"
			plain := string(kind)
			live.srv[strictServiceDNSKey(secure, "tcp", "live.invalid")] = strictServiceDNSResult{err: strictServiceNoRecords("live.invalid")}
			live.srv[strictServiceDNSKey(plain, "tcp", "live.invalid")] = strictServiceDNSResult{records: []*net.SRV{strictServiceSRV(0, 0, 8080, "plain.invalid.")}}
		}
		items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{
			Resolver: live, LiveDomain: "live.invalid", AllowInsecure: false,
		}, strictServiceDiscoveryFeatures())
		if len(items) != 1 || items[0].Status != harness.StatusPass || requests != 0 {
			t.Fatalf("results = %+v, requests = %d", items, requests)
		}
		wantQueries := []string{"SRV caldavs|tcp|live.invalid", "SRV carddavs|tcp|live.invalid"}
		if !reflect.DeepEqual(live.queries, wantQueries) {
			t.Errorf("queries = %v, want %v", live.queries, wantQueries)
		}
	})
	t.Run("unadvertised", func(t *testing.T) {
		live := strictServiceLiveResolver()
		items, requests := runStrictServiceDiscoveryCase(t, strictServiceDiscoveryOptions{
			Resolver: live, LiveDomain: "live.invalid", AllowInsecure: true,
		}, &discovery.Features{})
		if len(items) != 1 || items[0].Status != harness.StatusPass || requests != 0 {
			t.Fatalf("results = %+v, requests = %d", items, requests)
		}
		if len(live.queries) != 0 || !strings.Contains(items[0].Detail, "live records not advertised") {
			t.Errorf("detail = %s, queries = %v", items[0].Detail, live.queries)
		}
	})
}

func TestStrictServiceLiveDomain(t *testing.T) {
	for _, profile := range []struct {
		server       string
		wantDomain   string
		wantInsecure bool
	}{
		{server: "https://dav.example.com/base", wantDomain: "dav.example.com"},
		{server: "http://dav.example.com:8080/base", wantDomain: "dav.example.com", wantInsecure: true},
		{server: "https://127.0.0.1:8443"},
		{server: "https://[::1]:8443"},
	} {
		clientValue, err := client.New(config.ClientConfig{Server: profile.server})
		if err != nil {
			t.Fatal(err)
		}
		domain, insecure := strictServiceLiveDomain(&harness.T{Client: clientValue})
		if domain != profile.wantDomain || insecure != profile.wantInsecure {
			t.Errorf("strictServiceLiveDomain(%q) = %q/%t, want %q/%t", profile.server, domain, insecure, profile.wantDomain, profile.wantInsecure)
		}
	}
}
