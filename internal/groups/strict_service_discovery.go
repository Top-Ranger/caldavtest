package groups

import (
	"context"
	"net"
	"net/url"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictServiceDNSResult struct {
	records []*net.SRV
	txt     []string
	err     error
}

type strictServiceDNS struct {
	srv     map[string]strictServiceDNSResult
	txt     map[string]strictServiceDNSResult
	queries []string
}

func strictServiceDNSKey(parts ...string) string {
	for i := range parts {
		parts[i] = strings.ToLower(strings.TrimSuffix(parts[i], "."))
	}
	return strings.Join(parts, "|")
}

func (r *strictServiceDNS) LookupSRV(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
	r.queries = append(r.queries, "SRV "+service+"|"+proto+"|"+name)
	result := r.srv[strictServiceDNSKey(service, proto, name)]
	return "", append([]*net.SRV(nil), result.records...), result.err
}

func (r *strictServiceDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	r.queries = append(r.queries, "TXT "+name)
	result := r.txt[strictServiceDNSKey(name)]
	return append([]string(nil), result.txt...), result.err
}

func strictServiceNoRecords(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func strictServiceSRV(priority, weight, port uint16, target string) *net.SRV {
	return &net.SRV{Priority: priority, Weight: weight, Port: port, Target: target}
}

type strictServiceProfile struct {
	name          string
	kind          discovery.ServiceKind
	domain        string
	allowInsecure bool
	secureRecords []*net.SRV
	plainRecords  []*net.SRV
	secureTXT     []string
	plainTXT      []string
	secureErr     error
	plainErr      error
	random        []int
	want          discovery.ServiceEndpoint
	wantQueries   []string
}

func strictServiceControlledProfiles() []strictServiceProfile {
	return []strictServiceProfile{
		{
			name: "CalDAV TLS priority weight and TXT", kind: discovery.ServiceCalDAV,
			domain: "caldav-secure.controlled.invalid", allowInsecure: true,
			secureRecords: []*net.SRV{
				strictServiceSRV(20, 100, 443, "backup.invalid."),
				strictServiceSRV(10, 5, 8443, "five.invalid."),
				strictServiceSRV(10, 0, 9443, "zero.invalid."),
				strictServiceSRV(10, 1, 7443, "one.invalid."),
			},
			plainRecords: []*net.SRV{strictServiceSRV(0, 0, 80, "insecure.invalid.")},
			secureTXT:    []string{"version=1\t PATH=/dav/%7Ecalendar/  other=x"},
			random:       []int{6, 5, 0, 0},
			want: discovery.ServiceEndpoint{
				Kind: discovery.ServiceCalDAV, Service: "caldavs", Scheme: "https", Target: "one.invalid.",
				Port: 7443, Path: "/dav/%7Ecalendar/", PathFound: true, Records: 4,
				URL: "https://one.invalid:7443/dav/%7Ecalendar/",
			},
			wantQueries: []string{
				"SRV caldavs|tcp|caldav-secure.controlled.invalid",
				"TXT _caldavs._tcp.caldav-secure.controlled.invalid.",
			},
		},
		{
			name: "CalDAV plain fallback", kind: discovery.ServiceCalDAV,
			domain: "caldav-plain.controlled.invalid", allowInsecure: true,
			secureErr:    strictServiceNoRecords("caldav-plain.controlled.invalid"),
			plainRecords: []*net.SRV{strictServiceSRV(0, 0, 8080, "caldav-plain.invalid.")},
			plainTXT:     []string{"path=/caldav-plain/"},
			random:       []int{0},
			want: discovery.ServiceEndpoint{
				Kind: discovery.ServiceCalDAV, Service: "caldav", Scheme: "http", Target: "caldav-plain.invalid.",
				Port: 8080, Path: "/caldav-plain/", PathFound: true, Records: 1,
				URL: "http://caldav-plain.invalid:8080/caldav-plain/",
			},
			wantQueries: []string{
				"SRV caldavs|tcp|caldav-plain.controlled.invalid",
				"SRV caldav|tcp|caldav-plain.controlled.invalid",
				"TXT _caldav._tcp.caldav-plain.controlled.invalid.",
			},
		},
		{
			name: "CardDAV TLS preferred", kind: discovery.ServiceCardDAV,
			domain: "carddav-secure.controlled.invalid", allowInsecure: true,
			secureRecords: []*net.SRV{strictServiceSRV(0, 0, 9443, "carddav-secure.invalid.")},
			plainRecords:  []*net.SRV{strictServiceSRV(0, 0, 8080, "insecure.invalid.")},
			secureTXT:     []string{"other=x", "PATH=/carddav-secure/"},
			random:        []int{0},
			want: discovery.ServiceEndpoint{
				Kind: discovery.ServiceCardDAV, Service: "carddavs", Scheme: "https", Target: "carddav-secure.invalid.",
				Port: 9443, Path: "/carddav-secure/", PathFound: true, Records: 1,
				URL: "https://carddav-secure.invalid:9443/carddav-secure/",
			},
			wantQueries: []string{
				"SRV carddavs|tcp|carddav-secure.controlled.invalid",
				"TXT _carddavs._tcp.carddav-secure.controlled.invalid.",
			},
		},
		{
			name: "CardDAV plain fallback", kind: discovery.ServiceCardDAV,
			domain: "carddav-plain.controlled.invalid", allowInsecure: true,
			plainRecords: []*net.SRV{strictServiceSRV(0, 0, 8008, "carddav-plain.invalid.")},
			plainTXT:     []string{"path=/carddav-plain/"},
			random:       []int{0},
			want: discovery.ServiceEndpoint{
				Kind: discovery.ServiceCardDAV, Service: "carddav", Scheme: "http", Target: "carddav-plain.invalid.",
				Port: 8008, Path: "/carddav-plain/", PathFound: true, Records: 1,
				URL: "http://carddav-plain.invalid:8008/carddav-plain/",
			},
			wantQueries: []string{
				"SRV carddavs|tcp|carddav-plain.controlled.invalid",
				"SRV carddav|tcp|carddav-plain.controlled.invalid",
				"TXT _carddav._tcp.carddav-plain.controlled.invalid.",
			},
		},
	}
}

func strictServiceControlledResolver(profiles []strictServiceProfile) *strictServiceDNS {
	resolver := &strictServiceDNS{
		srv: map[string]strictServiceDNSResult{},
		txt: map[string]strictServiceDNSResult{},
	}
	for _, profile := range profiles {
		secure := string(profile.kind) + "s"
		plain := string(profile.kind)
		resolver.srv[strictServiceDNSKey(secure, "tcp", profile.domain)] = strictServiceDNSResult{records: profile.secureRecords, err: profile.secureErr}
		resolver.srv[strictServiceDNSKey(plain, "tcp", profile.domain)] = strictServiceDNSResult{records: profile.plainRecords, err: profile.plainErr}
		resolver.txt[strictServiceDNSKey("_"+secure+"._tcp."+profile.domain)] = strictServiceDNSResult{txt: profile.secureTXT}
		resolver.txt[strictServiceDNSKey("_"+plain+"._tcp."+profile.domain)] = strictServiceDNSResult{txt: profile.plainTXT}
	}
	return resolver
}

type strictServiceDiscoveryOptions struct {
	Resolver      discovery.DNSResolver
	Random        func(int) int
	LiveDomain    string
	AllowInsecure bool
	Controlled    *strictServiceDNS
}

func strictServiceDiscoveryCase(options *strictServiceDiscoveryOptions) harness.Case {
	return harness.Case{
		ID: "19f.16-srv-txt-service-discovery", Group: "strict-service-discovery", Kind: harness.Positive,
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictServiceDiscoveryOptions{}
			if options == nil {
				opts.LiveDomain, opts.AllowInsecure = strictServiceLiveDomain(t)
			} else {
				opts = *options
			}
			return strictServiceDiscoveryRunWithOptions(ctx, t, opts)
		},
	}
}

func strictServiceDiscoveryRunWithOptions(ctx context.Context, t *harness.T, opts strictServiceDiscoveryOptions) error {
	profiles := strictServiceControlledProfiles()
	controlled := opts.Controlled
	if controlled == nil {
		controlled = strictServiceControlledResolver(profiles)
	}
	for _, profile := range profiles {
		start := len(controlled.queries)
		values := append([]int(nil), profile.random...)
		random := func(int) int {
			if len(values) == 0 {
				return -1
			}
			value := values[0]
			values = values[1:]
			return value
		}
		endpoint, err := discovery.DiscoverService(ctx, controlled, profile.kind, profile.domain, profile.allowInsecure, random)
		if err != nil {
			t.Errorf("19f.16 %s: %v", profile.name, err)
		} else {
			if endpoint != profile.want {
				t.Errorf("19f.16 %s endpoint = %+v, want %+v", profile.name, endpoint, profile.want)
			}
			t.Notef("19f.16 controlled %s service=%s scheme=%s port=%d txt-path=%t", profile.name, endpoint.Service, endpoint.Scheme, endpoint.Port, endpoint.PathFound)
		}
		if len(values) != 0 {
			t.Errorf("19f.16 %s left %d random values unused", profile.name, len(values))
		}
		if queries := controlled.queries[start:]; !reflect.DeepEqual(queries, profile.wantQueries) {
			t.Errorf("19f.16 %s queries = %v, want %v", profile.name, queries, profile.wantQueries)
		}
	}
	t.Notef("19f.16 controlled profiles=%d", len(profiles))
	strictServiceDiscoveryLive(ctx, t, opts)
	return nil
}

func strictServiceDiscoveryLive(ctx context.Context, t *harness.T, opts strictServiceDiscoveryOptions) {
	if opts.LiveDomain == "" {
		t.Notef("19f.16 live records not applicable")
		return
	}
	var kinds []discovery.ServiceKind
	if t.Feats.HasCalendar {
		kinds = append(kinds, discovery.ServiceCalDAV)
	}
	if t.Feats.HasAddressbook {
		kinds = append(kinds, discovery.ServiceCardDAV)
	}
	if len(kinds) == 0 {
		t.Notef("19f.16 live records not advertised")
		return
	}
	for _, kind := range kinds {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		endpoint, err := discovery.DiscoverService(callCtx, opts.Resolver, kind, opts.LiveDomain, opts.AllowInsecure, opts.Random)
		cancel()
		if err != nil {
			t.Notef("19f.16 live %s no endpoint", kind)
			continue
		}
		t.Notef("19f.16 live %s service=%s scheme=%s port=%d records=%d txt-path=%t", kind, endpoint.Service, endpoint.Scheme, endpoint.Port, endpoint.Records, endpoint.PathFound)
	}
}

func strictServiceLiveDomain(t *harness.T) (string, bool) {
	parsed, err := url.Parse(t.Client.Base())
	if err != nil {
		return "", false
	}
	domain := parsed.Hostname()
	if domain == "" || net.ParseIP(domain) != nil {
		return "", false
	}
	return domain, parsed.Scheme == "http"
}

func registerStrictServiceDiscovery(r *harness.Runner) {
	r.Register(harness.Group{
		Name:  "strict-service-discovery",
		Cases: []harness.Case{strictServiceDiscoveryCase(nil), strictBootstrapCase(nil)},
	})
}
