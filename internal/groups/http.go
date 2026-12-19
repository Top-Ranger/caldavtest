package groups

import (
	"context"
	"regexp"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

// RFC 8288 link-value: "<" URI-Reference ">" *( ";" link-param ) where a
// link-param is token [ "=" ( token / quoted-string ) ] — values may be
// unquoted tokens (e.g. rel=alternate), not only quoted-strings.
var linkHeaderRe = regexp.MustCompile(`^<[^>]+>(; *[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+( *= *("[^"]*"|[^;]*))?)*$`)

// registerHTTP wires roadmap section 16 (HTTP-level RFC behaviors). Cases
// are added one roadmap test at a time.
func registerHTTP(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "http-level",
		Cases: []harness.Case{
			{
				ID: "16.1-current-user-principal-on-any-resource", Group: "http-level", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-16-1")
					principals := map[string]bool{}
					for _, p := range []string{davBase(t), col} {
						resp, err := t.Fixtures.Request(ctx, "PROPFIND", p, propfindProps("<D:current-user-principal/>", "<D:principal-URL/>", "<D:alternate-URI-set/>"), map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						if principal := strictCurrentPrincipal(t, "current-user-principal on "+p, resp, p, false); principal != "" {
							principals[principal] = true
						}
					}
					if len(principals) > 1 {
						t.Notef("SHOULD: current-user-principal was inconsistent across resources: %v", principals)
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: "/" + col, Body: propfindProps("<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoAuth: true})
					if err != nil {
						return err
					}
					if resp.Status == 401 {
						t.ExpectHeaderPresent(resp.Headers, "WWW-Authenticate")
						return nil
					}
					ms := t.ExpectMultistatus(resp)
					r := strictResponse(t, ms, col, "unauthenticated current-user-principal")
					ps := strictPropstat(r, davNamespace, "current-user-principal", 200)
					if ps == nil || strings.TrimSpace(ps.Prop.CurrentUserPrincipal.Href) != "DAV:unauthenticated" {
						t.Errorf("unauthenticated current-user-principal = %+v, want DAV:unauthenticated or a 401 challenge", ps)
					}
					return nil
				},
			},
			{
				ID: "16.2-well-formed-link-headers", Group: "http-level", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davBase(t)
					resps := make([]*client.Response, 0, 2)
					opt, err := t.Fixtures.Options(ctx, base)
					if err != nil {
						return err
					}
					resps = append(resps, opt)
					_, pf, err := t.Fixtures.Propfind(ctx, base, "0", false, "<D:current-user-principal/>")
					if err != nil {
						return err
					}
					resps = append(resps, pf)
					checked := 0
					for _, resp := range resps {
						for _, v := range resp.Headers.Values("Link") {
							checked++
							for _, part := range splitLinkHeader(v) {
								if !linkHeaderRe.MatchString(part) {
									t.Errorf("malformed Link header value %q", part)
								}
							}
						}
					}
					_ = checked
					return nil
				},
			},
			{
				ID: "16.3-malformed-link-request-header", Group: "http-level", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					base := mkDavCol(ctx, t, "col-16-3")
					resp, err := t.Client.Do(ctx, client.Request{
						Method: "PROPFIND", Path: base, Body: propfindProps("<D:displayname/>"),
						Headers:    map[string]string{"Depth": "0"},
						HeaderAdds: []string{"Link: no-brackets-and-no-rel", "Link: </broken"},
					})
					if err != nil {
						t.Errorf("server failed on malformed Link request header: %v", err)
						return nil
					}
					if resp.Status != 207 && resp.Status != 400 && resp.Status != 403 {
						t.ExpectStatusIn(resp.Status, 207, 400, 403)
					}
					if resp.Status == 207 {
						if _, perr := dav.ParseMultistatus(resp.Body); perr != nil {
							t.Errorf("207 response body not a valid multistatus: %v", perr)
						}
					}
					return nil
				},
			},
			{
				ID: "16.4-error-responses-have-body-and-content-type", Group: "http-level", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					base := mkDavCol(ctx, t, "col-16-4")
					get, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: base + "/no-such-object"})
					if err != nil {
						return err
					}
					if get.Status == 404 || get.Status == 403 {
						if len(get.Body) == 0 {
							t.Errorf("GET 404/403 on missing object returned empty body")
						}
						if ct := get.Headers.Get("Content-Type"); ct == "" {
							t.Errorf("error response %d missing Content-Type", get.Status)
						}
					} else {
						t.ExpectStatusIn(get.Status, 404, 403)
					}
					bad, err := t.Fixtures.Request(ctx, "PROPFIND", base, []byte("<not-xml"), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if bad.Status >= 400 && bad.Status < 600 {
						if len(bad.Body) == 0 {
							t.Errorf("PROPFIND error %d returned empty body", bad.Status)
						}
						if ct := bad.Headers.Get("Content-Type"); ct == "" {
							t.Errorf("error response %d missing Content-Type", bad.Status)
						}
					} else {
						t.ExpectStatusIn(bad.Status, 400, 422)
					}
					return nil
				},
			},
			{
				ID: "16.5-expect-100-continue-invalid-body", Group: "http-level", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-16-5")
					resp, err := t.Client.Do(ctx, client.Request{
						Method: "PUT", Path: col + "/x.bin", Body: []byte("not valid for anything"),
						Headers: map[string]string{
							"Content-Type": "application/octet-stream",
							"Expect":       "100-continue",
						},
					})
					if err != nil {
						// connection handled safely (reset/closed) is acceptable
						return nil
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(col + "/x.bin")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 417)
					return nil
				},
			},
		},
	})
}

func splitLinkHeader(v string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(v[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(v[start:]))
	return out
}
