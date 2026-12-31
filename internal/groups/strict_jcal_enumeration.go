package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictJCalEnumerationFixtures() []strictJCalValueFixture {
	fixtures := []strictJCalValueFixture{
		{name: "vtodo-status-needs-action", component: "VTODO", properties: []string{
			"STATUS:NEEDS-ACTION",
			"PERCENT-COMPLETE:0",
			"PRIORITY:9",
			"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:todo-needs-action@example.test",
		}},
		{name: "vtodo-status-in-process", component: "VTODO", properties: []string{
			"STATUS:IN-PROCESS",
			"PERCENT-COMPLETE:50",
			"ATTENDEE;PARTSTAT=IN-PROCESS:mailto:todo-in-process@example.test",
		}},
		{name: "vtodo-status-completed", component: "VTODO", properties: []string{
			"STATUS:COMPLETED",
			"COMPLETED:20260202T120000Z",
			"PERCENT-COMPLETE:100",
			"ATTENDEE;PARTSTAT=COMPLETED:mailto:todo-completed@example.test",
		}},
		{name: "vtodo-status-cancelled", component: "VTODO", properties: []string{"STATUS:CANCELLED"}},
		{name: "vtodo-attendee-common", component: "VTODO", properties: []string{
			"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:todo-common-needs@example.test",
			"ATTENDEE;PARTSTAT=ACCEPTED:mailto:todo-common-accepted@example.test",
			"ATTENDEE;PARTSTAT=DECLINED:mailto:todo-common-declined@example.test",
			"ATTENDEE;PARTSTAT=TENTATIVE:mailto:todo-common-tentative@example.test",
			"ATTENDEE;PARTSTAT=DELEGATED:mailto:todo-common-delegated@example.test",
			"ATTENDEE;PARTSTAT=X-CALDAVTEST-PARTSTAT:mailto:todo-x-name@example.test",
			"ATTENDEE;PARTSTAT=CALDAVTEST-PARTSTAT:mailto:todo-iana-token@example.test",
		}},
		{name: "vjournal-status-draft", component: "VJOURNAL", properties: []string{
			"STATUS:DRAFT",
			"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:journal-needs-action@example.test",
			"ATTENDEE;PARTSTAT=ACCEPTED:mailto:journal-accepted@example.test",
			"ATTENDEE;PARTSTAT=DECLINED:mailto:journal-declined@example.test",
			"ATTENDEE;PARTSTAT=X-CALDAVTEST-PARTSTAT:mailto:journal-x-name@example.test",
			"ATTENDEE;PARTSTAT=CALDAVTEST-PARTSTAT:mailto:journal-iana-token@example.test",
		}},
		{name: "vjournal-status-cancelled", component: "VJOURNAL", properties: []string{"STATUS:CANCELLED"}},
		{name: "vfreebusy-free", component: "VFREEBUSY", properties: []string{
			"DTEND:20260202T100000Z",
			"FREEBUSY;FBTYPE=FREE:20260202T090000Z/20260202T093000Z",
			"FREEBUSY;FBTYPE=X-CALDAVTEST-FBTYPE:20260202T093000Z/PT15M",
			"FREEBUSY;FBTYPE=CALDAVTEST-FBTYPE:20260202T094500Z/20260202T100000Z",
		}},
	}
	for index := range fixtures {
		fixtures[index].label = "19e.19i"
	}
	return fixtures
}

func strictJCalEnumerationRunCalendar(ctx context.Context, t *harness.T, component string, items []strictJCalValueFixture) error {
	if len(items) == 0 {
		return fmt.Errorf("no jCal enumeration fixtures allocated for %s", component)
	}
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-enumeration-"+strings.ToLower(component)), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-enumeration-"+strings.ToLower(component), component); err != nil {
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

func strictJCalEnumerationRun(ctx context.Context, t *harness.T) error {
	items := strictJCalEnumerationFixtures()
	supported := 0
	for _, component := range []string{"VTODO", "VJOURNAL", "VFREEBUSY"} {
		var selected []strictJCalValueFixture
		for _, fixture := range items {
			if fixture.component == component {
				selected = append(selected, fixture)
			}
		}
		if err := strictJCalEnumerationRunCalendar(ctx, t, component, selected); err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19e.19i %s variants skipped: %v", component, err)
				continue
			}
			return err
		}
		supported++
	}
	if supported == 0 {
		return fmt.Errorf("no jCal enumeration fixtures supported: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictJCalEnumeration(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-enumeration",
		Cases: []harness.Case{
			{
				ID: "19e.19i-jcal-component-enumerations", Group: "strict-jcal-enumeration", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalEnumerationRun,
			},
		},
	})
}
