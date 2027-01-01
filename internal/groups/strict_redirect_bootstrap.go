package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictRedirectBootstrapCaseID = "19f.4-redirect-bootstrapping"

func strictRedirectSameOrigin(left, right *url.URL) bool {
	return left != nil && right != nil && strings.EqualFold(left.Scheme, right.Scheme) && strings.EqualFold(left.Host, right.Host)
}

func strictRedirectSafeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String()
}

func strictRedirectEndpoint(t *harness.T, kind discovery.ServiceKind) (discovery.ServiceEndpoint, *url.URL, error) {
	root, err := url.Parse(t.Client.Root())
	if err != nil || root.Hostname() == "" || root.User != nil || root.Scheme != "http" && root.Scheme != "https" {
		return discovery.ServiceEndpoint{}, nil, fmt.Errorf("invalid configured service origin")
	}
	port := 80
	if root.Scheme == "https" {
		port = 443
	}
	if root.Port() != "" {
		parsed, err := strconv.Atoi(root.Port())
		if err != nil || parsed < 1 || parsed > 65535 {
			return discovery.ServiceEndpoint{}, nil, fmt.Errorf("invalid configured service port")
		}
		port = parsed
	}
	origin := *root
	origin.Path = ""
	origin.RawPath = ""
	origin.RawQuery = ""
	origin.Fragment = ""
	return discovery.ServiceEndpoint{
		Kind: kind, Scheme: root.Scheme, Target: root.Hostname(), Port: uint16(port), URL: origin.String(),
	}, root, nil
}

func strictRedirectCacheNotes(t *harness.T, label string, redirects []client.Redirect) {
	for index, redirect := range redirects {
		if len(redirect.CacheControl) == 0 {
			t.Notef("SHOULD: %s redirect %d omitted Cache-Control", label, index+1)
			continue
		}
		t.Notef("%s redirect %d declared Cache-Control: %s", label, index+1, strings.Join(redirect.CacheControl, ", "))
	}
}

func strictRedirectStoppedReduced(root *url.URL, status int, responseURL, location string) (bool, error) {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return false, fmt.Errorf("unsupported redirect HTTP %d", status)
	}
	location = strings.TrimSpace(location)
	base, err := url.Parse(responseURL)
	if location == "" || err != nil {
		return false, fmt.Errorf("redirect HTTP %d omitted a valid Location", status)
	}
	reference, err := url.Parse(location)
	if err != nil {
		return false, fmt.Errorf("redirect HTTP %d has an invalid Location", status)
	}
	target := base.ResolveReference(reference)
	if target.Host == "" || target.Scheme != "http" && target.Scheme != "https" {
		return false, fmt.Errorf("redirect HTTP %d does not resolve to HTTP(S)", status)
	}
	if target.User != nil || !strictRedirectSameOrigin(root, target) {
		return true, nil
	}
	return false, fmt.Errorf("same-origin redirect HTTP %d was not followed", status)
}

func strictRedirectBootstrapAddress(t *harness.T, root *url.URL) string {
	user, _ := t.Client.Credentials()
	return strictDeployedHTTPAddress(user, root.Host, root.Scheme)
}

func strictRedirectBootstrapOptions(t *harness.T, endpoint discovery.ServiceEndpoint, initialURL string, transport *http.Transport, cache *discovery.BootstrapCache) discovery.BootstrapOptions {
	return discovery.BootstrapOptions{
		Endpoint: &endpoint, InitialURL: initialURL, Transport: transport, Insecure: t.Client.Insecure(),
		Timeout: 30 * time.Second, Cache: cache, SameOriginRedirect: true,
	}
}

func strictRedirectBootstrapRun(ctx context.Context, t *harness.T, opts strictBootstrapOptions) error {
	root, err := url.Parse(t.Client.Root())
	if err != nil {
		return err
	}
	_, password := t.Client.Credentials()
	address := strictRedirectBootstrapAddress(t, root)
	full := 0
	reduced := 0
	for _, service := range []struct {
		kind    discovery.ServiceKind
		enabled bool
		token   string
	}{
		{kind: discovery.ServiceCalDAV, enabled: t.Feats.HasCalendar, token: "calendar-access"},
		{kind: discovery.ServiceCardDAV, enabled: t.Feats.HasAddressbook, token: "addressbook"},
	} {
		if !service.enabled {
			continue
		}
		label := "19f.4 " + string(service.kind)
		endpoint, _, err := strictRedirectEndpoint(t, service.kind)
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		initialURL := strings.TrimSuffix(t.Client.Root(), "/") + "/.well-known/" + string(service.kind)
		cache := &discovery.BootstrapCache{}
		first, err := discovery.BootstrapService(ctx, service.kind, address, password, endpoint.Scheme == "http", strictRedirectBootstrapOptions(t, endpoint, initialURL, opts.Transport, cache))
		if err != nil {
			var httpErr *discovery.BootstrapHTTPError
			if errors.As(err, &httpErr) && httpErr.Status >= 300 && httpErr.Status < 400 {
				strictRedirectCacheNotes(t, label, httpErr.Redirects)
				strictRedirectCacheNotes(t, label, []client.Redirect{{Status: httpErr.Status, Location: httpErr.Location, CacheControl: httpErr.CacheControl}})
				stopReduced, stopErr := strictRedirectStoppedReduced(root, httpErr.Status, httpErr.ResponseURL, httpErr.Location)
				if stopErr != nil {
					t.Errorf("%s: %v", label, stopErr)
					continue
				}
				if stopReduced {
					t.Notef("%s redirect left the configured origin; target was not dereferenced", label)
					reduced++
					continue
				}
			}
			return fmt.Errorf("%s bootstrap: %w", label, err)
		}
		strictRedirectCacheNotes(t, label, first.Redirects)
		resolved, resolveErr := url.Parse(first.ResolvedURL)
		if resolveErr != nil || !strictRedirectSameOrigin(root, resolved) {
			t.Errorf("%s resolved URL %q left the configured origin", label, strictRedirectSafeURL(first.ResolvedURL))
			continue
		}
		if len(first.Redirects) == 0 || strictHrefPath(first.ResolvedURL) == strictHrefPath(initialURL) {
			t.Errorf("%s service endpoint remained at the well-known URI instead of redirecting", label)
			continue
		}
		principal, principalErr := url.Parse(first.Principal)
		if principalErr != nil || principal.Host == "" || principal.Scheme != "http" && principal.Scheme != "https" || principal.User != nil {
			t.Errorf("%s returned an invalid principal URL", label)
			continue
		}
		if !strictRedirectSameOrigin(root, principal) {
			t.Notef("%s principal URL is cross-origin and was not dereferenced", label)
		}
		second, err := discovery.BootstrapService(ctx, service.kind, address, password, endpoint.Scheme == "http", strictRedirectBootstrapOptions(t, endpoint, initialURL, opts.Transport, cache))
		if err != nil {
			return fmt.Errorf("%s cached bootstrap: %w", label, err)
		}
		resolvedMismatch := second.ResolvedURL != first.ResolvedURL
		if resolved.RawQuery != "" {
			resolvedMismatch = strictRedirectSafeURL(second.ResolvedURL) != strictRedirectSafeURL(first.ResolvedURL)
		}
		cacheMismatch := !second.CacheHit || second.CacheRefresh || resolvedMismatch || second.Principal != first.Principal || second.UserIdentifier != first.UserIdentifier
		if resolved.RawQuery == "" {
			cacheMismatch = cacheMismatch || second.InitialURL != first.ResolvedURL || len(second.Redirects) != 0
		} else {
			cacheMismatch = cacheMismatch || second.InitialURL != first.InitialURL || len(second.Redirects) != len(first.Redirects)
		}
		if cacheMismatch {
			t.Errorf("%s account cache did not reuse the final service identity and URL", label)
			continue
		}
		if resolved.RawQuery != "" {
			t.Notef("%s query-bearing final URL was rediscovered instead of reused", label)
		}
		options, err := t.Client.Do(ctx, client.Request{Method: "OPTIONS", Path: first.ResolvedURL, SameOriginRedirect: true})
		if err != nil {
			return fmt.Errorf("%s final OPTIONS: %w", label, err)
		}
		strictRedirectCacheNotes(t, label+" OPTIONS", options.Redirects)
		if options.Status >= 300 && options.Status < 400 {
			responseURL := ""
			if options.URL != nil {
				responseURL = options.URL.String()
			}
			stopReduced, stopErr := strictRedirectStoppedReduced(root, options.Status, responseURL, options.Headers.Get("Location"))
			if stopErr != nil {
				t.Errorf("%s final OPTIONS: %v", label, stopErr)
				continue
			}
			if stopReduced {
				t.Notef("%s final OPTIONS redirect left the configured origin; target was not dereferenced", label)
				reduced++
				continue
			}
		}
		if options.Status < 200 || options.Status >= 300 {
			t.Errorf("%s final OPTIONS returned HTTP %d", label, options.Status)
			continue
		}
		if !strictHeaderToken(options.Headers, "DAV", service.token) {
			t.Notef("%s final endpoint omitted DAV token %s; account discovery can continue on the principal", label, service.token)
		}
		for _, token := range davTokens(options.Headers) {
			if !tokenRe.MatchString(token) {
				t.Errorf("%s final endpoint returned malformed DAV token %q", label, token)
				continue
			}
		}
		full++
		t.Notef("%s redirects=%d cache-hit=true requests=%d principal=true dav=%s resolved=%s", label, len(first.Redirects), first.Requests+second.Requests, service.token, strictRedirectSafeURL(first.ResolvedURL))
	}
	if full == 0 && reduced != 0 {
		return harness.NotApplicablef("19f.4 no same-origin redirect bootstrap completed; %d reduced", reduced)
	}
	return nil
}

func strictRedirectBootstrapCase(options *strictBootstrapOptions) harness.Case {
	return harness.Case{
		ID: strictRedirectBootstrapCaseID, Group: "strict-service-discovery", Kind: harness.Positive,
		RequiresFunc: func(features *discovery.Features) bool {
			return features.HasCalendar || features.HasAddressbook
		},
		SkipDetail: "no CalDAV or CardDAV service advertised",
		Run: func(ctx context.Context, t *harness.T) error {
			opts := strictBootstrapOptions{}
			if options != nil {
				opts = *options
			}
			return strictRedirectBootstrapRun(ctx, t, opts)
		},
	}
}
