package groups

import (
	"context"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func lockRequired(f *discovery.Features) bool { return f.Allow["LOCK"] }

// registerLocking wires roadmap section 2 (locking, RFC 4918 §6.3-6.6).
// Cases are added one roadmap test at a time.
func registerLocking(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "locking",
		Cases: []harness.Case{
			{
				ID: "2.1-lock-exclusive", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-1")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "lock me"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201)
					t.ExpectBodyContains(resp.Body, "locktoken")
					t.ExpectBodyContains(resp.Body, "lockdiscovery")
					if lockToken(resp.Body) == "" {
						t.Errorf("no opaquelocktoken in LOCK response")
					}
					return nil
				},
			},
		},
	})
}
