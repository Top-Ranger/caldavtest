package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalParameterFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "attendee-parameters", properties: []string{`ATTENDEE;CN="Doe, John";CUTYPE=INDIVIDUAL;DELEGATED-FROM="mailto:boss@example.test","mailto:manager@example.test";DELEGATED-TO="mailto:assistant@example.test","mailto:team@example.test";DIR="https://example.test/directory/john.vcf";LANGUAGE=en;MEMBER="mailto:team@example.test","mailto:project@example.test";PARTSTAT=ACCEPTED;ROLE=REQ-PARTICIPANT;RSVP=TRUE;SENT-BY="mailto:assistant@example.test";VALUE=CAL-ADDRESS:mailto:john@example.test`}},
		{name: "organizer-parameters", organizer: `ORGANIZER;CN="Org Anizer";DIR="https://example.test/organizer.vcf";LANGUAGE=fr;SENT-BY="mailto:assistant@example.test";VALUE=CAL-ADDRESS:mailto:organizer@example.test`},
		{name: "altrep-contact-location", properties: []string{`CONTACT;ALTREP="https://example.test/contact.vcf":Helpdesk\, Floor 2`, `LOCATION;ALTREP="https://example.test/room":Room\, Hall`}},
		{name: "class-transparency", properties: []string{"CLASS:CONFIDENTIAL", "TRANSP:TRANSPARENT"}},
		{name: "related-to", properties: []string{"RELATED-TO;RELTYPE=SIBLING:strict-jcal-parent@example.test"}},
		{name: "recurrence-range", start: "DTSTART;VALUE=DATE:20260202", properties: []string{"RECURRENCE-ID;RANGE=THISANDFUTURE;VALUE=DATE:20260202"}},
		{name: "alarm-audio-repeat", components: []string{"BEGIN:VALARM", "ACTION:AUDIO", "TRIGGER:-PT15M", "ATTACH;FMTTYPE=audio/basic:https://example.test/alarm.au", "DURATION:PT5M", "REPEAT:2", "END:VALARM"}},
		{name: "alarm-email", components: []string{"BEGIN:VALARM", "ACTION:EMAIL", "TRIGGER:-PT10M", "SUMMARY:Alarm summary", "DESCRIPTION:Alarm body", "ATTENDEE:mailto:alice@example.test", "END:VALARM"}},
		{name: "trigger-related-end", properties: []string{"DTEND:20260202T100000Z"}, components: []string{"BEGIN:VALARM", "ACTION:DISPLAY", "TRIGGER;RELATED=END:-PT15M", "DESCRIPTION:Reminder", "END:VALARM"}},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19d"
	}
	return fixtures
}

func strictJCalParameterRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-parameters"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-parameters", "VEVENT"); err != nil {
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
	for _, fixture := range strictJCalParameterFixtures() {
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalParameters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-parameters",
		Cases: []harness.Case{
			{
				ID: "19e.19d-jcal-standard-parameters", Group: "strict-jcal-parameters", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalParameterRun,
			},
		},
	})
}
