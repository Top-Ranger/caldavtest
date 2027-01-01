package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"caldavtest/internal/config"
)

type Request struct {
	Method             string
	Path               string
	Body               []byte
	Headers            map[string]string
	NoRedirect         bool
	SameOriginRedirect bool
	NoAuth             bool
	RawAuth            string
	// ContentLengthOverride, when non-nil, replaces the request
	// Content-Length, allowing deliberate mismatch/truncation probes.
	ContentLengthOverride *int64
	// HeaderAdds appends raw "Key: value" header lines (multiple values
	// for the same key allowed) after the Headers map is applied.
	HeaderAdds []string
	// NoThrottleRetry returns 429 responses to the caller instead of
	// waiting for Retry-After and retrying; used by probes that test
	// rate limiting itself.
	NoThrottleRetry     bool
	SuppressContentType bool
}

type Redirect struct {
	Status       int
	URL          *url.URL
	Location     string
	CacheControl []string
}

type Response struct {
	Status        int
	Headers       http.Header
	Body          []byte
	URL           *url.URL   `json:"-" xml:"-"`
	Redirects     []Redirect `json:"-" xml:"-"`
	digestError   string
	digestWarning string
	trailer       http.Header
}

func (r *Response) DigestError() string {
	if r == nil {
		return ""
	}
	return r.digestError
}

func (r *Response) DigestWarning() string {
	if r == nil {
		return ""
	}
	return r.digestWarning
}

type LoggedExchange struct {
	Request  Request
	Response Response
}

type ctxKey string

const noRedirectKey ctxKey = "no-redirect"
const sameOriginRedirectKey ctxKey = "same-origin-redirect"

type Client struct {
	base         string
	baseURL      *url.URL
	root         string
	insecure     bool
	http         *http.Client
	user         string
	pass         string
	scheme       string
	mu           sync.Mutex
	log          []LoggedExchange
	retries      int
	digestMu     sync.Mutex
	digest       *digestSession
	digestCnonce func() (string, error)
}

func New(cfg config.ClientConfig) (*Client, error) {
	return NewWithTransport(cfg, nil)
}

func NewWithTransport(cfg config.ClientConfig, tr *http.Transport) (*Client, error) {
	if cfg.Server == "" {
		return nil, fmt.Errorf("server URL is empty")
	}
	scheme := cfg.Auth
	if scheme == "" {
		scheme = "auto"
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	if tr == nil {
		tr = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.Insecure},
		}
	}
	baseURL, err := url.Parse(strings.TrimRight(cfg.Server, "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid server URL: %w", err)
	}
	root := *baseURL
	root.Path = ""
	root.RawPath = ""
	c := &Client{
		base:     baseURL.String(),
		baseURL:  baseURL,
		root:     root.String(),
		insecure: cfg.Insecure,
		user:     cfg.User,
		pass:     cfg.Password,
		scheme:   scheme,
		retries:  3,
	}
	c.http = &http.Client{
		Transport: tr,
		Timeout:   cfg.Timeout,
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.Context().Value(noRedirectKey) == true {
				return http.ErrUseLastResponse
			}
			if req.Context().Value(sameOriginRedirectKey) == true && len(via) != 0 {
				initial := via[0].URL
				if req.URL.User != nil || !strings.EqualFold(req.URL.Scheme, initial.Scheme) || !strings.EqualFold(req.URL.Host, initial.Host) {
					return http.ErrUseLastResponse
				}
			}
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			if req.Response != nil && len(via) != 0 {
				code := req.Response.StatusCode
				previous := via[len(via)-1]
				if (code == http.StatusMovedPermanently || code == http.StatusFound) &&
					req.Method == http.MethodGet && previous.Method != http.MethodGet &&
					previous.Method != http.MethodHead && previous.Method != http.MethodPost &&
					previous.GetBody != nil {
					req.Method = previous.Method
					req.Body, _ = previous.GetBody()
					req.ContentLength = previous.ContentLength
					req.GetBody = previous.GetBody
					if contentType := previous.Header.Get("Content-Type"); contentType != "" {
						req.Header.Set("Content-Type", contentType)
					}
				}
			}
			return nil
		},
	}
	return c, nil
}

// normalizePath makes a request path absolute: relative paths get a leading
// slash, absolute URLs are kept as-is, and the OPTIONS "*" form is preserved.
func normalizePath(p string) string {
	if p == "*" || strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

func (c *Client) DoOnce(ctx context.Context, req Request) (*Response, error) {
	req.Path = normalizePath(req.Path)
	resp, err := c.doOnce(ctx, req)
	if err == nil {
		c.mu.Lock()
		c.log = append(c.log, LoggedExchange{Request: req, Response: *resp})
		c.mu.Unlock()
	}
	return resp, err
}

func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	req.Path = normalizePath(req.Path)
	var lastErr error
	throttled := 0
	for attempt := 0; attempt <= c.retries; attempt++ {
		resp, err := c.doOnce(ctx, req)
		if err == nil {
			c.mu.Lock()
			c.log = append(c.log, LoggedExchange{Request: req, Response: *resp})
			c.mu.Unlock()
			if resp.Status == 429 && !req.NoThrottleRetry && throttled < maxThrottleRetries {
				if wait, ok := retryAfter(resp.Headers.Get("Retry-After"), time.Now()); ok && wait <= maxThrottleWait {
					throttled++
					attempt--
					select {
					case <-time.After(wait):
						continue
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
			}
			// Every status except 503 is returned to the caller so that
			// negative tests can assert on 4xx/5xx responses (RFC 9110:
			// the status code is the result, not a transport error).
			// 503 is treated as transient and retried.
			if resp.Status != 503 {
				return resp, nil
			}
			lastErr = fmt.Errorf("status %d", resp.Status)
		} else {
			lastErr = err
		}
		if attempt < c.retries {
			time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
		}
	}
	return nil, lastErr
}

const (
	maxThrottleRetries = 5
	maxThrottleWait    = 90 * time.Second
)

func retryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs)*time.Second + 250*time.Millisecond, true
	}
	if at, err := http.ParseTime(v); err == nil {
		d := at.Sub(now)
		if d < 0 {
			d = 0
		}
		return d + 250*time.Millisecond, true
	}
	return 0, false
}

func (c *Client) User() string {
	return c.user
}

func setEscapedPath(u *url.URL, escaped string) {
	if decoded, err := url.PathUnescape(escaped); err == nil {
		u.Path = decoded
		u.RawPath = escaped
		return
	}
	u.Path = escaped
	u.RawPath = ""
}

func (c *Client) requestURI(path string) string {
	if u, err := url.Parse(path); err == nil && u.IsAbs() {
		uri := u.RequestURI()
		if uri == "" {
			uri = "/"
		}
		return uri
	}
	u := *c.baseURL
	bp := strings.TrimSuffix(u.Path, "/")
	if bp != "" && (path == bp || strings.HasPrefix(path, bp+"/")) {
		setEscapedPath(&u, path)
	} else {
		setEscapedPath(&u, bp+path)
	}
	uri := u.RequestURI()
	if uri == "" {
		uri = "/"
	}
	return uri
}

func (c *Client) requestOrigin(path string) string {
	if u, err := url.Parse(path); err == nil && u.IsAbs() {
		return u.Scheme + "://" + u.Host
	}
	return c.baseURL.Scheme + "://" + c.baseURL.Host
}

func (c *Client) doOnce(ctx context.Context, req Request) (*Response, error) {
	authorization := c.preemptiveDigestAuthorization(req)
	resp, err := c.send(ctx, req, authorization.header)
	if err != nil {
		return nil, err
	}
	staleRetries := 0
	for {
		if resp.Status != 401 || !c.digestRequestEnabled(req) {
			if resp.Status != 401 {
				c.validateDigestAuthenticationInfo(resp, authorization)
				c.recordDigestNextNonce(resp, authorization)
			}
			return resp, nil
		}
		challenge, ok := selectDigestChallenge(resp.Headers.Values("WWW-Authenticate"))
		if !ok {
			c.invalidateDigestAuthorization(authorization)
			return resp, nil
		}
		if authorization.header != "" {
			if staleRetries >= 1 {
				c.invalidateDigestAuthorization(authorization)
				return resp, nil
			}
			staleRetries++
		}
		retry, ok := c.retryDigestAuthorization(req, challenge, authorization)
		if !ok {
			c.invalidateDigestAuthorization(authorization)
			return resp, nil
		}
		resp2, err2 := c.send(ctx, req, retry.header)
		if err2 != nil {
			return resp, nil
		}
		authorization = retry
		resp = resp2
	}
}

func clientRedirects(response *http.Response) []Redirect {
	var redirects []Redirect
	for previous := response.Request.Response; previous != nil; previous = previous.Request.Response {
		if previous.Request == nil {
			break
		}
		responseURL := *previous.Request.URL
		responseURL.User = nil
		redirect := Redirect{
			Status: previous.StatusCode, URL: &responseURL, Location: previous.Header.Get("Location"),
			CacheControl: append([]string(nil), previous.Header.Values("Cache-Control")...),
		}
		redirects = append([]Redirect{redirect}, redirects...)
	}
	return redirects
}

func (c *Client) send(ctx context.Context, req Request, authHeader string) (*Response, error) {
	if req.NoRedirect {
		ctx = context.WithValue(ctx, noRedirectKey, true)
	}
	if req.SameOriginRedirect {
		ctx = context.WithValue(ctx, sameOriginRedirectKey, true)
	}
	url := req.Path
	if url == "*" {
		url = c.base + "/"
	} else if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		// Absolute server paths (RFC 4918 hrefs) already carry the base path
		// of a subpath deployment; only prepend the base path when the
		// request path does not already include it.
		u := *c.baseURL
		bp := strings.TrimSuffix(u.Path, "/")
		if bp != "" && (url == bp || strings.HasPrefix(url, bp+"/")) {
			setEscapedPath(&u, url)
		} else {
			setEscapedPath(&u, bp+url)
		}
		url = u.String()
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, url, bytes.NewReader(req.Body))
	if err != nil {
		return nil, err
	}
	if req.Path == "*" {
		httpReq.URL.Opaque = "*"
		httpReq.URL.Path = ""
	}
	if req.ContentLengthOverride != nil {
		httpReq.ContentLength = *req.ContentLengthOverride
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	for _, line := range req.HeaderAdds {
		kv := strings.SplitN(line, ":", 2)
		if len(kv) == 2 {
			httpReq.Header.Add(strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1]))
		}
	}
	if req.Body != nil && !req.SuppressContentType && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", "application/xml; charset=utf-8")
	}
	if req.NoAuth {
		// send no Authorization header at all
	} else if req.RawAuth != "" {
		httpReq.Header.Set("Authorization", req.RawAuth)
	} else if authHeader != "" {
		httpReq.Header.Set("Authorization", authHeader)
	} else {
		authHeader = "Basic " + base64.StdEncoding.EncodeToString([]byte(c.user+":"+c.pass))
		httpReq.Header.Set("Authorization", authHeader)
	}
	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, err
	}
	responseURL := *httpResp.Request.URL
	responseURL.User = nil
	return &Response{Status: httpResp.StatusCode, Headers: httpResp.Header, Body: body, URL: &responseURL, Redirects: clientRedirects(httpResp), trailer: httpResp.Trailer}, nil
}

func (c *Client) Credentials() (user, pass string) {
	return c.user, c.pass
}

func (c *Client) Base() string {
	return c.base
}

// Root returns the scheme://host[:port] of the server, without any base path.
func (c *Client) Root() string {
	return c.root
}

// Insecure reports whether TLS verification is disabled for this client.
func (c *Client) Insecure() bool {
	return c.insecure
}

func (c *Client) Log() []LoggedExchange {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]LoggedExchange, len(c.log))
	copy(out, c.log)
	return out
}
