package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/harness"
)

type strictRecurrenceSpec struct {
	component     string
	start         string
	rrule         string
	rid           string
	overrideStart string
	masterExtra   []string
	overrideExtra []string
	zone          bool
	withoutMaster bool
}

type strictRecurrenceProbeBuilder struct {
	uid    func(string) string
	probes []strictCalendarDataProbe
}

func strictRecurrenceBuild(uid string, spec strictRecurrenceSpec) *strictRequiredNode {
	root := &strictRequiredNode{name: "VCALENDAR", properties: []string{"VERSION:2.0", "PRODID:-//caldavtest//recurrence//EN"}}
	if spec.zone {
		root.children = append(root.children, strictRequiredZoneNode())
	}
	if !spec.withoutMaster {
		master := &strictRequiredNode{name: spec.component, properties: []string{"UID:" + uid, "DTSTAMP:20260101T000000Z"}}
		for _, property := range []string{spec.start, spec.rrule} {
			if property != "" {
				master.properties = append(master.properties, property)
			}
		}
		master.properties = append(master.properties, spec.masterExtra...)
		master.properties = append(master.properties, "SUMMARY:Recurrence master")
		root.children = append(root.children, master)
	}
	if spec.rid != "" || spec.withoutMaster {
		override := &strictRequiredNode{name: spec.component, properties: []string{"UID:" + uid, "DTSTAMP:20260101T000000Z"}}
		for _, property := range []string{spec.rid, spec.overrideStart} {
			if property != "" {
				override.properties = append(override.properties, property)
			}
		}
		override.properties = append(override.properties, spec.overrideExtra...)
		override.properties = append(override.properties, "SUMMARY:Recurrence override")
		root.children = append(root.children, override)
	}
	return root
}

func strictRecurrenceFormSpec(component, form string) strictRecurrenceSpec {
	spec := strictRecurrenceSpec{component: component, rrule: "RRULE:FREQ=DAILY;COUNT=3"}
	switch form {
	case "DATE":
		spec.start = "DTSTART;VALUE=DATE:20260601"
		spec.rid = "RECURRENCE-ID;VALUE=DATE:20260602"
		spec.overrideStart = "DTSTART;VALUE=DATE:20260603"
	case "FLOATING":
		spec.start = "DTSTART:20260601T100000"
		spec.rid = "RECURRENCE-ID:20260602T100000"
		spec.overrideStart = "DTSTART:20260603T120000"
	case "ZONED":
		spec.start = "DTSTART;TZID=Caldavtest-Required-Zone:20260601T100000"
		spec.rid = "RECURRENCE-ID;TZID=Caldavtest-Required-Zone:20260602T100000"
		spec.overrideStart = "DTSTART;TZID=Caldavtest-Required-Zone:20260603T120000"
		spec.zone = true
	default:
		spec.start = "DTSTART:20260601T100000Z"
		spec.rid = "RECURRENCE-ID:20260602T100000Z"
		spec.overrideStart = "DTSTART:20260603T120000Z"
	}
	return spec
}

func strictRecurrenceRuleSpec(component, form string) strictRecurrenceSpec {
	spec := strictRecurrenceFormSpec(component, form)
	spec.rid = ""
	spec.overrideStart = ""
	spec.overrideExtra = nil
	return spec
}

func strictRecurrenceReplaceMutation(component string, occurrence int, property, line string) func(*strictRequiredNode) error {
	return func(root *strictRequiredNode) error {
		return strictTemporalReplace(root, component, occurrence, property, line)
	}
}

func (b *strictRecurrenceProbeBuilder) add(name string, spec strictRecurrenceSpec, mutate func(*strictRequiredNode) error) error {
	uid := b.uid(name)
	baseline := strictRecurrenceBuild(uid, spec)
	invalid := strictRecurrenceBuild(uid, spec)
	if mutate != nil {
		if err := mutate(invalid); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	b.probes = append(b.probes, strictCalendarDataProbe{name: name, precondition: "valid-calendar-data", body: strictRequiredSerialize(invalid), baseline: strictRequiredSerialize(baseline)})
	return nil
}

func strictRecurrenceRuleProbes(builder *strictRecurrenceProbeBuilder, component string) error {
	prefix := strings.ToLower(component)
	base := strictRecurrenceRuleSpec(component, "UTC")
	for _, probe := range []struct {
		name  string
		rrule string
		base  string
	}{
		{name: "missing-freq", rrule: "RRULE:COUNT=3"},
		{name: "duplicate-freq", rrule: "RRULE:FREQ=DAILY;FREQ=WEEKLY;COUNT=3"},
		{name: "invalid-freq", rrule: "RRULE:FREQ=SOMETIMES;COUNT=3"},
		{name: "zero-count", rrule: "RRULE:FREQ=DAILY;COUNT=0"},
		{name: "negative-count", rrule: "RRULE:FREQ=DAILY;COUNT=-1"},
		{name: "zero-interval", rrule: "RRULE:FREQ=DAILY;INTERVAL=0;COUNT=3", base: "RRULE:FREQ=DAILY;INTERVAL=2;COUNT=3"},
		{name: "negative-interval", rrule: "RRULE:FREQ=DAILY;INTERVAL=-1;COUNT=3", base: "RRULE:FREQ=DAILY;INTERVAL=2;COUNT=3"},
		{name: "count-until", rrule: "RRULE:FREQ=DAILY;COUNT=2;UNTIL=20260603T100000Z"},
		{name: "duplicate-count", rrule: "RRULE:FREQ=DAILY;COUNT=2;COUNT=3"},
		{name: "malformed-until", rrule: "RRULE:FREQ=DAILY;UNTIL=NOT_A_DATE", base: "RRULE:FREQ=DAILY;UNTIL=20260603T100000Z"},
	} {
		spec := base
		if probe.base != "" {
			spec.rrule = probe.base
		}
		if err := builder.add(prefix+"-rrule-"+probe.name, spec, strictRecurrenceReplaceMutation(component, 0, "RRULE", probe.rrule)); err != nil {
			return err
		}
	}
	for _, probe := range []struct {
		name  string
		form  string
		rrule string
		base  string
	}{
		{name: "date-start-datetime-until", form: "DATE", base: "RRULE:FREQ=DAILY;UNTIL=20260603", rrule: "RRULE:FREQ=DAILY;UNTIL=20260603T100000Z"},
		{name: "utc-start-floating-until", form: "UTC", base: "RRULE:FREQ=DAILY;UNTIL=20260603T100000Z", rrule: "RRULE:FREQ=DAILY;UNTIL=20260603T100000"},
		{name: "zoned-start-floating-until", form: "ZONED", base: "RRULE:FREQ=DAILY;UNTIL=20260603T100000Z", rrule: "RRULE:FREQ=DAILY;UNTIL=20260603T100000"},
		{name: "floating-start-utc-until", form: "FLOATING", base: "RRULE:FREQ=DAILY;UNTIL=20260603T100000", rrule: "RRULE:FREQ=DAILY;UNTIL=20260603T100000Z"},
	} {
		spec := strictRecurrenceRuleSpec(component, probe.form)
		spec.rrule = probe.base
		if err := builder.add(prefix+"-rrule-"+probe.name, spec, strictRecurrenceReplaceMutation(component, 0, "RRULE", probe.rrule)); err != nil {
			return err
		}
	}
	return nil
}

func strictRecurrenceIDProbes(builder *strictRecurrenceProbeBuilder, component string) error {
	prefix := strings.ToLower(component)
	for _, probe := range []struct {
		name string
		form string
		rid  string
	}{
		{name: "date-start-datetime-rid", form: "DATE", rid: "RECURRENCE-ID:20260602T100000Z"},
		{name: "datetime-start-date-rid", form: "UTC", rid: "RECURRENCE-ID;VALUE=DATE:20260602"},
		{name: "floating-start-utc-rid", form: "FLOATING", rid: "RECURRENCE-ID:20260602T100000Z"},
		{name: "utc-start-floating-rid", form: "UTC", rid: "RECURRENCE-ID:20260602T100000"},
		{name: "outside-count-range", form: "UTC", rid: "RECURRENCE-ID:20260604T100000Z"},
		{name: "before-start", form: "UTC", rid: "RECURRENCE-ID:20260531T100000Z"},
		{name: "off-instance", form: "UTC", rid: "RECURRENCE-ID:20260602T110000Z"},
	} {
		if err := builder.add(prefix+"-recurrence-"+probe.name, strictRecurrenceFormSpec(component, probe.form), strictRecurrenceReplaceMutation(component, 1, "RECURRENCE-ID", probe.rid)); err != nil {
			return err
		}
	}
	rangeSpec := strictRecurrenceFormSpec(component, "UTC")
	rangeSpec.rid = "RECURRENCE-ID;RANGE=THISANDFUTURE:20260602T100000Z"
	if err := builder.add(prefix+"-recurrence-range-parameter", rangeSpec, strictRecurrenceReplaceMutation(component, 1, "RECURRENCE-ID", "RECURRENCE-ID;RANGE=THISANDPREVIOUS:20260602T100000Z")); err != nil {
		return err
	}
	return nil
}

func strictRecurrenceCalendarProbes(components []string, uid func(string) string) ([]strictCalendarDataProbe, error) {
	builder := &strictRecurrenceProbeBuilder{uid: uid}
	for _, component := range components {
		if err := strictRecurrenceRuleProbes(builder, component); err != nil {
			return nil, err
		}
		if err := strictRecurrenceIDProbes(builder, component); err != nil {
			return nil, err
		}
	}
	return builder.probes, nil
}

func strictRecurrenceValidControls(components []string, uid func(string) string) ([]strictTemporalControl, error) {
	var controls []strictTemporalControl
	for _, component := range components {
		prefix := strings.ToLower(component)
		rdate := strictRecurrenceFormSpec(component, "UTC")
		rdate.masterExtra = []string{"RDATE:20260605T100000Z"}
		rdate.rid = "RECURRENCE-ID:20260605T100000Z"
		rdate.overrideStart = "DTSTART:20260606T120000Z"
		name := "valid-" + prefix + "-rdate"
		controls = append(controls, strictTemporalControl{name: name, body: strictRequiredSerialize(strictRecurrenceBuild(uid(name), rdate))})
		exdate := strictRecurrenceFormSpec(component, "UTC")
		exdate.masterExtra = []string{"EXDATE:20260602T100000Z"}
		name = "valid-" + prefix + "-exdate-override"
		controls = append(controls, strictTemporalControl{name: name, body: strictRequiredSerialize(strictRecurrenceBuild(uid(name), exdate))})
		overrideOnly := strictRecurrenceFormSpec(component, "UTC")
		overrideOnly.withoutMaster = true
		overrideOnly.rrule = ""
		name = "valid-" + prefix + "-override-only"
		controls = append(controls, strictTemporalControl{name: name, body: strictRequiredSerialize(strictRecurrenceBuild(uid(name), overrideOnly))})
	}
	return controls, nil
}

func strictRunRecurrenceData(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-recurrence"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-recurrence", "VEVENT", "VTODO"); err != nil {
		return err
	}
	advertised, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !advertised["VEVENT"] {
		return fmt.Errorf("calendar fixture does not advertise VEVENT support")
	}
	components := []string{"VEVENT"}
	for _, component := range []string{"VTODO", "VJOURNAL"} {
		if !present || advertised[component] {
			components = append(components, component)
		} else {
			t.Notef("19e.10b %s variants skipped: component is not advertised", component)
		}
	}
	uid := func(name string) string {
		return fmt.Sprintf("strict-recurrence-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	controls, err := strictRecurrenceValidControls(components, uid)
	if err != nil {
		return err
	}
	for _, control := range controls {
		if err := strictTemporalValidControl(ctx, t, calendar, "19e.10b valid control", control); err != nil {
			return err
		}
	}
	probes, err := strictRecurrenceCalendarProbes(components, uid)
	if err != nil {
		return err
	}
	for _, probe := range probes {
		if err := strictRunCalendarDataProbe(ctx, t, calendar, probe); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictRecurrenceData(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-recurrence",
		Cases: []harness.Case{
			{
				ID: "19e.10b-calendar-recurrence", Group: "strict-calendar-recurrence", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunRecurrenceData,
			},
		},
	})
}
