package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var strictJCalOrdinalStarts = map[string]string{
	"SU+": "20260111T090000Z", "SU-": "20261220T090000Z",
	"MO+": "20260112T090000Z", "MO-": "20261221T090000Z",
	"TU+": "20260113T090000Z", "TU-": "20261222T090000Z",
	"WE+": "20260114T090000Z", "WE-": "20261223T090000Z",
	"TH+": "20260108T090000Z", "TH-": "20261224T090000Z",
	"FR+": "20260109T090000Z", "FR-": "20261218T090000Z",
	"SA+": "20260110T090000Z", "SA-": "20261219T090000Z",
}

func strictJCalOrdinalForms(day, sign string) string {
	forms := make([]string, 0, 51)
	for ordinal := 2; ordinal <= 52; ordinal++ {
		forms = append(forms, fmt.Sprintf("%s%d%s", sign, ordinal, day))
	}
	return strings.Join(forms, ",")
}

func strictJCalOrdinalFixtures() []strictJCalValueFixture {
	var fixtures []strictJCalValueFixture
	for _, day := range strictJCalWeekdayDays {
		for _, profile := range []struct {
			sign string
			name string
		}{{"+", "positive"}, {"-", "negative"}} {
			fixtures = append(fixtures, strictJCalValueFixture{
				name:       "yearly-byday-" + profile.name + "-" + strings.ToLower(day),
				start:      "DTSTART:" + strictJCalOrdinalStarts[day+profile.sign],
				properties: []string{"RRULE:FREQ=YEARLY;BYDAY=" + strictJCalOrdinalForms(day, profile.sign) + ";COUNT=1"},
			})
		}
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19k"
	}
	return fixtures
}

func strictJCalOrdinalRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-ordinals"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-ordinals", "VEVENT"); err != nil {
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
	for _, fixture := range strictJCalOrdinalFixtures() {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalOrdinals(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-ordinals",
		Cases: []harness.Case{
			{
				ID: "19e.19k-jcal-recurrence-ordinals", Group: "strict-jcal-ordinals", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalOrdinalRun,
			},
		},
	})
}
