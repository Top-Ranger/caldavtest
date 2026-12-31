package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var strictJCalWeekdayDays = []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
var strictJCalWeekdayOrdinalPrefixes = []string{"+1", "+53", "-1", "-53"}

func strictJCalWeekdayUnnumbered() string {
	return strings.Join(strictJCalWeekdayDays, ",")
}

func strictJCalWeekdayOrdinals() string {
	var forms []string
	for _, day := range strictJCalWeekdayDays {
		for _, prefix := range strictJCalWeekdayOrdinalPrefixes {
			forms = append(forms, prefix+day)
		}
	}
	return strings.Join(forms, ",")
}

func strictJCalWeekdayFixtures() []strictJCalValueFixture {
	var fixtures []strictJCalValueFixture
	for _, day := range strictJCalWeekdayDays {
		name := strings.ToLower(day)
		fixtures = append(fixtures,
			strictJCalValueFixture{name: "weekly-wkst-" + name, start: "DTSTART:20260104T090000Z", properties: []string{"RRULE:FREQ=WEEKLY;INTERVAL=2;WKST=" + day + ";BYDAY=" + strictJCalWeekdayUnnumbered() + ";COUNT=2"}},
			strictJCalValueFixture{name: "yearly-week-wkst-" + name, start: "DTSTART:20260104T090000Z", properties: []string{"RRULE:FREQ=YEARLY;BYWEEKNO=1;WKST=" + day + ";BYDAY=" + strictJCalWeekdayUnnumbered() + ";COUNT=1"}},
		)
	}
	fixtures = append(fixtures, strictJCalValueFixture{name: "yearly-byday-ordinal-boundaries", start: "DTSTART:20260104T090000Z", properties: []string{"RRULE:FREQ=YEARLY;BYDAY=" + strictJCalWeekdayOrdinals() + ";COUNT=1"}})
	for index := range fixtures {
		fixtures[index].label = "19e.19j"
	}
	return fixtures
}

func strictJCalWeekdayRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-weekdays"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-weekdays", "VEVENT"); err != nil {
		return err
	}
	media, err := strictCalendarMediaTypes(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !strictCalendarMediaSupported(media, "text/calendar", "2.0") {
		return fmt.Errorf("fixture calendar does not advertise text/calendar 2.0 storage: %w", fixtures.ErrUnsupported)
	}
	if !strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "2.0") {
		return fmt.Errorf("fixture calendar does not advertise application/calendar+json 2.0: %w", fixtures.ErrUnsupported)
	}
	for _, fixture := range strictJCalWeekdayFixtures() {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalWeekdays(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-weekdays",
		Cases: []harness.Case{
			{
				ID: "19e.19j-jcal-recurrence-weekdays", Group: "strict-jcal-weekdays", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalWeekdayRun,
			},
		},
	})
}
