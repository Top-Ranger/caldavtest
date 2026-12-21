package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalExtendedTimezoneSource(uid string) []byte {
	return strictJCalValueFoldSource([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//EN",
		"BEGIN:VTIMEZONE",
		"TZID:Caldavtest-JCal-Extended-Zone",
		"LAST-MODIFIED:20260101T000000Z",
		"TZURL:https://example.test/timezones/extended.ics",
		"BEGIN:STANDARD",
		"DTSTART:19701101T020000",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"TZNAME;LANGUAGE=en:Eastern Standard",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"END:STANDARD",
		"BEGIN:DAYLIGHT",
		"DTSTART:19700308T020000",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"TZNAME;LANGUAGE=en:Eastern Daylight",
		"RDATE:20260308T020000,20270314T020000",
		"END:DAYLIGHT",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"ORGANIZER;VALUE=CAL-ADDRESS:mailto:organizer@example.test",
		"DTSTART;TZID=Caldavtest-JCal-Extended-Zone:20260202T090000",
		"DTEND;TZID=Caldavtest-JCal-Extended-Zone:20260202T100000",
		"SUMMARY:Timezone event",
		"END:VEVENT",
		"END:VCALENDAR",
	})
}

func strictJCalComponentFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "vjournal-date", component: "VJOURNAL", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"SUMMARY:Journal summary", `DESCRIPTION:Journal\, details`, "CLASS:PRIVATE", "STATUS:FINAL", "CATEGORIES:Notes,Work", `CONTACT;ALTREP="https://example.test/journal.vcf":Editor`, "RELATED-TO;RELTYPE=PARENT:strict-jcal-parent@example.test", "URL:https://example.test/journal", "ATTACH;FMTTYPE=text/plain:https://example.test/journal.txt", "COMMENT:First", "COMMENT:Second"}},
		{name: "vjournal-recurrence", component: "VJOURNAL", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"RRULE:FREQ=DAILY;COUNT=3", "RDATE;VALUE=DATE:20260204,20260205", "EXDATE;VALUE=DATE:20260203", "SEQUENCE:2", "CREATED:20260101T000000Z", "LAST-MODIFIED:20260102T000000Z"}},
		{name: "vfreebusy-publish", component: "VFREEBUSY", properties: []string{"DTEND:20260202T100000Z", "FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T090000Z/20260202T093000Z,20260202T093000Z/PT15M", `CONTACT;ALTREP="https://example.test/helpdesk.vcf":Helpdesk`, "URL:https://example.test/freebusy", "COMMENT:Published busy time"}},
		{name: "vfreebusy-repeated", component: "VFREEBUSY", properties: []string{"DTEND:20260202T100000Z", "FREEBUSY;FBTYPE=BUSY:20260202T090000Z/20260202T093000Z", "FREEBUSY;FBTYPE=BUSY-TENTATIVE:20260202T093000Z/20260202T094500Z", "URL:https://example.test/freebusy/second", "COMMENT:Second busy interval"}},
		{name: "vtimezone-extended", component: "VEVENT", timezone: true, source: strictJCalExtendedTimezoneSource},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19e"
	}
	return fixtures
}

func strictJCalComponentRunCalendar(ctx context.Context, t *harness.T, component string, items []strictJCalValueFixture) error {
	if len(items) == 0 {
		return fmt.Errorf("no jCal fixtures allocated for %s", component)
	}
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-components-"+strings.ToLower(component)), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-components-"+strings.ToLower(component), component); err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components[component] {
		return fmt.Errorf("fixture calendar does not advertise %s support: %w", component, fixtures.ErrUnsupported)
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
	for _, fixture := range items {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func strictJCalComponentRun(ctx context.Context, t *harness.T) error {
	items := strictJCalComponentFixtures()
	supported := 0
	for _, component := range []string{"VJOURNAL", "VFREEBUSY", "VEVENT"} {
		var selected []strictJCalValueFixture
		for _, fixture := range items {
			fixtureComponent := fixture.component
			if fixtureComponent == "" {
				fixtureComponent = "VEVENT"
			}
			if fixtureComponent == component {
				selected = append(selected, fixture)
			}
		}
		if err := strictJCalComponentRunCalendar(ctx, t, component, selected); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19e.19e %s variants skipped: %v", component, err)
				continue
			}
			return err
		}
		supported++
	}
	if supported == 0 {
		return fmt.Errorf("no jCal component fixtures supported: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictJCalComponents(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-components",
		Cases: []harness.Case{
			{
				ID: "19e.19e-jcal-remaining-components", Group: "strict-jcal-components", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalComponentRun,
			},
		},
	})
}
