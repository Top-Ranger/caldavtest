package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"
)

type serviceTestSRVResult struct {
	records []*net.SRV
	err     error
}

type serviceTestTXTResult struct {
	records []string
	err     error
}

type serviceTestResolver struct {
	srv     map[string]serviceTestSRVResult
	txt     map[string]serviceTestTXTResult
	queries []string
}

func serviceTestKey(parts ...string) string {
	for i := range parts {
		parts[i] = strings.ToLower(strings.TrimSuffix(parts[i], "."))
	}
	return strings.Join(parts, "|")
}

func (r *serviceTestResolver) LookupSRV(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
	r.queries = append(r.queries, "SRV "+service+"|"+proto+"|"+name)
	result := r.srv[serviceTestKey(service, proto, name)]
	return "", append([]*net.SRV(nil), result.records...), result.err
}

func (r *serviceTestResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	r.queries = append(r.queries, "TXT "+name)
	result := r.txt[serviceTestKey(name)]
	return append([]string(nil), result.records...), result.err
}

func serviceTestSRV(priority, weight uint16, port uint16, target string) *net.SRV {
	return &net.SRV{Priority: priority, Weight: weight, Port: port, Target: target}
}

func serviceTestNotFound(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func serviceTestTargets(records []*net.SRV) []string {
	out := make([]string, len(records))
	for i, record := range records {
		out[i] = record.Target
	}
	return out
}

func TestOrderSRVRecordsRFC2782Vector(t *testing.T) {
	records := []*net.SRV{
		serviceTestSRV(20, 100, 443, "backup.invalid."),
		serviceTestSRV(10, 5, 8443, "five.invalid."),
		serviceTestSRV(10, 0, 9443, "zero.invalid."),
		serviceTestSRV(10, 1, 7443, "one.invalid."),
	}
	original := serviceTestTargets(records)
	values := []int{6, 5, 0, 0}
	var maximums []int
	random := func(max int) int {
		maximums = append(maximums, max)
		value := values[0]
		values = values[1:]
		return value
	}
	ordered, err := OrderSRVRecords(records, random)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"one.invalid.", "five.invalid.", "zero.invalid.", "backup.invalid."}
	if got := serviceTestTargets(ordered); !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(maximums, []int{6, 5, 0, 100}) {
		t.Errorf("random maximums = %v", maximums)
	}
	if !reflect.DeepEqual(serviceTestTargets(records), original) {
		t.Error("input record order was mutated")
	}
}

func TestOrderSRVRecordsZeroAndInclusiveBoundaries(t *testing.T) {
	t.Run("all zero", func(t *testing.T) {
		records := []*net.SRV{
			serviceTestSRV(0, 0, 80, "a.invalid."),
			serviceTestSRV(0, 0, 80, "b.invalid."),
			serviceTestSRV(0, 0, 80, "c.invalid."),
		}
		ordered, err := OrderSRVRecords(records, func(max int) int {
			if max != 0 {
				t.Errorf("maximum = %d, want 0", max)
			}
			return 0
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := serviceTestTargets(ordered); !reflect.DeepEqual(got, []string{"a.invalid.", "b.invalid.", "c.invalid."}) {
			t.Errorf("order = %v", got)
		}
	})
	for _, choice := range []int{0, 5} {
		t.Run(fmt.Sprintf("inclusive %d", choice), func(t *testing.T) {
			records := []*net.SRV{serviceTestSRV(0, 5, 80, "only.invalid.")}
			ordered, err := OrderSRVRecords(records, func(max int) int {
				if max != 5 {
					t.Errorf("maximum = %d, want 5", max)
				}
				return choice
			})
			if err != nil || len(ordered) != 1 || ordered[0].Target != "only.invalid." {
				t.Errorf("ordered = %v, err = %v", ordered, err)
			}
		})
	}
}

func TestOrderSRVRecordsRejectsInvalidRandom(t *testing.T) {
	records := []*net.SRV{serviceTestSRV(0, 5, 80, "a.invalid.")}
	for _, choice := range []int{-1, 6} {
		if _, err := OrderSRVRecords(records, func(int) int { return choice }); err == nil {
			t.Errorf("random value %d was accepted", choice)
		}
	}
	if ordered, err := OrderSRVRecords(nil, func(int) int { return -1 }); err != nil || len(ordered) != 0 {
		t.Errorf("empty records = %v, %v", ordered, err)
	}
}

func TestServiceContextPath(t *testing.T) {
	for _, profile := range []struct {
		name      string
		records   []string
		want      string
		wantFound bool
		wantErr   bool
	}{
		{name: "simple", records: []string{"path=/caldav"}, want: "/caldav", wantFound: true},
		{name: "case whitespace and order", records: []string{"version=1\t PATH=/dav/%7Ealice/  other=x"}, want: "/dav/%7Ealice/", wantFound: true},
		{name: "record order", records: []string{"other=x", "path=/first/", "path=/second/"}, want: "/first/", wantFound: true},
		{name: "escaped path remains exact", records: []string{"path=/dav/a%2Fb/"}, want: "/dav/a%2Fb/", wantFound: true},
		{name: "absent", records: []string{"version=1", "other"}, wantFound: false},
		{name: "boolean path ignored", records: []string{"path"}, wantFound: false},
		{name: "relative", records: []string{"path=caldav"}, wantErr: true},
		{name: "empty", records: []string{"path="}, wantErr: true},
		{name: "query", records: []string{"path=/caldav?x=1"}, wantErr: true},
		{name: "bad escape", records: []string{"path=/caldav/%zz"}, wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			got, found, err := ServiceContextPath(profile.records)
			if (err != nil) != profile.wantErr || got != profile.want || found != profile.wantFound {
				t.Fatalf("ServiceContextPath() = %q/%t/%v, want %q/%t/error=%t", got, found, err, profile.want, profile.wantFound, profile.wantErr)
			}
		})
	}
}

func TestDiscoverServiceSecureVector(t *testing.T) {
	domain := "caldav.invalid"
	resolver := &serviceTestResolver{
		srv: map[string]serviceTestSRVResult{
			serviceTestKey("caldavs", "tcp", domain): {records: []*net.SRV{
				serviceTestSRV(20, 100, 443, "backup.invalid."),
				serviceTestSRV(10, 5, 8443, "five.invalid."),
				serviceTestSRV(10, 0, 9443, "zero.invalid."),
				serviceTestSRV(10, 1, 7443, "one.invalid."),
			}},
			serviceTestKey("caldav", "tcp", domain): {records: []*net.SRV{serviceTestSRV(0, 0, 80, "insecure.invalid.")}},
		},
		txt: map[string]serviceTestTXTResult{
			serviceTestKey("_caldavs._tcp." + domain): {records: []string{"version=1", "PATH=/dav/%7Ecalendar/"}},
		},
	}
	values := []int{6, 5, 0, 0}
	endpoint, err := DiscoverService(context.Background(), resolver, ServiceCalDAV, domain, true, func(int) int {
		value := values[0]
		values = values[1:]
		return value
	})
	if err != nil {
		t.Fatal(err)
	}
	want := ServiceEndpoint{
		Kind: ServiceCalDAV, Service: "caldavs", Scheme: "https", Target: "one.invalid.",
		Port: 7443, Path: "/dav/%7Ecalendar/", PathFound: true, Records: 4,
		URL: "https://one.invalid:7443/dav/%7Ecalendar/",
	}
	if endpoint != want {
		t.Errorf("endpoint = %+v, want %+v", endpoint, want)
	}
	wantQueries := []string{"SRV caldavs|tcp|caldav.invalid", "TXT _caldavs._tcp.caldav.invalid."}
	if !reflect.DeepEqual(resolver.queries, wantQueries) {
		t.Errorf("queries = %v, want %v", resolver.queries, wantQueries)
	}
}

func TestDiscoverServiceLabelMatrix(t *testing.T) {
	for _, profile := range []struct {
		name          string
		kind          ServiceKind
		secure        bool
		allowInsecure bool
	}{
		{name: "CalDAV TLS", kind: ServiceCalDAV, secure: true},
		{name: "CalDAV plain", kind: ServiceCalDAV, allowInsecure: true},
		{name: "CardDAV TLS", kind: ServiceCardDAV, secure: true, allowInsecure: true},
		{name: "CardDAV plain", kind: ServiceCardDAV, allowInsecure: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			domain := strings.ToLower(profile.name) + ".invalid"
			domain = strings.ReplaceAll(domain, " ", "-")
			secureService := string(profile.kind) + "s"
			plainService := string(profile.kind)
			selectedService := plainService
			selectedScheme := "http"
			selectedPort := uint16(8080)
			if profile.secure {
				selectedService = secureService
				selectedScheme = "https"
				selectedPort = 8443
			}
			secureResult := serviceTestSRVResult{err: serviceTestNotFound(domain)}
			if profile.secure {
				secureResult = serviceTestSRVResult{records: []*net.SRV{serviceTestSRV(0, 0, selectedPort, "secure.invalid.")}}
			}
			resolver := &serviceTestResolver{
				srv: map[string]serviceTestSRVResult{
					serviceTestKey(secureService, "tcp", domain): secureResult,
					serviceTestKey(plainService, "tcp", domain):  {records: []*net.SRV{serviceTestSRV(0, 0, 8080, "plain.invalid.")}},
				},
				txt: map[string]serviceTestTXTResult{
					serviceTestKey("_" + selectedService + "._tcp." + domain): {records: []string{"path=/" + selectedService + "/"}},
				},
			}
			endpoint, err := DiscoverService(context.Background(), resolver, profile.kind, domain, profile.allowInsecure, func(int) int { return 0 })
			if err != nil {
				t.Fatal(err)
			}
			if endpoint.Service != selectedService || endpoint.Scheme != selectedScheme || endpoint.Port != selectedPort || endpoint.Path != "/"+selectedService+"/" {
				t.Errorf("endpoint = %+v", endpoint)
			}
			wantQueries := 2
			if !profile.secure {
				wantQueries = 3
			}
			if len(resolver.queries) != wantQueries {
				t.Errorf("queries = %v, want %d", resolver.queries, wantQueries)
			}
		})
	}
}

func TestDiscoverServiceDoesNotDowngrade(t *testing.T) {
	t.Run("explicit TLS", func(t *testing.T) {
		domain := "tls.invalid"
		resolver := &serviceTestResolver{srv: map[string]serviceTestSRVResult{
			serviceTestKey("caldavs", "tcp", domain): {err: serviceTestNotFound(domain)},
			serviceTestKey("caldav", "tcp", domain):  {records: []*net.SRV{serviceTestSRV(0, 0, 80, "plain.invalid.")}},
		}}
		_, err := DiscoverService(context.Background(), resolver, ServiceCalDAV, domain, false, nil)
		if !errors.Is(err, ErrNoServiceRecords) {
			t.Fatalf("error = %v", err)
		}
		if !reflect.DeepEqual(resolver.queries, []string{"SRV caldavs|tcp|tls.invalid"}) {
			t.Errorf("queries = %v", resolver.queries)
		}
	})
	t.Run("temporary secure failure", func(t *testing.T) {
		domain := "error.invalid"
		temporary := errors.New("temporary resolver failure")
		resolver := &serviceTestResolver{srv: map[string]serviceTestSRVResult{
			serviceTestKey("caldavs", "tcp", domain): {err: temporary},
			serviceTestKey("caldav", "tcp", domain):  {records: []*net.SRV{serviceTestSRV(0, 0, 80, "plain.invalid.")}},
		}}
		_, err := DiscoverService(context.Background(), resolver, ServiceCalDAV, domain, true, nil)
		if !errors.Is(err, temporary) {
			t.Fatalf("error = %v", err)
		}
		if len(resolver.queries) != 1 {
			t.Errorf("queries = %v", resolver.queries)
		}
	})
}

func TestDiscoverServiceTXTAndTargetFaults(t *testing.T) {
	t.Run("TXT absent", func(t *testing.T) {
		domain := "no-txt.invalid"
		resolver := &serviceTestResolver{
			srv: map[string]serviceTestSRVResult{serviceTestKey("carddavs", "tcp", domain): {records: []*net.SRV{serviceTestSRV(0, 0, 443, "dav.invalid.")}}},
			txt: map[string]serviceTestTXTResult{serviceTestKey("_carddavs._tcp." + domain): {err: serviceTestNotFound(domain)}},
		}
		endpoint, err := DiscoverService(context.Background(), resolver, ServiceCardDAV, domain, false, func(int) int { return 0 })
		if err != nil {
			t.Fatal(err)
		}
		if endpoint.PathFound || endpoint.Path != "" || endpoint.URL != "https://dav.invalid:443" {
			t.Errorf("endpoint = %+v", endpoint)
		}
	})
	t.Run("TXT temporary failure", func(t *testing.T) {
		domain := "txt-error.invalid"
		temporary := errors.New("temporary TXT failure")
		resolver := &serviceTestResolver{
			srv: map[string]serviceTestSRVResult{serviceTestKey("carddavs", "tcp", domain): {records: []*net.SRV{serviceTestSRV(0, 0, 443, "dav.invalid.")}}},
			txt: map[string]serviceTestTXTResult{serviceTestKey("_carddavs._tcp." + domain): {err: temporary}},
		}
		if _, err := DiscoverService(context.Background(), resolver, ServiceCardDAV, domain, false, func(int) int { return 0 }); !errors.Is(err, temporary) {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("unavailable target", func(t *testing.T) {
		domain := "unavailable.invalid"
		resolver := &serviceTestResolver{srv: map[string]serviceTestSRVResult{
			serviceTestKey("caldavs", "tcp", domain): {records: []*net.SRV{serviceTestSRV(0, 0, 443, ".")}},
		}}
		if _, err := DiscoverService(context.Background(), resolver, ServiceCalDAV, domain, false, func(int) int { return 0 }); err == nil {
			t.Error("unavailable target was accepted")
		}
	})
}
