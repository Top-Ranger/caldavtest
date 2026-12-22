package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictRootFallbackUnavailable(err error) bool {
	var httpErr *discovery.BootstrapHTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusNotFound {
		return false
	}
	parsed, parseErr := url.Parse(httpErr.URL)
	return parseErr == nil && parsed.Path == "/"
}

func strictServiceFallbackRun(ctx context.Context, t *harness.T, opts strictServiceDiscoveryOptions) error {
	attempted := false
	for _, item := range strictDeployedEndpoints(t.Feats, false) {
		if !item.endpoint.PathFound {
			continue
		}
		attempted = true
		result, err := strictRunDeployedBootstrap(ctx, t, item.kind, item.endpoint, opts.Transport, false, t.Client.Insecure())
		if err != nil {
			if strictRootFallbackUnavailable(err) {
				return harness.NotApplicablef("19f.18 %s deployed root fallback is not available", item.kind)
			}
			return fmt.Errorf("19f.18 %s deployed TXT path: %w", item.kind, err)
		}
		if result.Domain != t.Feats.ServiceDomain || result.Endpoint != item.endpoint || result.Principal == "" || result.Requests < 1 {
			t.Errorf("19f.18 %s returned an inconsistent deployed TXT fallback result", item.kind)
			continue
		}
		t.Notef("19f.18 deployed %s txt-path=true path-fallback=%t root-fallback=%t requests=%d principal=true", item.kind, result.PathFallback, result.RootFallback, result.Requests)
	}
	if !attempted {
		return harness.NotApplicablef("19f.18 no deployed TXT context path is available")
	}
	return nil
}

func strictServiceFallbackCase(options *strictServiceDiscoveryOptions) harness.Case {
	return harness.Case{
		ID: "19f.18-srv-txt-http-fallback", Group: "strict-service-discovery", Kind: harness.Negative,
		RequiresFunc: func(features *discovery.Features) bool {
			return features.HasRealDNS && len(strictDeployedEndpoints(features, false)) != 0
		},
		SkipDetail: "real DNS service endpoints are not available",
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictServiceDiscoveryOptions{}
			if options != nil {
				opts = *options
			}
			return strictServiceFallbackRun(ctx, t, opts)
		},
	}
}

func strictBootstrapCacheRun(ctx context.Context, t *harness.T, opts strictBootstrapOptions) error {
	endpoints := strictDeployedEndpoints(t.Feats, false)
	if len(endpoints) == 0 {
		return harness.NotApplicablef("19f.18a no deployed service endpoint is available")
	}
	for _, item := range endpoints {
		cache := &discovery.BootstrapCache{}
		first, err := strictRunDeployedBootstrapCached(ctx, t, item.kind, item.endpoint, opts.Transport, false, t.Client.Insecure(), cache)
		if err != nil {
			if strictRootFallbackUnavailable(err) {
				return harness.NotApplicablef("19f.18a %s deployed root fallback is not available", item.kind)
			}
			return fmt.Errorf("19f.18a %s initial deployed bootstrap: %w", item.kind, err)
		}
		second, err := strictRunDeployedBootstrapCached(ctx, t, item.kind, item.endpoint, opts.Transport, false, t.Client.Insecure(), cache)
		if err != nil {
			if strictRootFallbackUnavailable(err) {
				return harness.NotApplicablef("19f.18a %s deployed root fallback is not available", item.kind)
			}
			return fmt.Errorf("19f.18a %s cached deployed bootstrap: %w", item.kind, err)
		}
		if first.CacheHit || !second.CacheHit || second.CacheRefresh || first.Principal == "" || second.Principal == "" || first.Requests < 1 || second.Requests < 1 || first.ResolvedURL == "" || second.ResolvedURL != first.ResolvedURL {
			t.Errorf("19f.18a %s returned an inconsistent deployed cache result", item.kind)
			continue
		}
		t.Notef("19f.18a deployed %s cache-hit=true root-fallback=%t requests=%d principal=true", item.kind, first.RootFallback, first.Requests+second.Requests)
	}
	return nil
}

func strictBootstrapCacheCase(options *strictBootstrapOptions) harness.Case {
	return harness.Case{
		ID: "19f.18a-root-account-cache-refresh", Group: "strict-service-discovery", Kind: harness.Positive,
		RequiresFunc: func(features *discovery.Features) bool {
			return features.HasRealDNS && len(strictDeployedEndpoints(features, false)) != 0
		},
		SkipDetail: "real DNS service endpoints are not available",
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictBootstrapOptions{}
			if options != nil {
				opts = *options
			}
			return strictBootstrapCacheRun(ctx, t, opts)
		},
	}
}
