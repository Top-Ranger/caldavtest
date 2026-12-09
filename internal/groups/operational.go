package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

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
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: "/", NoAuth: true, NoRedirect: true})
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
		},
	})
}
