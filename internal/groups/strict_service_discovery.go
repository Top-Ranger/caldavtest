package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictServiceDiscoveryOptions struct {
	Transport *http.Transport
}

type strictDeployedEndpoint struct {
	kind     discovery.ServiceKind
	endpoint discovery.ServiceEndpoint
}

func strictDeployedEndpoints(features *discovery.Features, httpsOnly bool) []strictDeployedEndpoint {
	var endpoints []strictDeployedEndpoint
	if features.CalDAVService != nil && (!httpsOnly || features.CalDAVService.Scheme == "https") {
		endpoints = append(endpoints, strictDeployedEndpoint{kind: discovery.ServiceCalDAV, endpoint: *features.CalDAVService})
	}
	if features.CardDAVService != nil && (!httpsOnly || features.CardDAVService.Scheme == "https") {
		endpoints = append(endpoints, strictDeployedEndpoint{kind: discovery.ServiceCardDAV, endpoint: *features.CardDAVService})
	}
	return endpoints
}

func strictDeployedHTTPAddress(user, domain, scheme string) string {
	return (&url.URL{Scheme: scheme, User: url.User(user), Host: domain}).String()
}

func strictDeployedBootstrapAddress(user, domain, scheme string, allowMailbox bool) string {
	if allowMailbox {
		at := strings.LastIndex(user, "@")
		if at > 0 && at < len(user)-1 && strings.EqualFold(user[at+1:], domain) && !strings.ContainsAny(user, "/?#%") {
			return (&url.URL{Scheme: "mailto", Opaque: user}).String()
		}
	}
	return strictDeployedHTTPAddress(user, domain, scheme)
}

func strictRunDeployedBootstrap(ctx context.Context, t *harness.T, kind discovery.ServiceKind, endpoint discovery.ServiceEndpoint, transport *http.Transport, allowMailbox, insecure bool) (discovery.BootstrapResult, error) {
	return strictRunDeployedBootstrapCached(ctx, t, kind, endpoint, transport, allowMailbox, insecure, nil)
}

func strictRunDeployedBootstrapCached(ctx context.Context, t *harness.T, kind discovery.ServiceKind, endpoint discovery.ServiceEndpoint, transport *http.Transport, allowMailbox, insecure bool, cache *discovery.BootstrapCache) (discovery.BootstrapResult, error) {
	user, password := t.Client.Credentials()
	address := strictDeployedBootstrapAddress(user, t.Feats.ServiceDomain, endpoint.Scheme, allowMailbox)
	return discovery.BootstrapService(ctx, kind, address, password, endpoint.Scheme == "http", discovery.BootstrapOptions{
		Endpoint: &endpoint, Transport: transport, Insecure: insecure, Timeout: 30 * time.Second, Cache: cache,
	})
}

func strictServiceDiscoveryDeployedRun(ctx context.Context, t *harness.T, opts strictServiceDiscoveryOptions) error {
	endpoints := strictDeployedEndpoints(t.Feats, true)
	if len(endpoints) == 0 {
		return fmt.Errorf("19f.16 no real DNS TLS endpoints")
	}
	for _, item := range endpoints {
		result, err := strictRunDeployedBootstrap(ctx, t, item.kind, item.endpoint, opts.Transport, false, t.Client.Insecure())
		if err != nil {
			return fmt.Errorf("19f.16 %s deployed endpoint: %w", item.kind, err)
		}
		if result.Domain != t.Feats.ServiceDomain || result.Endpoint != item.endpoint || result.Principal == "" {
			t.Errorf("19f.16 %s returned an inconsistent deployed bootstrap result", item.kind)
			continue
		}
		t.Notef("19f.16 deployed %s service=%s scheme=%s port=%d records=%d txt-path=%t principal=true", item.kind, result.Endpoint.Service, result.Endpoint.Scheme, result.Endpoint.Port, result.Endpoint.Records, result.Endpoint.PathFound)
	}
	return nil
}

func strictServiceDiscoveryCase(options *strictServiceDiscoveryOptions) harness.Case {
	return harness.Case{
		ID: "19f.16-srv-txt-service-discovery", Group: "strict-service-discovery", Kind: harness.Positive,
		RequiresFunc: func(features *discovery.Features) bool {
			return features.HasRealDNS && features.HasTLS
		},
		SkipDetail: "real DNS with TLS is not available",
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictServiceDiscoveryOptions{}
			if options != nil {
				opts = *options
			}
			return strictServiceDiscoveryDeployedRun(ctx, t, opts)
		},
	}
}

func registerStrictServiceDiscovery(r *harness.Runner) {
	r.Register(harness.Group{
		Name:  "strict-service-discovery",
		Cases: []harness.Case{strictRedirectBootstrapCase(nil), strictServiceDiscoveryCase(nil), strictBootstrapCase(nil), strictServiceFallbackCase(nil), strictBootstrapCacheCase(nil)},
	})
}
