package groups

import (
	"context"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func syncRequired(f *discovery.Features) bool { return f.HasSync }

// registerSync wires roadmap section 9 (collection synchronization,
// RFC 6578). Cases are added one roadmap test at a time.
func registerSync(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "sync",
		Cases: []harness.Case{
			{
				ID: "9.1-initial-sync-collection", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-1", "VEVENT")
					obj := cal + "/a.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-1", "20260202T090000Z", "20260202T100000Z", "Sync me"))); err != nil {
						return err
					}
					ms, resp, err := t.Fixtures.REPORT(ctx, cal, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms.SyncToken == "" {
						t.Errorf("sync-collection response missing new sync-token")
					}
					if ms.FindHrefSuffix("/"+obj) == nil {
						t.Errorf("initial sync did not list member %s", obj)
					}
					return nil
				},
			},
		},
	})
}
