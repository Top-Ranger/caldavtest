package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalVariantFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "attendee-group", properties: []string{`ATTENDEE;CUTYPE=GROUP;PARTSTAT=DECLINED;ROLE=OPT-PARTICIPANT;RSVP=FALSE:mailto:group@example.test`}},
		{name: "attendee-resource", properties: []string{`ATTENDEE;CUTYPE=RESOURCE;PARTSTAT=TENTATIVE;ROLE=NON-PARTICIPANT:mailto:resource@example.test`}},
		{name: "attendee-room", properties: []string{`ATTENDEE;CUTYPE=ROOM;PARTSTAT=NEEDS-ACTION;ROLE=CHAIR:mailto:room@example.test`}},
		{name: "attendee-unknown", properties: []string{`ATTENDEE;CUTYPE=UNKNOWN;PARTSTAT=DELEGATED;ROLE=REQ-PARTICIPANT:mailto:unknown@example.test`}},
		{name: "attendee-extension-tokens", properties: []string{
			`ATTENDEE;CUTYPE=X-CALDAVTEST-CUTYPE;PARTSTAT=CALDAVTEST-PARTSTAT;ROLE=X-CALDAVTEST-ROLE:mailto:x-name@example.test`,
			`ATTENDEE;CUTYPE=CALDAVTEST-CUTYPE;PARTSTAT=X-CALDAVTEST-PARTSTAT;ROLE=CALDAVTEST-ROLE:mailto:iana-token@example.test`,
		}},
		{name: "event-status-tentative", properties: []string{"STATUS:TENTATIVE", "CLASS:PUBLIC", "TRANSP:OPAQUE"}},
		{name: "event-status-cancelled", properties: []string{"STATUS:CANCELLED"}},
		{name: "related-child", properties: []string{"RELATED-TO;RELTYPE=CHILD:strict-jcal-child@example.test"}},
		{name: "action-x-name", components: []string{"BEGIN:VALARM", "ACTION:X-CALDAVTEST-ACTION", "TRIGGER:-PT15M", "DESCRIPTION:Extension action", "END:VALARM"}},
		{name: "action-iana-token", components: []string{"BEGIN:VALARM", "ACTION:CALDAVTEST-ACTION", "TRIGGER:-PT15M", "DESCRIPTION:Registered action", "END:VALARM"}},
		{name: "scalar-boundaries", properties: []string{
			"X-CALDAVTEST-BOOLEAN;VALUE=BOOLEAN:FALSE",
			"X-CALDAVTEST-INTEGER;VALUE=INTEGER:0",
			"X-CALDAVTEST-FLOAT;VALUE=FLOAT:-0.125",
			"PRIORITY:0",
			"SEQUENCE:0",
		}},
		{name: "utc-offset-seconds", properties: []string{"X-CALDAVTEST-OFFSET;VALUE=UTC-OFFSET:-053015"}},
		{name: "procedure-alarm", components: []string{"BEGIN:VALARM", "ACTION:PROCEDURE", "TRIGGER:-PT15M", "ATTACH;FMTTYPE=text/plain:https://example.test/procedure.txt", "DESCRIPTION:Procedure reminder", "END:VALARM"}},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19h"
	}
	return fixtures
}

func strictJCalVariantRunProcedure(ctx context.Context, t *harness.T, calendar string, fixture strictJCalValueFixture) error {
	uid := fmt.Sprintf("strict-jcal-variant-%s-%x@caldavtest.local", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, fixture.name+".ics")
	source := strictJCalValueSource(uid, fixture)
	expected, err := strictJCalValuePlainComponent(source)
	if err != nil {
		return fmt.Errorf("invalid %s source fixture: %w", fixture.name, err)
	}
	label := strictJCalValueLabel(fixture) + " " + fixture.name
	created, err := strictPutCalendarData(ctx, t, path, source, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" source PUT", created)
	switch created.Status {
	case 200, 201, 204:
		t.Notef("%s: PROCEDURE accepted; Appendix A deprecation and actionvalue iana-token tension recorded", label)
		if err := strictJCalValueGET(ctx, t, path, fixture, expected); err != nil {
			return err
		}
		return strictJCalValueSourceGET(ctx, t, path, fixture, expected)
	case 403, 409:
		if strictExpectPrecondition(t, label+" rejection", created.Body, caldavNamespace, "valid-calendar-data") == nil {
			return fmt.Errorf("%s rejection lacked CALDAV:valid-calendar-data", fixture.name)
		}
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" rejected GET", stored)
		if stored.Status != 404 {
			t.Errorf("%s: rejected GET returned HTTP %d, want 404", label, stored.Status)
			return fmt.Errorf("%s rejection changed stored state", fixture.name)
		}
		t.Notef("%s: PROCEDURE rejected; Appendix A deprecation and actionvalue iana-token tension recorded", label)
		return nil
	default:
		t.Errorf("%s: PUT returned HTTP %d, want 200/201/204 or exact 403/409 valid-calendar-data", label, created.Status)
		return fmt.Errorf("%s returned HTTP %d", fixture.name, created.Status)
	}
}

func strictJCalVariantRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-variants"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-variants", "VEVENT"); err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components["VEVENT"] {
		return fmt.Errorf("fixture calendar does not advertise VEVENT support: %w", fixtures.ErrUnsupported)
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
	for _, fixture := range strictJCalVariantFixtures() {
		if fixture.name == "procedure-alarm" {
			if err := strictJCalVariantRunProcedure(ctx, t, calendar, fixture); err != nil {
				return err
			}
			continue
		}
		if err := strictJCalValueRunFixture(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictJCalVariants(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-variants",
		Cases: []harness.Case{
			{
				ID: "19e.19h-jcal-enumeration-variants", Group: "strict-jcal-variants", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalVariantRun,
			},
		},
	})
}
