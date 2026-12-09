package groups

import (
	"context"

	"caldavtest/internal/harness"
)

// registerCore wires roadmap section 0 (discovery & bootstrap) and the
// always-on parts of section 1. Further sections register here as they
// are implemented.
func registerCore(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "discovery",
		Cases: []harness.Case{
			{
				ID: "0.1-options-dav-header", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, mkReq("OPTIONS", "/"))
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					t.ExpectHeader(resp.Headers, "DAV", "")
					t.ExpectHeader(resp.Headers, "Allow", "")
					return nil
				},
			},
			{
				ID: "0.2-options-missing-path-404", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, mkReq("OPTIONS", "/caldavtest-no-such-path-xyz"))
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 404)
					return nil
				},
			},
		},
	})
}
