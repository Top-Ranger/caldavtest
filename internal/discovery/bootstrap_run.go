package discovery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"caldavtest/internal/client"
)

type BootstrapCache struct {
	mu      sync.Mutex
	entries map[string]BootstrapResult
}

func bootstrapCacheKey(kind ServiceKind, domain string, identifiers []string) string {
	return string(kind) + "\x00" + domain + "\x00" + strings.Join(identifiers, "\x00")
}

func (c *BootstrapCache) load(key string) (BootstrapResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, ok := c.entries[key]
	return result, ok
}

func (c *BootstrapCache) store(key string, result BootstrapResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]BootstrapResult{}
	}
	result.CacheHit = false
	result.CacheRefresh = false
	if result.cacheInitialURL == "" {
		result.cacheInitialURL = result.InitialURL
	}
	c.entries[key] = result
}

func (c *BootstrapCache) invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

func BootstrapService(ctx context.Context, kind ServiceKind, address, password string, allowInsecure bool, opts BootstrapOptions) (BootstrapResult, error) {
	var zero BootstrapResult
	domain, identifiers, err := ServiceUserIdentifiers(address)
	if err != nil {
		return zero, err
	}
	explicitHTTPS := strings.HasPrefix(strings.ToLower(strings.TrimSpace(address)), "https://")
	plainAllowed := allowInsecure && !explicitHTTPS
	if explicitHTTPS {
		allowInsecure = false
	}
	key := bootstrapCacheKey(kind, domain, identifiers)
	if opts.Cache != nil {
		if cached, ok := opts.Cache.load(key); ok {
			cachedOpts := opts
			cachedOpts.Cache = nil
			cachedOpts.Endpoint = &cached.Endpoint
			cachedInitialURL := cached.ResolvedURL
			if _, err := serviceBootstrapInitialURL(cached.Endpoint, cachedInitialURL); err != nil {
				cachedInitialURL = cached.cacheInitialURL
			}
			if cachedInitialURL == "" {
				cachedInitialURL = cached.InitialURL
			}
			cachedOpts.InitialURL = cachedInitialURL
			result, err := bootstrapEndpointAttempts(ctx, kind, domain, password, bootstrapCachedIdentifiers(identifiers, cached.UserIdentifier), cached.Endpoint, cachedOpts)
			if err == nil {
				result.CacheHit = true
				result.cacheInitialURL = cached.cacheInitialURL
				if result.cacheInitialURL == "" {
					result.cacheInitialURL = cached.InitialURL
				}
				opts.Cache.store(key, result)
				return result, nil
			}
			if !bootstrapRefreshableError(err) {
				return zero, err
			}
			opts.Cache.invalidate(key)
			opts.Endpoint = nil
			opts.InitialURL = ""
			result, err = bootstrapDiscoveredAttempts(ctx, kind, domain, password, identifiers, allowInsecure, plainAllowed, explicitHTTPS, opts)
			if err == nil {
				result.CacheRefresh = true
				opts.Cache.store(key, result)
			}
			return result, err
		}
	}
	result, err := bootstrapDiscoveredAttempts(ctx, kind, domain, password, identifiers, allowInsecure, plainAllowed, explicitHTTPS, opts)
	if err == nil && opts.Cache != nil {
		opts.Cache.store(key, result)
	}
	return result, err
}

func bootstrapRefreshableError(err error) bool {
	var transportErr *BootstrapTransportError
	var httpErr *BootstrapHTTPError
	return errors.As(err, &transportErr) || errors.As(err, &httpErr)
}

func bootstrapCachedIdentifiers(identifiers []string, cached string) []string {
	if cached == "" {
		return append([]string(nil), identifiers...)
	}
	result := []string{cached}
	for _, identifier := range identifiers {
		if identifier != cached {
			result = append(result, identifier)
		}
	}
	return result
}

func bootstrapDiscoveredAttempts(ctx context.Context, kind ServiceKind, domain, password string, identifiers []string, allowInsecure, plainAllowed, explicitHTTPS bool, opts BootstrapOptions) (BootstrapResult, error) {
	var zero BootstrapResult
	if opts.Endpoint != nil {
		return bootstrapEndpointAttempts(ctx, kind, domain, password, identifiers, *opts.Endpoint, opts)
	}
	endpoint, err := DiscoverService(ctx, opts.Resolver, kind, domain, allowInsecure, opts.Random)
	if err == nil {
		return bootstrapEndpointAttempts(ctx, kind, domain, password, identifiers, endpoint, opts)
	}
	if !errors.Is(err, ErrNoServiceRecords) || explicitHTTPS {
		return zero, err
	}
	secure, secureErr := serviceWellKnownEndpoint(kind, domain, "https")
	if secureErr != nil {
		return zero, secureErr
	}
	candidates := []ServiceEndpoint{secure}
	if plainAllowed {
		plain, plainErr := serviceWellKnownEndpoint(kind, domain, "http")
		if plainErr != nil {
			return zero, plainErr
		}
		candidates = append(candidates, plain)
	}
	var lastErr error
	for _, candidate := range candidates {
		result, attemptErr := bootstrapEndpointAttempts(ctx, kind, domain, password, identifiers, candidate, opts)
		if attemptErr == nil {
			return result, nil
		}
		lastErr = attemptErr
		var transportErr *BootstrapTransportError
		if !errors.As(attemptErr, &transportErr) {
			return zero, attemptErr
		}
	}
	if lastErr != nil {
		return zero, lastErr
	}
	return zero, err
}

func bootstrapEndpointAttempts(ctx context.Context, kind ServiceKind, domain, password string, identifiers []string, endpoint ServiceEndpoint, opts BootstrapOptions) (BootstrapResult, error) {
	var zero BootstrapResult
	initialURL, err := serviceBootstrapInitialURL(endpoint, opts.InitialURL)
	if err != nil {
		return zero, err
	}
	wellKnownEndpoint := endpoint
	wellKnownEndpoint.Path = ""
	wellKnownEndpoint.PathFound = false
	wellKnownURL, err := serviceInitialURL(wellKnownEndpoint)
	if err != nil {
		return zero, err
	}
	origin, err := serviceOriginURL(endpoint)
	if err != nil {
		return zero, err
	}
	rootURL := origin + "/"
	requests := 0
	var redirects []client.Redirect
	for index, identifier := range identifiers {
		currentURL := initialURL
		pathFallback := false
		rootFallback := false
		for {
			singleOpts := opts
			singleOpts.Cache = nil
			singleOpts.Endpoint = &endpoint
			singleOpts.InitialURL = currentURL
			result, err := bootstrapServiceSingle(ctx, kind, serviceSingleIdentifierAddress(identifier, domain), password, false, singleOpts)
			if err == nil {
				requests += result.Requests
				result.InitialURL = initialURL
				result.Redirects = append(redirects, result.Redirects...)
				result.Attempts = index + 1
				result.Requests = requests
				result.PathFallback = pathFallback
				result.RootFallback = rootFallback
				return result, nil
			}
			var httpErr *BootstrapHTTPError
			if errors.As(err, &httpErr) {
				requestCount := httpErr.Requests
				if requestCount < 1 {
					requestCount = 1
				}
				requests += requestCount
				redirects = append(redirects, httpErr.Redirects...)
			} else {
				return zero, err
			}
			if httpErr.Status == http.StatusUnauthorized {
				if index+1 < len(identifiers) {
					break
				}
				return zero, fmt.Errorf("authentication failed for all service identifiers: %w", httpErr)
			}
			if httpErr.Status == http.StatusForbidden {
				return zero, err
			}
			nextURL, nextPathFallback, nextRootFallback := serviceNextFallback(endpoint, initialURL, currentURL, wellKnownURL, rootURL, httpErr.Status, pathFallback, rootFallback)
			if nextURL == "" {
				return zero, err
			}
			pathFallback = nextPathFallback
			rootFallback = nextRootFallback
			currentURL = nextURL
		}
	}
	return zero, fmt.Errorf("no service identifiers available")
}

func serviceSingleIdentifierAddress(identifier, domain string) string {
	host := domain
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return (&url.URL{Scheme: "http", User: url.User(identifier), Host: host}).String()
}

func serviceNextFallback(endpoint ServiceEndpoint, initialURL, currentURL, wellKnownURL, rootURL string, status int, pathFallback, rootFallback bool) (string, bool, bool) {
	if endpoint.PathFound && !pathFallback && currentURL == initialURL && initialURL != wellKnownURL && status >= 400 {
		return wellKnownURL, true, rootFallback
	}
	if status == http.StatusNotFound && !rootFallback && currentURL != rootURL {
		return rootURL, pathFallback, true
	}
	return "", pathFallback, rootFallback
}
