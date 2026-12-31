package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAlarmSpec struct {
	parent     string
	properties []string
	alarms     []*strictRequiredNode
}

type strictAlarmProbeBuilder struct {
	uid    func(string) string
	probes []strictCalendarDataProbe
}

func strictAlarmParentProperties(parent string) []string {
	switch parent {
	case "VEVENT":
		return []string{"DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "SUMMARY:Alarm event"}
	case "VTODO":
		return []string{"DTSTART:20260601T100000Z", "DUE:20260602T100000Z", "SUMMARY:Alarm task"}
	case "VJOURNAL":
		return []string{"DTSTART;VALUE=DATE:20260601", "SUMMARY:Alarm journal"}
	case "VFREEBUSY":
		return []string{"DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "FREEBUSY:20260601T100000Z/20260601T110000Z"}
	}
	return nil
}

func strictAlarmNode(action string) *strictRequiredNode {
	node := &strictRequiredNode{name: "VALARM"}
	switch action {
	case "EMAIL":
		node.properties = []string{"ACTION:EMAIL", "DESCRIPTION:Alarm body", "SUMMARY:Alarm subject", "ATTENDEE:mailto:alice@example.com", "TRIGGER:-PT15M"}
	case "AUDIO":
		node.properties = []string{"ACTION:AUDIO", "TRIGGER:-PT15M", "ATTACH;FMTTYPE=audio/basic:urn:caldavtest:audio:bell"}
	default:
		node.properties = []string{"ACTION:DISPLAY", "DESCRIPTION:Alarm text", "TRIGGER:-PT15M"}
	}
	return node
}

func strictAlarmParentSpec(parent, action string) strictAlarmSpec {
	spec := strictAlarmSpec{parent: parent, alarms: []*strictRequiredNode{strictAlarmNode(action)}}
	if parent != "" {
		spec.properties = strictAlarmParentProperties(parent)
	}
	return spec
}

func strictAlarmClone(node *strictRequiredNode) *strictRequiredNode {
	if node == nil {
		return nil
	}
	clone := &strictRequiredNode{name: node.name, properties: append([]string(nil), node.properties...)}
	for _, child := range node.children {
		clone.children = append(clone.children, strictAlarmClone(child))
	}
	return clone
}

func strictAlarmBuild(uid string, spec strictAlarmSpec) *strictRequiredNode {
	root := &strictRequiredNode{name: "VCALENDAR", properties: []string{"VERSION:2.0", "PRODID:-//caldavtest//alarm//EN"}}
	if spec.parent == "" {
		for _, alarm := range spec.alarms {
			root.children = append(root.children, strictAlarmClone(alarm))
		}
		return root
	}
	properties := spec.properties
	if properties == nil {
		properties = strictAlarmParentProperties(spec.parent)
	}
	parent := &strictRequiredNode{name: spec.parent, properties: []string{"UID:" + uid, "DTSTAMP:20260101T000000Z"}}
	parent.properties = append(parent.properties, properties...)
	for _, alarm := range spec.alarms {
		parent.children = append(parent.children, strictAlarmClone(alarm))
	}
	root.children = []*strictRequiredNode{parent}
	return root
}

func strictAlarmFindAll(root *strictRequiredNode) []*strictRequiredNode {
	var alarms []*strictRequiredNode
	var walk func(*strictRequiredNode)
	walk = func(node *strictRequiredNode) {
		if node.name == "VALARM" {
			alarms = append(alarms, node)
		}
		for _, child := range node.children {
			walk(child)
		}
	}
	walk(root)
	return alarms
}

func strictAlarmMutation(occurrence int, property, action, line string) func(*strictRequiredNode) error {
	return func(root *strictRequiredNode) error {
		alarms := strictAlarmFindAll(root)
		if occurrence >= len(alarms) {
			return fmt.Errorf("alarm occurrence %d not found", occurrence)
		}
		alarm := alarms[occurrence]
		if action == "add" {
			alarm.properties = append(alarm.properties, line)
			return nil
		}
		index := -1
		for i, candidate := range alarm.properties {
			if strictRequiredPropertyName(candidate) == property {
				index = i
				break
			}
		}
		if index < 0 {
			return fmt.Errorf("alarm property %s not found", property)
		}
		switch action {
		case "remove":
			alarm.properties = append(alarm.properties[:index], alarm.properties[index+1:]...)
		case "duplicate":
			alarm.properties = append(alarm.properties, "")
			copy(alarm.properties[index+2:], alarm.properties[index+1:])
			alarm.properties[index+1] = alarm.properties[index]
		case "replace":
			alarm.properties[index] = line
		default:
			return fmt.Errorf("unknown alarm mutation %q", action)
		}
		return nil
	}
}

func (b *strictAlarmProbeBuilder) add(name string, spec strictAlarmSpec, mutate func(*strictRequiredNode) error) error {
	uid := b.uid(name)
	baseline := strictAlarmBuild(uid, spec)
	invalid := strictAlarmBuild(uid, spec)
	if mutate != nil {
		if err := mutate(invalid); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	b.probes = append(b.probes, strictCalendarDataProbe{name: name, precondition: "valid-calendar-data", body: strictRequiredSerialize(invalid), baseline: strictRequiredSerialize(baseline)})
	return nil
}

func (b *strictAlarmProbeBuilder) addPair(name string, invalidSpec, baselineSpec strictAlarmSpec) error {
	uid := b.uid(name)
	b.probes = append(b.probes, strictCalendarDataProbe{name: name, precondition: "valid-calendar-data", body: strictRequiredSerialize(strictAlarmBuild(uid, invalidSpec)), baseline: strictRequiredSerialize(strictAlarmBuild(uid, baselineSpec))})
	return nil
}

func strictAlarmCalendarProbes(enabled map[string]bool, uid func(string) string) ([]strictCalendarDataProbe, error) {
	builder := &strictAlarmProbeBuilder{uid: uid}
	baseline := strictAlarmParentSpec("VEVENT", "DISPLAY")
	rootAlarm := strictAlarmParentSpec("", "DISPLAY")
	if err := builder.addPair("alarm-root-placement", rootAlarm, baseline); err != nil {
		return nil, err
	}
	outer := strictAlarmNode("DISPLAY")
	outer.children = []*strictRequiredNode{strictAlarmNode("DISPLAY")}
	nested := strictAlarmSpec{parent: "VEVENT", properties: strictAlarmParentProperties("VEVENT"), alarms: []*strictRequiredNode{outer}}
	if err := builder.addPair("alarm-nested", nested, baseline); err != nil {
		return nil, err
	}
	for _, parent := range []string{"VJOURNAL", "VFREEBUSY"} {
		if !enabled[parent] {
			continue
		}
		if err := builder.addPair("alarm-"+strings.ToLower(parent)+"-placement", strictAlarmParentSpec(parent, "DISPLAY"), baseline); err != nil {
			return nil, err
		}
	}
	for _, probe := range []struct {
		name     string
		action   string
		property string
		mutation string
		line     string
		prepare  func(*strictRequiredNode)
	}{
		{name: "missing-action", action: "DISPLAY", property: "ACTION", mutation: "remove"},
		{name: "duplicate-action", action: "DISPLAY", property: "ACTION", mutation: "duplicate", line: "ACTION:DISPLAY"},
		{name: "missing-trigger", action: "DISPLAY", property: "TRIGGER", mutation: "remove"},
		{name: "duplicate-trigger", action: "DISPLAY", property: "TRIGGER", mutation: "duplicate", line: "TRIGGER:-PT15M"},
		{name: "display-duplicate-description", action: "DISPLAY", property: "DESCRIPTION", mutation: "duplicate", line: "DESCRIPTION:Alarm text"},
		{name: "duplicate-duration", action: "DISPLAY", property: "DURATION", mutation: "duplicate", line: "DURATION:PT15M", prepare: func(alarm *strictRequiredNode) {
			alarm.properties = append(alarm.properties, "DURATION:PT15M", "REPEAT:2")
		}},
		{name: "duplicate-repeat", action: "DISPLAY", property: "REPEAT", mutation: "duplicate", line: "REPEAT:2", prepare: func(alarm *strictRequiredNode) {
			alarm.properties = append(alarm.properties, "DURATION:PT15M", "REPEAT:2")
		}},
		{name: "repeat-without-duration", action: "DISPLAY", property: "REPEAT", mutation: "add", line: "REPEAT:2"},
		{name: "duration-without-repeat", action: "DISPLAY", property: "DURATION", mutation: "add", line: "DURATION:PT15M"},
		{name: "display-missing-description", action: "DISPLAY", property: "DESCRIPTION", mutation: "remove"},
		{name: "display-summary", action: "DISPLAY", property: "SUMMARY", mutation: "add", line: "SUMMARY:Not allowed"},
		{name: "display-attendee", action: "DISPLAY", property: "ATTENDEE", mutation: "add", line: "ATTENDEE:mailto:alice@example.com"},
		{name: "display-attach", action: "DISPLAY", property: "ATTACH", mutation: "add", line: "ATTACH:urn:caldavtest:not-allowed"},
		{name: "email-missing-description", action: "EMAIL", property: "DESCRIPTION", mutation: "remove"},
		{name: "email-duplicate-description", action: "EMAIL", property: "DESCRIPTION", mutation: "duplicate", line: "DESCRIPTION:Alarm body"},
		{name: "email-missing-summary", action: "EMAIL", property: "SUMMARY", mutation: "remove"},
		{name: "email-duplicate-summary", action: "EMAIL", property: "SUMMARY", mutation: "duplicate", line: "SUMMARY:Alarm subject"},
		{name: "email-missing-attendee", action: "EMAIL", property: "ATTENDEE", mutation: "remove"},
		{name: "audio-multiple-attach", action: "AUDIO", property: "ATTACH", mutation: "add", line: "ATTACH;FMTTYPE=audio/basic:urn:caldavtest:audio:second"},
		{name: "audio-description", action: "AUDIO", property: "DESCRIPTION", mutation: "add", line: "DESCRIPTION:Not allowed"},
		{name: "audio-summary", action: "AUDIO", property: "SUMMARY", mutation: "add", line: "SUMMARY:Not allowed"},
		{name: "audio-attendee", action: "AUDIO", property: "ATTENDEE", mutation: "add", line: "ATTENDEE:mailto:alice@example.com"},
		{name: "absolute-related", action: "DISPLAY", property: "TRIGGER", mutation: "replace", line: "TRIGGER;VALUE=DATE-TIME;RELATED=END:20260601T100000Z"},
		{name: "absolute-non-utc", action: "DISPLAY", property: "TRIGGER", mutation: "replace", line: "TRIGGER;VALUE=DATE-TIME:20260601T100000"},
		{name: "invalid-related", action: "DISPLAY", property: "TRIGGER", mutation: "replace", line: "TRIGGER;RELATED=MIDDLE:-PT15M"},
	} {
		spec := strictAlarmParentSpec("VEVENT", probe.action)
		if probe.prepare != nil {
			probe.prepare(spec.alarms[0])
		}
		if err := builder.add("alarm-"+probe.name, spec, strictAlarmMutation(0, probe.property, probe.mutation, probe.line)); err != nil {
			return nil, err
		}
	}
	if enabled["VTODO"] {
		todo := strictAlarmParentSpec("VTODO", "DISPLAY")
		if err := builder.add("alarm-todo-start-without-dtstart", todo, func(root *strictRequiredNode) error {
			return strictRequiredMutate(root, strictRequiredMutation{path: []string{"VCALENDAR", "VTODO"}, property: "DTSTART", action: "remove-property"})
		}); err != nil {
			return nil, err
		}
		if err := builder.add("alarm-todo-end-without-end", todo, func(root *strictRequiredNode) error {
			if err := strictAlarmMutation(0, "TRIGGER", "replace", "TRIGGER;RELATED=END:-PT15M")(root); err != nil {
				return err
			}
			return strictRequiredMutate(root, strictRequiredMutation{path: []string{"VCALENDAR", "VTODO"}, property: "DUE", action: "remove-property"})
		}); err != nil {
			return nil, err
		}
	}
	eventEnd := strictAlarmParentSpec("VEVENT", "DISPLAY")
	if err := builder.add("alarm-event-end-without-end", eventEnd, func(root *strictRequiredNode) error {
		if err := strictAlarmMutation(0, "TRIGGER", "replace", "TRIGGER;RELATED=END:-PT15M")(root); err != nil {
			return err
		}
		return strictRequiredMutate(root, strictRequiredMutation{path: []string{"VCALENDAR", "VEVENT"}, property: "DTEND", action: "remove-property"})
	}); err != nil {
		return nil, err
	}
	return builder.probes, nil
}

func strictAlarmControl(name string, spec strictAlarmSpec, uid func(string) string) strictTemporalControl {
	return strictTemporalControl{name: name, body: strictRequiredSerialize(strictAlarmBuild(uid(name), spec))}
}

func strictAlarmValidControls(enabled map[string]bool, uid func(string) string) []strictTemporalControl {
	var controls []strictTemporalControl
	siblings := strictAlarmParentSpec("VEVENT", "DISPLAY")
	siblings.alarms = append(siblings.alarms, strictAlarmNode("DISPLAY"))
	controls = append(controls, strictAlarmControl("valid-sibling-alarms", siblings, uid))
	email := strictAlarmParentSpec("VEVENT", "EMAIL")
	email.alarms[0].properties = append(email.alarms[0].properties, "ATTENDEE:mailto:bob@example.com", "ATTACH:urn:caldavtest:attachment-one", "ATTACH:urn:caldavtest:attachment-two")
	controls = append(controls, strictAlarmControl("valid-email-multiple", email, uid))
	controls = append(controls, strictAlarmControl("valid-audio-single-sound", strictAlarmParentSpec("VEVENT", "AUDIO"), uid))
	repeat := strictAlarmParentSpec("VEVENT", "DISPLAY")
	repeat.alarms[0].properties = append(repeat.alarms[0].properties, "REPEAT:0", "DURATION:PT15M")
	controls = append(controls, strictAlarmControl("valid-repeat-zero", repeat, uid))
	eventEnd := strictAlarmParentSpec("VEVENT", "DISPLAY")
	eventEnd.properties = []string{"DTSTART:20260601T100000Z", "DURATION:PT1H", "SUMMARY:Alarm event"}
	eventEnd.alarms[0].properties[2] = "TRIGGER;RELATED=END:-PT15M"
	controls = append(controls, strictAlarmControl("valid-event-end-duration", eventEnd, uid))
	if enabled["VTODO"] {
		todoEnd := strictAlarmParentSpec("VTODO", "DISPLAY")
		todoEnd.properties = []string{"DTSTART:20260601T100000Z", "DURATION:PT1H", "SUMMARY:Alarm task"}
		todoEnd.alarms[0].properties[2] = "TRIGGER;RELATED=END:-PT15M"
		controls = append(controls, strictAlarmControl("valid-todo-end-duration", todoEnd, uid))
		absolute := strictAlarmParentSpec("VTODO", "DISPLAY")
		absolute.properties = []string{"DUE:20260602T100000Z", "SUMMARY:Alarm task"}
		absolute.alarms[0].properties[2] = "TRIGGER;VALUE=DATE-TIME:20260601T100000Z"
		controls = append(controls, strictAlarmControl("valid-todo-absolute-no-start", absolute, uid))
	}
	return controls
}

func strictAlarmNonSound(ctx context.Context, t *harness.T, calendar string, uid func(string) string) error {
	const label = "19e.11 non-sound AUDIO"
	spec := strictAlarmParentSpec("VEVENT", "AUDIO")
	spec.alarms[0].properties[2] = "ATTACH;FMTTYPE=text/plain:urn:caldavtest:not-a-sound"
	control := strictAlarmControl("non-sound-audio", spec, uid)
	path := fixtures.JoinPath(calendar, control.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, control.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", resp)
	switch resp.Status {
	case 200, 201, 204:
		t.Notef("%s accepted; user-agent fallback remains implementation-specific", label)
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" accepted GET", stored, 200) {
			return fmt.Errorf("%s accepted GET returned HTTP %d", label, stored.Status)
		}
		if !ical.EqualUnordered(control.body, stored.Body) {
			t.Errorf("%s: accepted object changed semantically", label)
		}
	case 403, 409:
		if strictExpectPrecondition(t, label+" rejection", resp.Body, caldavNamespace, "valid-calendar-data") != nil {
			t.Notef("%s rejected; implementation-specific fallback outcome recorded", label)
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

func strictRunAlarmData(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-alarms"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-alarms", "VEVENT", "VTODO"); err != nil {
		return err
	}
	advertised, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !advertised["VEVENT"] {
		return fmt.Errorf("calendar fixture does not advertise VEVENT support")
	}
	enabled := map[string]bool{"VEVENT": true}
	for _, component := range []string{"VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !present || advertised[component] {
			enabled[component] = true
		} else {
			t.Notef("19e.11 %s variants skipped: component is not advertised", component)
		}
	}
	uid := func(name string) string {
		return fmt.Sprintf("strict-alarm-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	for _, control := range strictAlarmValidControls(enabled, uid) {
		if err := strictTemporalValidControl(ctx, t, calendar, "19e.11 valid control", control); err != nil {
			return err
		}
	}
	if err := strictAlarmNonSound(ctx, t, calendar, uid); err != nil {
		return err
	}
	probes, err := strictAlarmCalendarProbes(enabled, uid)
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

func registerStrictAlarmData(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-alarms",
		Cases: []harness.Case{
			{
				ID: "19e.11-calendar-valarm", Group: "strict-calendar-alarms", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunAlarmData,
			},
		},
	})
}
