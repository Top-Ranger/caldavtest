package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalRecurrenceFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "calscale-gregorian", calendarProperties: []string{"CALSCALE:GREGORIAN"}},
		{name: "recur-secondly", properties: []string{"RRULE:FREQ=SECONDLY;INTERVAL=2;BYSECOND=0,30,60;COUNT=3"}},
		{name: "recur-minutely", properties: []string{"RRULE:FREQ=MINUTELY;INTERVAL=5;BYMINUTE=0,15,59;BYSECOND=0,30;BYHOUR=9,17;COUNT=4"}},
		{name: "recur-hourly", properties: []string{"RRULE:FREQ=HOURLY;INTERVAL=2;BYHOUR=9,23;BYMINUTE=0,30;BYSECOND=0;COUNT=2"}},
		{name: "recur-weekly-interval", properties: []string{"RRULE:FREQ=WEEKLY;INTERVAL=2;WKST=SU;BYDAY=MO,WE,FR;BYSETPOS=1,-1;COUNT=4"}},
		{name: "recur-monthly-byday", properties: []string{"RRULE:FREQ=MONTHLY;BYDAY=+1MO,-1FR;BYSETPOS=1,-1;COUNT=2"}},
		{name: "recur-yearly-byday", start: "DTSTART;VALUE=DATE-TIME:20260105T090000Z", properties: []string{"RRULE:FREQ=YEARLY;BYMONTH=1;BYDAY=+1MO,-1FR;BYSETPOS=1,-1;COUNT=2"}},
		{name: "recur-yearly-week", start: "DTSTART;VALUE=DATE-TIME:20260105T090000Z", properties: []string{"RRULE:FREQ=YEARLY;WKST=SU;BYWEEKNO=1,2,-1;BYDAY=MO,FR;BYSETPOS=1,-1;COUNT=2"}},
		{name: "recur-yearly-days", start: "DTSTART;VALUE=DATE-TIME:20260101T090000Z", properties: []string{"RRULE:FREQ=YEARLY;BYYEARDAY=1,100,-100;BYMONTH=1,12;BYMONTHDAY=1,-1;BYSETPOS=1,-1;COUNT=2"}},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19f"
	}
	return fixtures
}

func strictJCalRecurrenceRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-recurrence"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-recurrence", "VEVENT"); err != nil {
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
	for _, fixture := range strictJCalRecurrenceFixtures() {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalRecurrence(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-recurrence",
		Cases: []harness.Case{
			{
				ID: "19e.19f-jcal-calendar-recurrence", Group: "strict-jcal-recurrence", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalRecurrenceRun,
			},
		},
	})
}
