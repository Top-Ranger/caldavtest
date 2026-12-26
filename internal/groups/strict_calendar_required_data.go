package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictRequiredNode struct {
	name       string
	properties []string
	children   []*strictRequiredNode
}

type strictRequiredMutation struct {
	path     []string
	property string
	action   string
}

type strictRequiredProbeBuilder struct {
	component string
	zone      bool
	uid       func(string) string
	probes    []strictCalendarDataProbe
}

func strictRequiredComponentNode(component, uid string, alarm bool) *strictRequiredNode {
	node := &strictRequiredNode{name: component, properties: []string{"UID:" + uid, "DTSTAMP:20260101T000000Z"}}
	switch component {
	case "VEVENT":
		node.properties = append(node.properties, "DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "SUMMARY:Required event")
		if alarm {
			node.children = []*strictRequiredNode{{name: "VALARM", properties: []string{"ACTION:DISPLAY", "DESCRIPTION:Required reminder", "TRIGGER:-PT15M"}}}
		}
	case "VTODO":
		node.properties = append(node.properties, "DTSTART:20260601T100000Z", "DUE:20260602T100000Z", "SUMMARY:Required task")
	case "VJOURNAL":
		node.properties = append(node.properties, "DTSTART;VALUE=DATE:20260601", "SUMMARY:Required journal")
	case "VFREEBUSY":
		node.properties = append(node.properties, "DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "FREEBUSY:20260601T100000Z/20260601T110000Z")
	}
	return node
}

func strictRequiredZoneNode() *strictRequiredNode {
	return &strictRequiredNode{name: "VTIMEZONE", properties: []string{"TZID:Caldavtest-Required-Zone"}, children: []*strictRequiredNode{
		{name: "STANDARD", properties: []string{"DTSTART:19701101T020000", "TZOFFSETFROM:+0000", "TZOFFSETTO:+0100", "TZNAME:Standard"}},
		{name: "DAYLIGHT", properties: []string{"DTSTART:19700308T020000", "TZOFFSETFROM:+0100", "TZOFFSETTO:+0000", "TZNAME:Daylight"}},
	}}
}

func strictRequiredDocument(component, uid string, zone bool) *strictRequiredNode {
	root := &strictRequiredNode{name: "VCALENDAR", properties: []string{"VERSION:2.0", "PRODID:-//caldavtest//required//EN"}}
	if zone {
		root.children = []*strictRequiredNode{strictRequiredZoneNode(), strictRequiredComponentNode("VEVENT", uid, false)}
	} else {
		root.children = []*strictRequiredNode{strictRequiredComponentNode(component, uid, true)}
	}
	return root
}

func strictRequiredSerialize(node *strictRequiredNode) []byte {
	var body strings.Builder
	var write func(*strictRequiredNode)
	write = func(current *strictRequiredNode) {
		body.WriteString("BEGIN:" + current.name + "\r\n")
		for _, property := range current.properties {
			body.WriteString(property + "\r\n")
		}
		for _, child := range current.children {
			write(child)
		}
		body.WriteString("END:" + current.name + "\r\n")
	}
	write(node)
	return []byte(body.String())
}

func strictRequiredPropertyName(line string) string {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(strictICalSplitUnquoted(parts[0], ';')[0]))
}

func strictRequiredFindNode(node *strictRequiredNode, path []string) *strictRequiredNode {
	if node == nil || len(path) == 0 || node.name != path[0] {
		return nil
	}
	if len(path) == 1 {
		return node
	}
	for _, child := range node.children {
		if found := strictRequiredFindNode(child, path[1:]); found != nil {
			return found
		}
	}
	return nil
}

func strictRequiredMutate(root *strictRequiredNode, mutation strictRequiredMutation) error {
	node := strictRequiredFindNode(root, mutation.path)
	if node == nil {
		return fmt.Errorf("mutation path %v not found", mutation.path)
	}
	if mutation.action == "remove-subcomponents" || mutation.action == "remove-children" {
		children := node.children[:0]
		removed := false
		for _, child := range node.children {
			if mutation.action == "remove-children" || child.name == "STANDARD" || child.name == "DAYLIGHT" {
				removed = true
				continue
			}
			children = append(children, child)
		}
		if !removed {
			return fmt.Errorf("mutation path %v has no observances", mutation.path)
		}
		node.children = children
		return nil
	}
	index := -1
	for i, property := range node.properties {
		if strictRequiredPropertyName(property) == mutation.property {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("mutation property %s at %v not found", mutation.property, mutation.path)
	}
	switch mutation.action {
	case "remove-property":
		node.properties = append(node.properties[:index], node.properties[index+1:]...)
	case "duplicate-property":
		node.properties = append(node.properties, "")
		copy(node.properties[index+2:], node.properties[index+1:])
		node.properties[index+1] = node.properties[index]
	default:
		return fmt.Errorf("unknown mutation action %q", mutation.action)
	}
	return nil
}

func (b *strictRequiredProbeBuilder) add(name string, mutation strictRequiredMutation) error {
	uid := b.uid(name)
	baseline := strictRequiredDocument(b.component, uid, b.zone)
	invalid := strictRequiredDocument(b.component, uid, b.zone)
	if err := strictRequiredMutate(invalid, mutation); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	b.probes = append(b.probes, strictCalendarDataProbe{name: name, precondition: "valid-calendar-data", body: strictRequiredSerialize(invalid), baseline: strictRequiredSerialize(baseline)})
	return nil
}

func (b *strictRequiredProbeBuilder) propertyProbes(prefix string, path []string, properties ...string) error {
	for _, property := range properties {
		lower := strings.ToLower(property)
		if err := b.add(prefix+"-missing-"+lower, strictRequiredMutation{path: path, property: property, action: "remove-property"}); err != nil {
			return err
		}
		if err := b.add(prefix+"-duplicate-"+lower, strictRequiredMutation{path: path, property: property, action: "duplicate-property"}); err != nil {
			return err
		}
	}
	return nil
}

func strictRequiredValidControl(ctx context.Context, t *harness.T, calendar, name string, body []byte) error {
	path := fixtures.JoinPath(calendar, name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	label := "19e.9 valid control " + name
	if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	stored, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	if !ical.EqualUnordered(body, stored.Body) {
		t.Errorf("%s: valid control changed semantically", label)
	}
	return nil
}

func strictRequiredCalendarProbes(componentTypes []string, uid func(string) string) ([]strictCalendarDataProbe, error) {
	var probes []strictCalendarDataProbe
	calendarProbes := &strictRequiredProbeBuilder{component: "VEVENT", uid: uid}
	if err := calendarProbes.propertyProbes("calendar", []string{"VCALENDAR"}, "PRODID", "VERSION"); err != nil {
		return nil, err
	}
	if err := calendarProbes.add("calendar-missing-components", strictRequiredMutation{path: []string{"VCALENDAR"}, action: "remove-children"}); err != nil {
		return nil, err
	}
	probes = append(probes, calendarProbes.probes...)
	for _, component := range componentTypes {
		builder := &strictRequiredProbeBuilder{component: component, uid: uid}
		path := []string{"VCALENDAR", component}
		properties := []string{"UID", "DTSTAMP"}
		if component == "VEVENT" {
			properties = append(properties, "DTSTART")
		}
		if err := builder.propertyProbes(strings.ToLower(component), path, properties...); err != nil {
			return nil, err
		}
		probes = append(probes, builder.probes...)
	}
	zoneProbes := &strictRequiredProbeBuilder{component: "VEVENT", zone: true, uid: uid}
	zonePath := []string{"VCALENDAR", "VTIMEZONE"}
	if err := zoneProbes.propertyProbes("timezone", zonePath, "TZID"); err != nil {
		return nil, err
	}
	if err := zoneProbes.add("timezone-missing-observances", strictRequiredMutation{path: zonePath, action: "remove-subcomponents"}); err != nil {
		return nil, err
	}
	for _, observance := range []string{"STANDARD", "DAYLIGHT"} {
		path := []string{"VCALENDAR", "VTIMEZONE", observance}
		if err := zoneProbes.propertyProbes("timezone-"+strings.ToLower(observance), path, "DTSTART", "TZOFFSETFROM", "TZOFFSETTO"); err != nil {
			return nil, err
		}
	}
	probes = append(probes, zoneProbes.probes...)
	return probes, nil
}

func strictRunRequiredCalendarData(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-required-data"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-required-data", "VEVENT", "VTODO"); err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !components["VEVENT"] {
		return fmt.Errorf("calendar fixture does not advertise VEVENT support")
	}
	enabled := func(component string) bool {
		return !present || components[component]
	}
	uid := func(name string) string {
		return fmt.Sprintf("strict-required-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	var componentTypes []string
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !enabled(component) {
			t.Notef("19e.9 %s variants skipped: component is not advertised", component)
			continue
		}
		componentTypes = append(componentTypes, component)
		if err := strictRequiredValidControl(ctx, t, calendar, "valid-"+strings.ToLower(component), strictRequiredSerialize(strictRequiredDocument(component, uid("valid-"+component), false))); err != nil {
			return err
		}
	}
	if err := strictRequiredValidControl(ctx, t, calendar, "valid-timezone", strictRequiredSerialize(strictRequiredDocument("VEVENT", uid("valid-timezone"), true))); err != nil {
		return err
	}
	probes, err := strictRequiredCalendarProbes(componentTypes, uid)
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

func registerStrictRequiredCalendarData(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-required-data",
		Cases: []harness.Case{
			{
				ID: "19e.9-calendar-required-properties", Group: "strict-calendar-required-data", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunRequiredCalendarData,
			},
		},
	})
}
