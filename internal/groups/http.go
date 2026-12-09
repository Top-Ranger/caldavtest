package groups

import (
	"context"
	"regexp"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

var linkHeaderRe = regexp.MustCompile(`^<[^>]+>(\s*;\s*[A-Za-z-]+="[^"]*")*$`)

// registerHTTP wires roadmap section 16 (HTTP-level RFC behaviors). Cases
// are added one roadmap test at a time.
func registerHTTP(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "http-level",
		Cases: []harness.Case{
			{
				ID: "16.1-current-user-principal-on-any-resource", Group: "http-level", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					for _, p := range []string{davBase(t), davCol(t, "col-16-1")} {
						ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false, "<D:current-user-principal/>")
						if err != nil {
							return err
						}
						t.ExpectMultistatus(resp)
						found := false
						for i := range ms.Responses {
							if p := ms.Responses[i].Prop(); p != nil && p.CurrentUserPrincipal.Href != "" {
								found = true
							}
						}
						if !found {
							t.Errorf("current-user-principal not returned for %s", p)
						}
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
					base := davCol(t, "col-16-3")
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
