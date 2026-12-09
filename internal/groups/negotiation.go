package groups

import (
	"context"
	"encoding/json"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

func jcalRequired(f *discovery.Features) bool { return calRequired(f) && f.SupportsJCal }
func xcardRequired(f *discovery.Features) bool {
	return abRequired(f) && f.SupportsXCard
}

// registerNegotiation wires roadmap section 15 (content-negotiation data
// formats). Cases are added one roadmap test at a time.
func registerNegotiation(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "negotiation",
		Cases: []harness.Case{
			{
				ID: "15.1-jcal-get", Group: "negotiation", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-15-1", "VEVENT")
					obj := cal + "/j.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: obj,
						Headers: map[string]string{"Accept": "application/calendar+json"}})
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 207 {
						t.ExpectStatusIn(resp.Status, 200, 207)
						return nil
					}
					if ct := resp.Headers.Get("Content-Type"); !strings.Contains(ct, "calendar+json") {
						t.Errorf("Content-Type %q, want application/calendar+json", ct)
					}
					var arr []any
					if err := json.Unmarshal(resp.Body, &arr); err != nil || len(arr) == 0 || arr[0] != "vcalendar" {
						t.Errorf("jCal body is not a vcalendar array: %.80s", resp.Body)
					}
					return nil
				},
			},
		},
	})
}
