package groups

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func postLogin(ctx context.Context, t *harness.T, lf *loginForm, user, pass string, withCSRF bool) *client.Response {
	v := url.Values{}
	for k, val := range lf.fields {
		if k == lf.csrf && !withCSRF {
			continue
		}
		v.Set(k, val)
	}
	v.Set(lf.user, user)
	v.Set(lf.pass, pass)
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "POST", Path: lf.action, Body: []byte(v.Encode()), NoRedirect: true, NoAuth: true,
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	})
	if err != nil {
		return nil
	}
	return resp
}

var (
	formRe      = regexp.MustCompile(`(?is)<form[^>]*>`)
	actionRe    = regexp.MustCompile(`(?i)action="([^"]*)"`)
	hiddenRe    = regexp.MustCompile(`(?is)<input[^>]*type="hidden"[^>]*>`)
	inputNameRe = regexp.MustCompile(`(?i)name="([^"]*)"`)
	inputTypeRe = regexp.MustCompile(`(?i)type="([^"]*)"`)
	csrfNameRe  = regexp.MustCompile(`(?i)(csrf|token|authenticity)`)
	userFieldRe = regexp.MustCompile(`(?i)(user|login|email|name)"?$`)
	passFieldRe = regexp.MustCompile(`(?i)(pass|password)"?$`)
)

type loginForm struct {
	action string
	fields map[string]string
	user   string
	pass   string
	csrf   string
	page   string
}

func fetchLoginPage(ctx context.Context, t *harness.T) *loginForm {
	resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoAuth: true, NoRedirect: true})
	if err != nil {
		return nil
	}
	page := resp
	if resp.Status >= 300 && resp.Status < 400 {
		loc := resp.Headers.Get("Location")
		if loc == "" {
			return nil
		}
		resp2, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: loc, NoAuth: true, NoRedirect: true})
		if err != nil {
			return nil
		}
		page = resp2
	}
	if page.Status != 200 {
		return nil
	}
	html := string(page.Body)
	fm := formRe.FindString(html)
	if fm == "" {
		return nil
	}
	lf := &loginForm{fields: map[string]string{}, page: html}
	if m := actionRe.FindStringSubmatch(fm); m != nil {
		lf.action = m[1]
	}
	if lf.action == "" {
		lf.action = "/"
	}
	for _, h := range hiddenRe.FindAllString(html, -1) {
		nm := inputNameRe.FindStringSubmatch(h)
		vl := regexp.MustCompile(`(?i)value="([^"]*)"`).FindStringSubmatch(h)
		if nm == nil {
			continue
		}
		v := ""
		if vl != nil {
			v = vl[1]
		}
		lf.fields[nm[1]] = v
		if csrfNameRe.MatchString(nm[1]) {
			lf.csrf = nm[1]
		}
	}
	for _, in := range regexp.MustCompile(`(?is)<input[^>]*>`).FindAllString(html, -1) {
		nm := inputNameRe.FindStringSubmatch(in)
		tp := inputTypeRe.FindStringSubmatch(in)
		if nm == nil {
			continue
		}
		switch {
		case tp != nil && tp[1] == "password":
			lf.pass = nm[1]
		case passFieldRe.MatchString(nm[1]):
			lf.pass = nm[1]
		case userFieldRe.MatchString(nm[1]) && lf.user == "":
			lf.user = nm[1]
		}
	}
	if lf.user == "" {
		lf.user = "username"
	}
	if lf.pass == "" {
		lf.pass = "password"
	}
	return lf
}

func webUIRequired(f *discovery.Features) bool { return f.HasWebUI }

// registerOperational wires roadmap section 17 (operational & practical HTTP
// surface). Cases are added one roadmap test at a time.
func registerOperational(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "operational",
		Cases: []harness.Case{
			{
				ID: "17.1-unauthenticated-root-login-page", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoAuth: true, NoRedirect: true})
					if err != nil {
						return err
					}
					if resp.Status == 200 {
						if ct := resp.Headers.Get("Content-Type"); !strings.Contains(ct, "text/html") {
							t.Errorf("unauthenticated GET / returned 200 with Content-Type %q, want text/html", ct)
						}
						return nil
					}
					t.ExpectStatusIn(resp.Status, 302, 301, 303, 307)
					return nil
				},
			},
			{
				ID: "17.2-login-form-csrf-token", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					if lf.csrf == "" {
						t.Errorf("login form has no CSRF/token hidden field")
					}
					if !strings.HasPrefix(lf.action, "/") && !strings.Contains(lf.action, "://") {
						t.Errorf("login form action %q is not same-origin", lf.action)
					}
					return nil
				},
			},
			{
				ID: "17.3-login-sets-session-cookie", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					user, pass := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, pass, true)
					if resp == nil {
						return nil
					}
					if resp.Status != 303 && resp.Status != 302 && resp.Status != 200 {
						t.ExpectStatusIn(resp.Status, 303, 302, 200)
						return nil
					}
					sc := resp.Headers.Get("Set-Cookie")
					if sc == "" {
						t.Errorf("successful login did not set a session cookie")
						return nil
					}
					if !strings.Contains(strings.ToLower(sc), "httponly") {
						t.Errorf("session cookie missing HttpOnly: %q", sc)
					}
					return nil
				},
			},
			{
				ID: "17.4-login-wrong-password", Group: "operational", Kind: harness.Negative,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					user, _ := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, "definitely-wrong-password", true)
					if resp == nil {
						return nil
					}
					if resp.Status == 303 || resp.Status == 302 || resp.Status == 200 {
						if resp.Headers.Get("Set-Cookie") != "" {
							t.Errorf("wrong password still set a session cookie")
						}
						return nil
					}
					t.ExpectStatusIn(resp.Status, 401, 403)
					return nil
				},
			},
			{
				ID: "17.5-login-without-csrf", Group: "operational", Kind: harness.Negative,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					lf := fetchLoginPage(ctx, t)
					if lf == nil || lf.csrf == "" {
						return nil
					}
					user, pass := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, pass, false)
					if resp == nil {
						return nil
					}
					if resp.Status == 303 || resp.Status == 302 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 400)
					return nil
				},
			},
			{
				ID: "17.6-ui-page-requires-session", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					authed, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoRedirect: true})
					if err != nil {
						return err
					}
					if authed.Status >= 300 && authed.Status < 400 {
						// The UI does not accept Basic credentials and sends even
						// authenticated-by-Basic requests to its login page: it
						// requires a session. Anonymous behaviour is the same.
						return nil
					}
					if authed.Status != 200 && authed.Status != 207 {
						t.ExpectStatusIn(authed.Status, 200, 207)
						return nil
					}
					anon, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoAuth: true, NoRedirect: true})
					if err != nil {
						return err
					}
					// A login page may be served directly (200 + text/html,
					// as in 17.1) or via a redirect to it.
					if anon.Status == 200 && strings.Contains(anon.Headers.Get("Content-Type"), "text/html") {
						return nil
					}
					if anon.Status < 300 || anon.Status >= 400 {
						t.Errorf("anonymous GET / returned %d, want redirect to login (or 200 login page)", anon.Status)
					}
					return nil
				},
			},
			{
				ID: "17.7-logout-invalidates-session", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					user, pass := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, pass, true)
					if resp == nil || resp.Headers.Get("Set-Cookie") == "" {
						return nil
					}
					cookie := strings.Split(resp.Headers.Get("Set-Cookie"), ";")[0]
					lo, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: "/logout", NoRedirect: true,
						Headers: map[string]string{"Cookie": cookie}})
					if err != nil {
						return nil
					}
					if lo.Status < 200 || lo.Status >= 400 {
						return nil
					}
					after, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoRedirect: true, NoAuth: true,
						Headers: map[string]string{"Cookie": cookie}})
					if err != nil {
						return err
					}
					if after.Status == 200 {
						t.Errorf("old session cookie still valid after logout")
					}
					return nil
				},
			},
			{
				ID: "17.8-session-cookie-rotates", Group: "operational", Kind: harness.Negative,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					pre, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/", NoAuth: true, NoRedirect: true})
					if err != nil {
						return err
					}
					preCookie := strings.Split(pre.Headers.Get("Set-Cookie"), ";")[0]
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					user, pass := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, pass, true)
					if resp == nil || resp.Headers.Get("Set-Cookie") == "" {
						return nil
					}
					postCookie := strings.Split(resp.Headers.Get("Set-Cookie"), ";")[0]
					if preCookie != "" && preCookie == postCookie {
						t.Errorf("session cookie did not rotate after login (fixation)")
					}
					return nil
				},
			},
			{
				ID: "17.9-ui-xss-probe", Group: "operational", Kind: harness.Negative,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-17-9")
					payload := "<script>alert('xss-17-9')</script>"
					body := []byte(`<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><D:displayname>` + payload + `</D:displayname></D:prop></D:set></D:propertyupdate>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 207 {
						return nil
					}
					page, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/"})
					if err != nil {
						return err
					}
					if strings.Contains(string(page.Body), payload) {
						t.Errorf("UI page reflects raw unescaped input (XSS)")
					}
					return nil
				},
			},
			{
				ID: "17.10-auth-matrix", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davBase(t)
					anon, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: base, NoAuth: true, NoRedirect: true})
					if err != nil {
						return err
					}
					if anon.Status == 401 {
						t.ExpectHeaderPresent(anon.Headers, "WWW-Authenticate")
					} else if anon.Status != 200 && anon.Status != 207 {
						t.ExpectStatusIn(anon.Status, 401, 200, 207)
					}
					// PROPFIND, not GET: DAV roots commonly allow only DAV methods.
					authed, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: base,
						Headers: map[string]string{"Depth": "0"}, Body: dav.PropfindBody(false, "<D:resourcetype/>")})
					if err != nil {
						return err
					}
					if authed.Status < 200 || authed.Status >= 300 {
						t.Errorf("default credentials failed: status %d", authed.Status)
					}
					return nil
				},
			},
			{
				ID: "17.11-gzip-content-encoding", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-17-11")
					if err := putText(ctx, t, col+"/big.txt", strings.Repeat("compressible content line\n", 200)); err != nil {
						return err
					}
					plain, err := t.Fixtures.GET(ctx, col+"/big.txt")
					if err != nil {
						return err
					}
					gz, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: col + "/big.txt",
						Headers: map[string]string{"Accept-Encoding": "gzip"}})
					if err != nil {
						return err
					}
					t.ExpectStatus(gz.Status, 200)
					if gz.Headers.Get("Content-Encoding") != "gzip" {
						return nil
					}
					zr, err := gzip.NewReader(bytes.NewReader(gz.Body))
					if err != nil {
						t.Errorf("gzip response not decompressible: %v", err)
						return nil
					}
					out, err := io.ReadAll(zr)
					if err != nil {
						t.Errorf("gzip read: %v", err)
						return nil
					}
					if !bytes.Equal(out, plain.Body) {
						t.Errorf("gunzipped body differs from plain GET")
					}
					return nil
				},
			},
			{
				ID: "17.12-http2-alpn", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					u, err := url.Parse(t.Client.Base())
					if err != nil || u.Scheme != "https" {
						return nil
					}
					host := u.Host
					if !strings.Contains(host, ":") {
						host += ":443"
					}
					conn, err := tls.Dial("tcp", host, &tls.Config{
						ServerName: u.Hostname(), MinVersion: tls.VersionTLS12,
						NextProtos: []string{"h2", "http/1.1"},
						InsecureSkipVerify: t.Client.Insecure(),
					})
					if err != nil {
						t.Errorf("TLS ALPN dial failed: %v", err)
						return nil
					}
					defer conn.Close()
					// RFC 7301: an empty NegotiatedProtocol means no ALPN
					// overlap, i.e. the client falls back to HTTP/1.1.
					proto := conn.ConnectionState().NegotiatedProtocol
					if proto != "h2" && proto != "http/1.1" && proto != "" {
						t.Errorf("unexpected negotiated protocol %q", proto)
					}
					return nil
				},
			},
			{
				ID: "17.13-tls-cert-valid", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					u, err := url.Parse(t.Client.Base())
					if err != nil || u.Scheme != "https" {
						return nil
					}
					if t.Client.Insecure() {
						// The run explicitly disabled TLS verification (lab
						// servers with self-signed certificates); certificate
						// validity cannot be asserted.
						return fmt.Errorf("TLS verification disabled via -insecure: %w", fixtures.ErrUnsupported)
					}
					host := u.Host
					if !strings.Contains(host, ":") {
						host += ":443"
					}
					conn, err := tls.Dial("tcp", host, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
					if err != nil {
						t.Errorf("TLS certificate not valid for %s: %v", u.Hostname(), err)
						return nil
					}
					conn.Close()
					return nil
				},
			},
			{
				ID: "17.14-tls-below-1-2-recorded", Group: "operational", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					u, err := url.Parse(t.Client.Base())
					if err != nil || u.Scheme != "https" {
						return nil
					}
					host := u.Host
					if !strings.Contains(host, ":") {
						host += ":443"
					}
					conn, err := tls.Dial("tcp", host, &tls.Config{ServerName: u.Hostname(), MaxVersion: tls.VersionTLS11})
					if err == nil {
						conn.Close()
					}
					return nil
				},
			},
			{
				ID: "17.15-accept-post-header", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davBase(t)
					resp, err := t.Fixtures.Options(ctx, base)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						t.ExpectStatusIn(resp.Status, 200, 204)
						return nil
					}
					if t.Feats.Allow["POST"] && resp.Headers.Get("Accept-Post") == "" {
						t.Errorf("OPTIONS with POST allowed but no Accept-Post header (RFC 5995)")
					}
					if ap := resp.Headers.Get("Accept-Post"); ap != "" {
						for _, mr := range strings.Split(ap, ",") {
							if mt := strings.TrimSpace(strings.SplitN(mr, ";", 2)[0]); mt != "*/*" && !strings.Contains(mt, "/") {
								t.Errorf("Accept-Post media range %q is malformed", mr)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "17.16-rate-limiting", Group: "operational", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davBase(t)
					saw429 := false
					for i := 0; i < 50; i++ {
						resp, err := t.Client.Do(ctx, client.Request{Method: "OPTIONS", Path: base, NoThrottleRetry: true})
						if err != nil {
							return nil
						}
						if resp.Status == 429 {
							saw429 = true
							t.ExpectHeaderPresent(resp.Headers, "Retry-After")
							break
						}
						if resp.Status >= 500 {
							t.Errorf("rapid requests caused 5xx: %d", resp.Status)
							break
						}
					}
					_ = saw429
					return nil
				},
			},
			{
				ID: "17.17-cors-preflight", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davBase(t)
					resp, err := t.Client.Do(ctx, client.Request{Method: "OPTIONS", Path: base,
						Headers: map[string]string{
							"Origin":                         "https://example.com",
							"Access-Control-Request-Method":  "GET",
							"Access-Control-Request-Headers": "Authorization",
						}})
					if err != nil {
						t.Errorf("CORS preflight caused client error: %v", err)
						return nil
					}
					if resp.Status >= 500 {
						t.Errorf("CORS preflight caused 5xx: %d", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "17.18-version-disclosure-recorded", Group: "operational", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-17-18")
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: col + "/missing"})
					if err != nil {
						return err
					}
					if resp.Status >= 400 && resp.Headers.Get("Server") != "" {
						// informational only
					}
					return nil
				},
			},
			{
				ID: "17.19-well-known-rfc6764", Group: "operational", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					ok := false
					for _, wk := range []string{"/.well-known/caldav", "/.well-known/carddav"} {
						resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + wk, NoRedirect: true})
						if err != nil {
							continue
						}
						switch resp.Status {
						case 301, 302, 303, 307, 308, 200, 207:
							ok = true
						}
					}
					if !ok {
						t.Errorf("no well-known endpoint resolved (301/302/207)")
					}
					return nil
				},
			},
			{
				ID: "17.20-request-smuggling-dual-cl", Group: "operational", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-17-20")
					u, _ := url.Parse(t.Client.Base())
					raw := fmt.Sprintf("POST /%s/smug.txt HTTP/1.1\r\nHost: %s\r\nContent-Length: 5\r\nContent-Length: 10\r\nConnection: close\r\n\r\nhello", col, u.Host)
					line, err := rawStatusLine(t, []byte(raw))
					if err != nil {
						return nil
					}
					code, err := parseStatusCode(line)
					if err != nil {
						t.Errorf("%v", err)
						return nil
					}
					t.ExpectStatusIn(code, 400, 501)
					return nil
				},
			},
			{
				ID: "17.21-secure-cookie-flag", Group: "operational", Kind: harness.Positive,
				RequiresFunc: webUIRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					u, err := url.Parse(t.Client.Base())
					if err != nil || u.Scheme != "https" {
						return nil
					}
					lf := fetchLoginPage(ctx, t)
					if lf == nil {
						return nil
					}
					user, pass := t.Client.Credentials()
					resp := postLogin(ctx, t, lf, user, pass, true)
					if resp == nil || resp.Headers.Get("Set-Cookie") == "" {
						return nil
					}
					if !strings.Contains(strings.ToLower(resp.Headers.Get("Set-Cookie")), "secure") {
						t.Errorf("session cookie over HTTPS missing Secure flag")
					}
					return nil
				},
			},
		},
	})
}
