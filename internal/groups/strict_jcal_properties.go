package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalPropertyFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "geo", properties: []string{"GEO:37.386013;-122.082932"}},
		{name: "request-status-two", properties: []string{"REQUEST-STATUS:2.0;Success"}},
		{name: "request-status-three", properties: []string{"REQUEST-STATUS:3.7;Invalid calendar user;ATTENDEE:mailto:attendee@example.test"}},
		{name: "categories", properties: []string{`CATEGORIES:Meetings,Work\, Lab`}},
		{name: "resources", properties: []string{`RESOURCES:Room A,Projector\, Hall`}},
		{name: "exdate-list", properties: []string{"EXDATE:20260202T090000Z,20260203T090000Z"}},
		{name: "rdate-date-list", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"RDATE;VALUE=DATE:20260202,20260203"}},
		{name: "rdate-period-list", properties: []string{"RDATE;VALUE=PERIOD:20260202T090000Z/20260202T100000Z,20260203T090000Z/PT1H"}},
		{name: "attach-uri", properties: []string{"ATTACH:https://example.test/image.png"}},
		{name: "trigger-absolute", components: []string{"BEGIN:VALARM", "ACTION:DISPLAY", "TRIGGER;VALUE=DATE-TIME:20260202T090000Z", "DESCRIPTION:Reminder", "END:VALARM"}},
		{name: "trigger-negative", components: []string{"BEGIN:VALARM", "ACTION:DISPLAY", "TRIGGER:-PT15M", "DESCRIPTION:Reminder", "END:VALARM"}},
		{name: "recurrence-id-date", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"RECURRENCE-ID;VALUE=DATE:20260202"}},
		{name: "sequence-priority", properties: []string{"SEQUENCE:3", "PRIORITY:5"}},
		{name: "repeated-comments", properties: []string{"COMMENT:First", `COMMENT:Second\, floor`}},
		{name: "vtodo-standard", component: "VTODO", start: "DUE;VALUE=DATE:20260203", properties: []string{"PERCENT-COMPLETE:42", "COMPLETED:20260202T120000Z", "CREATED:20260101T000000Z", "LAST-MODIFIED:20260202T130000Z", "STATUS:COMPLETED"}},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19c"
	}
	return fixtures
}

func strictJCalPropertyRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-properties"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-properties", "VEVENT", "VTODO"); err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components["VEVENT"] {
		return fmt.Errorf("fixture calendar does not advertise VEVENT support")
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
	for _, fixture := range strictJCalPropertyFixtures() {
		if present && fixture.component == "VTODO" && !components["VTODO"] {
			t.Notef("19e.19c VTODO variants skipped: component is not advertised")
			continue
		}
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalProperties(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-properties",
		Cases: []harness.Case{
			{
				ID: "19e.19c-jcal-standard-properties", Group: "strict-jcal-properties", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalPropertyRun,
			},
		},
	})
}
