package discovery

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
)

type BootstrapResult struct {
	Endpoint        ServiceEndpoint
	Domain          string
	InitialURL      string `json:"-" xml:"-"`
	ResolvedURL     string `json:"-" xml:"-"`
	UserIdentifier  string
	Principal       string `json:"-" xml:"-"`
	Attempts        int
	Requests        int
	PathFallback    bool
	RootFallback    bool
	CacheHit        bool
	CacheRefresh    bool
	Redirects       []client.Redirect `json:"-" xml:"-"`
	cacheInitialURL string
}

type BootstrapProbe func(ctx context.Context, cl *client.Client, request client.Request) (*client.Response, error)

type BootstrapOptions struct {
	Resolver           DNSResolver
	Random             func(int) int
	Transport          *http.Transport
	Endpoint           *ServiceEndpoint
	InitialURL         string
	Insecure           bool
	Timeout            time.Duration
	Probe              BootstrapProbe
	Cache              *BootstrapCache
	SameOriginRedirect bool
}

type BootstrapHTTPError struct {
	Status       int
	URL          string
	ResponseURL  string
	Location     string
	CacheControl []string
	Requests     int
	Redirects    []client.Redirect
}

func (e *BootstrapHTTPError) Error() string {
	return fmt.Sprintf("bootstrap PROPFIND returned HTTP %d", e.Status)
}

type BootstrapTransportError struct {
	Err error
}

func (e *BootstrapTransportError) Error() string {
	return e.Err.Error()
}

func (e *BootstrapTransportError) Unwrap() error {
	return e.Err
}

func ServiceUserIdentifiers(address string) (string, []string, error) {
	address = strings.TrimSpace(address)
	lower := strings.ToLower(address)
	if strings.HasPrefix(lower, "mailto:") {
		mailbox := strings.SplitN(address[len("mailto:"):], "?", 2)[0]
		decoded, err := url.PathUnescape(mailbox)
		if err != nil {
			return "", nil, fmt.Errorf("invalid mailto mailbox")
		}
		return serviceMailboxIdentifiers(decoded)
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		parsed, err := url.Parse(address)
		if err != nil || parsed.User == nil {
			return "", nil, fmt.Errorf("invalid HTTP service address")
		}
		identifier := parsed.User.Username()
		domain := parsed.Hostname()
		if identifier == "" || domain == "" {
			return "", nil, fmt.Errorf("invalid HTTP service identity")
		}
		return domain, []string{identifier}, nil
	}
	if strings.Contains(address, "://") {
		return "", nil, fmt.Errorf("unsupported service address scheme")
	}
	return serviceMailboxIdentifiers(address)
}

func serviceMailboxIdentifiers(mailbox string) (string, []string, error) {
	at := strings.LastIndex(mailbox, "@")
	if at <= 0 || at == len(mailbox)-1 {
		return "", nil, fmt.Errorf("invalid service mailbox")
	}
	local := mailbox[:at]
	domain := mailbox[at+1:]
	if strings.ContainsAny(domain, " \t\r\n/@") {
		return "", nil, fmt.Errorf("invalid service domain")
	}
	return domain, []string{mailbox, local}, nil
}

func ServiceInitialPath(endpoint ServiceEndpoint) string {
	if endpoint.PathFound {
		return endpoint.Path
	}
	return "/.well-known/" + string(endpoint.Kind)
}

func bootstrapServiceSingle(ctx context.Context, kind ServiceKind, address, password string, allowInsecure bool, opts BootstrapOptions) (BootstrapResult, error) {
	var zero BootstrapResult
	domain, identifiers, err := ServiceUserIdentifiers(address)
	if err != nil {
		return zero, err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(address)), "https://") {
		allowInsecure = false
	}
	endpoint := ServiceEndpoint{}
	if opts.Endpoint != nil {
		endpoint = *opts.Endpoint
		if endpoint.Kind != kind {
			return zero, fmt.Errorf("service endpoint kind mismatch")
		}
	} else {
		endpoint, err = DiscoverService(ctx, opts.Resolver, kind, domain, allowInsecure, opts.Random)
		if err != nil {
			return zero, err
		}
	}
	initialURL, err := serviceBootstrapInitialURL(endpoint, opts.InitialURL)
	if err != nil {
		return zero, err
	}
	transport := opts.Transport
	if transport == nil {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	if endpoint.Scheme == "https" {
		if opts.Insecure {
			config := &tls.Config{}
			if transport.TLSClientConfig != nil {
				config = transport.TLSClientConfig.Clone()
			}
			config.ServerName = strings.TrimSuffix(endpoint.Target, ".")
			config.InsecureSkipVerify = true
			transport.TLSClientConfig = config
		} else if err := configureServiceTLS(transport, endpoint, domain); err != nil {
			return zero, err
		}
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	probe := opts.Probe
	if probe == nil {
		probe = func(ctx context.Context, cl *client.Client, request client.Request) (*client.Response, error) {
			return cl.Do(ctx, request)
		}
	}
	for index, identifier := range identifiers {
		cl, err := client.NewWithTransport(config.ClientConfig{
			Server: initialURL, User: identifier, Password: password, Auth: "auto", Timeout: timeout,
		}, transport)
		if err != nil {
			return zero, err
		}
		request := client.Request{
			Method: "PROPFIND", Path: initialURL,
			Body:    dav.PropfindBody(false, "<D:current-user-principal/>"),
			Headers: map[string]string{"Depth": "0"}, SameOriginRedirect: opts.SameOriginRedirect,
		}
		response, err := probe(ctx, cl, request)
		if err != nil {
			return zero, &BootstrapTransportError{Err: err}
		}
		responseURL := ""
		if response.URL != nil {
			responseURL = response.URL.String()
		}
		requests := 1
		if opts.SameOriginRedirect {
			requests += len(response.Redirects)
		}
		if response.Status != http.StatusMultiStatus {
			return zero, &BootstrapHTTPError{
				Status: response.Status, URL: request.Path, ResponseURL: responseURL, Location: response.Headers.Get("Location"),
				CacheControl: append([]string(nil), response.Headers.Values("Cache-Control")...), Requests: requests, Redirects: response.Redirects,
			}
		}
		principal, err := serviceBootstrapPrincipal(response)
		if err != nil {
			return zero, err
		}
		resolvedURL := initialURL
		if opts.SameOriginRedirect && response.URL != nil {
			resolved := *response.URL
			resolved.User = nil
			resolved.Fragment = ""
			resolvedURL = resolved.String()
		}
		return BootstrapResult{
			Endpoint: endpoint, Domain: domain, InitialURL: initialURL, ResolvedURL: resolvedURL,
			UserIdentifier: identifier, Principal: principal, Attempts: index + 1, Requests: requests, Redirects: response.Redirects,
		}, nil
	}
	return zero, fmt.Errorf("no service identifiers available")
}

func serviceOriginURL(endpoint ServiceEndpoint) (string, error) {
	parsed, err := url.Parse(endpoint.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid service endpoint")
	}
	parsed.User = nil
	parsed.Path = ""
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func serviceInitialURL(endpoint ServiceEndpoint) (string, error) {
	origin, err := serviceOriginURL(endpoint)
	if err != nil {
		return "", err
	}
	return origin + ServiceInitialPath(endpoint), nil
}

func serviceBootstrapInitialURL(endpoint ServiceEndpoint, override string) (string, error) {
	if override == "" {
		return serviceInitialURL(endpoint)
	}
	origin, err := serviceOriginURL(endpoint)
	if err != nil {
		return "", err
	}
	base, err := url.Parse(origin)
	if err != nil {
		return "", fmt.Errorf("invalid service endpoint")
	}
	candidate, err := url.Parse(override)
	if err != nil || candidate.Scheme != base.Scheme || candidate.Host != base.Host || candidate.User != nil || candidate.RawQuery != "" || candidate.Fragment != "" || !strings.HasPrefix(candidate.Path, "/") {
		return "", fmt.Errorf("bootstrap fallback leaves the service origin")
	}
	return override, nil
}

func serviceBootstrapPrincipal(response *client.Response) (string, error) {
	if response.URL == nil {
		return "", fmt.Errorf("bootstrap response has no final URL")
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return "", fmt.Errorf("invalid bootstrap multistatus: %w", err)
	}
	for _, item := range multistatus.Responses {
		prop := item.Prop()
		if prop == nil || prop.CurrentUserPrincipal.Href == "" {
			continue
		}
		principal, err := response.URL.Parse(prop.CurrentUserPrincipal.Href)
		if err != nil {
			return "", fmt.Errorf("invalid principal URL")
		}
		principal.User = nil
		principal.Fragment = ""
		return principal.String(), nil
	}
	return "", fmt.Errorf("bootstrap response has no current-user-principal")
}
