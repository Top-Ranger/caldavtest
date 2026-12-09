package groups

import (
	"context"

	"caldavtest/internal/harness"
)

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
		},
	})
}
