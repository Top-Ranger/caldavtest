package groups

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictTemporalSpec struct {
	component string
	start     string
	end       string
	duration  string
	extra     []string
}

type strictTemporalProbeBuilder struct {
	uid    func(string) string
	probes []strictCalendarDataProbe
}

type strictTemporalControl struct {
	name string
	body []byte
}

func strictTemporalBuild(uid string, spec strictTemporalSpec) *strictRequiredNode {
	root := &strictRequiredNode{name: "VCALENDAR", properties: []string{"VERSION:2.0", "PRODID:-//caldavtest//temporal//EN"}}
	component := &strictRequiredNode{name: spec.component, properties: []string{"UID:" + uid, "DTSTAMP:20260101T000000Z"}}
	for _, property := range []string{spec.start, spec.end, spec.duration} {
		if property != "" {
			component.properties = append(component.properties, property)
		}
	}
	component.properties = append(component.properties, spec.extra...)
	component.properties = append(component.properties, "SUMMARY:Temporal "+spec.component)
	root.children = []*strictRequiredNode{component}
	return root
}

func strictTemporalEventSpec() strictTemporalSpec {
	return strictTemporalSpec{component: "VEVENT", start: "DTSTART:20260601T100000Z", end: "DTEND:20260601T110000Z"}
}

func strictTemporalTodoSpec() strictTemporalSpec {
	return strictTemporalSpec{component: "VTODO", start: "DTSTART:20260601T100000Z", end: "DUE:20260602T100000Z"}
}

func strictTemporalDurationSpec(component string, date bool) strictTemporalSpec {
	spec := strictTemporalSpec{component: component, start: "DTSTART:20260601T100000Z", duration: "DURATION:PT1H"}
	if date {
		spec.start = "DTSTART;VALUE=DATE:20260601"
		spec.duration = "DURATION:P1D"
	}
	return spec
}

func strictTemporalComponent(root *strictRequiredNode, name string, occurrence int) *strictRequiredNode {
	for _, child := range root.children {
		if child.name != name {
			continue
		}
		if occurrence == 0 {
			return child
		}
		occurrence--
	}
	return nil
}

func strictTemporalReplace(root *strictRequiredNode, component string, occurrence int, property, line string) error {
	node := strictTemporalComponent(root, component, occurrence)
	if node == nil {
		return fmt.Errorf("component %s occurrence %d not found", component, occurrence)
	}
	for i, candidate := range node.properties {
		if strictRequiredPropertyName(candidate) == property {
			node.properties[i] = line
			return nil
		}
	}
	return fmt.Errorf("property %s in %s occurrence %d not found", property, component, occurrence)
}

func strictTemporalAdd(root *strictRequiredNode, component string, occurrence int, line string) error {
	node := strictTemporalComponent(root, component, occurrence)
	if node == nil {
		return fmt.Errorf("component %s occurrence %d not found", component, occurrence)
	}
	node.properties = append(node.properties, line)
	return nil
}

func (b *strictTemporalProbeBuilder) add(name string, spec strictTemporalSpec, mutate func(*strictRequiredNode) error) error {
	uid := b.uid(name)
	baseline := strictTemporalBuild(uid, spec)
	invalid := strictTemporalBuild(uid, spec)
	if mutate != nil {
		if err := mutate(invalid); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	b.probes = append(b.probes, strictCalendarDataProbe{name: name, precondition: "valid-calendar-data", body: strictRequiredSerialize(invalid), baseline: strictRequiredSerialize(baseline)})
	return nil
}

func strictTemporalReplaceMutation(component, property, line string) func(*strictRequiredNode) error {
	return func(root *strictRequiredNode) error {
		return strictTemporalReplace(root, component, 0, property, line)
	}
}

func strictTemporalAddMutation(component, line string) func(*strictRequiredNode) error {
	return func(root *strictRequiredNode) error {
		return strictTemporalAdd(root, component, 0, line)
	}
}

func strictTemporalDateProbes(components []string, uid func(string) string) ([]strictCalendarDataProbe, error) {
	builder := &strictTemporalProbeBuilder{uid: uid}
	enabled := map[string]bool{}
	for _, component := range components {
		enabled[component] = true
	}
	if enabled["VEVENT"] {
		event := strictTemporalEventSpec()
		if err := builder.add("event-dtend-duration-exclusion", event, strictTemporalAddMutation("VEVENT", "DURATION:PT1H")); err != nil {
			return nil, err
		}
		for _, probe := range []struct {
			name  string
			start string
			end   string
			line  string
		}{
			{name: "event-dtend-equal", start: event.start, end: event.end, line: "DTEND:20260601T100000Z"},
			{name: "event-dtend-before", start: event.start, end: event.end, line: "DTEND:20260601T090000Z"},
			{name: "event-date-start-datetime-end", start: "DTSTART;VALUE=DATE:20260601", end: "DTEND;VALUE=DATE:20260602", line: "DTEND:20260602T110000Z"},
			{name: "event-datetime-start-date-end", start: event.start, end: event.end, line: "DTEND;VALUE=DATE:20260602"},
			{name: "event-floating-start-utc-end", start: "DTSTART:20260601T100000", end: "DTEND:20260601T110000", line: "DTEND:20260601T110000Z"},
			{name: "event-utc-start-floating-end", start: event.start, end: event.end, line: "DTEND:20260601T110000"},
		} {
			spec := event
			spec.start = probe.start
			spec.end = probe.end
			if err := builder.add(probe.name, spec, strictTemporalReplaceMutation("VEVENT", "DTEND", probe.line)); err != nil {
				return nil, err
			}
		}
	}
	if enabled["VTODO"] {
		todo := strictTemporalTodoSpec()
		if err := builder.add("todo-due-duration-exclusion", todo, strictTemporalAddMutation("VTODO", "DURATION:PT1H")); err != nil {
			return nil, err
		}
		for _, probe := range []struct {
			name  string
			start string
			end   string
			line  string
		}{
			{name: "todo-due-before", start: todo.start, end: todo.end, line: "DUE:20260531T100000Z"},
			{name: "todo-date-start-datetime-due", start: "DTSTART;VALUE=DATE:20260601", end: "DUE;VALUE=DATE:20260602", line: "DUE:20260602T110000Z"},
			{name: "todo-datetime-start-date-due", start: todo.start, end: todo.end, line: "DUE;VALUE=DATE:20260602"},
			{name: "todo-floating-start-utc-due", start: "DTSTART:20260601T100000", end: "DUE:20260602T100000", line: "DUE:20260602T100000Z"},
			{name: "todo-utc-start-floating-due", start: todo.start, end: todo.end, line: "DUE:20260602T100000"},
		} {
			spec := todo
			spec.start = probe.start
			spec.end = probe.end
			if err := builder.add(probe.name, spec, strictTemporalReplaceMutation("VTODO", "DUE", probe.line)); err != nil {
				return nil, err
			}
		}
	}
	for _, probe := range []struct {
		name      string
		component string
		date      bool
		value     string
	}{
		{name: "event-duration-zero-day", component: "VEVENT", value: "P0D"},
		{name: "event-duration-zero-time", component: "VEVENT", value: "PT0S"},
		{name: "event-duration-negative", component: "VEVENT", value: "-P1D"},
		{name: "event-duration-missing-p", component: "VEVENT", value: "1D"},
		{name: "event-duration-years", component: "VEVENT", value: "P1Y"},
		{name: "event-duration-months", component: "VEVENT", value: "P1M"},
		{name: "event-duration-empty-time", component: "VEVENT", value: "PT"},
		{name: "event-duration-trailing-time", component: "VEVENT", value: "P1DT"},
		{name: "event-date-duration-time", component: "VEVENT", date: true, value: "PT1H"},
		{name: "todo-duration-zero", component: "VTODO", value: "PT0S"},
		{name: "todo-duration-negative", component: "VTODO", value: "-P1D"},
		{name: "todo-date-duration-time", component: "VTODO", date: true, value: "PT1H"},
	} {
		if !enabled[probe.component] {
			continue
		}
		if err := builder.add(probe.name, strictTemporalDurationSpec(probe.component, probe.date), strictTemporalReplaceMutation(probe.component, "DURATION", "DURATION:"+probe.value)); err != nil {
			return nil, err
		}
	}
	return builder.probes, nil
}

func strictTemporalControlBody(name string, spec strictTemporalSpec, uid func(string) string, mutate func(*strictRequiredNode) error) (strictTemporalControl, error) {
	root := strictTemporalBuild(uid(name), spec)
	if mutate != nil {
		if err := mutate(root); err != nil {
			return strictTemporalControl{}, fmt.Errorf("%s: %w", name, err)
		}
	}
	return strictTemporalControl{name: name, body: strictRequiredSerialize(root)}, nil
}

func strictTemporalValidControls(components []string, uid func(string) string) ([]strictTemporalControl, error) {
	enabled := map[string]bool{}
	for _, component := range components {
		enabled[component] = true
	}
	var controls []strictTemporalControl
	for _, probe := range []struct {
		name      string
		component string
		date      bool
		value     string
	}{
		{name: "valid-event-duration-positive-sign", component: "VEVENT", value: "+P1D"},
		{name: "valid-event-duration-week", component: "VEVENT", value: "P1W"},
		{name: "valid-event-duration-minute", component: "VEVENT", value: "PT1M"},
		{name: "valid-todo-duration-week", component: "VTODO", date: true, value: "P1W"},
	} {
		if !enabled[probe.component] {
			continue
		}
		control, err := strictTemporalControlBody(probe.name, strictTemporalDurationSpec(probe.component, probe.date), uid, strictTemporalReplaceMutation(probe.component, "DURATION", "DURATION:"+probe.value))
		if err != nil {
			return nil, err
		}
		controls = append(controls, control)
	}
	return controls, nil
}

func strictTemporalDurationSeconds(value string) (*big.Int, error) {
	upper := strings.ToUpper(strings.TrimSpace(value))
	matches := strictAvailabilityDurationPattern.FindStringSubmatch(upper)
	if matches == nil {
		return nil, fmt.Errorf("invalid duration %q", value)
	}
	units := map[int]int64{2: 7 * 24 * 60 * 60, 3: 24 * 60 * 60, 4: 60 * 60, 5: 60, 6: 1, 7: 60 * 60, 8: 60, 9: 1}
	seconds := new(big.Int)
	present := false
	for index, unit := range units {
		if matches[index] == "" {
			continue
		}
		present = true
		number, ok := new(big.Int).SetString(matches[index], 10)
		if !ok {
			return nil, fmt.Errorf("invalid duration component %q", matches[index])
		}
		number.Mul(number, big.NewInt(unit))
		seconds.Add(seconds, number)
	}
	if !present || strings.HasSuffix(upper, "T") {
		return nil, fmt.Errorf("empty duration %q", value)
	}
	if matches[1] == "-" {
		seconds.Neg(seconds)
	}
	if seconds.Sign() <= 0 {
		return nil, fmt.Errorf("DURATION is not positive %q", value)
	}
	return seconds, nil
}

func strictTemporalCanonicalDurations(body []byte) ([]byte, error) {
	lines := ical.Unfold(string(body))
	for index, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		name := strictICalSplitUnquoted(parts[0], ';')[0]
		if !strings.EqualFold(strings.TrimSpace(name), "DURATION") {
			continue
		}
		seconds, err := strictTemporalDurationSeconds(strings.Join(parts[1:], ":"))
		if err != nil {
			return nil, err
		}
		lines[index] = parts[0] + ":" + seconds.String()
	}
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictTemporalSemanticEqual(expected, actual []byte) (bool, error) {
	canonicalExpected, err := strictTemporalCanonicalDurations(expected)
	if err != nil {
		return false, fmt.Errorf("expected DURATION: %w", err)
	}
	canonicalActual, err := strictTemporalCanonicalDurations(actual)
	if err != nil {
		return false, fmt.Errorf("stored DURATION: %w", err)
	}
	return ical.EqualUnordered(canonicalExpected, canonicalActual), nil
}

func strictTemporalValidControl(ctx context.Context, t *harness.T, calendar, label string, control strictTemporalControl) error {
	path := fixtures.JoinPath(calendar, control.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, control.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" "+control.name+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s %s PUT returned HTTP %d", label, control.name, resp.Status)
	}
	stored, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" "+control.name+" GET", stored, 200) {
		return fmt.Errorf("%s %s GET returned HTTP %d", label, control.name, stored.Status)
	}
	equal, err := strictTemporalSemanticEqual(control.body, stored.Body)
	if err != nil {
		t.Errorf("%s %s: %v", label, control.name, err)
	} else if !equal {
		t.Errorf("%s %s: valid control changed semantically", label, control.name)
	}
	return nil
}

func strictTemporalDueEquality(ctx context.Context, t *harness.T, calendar string, uid func(string) string) error {
	const label = "19e.10a DUE equality"
	control, err := strictTemporalControlBody("due-equality", strictTemporalTodoSpec(), uid, strictTemporalReplaceMutation("VTODO", "DUE", "DUE:20260601T100000Z"))
	if err != nil {
		return err
	}
	path := fixtures.JoinPath(calendar, control.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, control.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", resp)
	switch resp.Status {
	case 200, 201, 204:
		t.Notef("%s accepted; RFC 5545 strictly-later and RFC 4791 equal-or-later conflict recorded", label)
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" accepted GET", stored, 200) {
			return fmt.Errorf("%s accepted GET returned HTTP %d", label, stored.Status)
		}
		equal, err := strictTemporalSemanticEqual(control.body, stored.Body)
		if err != nil {
			t.Errorf("%s: %v", label, err)
		} else if !equal {
			t.Errorf("%s: accepted object changed semantically", label)
		}
	case 403, 409:
		if strictExpectPrecondition(t, label+" rejection", resp.Body, caldavNamespace, "valid-calendar-data") != nil {
			t.Notef("%s rejected; RFC 5545 strictly-later and RFC 4791 equal-or-later conflict recorded", label)
		}
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" rejected GET", stored, 404) {
			return fmt.Errorf("%s rejected GET returned HTTP %d", label, stored.Status)
		}
	default:
		t.Errorf("%s: PUT returned HTTP %d, want 200/201/204 or 403/409", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
	return nil
}

func strictRunTemporalData(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-date-duration"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-date-duration", "VEVENT", "VTODO"); err != nil {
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
	if !present || advertised["VTODO"] {
		components = append(components, "VTODO")
	} else {
		t.Notef("19e.10a VTODO variants skipped: component is not advertised")
	}
	uid := func(name string) string {
		return fmt.Sprintf("strict-temporal-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	controls, err := strictTemporalValidControls(components, uid)
	if err != nil {
		return err
	}
	for _, control := range controls {
		if err := strictTemporalValidControl(ctx, t, calendar, "19e.10a valid control", control); err != nil {
			return err
		}
	}
	if len(components) == 2 {
		if err := strictTemporalDueEquality(ctx, t, calendar, uid); err != nil {
			return err
		}
	}
	probes, err := strictTemporalDateProbes(components, uid)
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

func registerStrictTemporalData(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-date-duration",
		Cases: []harness.Case{
			{
				ID: "19e.10a-calendar-date-duration", Group: "strict-calendar-date-duration", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunTemporalData,
			},
		},
	})
}
