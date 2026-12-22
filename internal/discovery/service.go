package discovery

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
)

type ServiceKind string

const (
	ServiceCalDAV  ServiceKind = "caldav"
	ServiceCardDAV ServiceKind = "carddav"
)

var ErrNoServiceRecords = errors.New("no service SRV records")

type DNSResolver interface {
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

type ServiceEndpoint struct {
	Kind      ServiceKind
	Service   string
	Scheme    string
	Target    string
	Port      uint16
	Path      string
	PathFound bool
	Records   int
	URL       string
}

func OrderSRVRecords(records []*net.SRV, random func(int) int) ([]*net.SRV, error) {
	if random == nil {
		random = func(max int) int { return rand.Intn(max + 1) }
	}
	ordered := append([]*net.SRV(nil), records...)
	for _, record := range ordered {
		if record == nil {
			return nil, fmt.Errorf("nil SRV record")
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Priority < ordered[j].Priority })
	result := make([]*net.SRV, 0, len(ordered))
	for len(ordered) != 0 {
		priority := ordered[0].Priority
		end := 1
		for end < len(ordered) && ordered[end].Priority == priority {
			end++
		}
		group := ordered[:end]
		ordered = ordered[end:]
		for len(group) != 0 {
			sort.SliceStable(group, func(i, j int) bool {
				return group[i].Weight == 0 && group[j].Weight != 0
			})
			sum := 0
			for _, record := range group {
				sum += int(record.Weight)
			}
			choice := random(sum)
			if choice < 0 || choice > sum {
				return nil, fmt.Errorf("SRV random value %d outside 0..%d", choice, sum)
			}
			running := 0
			selected := 0
			for i, record := range group {
				running += int(record.Weight)
				if running >= choice {
					selected = i
					break
				}
			}
			result = append(result, group[selected])
			group = append(group[:selected], group[selected+1:]...)
		}
	}
	return result, nil
}

func ServiceContextPath(records []string) (string, bool, error) {
	for _, record := range records {
		for _, field := range strings.Fields(record) {
			key, value, ok := strings.Cut(field, "=")
			if !ok || !strings.EqualFold(key, "path") {
				continue
			}
			if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
				return "", false, fmt.Errorf("invalid service context path")
			}
			parsed, err := url.ParseRequestURI(value)
			if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
				return "", false, fmt.Errorf("invalid service context path")
			}
			return value, true, nil
		}
	}
	return "", false, nil
}

func serviceEndpointURL(scheme, target string, port uint16, path string) (string, error) {
	if strings.TrimSpace(target) != target {
		return "", fmt.Errorf("invalid service endpoint")
	}
	target = strings.TrimSuffix(target, ".")
	if (scheme != "http" && scheme != "https") || target == "" || port == 0 || strings.ContainsAny(target, "/?#@\\ \t\r\n") {
		return "", fmt.Errorf("invalid service endpoint")
	}
	rawURL := scheme + "://" + net.JoinHostPort(target, strconv.Itoa(int(port))) + path
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != scheme || parsed.User != nil || parsed.Hostname() != target || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid service endpoint")
	}
	return rawURL, nil
}

func serviceWellKnownEndpoint(kind ServiceKind, domain, scheme string) (ServiceEndpoint, error) {
	service := string(kind) + "s"
	port := uint16(443)
	if scheme == "http" {
		service = string(kind)
		port = 80
	}
	target := strings.TrimSuffix(strings.TrimSpace(domain), ".")
	rawURL, err := serviceEndpointURL(scheme, target, port, "")
	if err != nil {
		return ServiceEndpoint{}, err
	}
	return ServiceEndpoint{Kind: kind, Service: service, Scheme: scheme, Target: target, Port: port, URL: rawURL}, nil
}

func DiscoverService(ctx context.Context, resolver DNSResolver, kind ServiceKind, domain string, allowInsecure bool, random func(int) int) (ServiceEndpoint, error) {
	var zero ServiceEndpoint
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	if kind != ServiceCalDAV && kind != ServiceCardDAV {
		return zero, fmt.Errorf("unsupported service kind %q", kind)
	}
	domain = strings.TrimSuffix(strings.TrimSpace(domain), ".")
	if domain == "" || net.ParseIP(domain) != nil {
		return zero, fmt.Errorf("invalid service domain")
	}
	candidates := []struct {
		service string
		scheme  string
	}{
		{service: string(kind) + "s", scheme: "https"},
	}
	if allowInsecure {
		candidates = append(candidates, struct {
			service string
			scheme  string
		}{service: string(kind), scheme: "http"})
	}
	for _, candidate := range candidates {
		_, records, err := resolver.LookupSRV(ctx, candidate.service, "tcp", domain)
		if err != nil {
			if dnsNotFound(err) {
				continue
			}
			return zero, fmt.Errorf("SRV lookup for %s: %w", candidate.service, err)
		}
		if len(records) == 0 {
			continue
		}
		ordered, err := OrderSRVRecords(records, random)
		if err != nil {
			return zero, err
		}
		path := ""
		pathFound := false
		name := serviceDNSName(candidate.service, "tcp", domain)
		txt, err := resolver.LookupTXT(ctx, name)
		if err != nil && !dnsNotFound(err) {
			return zero, fmt.Errorf("TXT lookup for %s: %w", candidate.service, err)
		}
		if err == nil {
			path, pathFound, err = ServiceContextPath(txt)
			if err != nil {
				return zero, err
			}
		}
		var targetErr error
		for _, selected := range ordered {
			target := strings.TrimSuffix(selected.Target, ".")
			if target == "" || selected.Target == "." || selected.Port == 0 {
				targetErr = fmt.Errorf("invalid SRV target for %s", candidate.service)
				continue
			}
			rawURL, err := serviceEndpointURL(candidate.scheme, target, selected.Port, path)
			if err != nil {
				targetErr = err
				continue
			}
			return ServiceEndpoint{
				Kind: kind, Service: candidate.service, Scheme: candidate.scheme,
				Target: selected.Target, Port: selected.Port, Path: path,
				PathFound: pathFound, Records: len(records), URL: rawURL,
			}, nil
		}
		if targetErr != nil {
			return zero, targetErr
		}
	}
	return zero, fmt.Errorf("%w for %s at %s", ErrNoServiceRecords, kind, domain)
}

func serviceDNSName(service, proto, domain string) string {
	return "_" + service + "._" + proto + "." + strings.TrimSuffix(domain, ".") + "."
}

func dnsNotFound(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}

func discoverDeploymentServices(ctx context.Context, cl *client.Client, features *Features, resolver DNSResolver) {
	features.AllowInsecure = cl.Insecure()
	base, err := url.Parse(cl.Base())
	if err != nil {
		return
	}
	features.ServiceDomain = base.Hostname()
	if features.ServiceDomain == "" || net.ParseIP(features.ServiceDomain) != nil {
		return
	}
	var kinds []ServiceKind
	if features.HasCalendar {
		kinds = append(kinds, ServiceCalDAV)
	}
	if features.HasAddressbook {
		kinds = append(kinds, ServiceCardDAV)
	}
	for _, kind := range kinds {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		endpoint, err := DiscoverService(callCtx, resolver, kind, features.ServiceDomain, base.Scheme == "http", nil)
		cancel()
		if err != nil {
			continue
		}
		endpointCopy := endpoint
		switch kind {
		case ServiceCalDAV:
			features.CalDAVService = &endpointCopy
		case ServiceCardDAV:
			features.CardDAVService = &endpointCopy
		}
		features.HasRealDNS = true
		if endpoint.Scheme == "https" {
			features.HasTLS = true
		}
	}
}
