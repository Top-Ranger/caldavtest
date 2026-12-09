package groups

import (
	"context"
	"strconv"

	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

// registerPayload wires roadmap section 10 (iCalendar/vCard payload
// validation, RFC 5545 / 6350 / 6764). Cases are added one roadmap test at
// a time.
func registerPayload(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "payload",
		Cases: []harness.Case{
			{
				ID: "10.1-vevent-vtodo-vjournal-roundtrip", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-1", "VEVENT", "VTODO", "VJOURNAL")
					for i, f := range []string{"ical/valid/event.ics", "ical/valid/todo.ics"} {
						obj := cal + "/" + strconv.Itoa(i) + ".ics"
						payload := testdata.MustGet(f)
						if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
							return err
						}
						ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false,
							`<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
						if err != nil {
							return err
						}
						r := ms.FindHrefSuffix("/" + obj)
						if r == nil || r.Prop() == nil || normalizeWS(r.Prop().InnerXML) != normalizeWS(string(payload)) {
							t.Errorf("fixture %s did not round-trip via calendar-data", f)
						}
					}
					return nil
				},
			},
		},
	})
}
