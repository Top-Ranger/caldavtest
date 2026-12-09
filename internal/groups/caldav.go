package groups

import (
	"context"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func calRequired(f *discovery.Features) bool {
	return f.HasCalendar && f.CalendarHome != ""
}

func mkCal(ctx context.Context, t *harness.T, name string, comps ...string) string {
	path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, name), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, path, name, comps...); err != nil {
		panic(err)
	}
	return path
}

// registerCalDAV wires roadmap section 5 (CalDAV core, RFC 4791). Cases are
// added one roadmap test at a time.
func registerCalDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "caldav-core",
		Cases: []harness.Case{
			{
				ID: "5.1-propfind-home-lists-calendars", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-1", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.CalendarHome, "/"), "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+cal, "calendar")
					return nil
				},
			},
		},
	})
}
