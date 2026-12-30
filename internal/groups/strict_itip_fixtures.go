package groups

import (
	"fmt"
	"strings"
)

var strictITIPComponentMethods = []struct {
	component string
	methods   []string
}{
	{component: "VEVENT", methods: []string{"PUBLISH", "REQUEST", "REPLY", "ADD", "CANCEL", "REFRESH", "COUNTER", "DECLINECOUNTER"}},
	{component: "VFREEBUSY", methods: []string{"PUBLISH", "REQUEST", "REPLY"}},
	{component: "VTODO", methods: []string{"PUBLISH", "REQUEST", "REPLY", "ADD", "CANCEL", "REFRESH", "COUNTER", "DECLINECOUNTER"}},
	{component: "VJOURNAL", methods: []string{"PUBLISH", "ADD", "CANCEL"}},
}

var strictITIPMethods = []string{"PUBLISH", "REQUEST", "REPLY", "ADD", "CANCEL", "REFRESH", "COUNTER", "DECLINECOUNTER"}
var strictITIPComponents = []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"}

type strictITIPMutation struct {
	Name      string
	Operation string
	Rule      strictITIPRule
	Pair      [2]string
	Extended  int
	Value     string
	Expected  string
}

func strictITIPPrefixPath(prefix, path string) string {
	if prefix == "" {
		return path
	}
	if path == "" {
		return prefix
	}
	return prefix + "/" + path
}

func strictITIPTableFor(component, method string) (strictITIPTable, error) {
	key := component + "/" + method
	raw, ok := strictITIPRawRules[key]
	if !ok {
		return strictITIPTable{}, fmt.Errorf("unknown iTIP table %s", key)
	}
	table := strictITIPTable{Component: component, Method: method}
	table.Rules = append(table.Rules, strictITIPRawRules["VCALENDAR"]...)
	table.Rules = append(table.Rules, raw...)
	table.Exclusions = append(table.Exclusions, strictITIPRawExclusions[key]...)
	for _, rule := range raw {
		if rule.Kind == "C" && rule.Path == component+"/VALARM" && rule.Presence != "0" {
			for _, common := range strictITIPRawRules["VALARM"] {
				if common.Path == "VALARM" {
					continue
				}
				common.Path = strictITIPPrefixPath(component, common.Path)
				table.Rules = append(table.Rules, common)
			}
			for _, pair := range strictITIPRawExclusions["VALARM"] {
				table.Exclusions = append(table.Exclusions, [2]string{strictITIPPrefixPath(component, pair[0]), strictITIPPrefixPath(component, pair[1])})
			}
		}
		if rule.Kind == "C" && rule.Path == "VTIMEZONE" && rule.Presence != "0" {
			for _, common := range strictITIPRawRules["VTIMEZONE"] {
				if common.Path == "VTIMEZONE" {
					continue
				}
				table.Rules = append(table.Rules, common)
			}
			table.Exclusions = append(table.Exclusions, strictITIPRawExclusions["VTIMEZONE"]...)
		}
	}
	return table, nil
}

func strictITIPTables() ([]strictITIPTable, error) {
	var tables []strictITIPTable
	for _, group := range strictITIPComponentMethods {
		for _, method := range group.methods {
			table, err := strictITIPTableFor(group.component, method)
			if err != nil {
				return nil, err
			}
			tables = append(tables, table)
		}
	}
	return tables, nil
}

func strictITIPValue(table strictITIPTable, path, uid, organizer, attendee string) string {
	parts := strings.Split(path, "/")
	name := parts[len(parts)-1]
	switch name {
	case "METHOD":
		return table.Method
	case "VERSION":
		return "2.0"
	case "PRODID":
		return "-//caldavtest//EN"
	case "CALSCALE":
		return "GREGORIAN"
	case "UID", "RELATED-TO":
		return uid
	case "DTSTAMP", "CREATED", "LAST-MODIFIED", "COMPLETED":
		return "20260202T000000Z"
	case "DTSTART":
		if strings.HasPrefix(path, "VTIMEZONE/") {
			return "20261101T020000"
		}
		if table.Component == "VFREEBUSY" {
			return "20260202T000000Z"
		}
		return "20260202T090000Z"
	case "DTEND":
		if table.Component == "VFREEBUSY" {
			return "20260203T000000Z"
		}
		return "20260202T100000Z"
	case "DUE":
		return "20260203T090000Z"
	case "RECURRENCE-ID":
		return "20260202T090000Z"
	case "RDATE", "EXDATE":
		return "20260203T090000Z"
	case "RRULE":
		return "FREQ=WEEKLY;COUNT=2"
	case "DURATION":
		return "PT1H"
	case "SEQUENCE":
		return "1"
	case "PRIORITY":
		return "5"
	case "PERCENT-COMPLETE":
		return "50"
	case "REPEAT":
		return "2"
	case "GEO":
		return "37.386013;-122.082932"
	case "ATTACH":
		return "https://example.test/attachment.ics"
	case "URL", "TZURL":
		return "https://example.test/calendar.ics"
	case "ORGANIZER":
		return organizer
	case "ATTENDEE":
		return attendee
	case "FREEBUSY":
		return "20260202T090000Z/20260202T100000Z"
	case "REQUEST-STATUS":
		return "2.0;Success"
	case "STATUS":
		if table.Method == "CANCEL" {
			return "CANCELLED"
		}
		switch table.Component {
		case "VTODO":
			return "NEEDS-ACTION"
		case "VJOURNAL":
			return "FINAL"
		default:
			return "CONFIRMED"
		}
	case "CLASS":
		return "PUBLIC"
	case "TRANSP":
		return "OPAQUE"
	case "ACTION":
		return "DISPLAY"
	case "TRIGGER":
		return "-PT15M"
	case "TZID":
		return "America/New_York"
	case "TZOFFSETFROM":
		if strings.Contains(path, "DAYLIGHT") {
			return "-0500"
		}
		return "-0400"
	case "TZOFFSETTO":
		if strings.Contains(path, "DAYLIGHT") {
			return "-0400"
		}
		return "-0500"
	case "TZNAME":
		if strings.Contains(path, "DAYLIGHT") {
			return "EDT"
		}
		return "EST"
	case "CATEGORIES":
		return "Category"
	case "COMMENT":
		return "Comment"
	case "CONTACT":
		return "Calendar Admin"
	case "DESCRIPTION":
		return "Description"
	case "LOCATION":
		return "Location"
	case "RESOURCES":
		return "Projector"
	case "SUMMARY":
		return "Summary"
	default:
		return "Value"
	}
}

func strictITIPProperty(table strictITIPTable, path, uid, organizer, attendee string) string {
	parts := strings.Split(path, "/")
	name := parts[len(parts)-1]
	actual := name
	if name == "X-PROPERTY" {
		actual = "X-CALDAVTEST-ITIP"
	}
	value := strictITIPValue(table, path, uid, organizer, attendee)
	if name == "ATTENDEE" && table.Method == "REPLY" {
		return actual + ";PARTSTAT=ACCEPTED:" + value
	}
	return actual + ":" + value
}

func strictITIPObservance(table strictITIPTable, name, uid, organizer, attendee string, reverse bool) *strictITIPNode {
	node := &strictITIPNode{Name: name}
	paths := []string{"VTIMEZONE/" + name + "/DTSTART", "VTIMEZONE/" + name + "/TZOFFSETFROM", "VTIMEZONE/" + name + "/TZOFFSETTO", "VTIMEZONE/" + name + "/TZNAME", "VTIMEZONE/" + name + "/COMMENT", "VTIMEZONE/" + name + "/X-PROPERTY"}
	for _, path := range paths {
		node.Properties = append(node.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	}
	choice := "RDATE"
	if reverse {
		choice = "RRULE"
	}
	path := "VTIMEZONE/" + name + "/" + choice
	node.Properties = append(node.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	return node
}

func strictITIPFullTimezone(table strictITIPTable, uid, organizer, attendee string, reverse bool) *strictITIPNode {
	node := &strictITIPNode{Name: "VTIMEZONE"}
	for _, path := range []string{"VTIMEZONE/TZID", "VTIMEZONE/TZURL", "VTIMEZONE/LAST-MODIFIED", "VTIMEZONE/X-PROPERTY"} {
		node.Properties = append(node.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	}
	node.Children = append(node.Children, strictITIPObservance(table, "STANDARD", uid, organizer, attendee, reverse), strictITIPObservance(table, "DAYLIGHT", uid, organizer, attendee, reverse))
	return node
}

func strictITIPFullValarm(table strictITIPTable, uid, organizer, attendee string) *strictITIPNode {
	node := &strictITIPNode{Name: "VALARM"}
	for _, name := range []string{"ACTION", "ATTACH", "ATTENDEE", "DESCRIPTION", "DURATION", "REPEAT", "SUMMARY", "TRIGGER", "X-PROPERTY"} {
		path := "VALARM/" + name
		node.Properties = append(node.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	}
	return node
}

func strictITIPGenericComponent(table strictITIPTable, name, uid, organizer, attendee string, reverse bool) *strictITIPNode {
	switch name {
	case "VTIMEZONE":
		return strictITIPFullTimezone(table, uid, organizer, attendee, reverse)
	case "VALARM":
		return strictITIPFullValarm(table, uid, organizer, attendee)
	case "STANDARD", "DAYLIGHT":
		return strictITIPObservance(table, name, uid, organizer, attendee, reverse)
	}
	actual := name
	if name == "X-COMPONENT" {
		actual = "X-CALDAVTEST-ITIP"
	}
	node := &strictITIPNode{Name: actual}
	properties := []string{"UID", "DTSTAMP", "DTSTART"}
	switch name {
	case "VEVENT":
		properties = append(properties, "SUMMARY", "ORGANIZER", "ATTENDEE")
	case "VTODO":
		properties = append(properties, "SUMMARY", "ORGANIZER", "ATTENDEE", "PRIORITY")
	case "VJOURNAL":
		properties = append(properties, "DESCRIPTION", "ORGANIZER")
	case "VFREEBUSY":
		properties = append(properties, "DTEND", "ORGANIZER", "FREEBUSY")
	case "X-COMPONENT":
		properties = []string{"X-PROPERTY"}
	}
	for _, property := range properties {
		path := strictITIPPrefixPath(name, property)
		node.Properties = append(node.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	}
	return node
}

func strictITIPTemplateFor(table strictITIPTable, rule strictITIPRule, uid, organizer, attendee string, reverse bool) strictITIPTemplate {
	if rule.Kind == "P" {
		return strictITIPTemplate{Property: strictITIPProperty(table, rule.Path, uid, organizer, attendee)}
	}
	parts := strings.Split(rule.Path, "/")
	name := parts[len(parts)-1]
	return strictITIPTemplate{Component: strictITIPGenericComponent(table, name, uid, organizer, attendee, reverse)}
}

func strictITIPRequired(presence string) bool {
	return presence == "1" || presence == "1+"
}

func strictITIPBuildBase(table strictITIPTable, uid, organizer, attendee string) (*strictITIPNode, error) {
	root := &strictITIPNode{Name: "VCALENDAR"}
	var main *strictITIPNode
	for _, rule := range table.Rules {
		if rule.Kind == "C" && rule.Path == table.Component && strictITIPRequired(rule.Presence) {
			main = &strictITIPNode{Name: table.Component}
			root.Children = append(root.Children, main)
			break
		}
	}
	if main == nil {
		return nil, fmt.Errorf("%s %s has no required main component", table.Component, table.Method)
	}
	for _, rule := range table.Rules {
		if !strictITIPRequired(rule.Presence) {
			continue
		}
		parentPath, _ := strictITIPSplitRulePath(rule)
		switch {
		case rule.Kind == "P" && parentPath == "":
			root.Properties = append(root.Properties, strictITIPProperty(table, rule.Path, uid, organizer, attendee))
		case rule.Kind == "P" && parentPath == table.Component:
			main.Properties = append(main.Properties, strictITIPProperty(table, rule.Path, uid, organizer, attendee))
		case rule.Kind == "C" && rule.Path != table.Component:
			template := strictITIPTemplateFor(table, rule, uid, organizer, attendee, false)
			if err := strictITIPAdd(root, rule, template); err != nil {
				return nil, err
			}
		}
	}
	if violations := strictITIPValidate(root, table); len(violations) != 0 {
		return nil, fmt.Errorf("%s %s base violations: %v", table.Component, table.Method, violations)
	}
	return root, nil
}

func strictITIPExtendedChoice(table strictITIPTable, path string, reverse bool) bool {
	for _, pair := range table.Exclusions {
		if path != pair[0] && path != pair[1] {
			continue
		}
		chosen := pair[0]
		if reverse {
			chosen = pair[1]
		}
		return path == chosen
	}
	return true
}

func strictITIPBuildExtended(table strictITIPTable, uid, organizer, attendee string, reverse bool) (*strictITIPNode, error) {
	root, err := strictITIPBuildBase(table, uid, organizer, attendee)
	if err != nil {
		return nil, err
	}
	for _, rule := range table.Rules {
		if rule.Kind != "C" || rule.Presence != "0+" && rule.Presence != "0 or 1" || rule.Path == table.Component {
			continue
		}
		if rule.Path == "IANA-COMPONENT" {
			continue
		}
		template := strictITIPTemplateFor(table, rule, uid, organizer, attendee, reverse)
		if err := strictITIPAdd(root, rule, template); err != nil {
			return nil, err
		}
	}
	for _, rule := range table.Rules {
		if rule.Kind != "P" || rule.Presence != "0+" && rule.Presence != "0 or 1" {
			continue
		}
		if strings.HasPrefix(rule.Path, "IANA-") || strings.Contains(rule.Path, "/IANA-") || strings.HasSuffix(rule.Path, "RECURRENCE-ID") {
			continue
		}
		if strings.HasPrefix(rule.Path, "VTIMEZONE/") || strings.Contains(rule.Path, "/VALARM/") {
			continue
		}
		if !strictITIPExtendedChoice(table, rule.Path, reverse) {
			continue
		}
		template := strictITIPTemplateFor(table, rule, uid, organizer, attendee, reverse)
		if err := strictITIPAdd(root, rule, template); err != nil {
			return nil, err
		}
	}
	if violations := strictITIPValidate(root, table); len(violations) != 0 {
		return nil, fmt.Errorf("%s %s extended violations: %v", table.Component, table.Method, violations)
	}
	return root, nil
}

func strictITIPCommonNested(path string) bool {
	return strings.HasPrefix(path, "VTIMEZONE/") || strings.Contains(path, "/VALARM/")
}

func strictITIPMutations(table strictITIPTable) []strictITIPMutation {
	var mutations []strictITIPMutation
	add := func(operation string, rule strictITIPRule, extended int, value, expected string) {
		name := operation + " " + rule.Path
		if extended != 0 {
			name += fmt.Sprintf(" extended-%d", extended)
		}
		mutations = append(mutations, strictITIPMutation{Name: name, Operation: operation, Rule: rule, Extended: extended, Value: value, Expected: expected})
	}
	for _, rule := range table.Rules {
		extended := 0
		if strictITIPCommonNested(rule.Path) {
			extended = 1
		}
		switch rule.Presence {
		case "1":
			add("missing", rule, extended, "", rule.Path+" presence")
			add("duplicate", rule, extended, "", rule.Path+" presence")
			if rule.Path == "METHOD" {
				value := "PUBLISH"
				if table.Method == value {
					value = "REQUEST"
				}
				add("value", rule, 0, value, "METHOD value")
			}
			if rule.Path == "VERSION" {
				add("value", rule, 0, "1.0", "VERSION value")
			}
		case "1+":
			add("missing", rule, extended, "", rule.Path+" presence")
		case "0":
			add("add", rule, 0, "", rule.Path+" presence")
		case "0 or 1":
			profile := extended
			if profile == 0 {
				profile = 1
				for _, pair := range table.Exclusions {
					if rule.Path == pair[0] || rule.Path == pair[1] {
						if !strictITIPExtendedChoice(table, rule.Path, false) {
							profile = 2
						}
					}
				}
			}
			add("duplicate", rule, profile, "", rule.Path+" presence")
		}
	}
	for _, pair := range table.Exclusions {
		extended := 0
		if strictITIPCommonNested(pair[0]) {
			extended = 1
		}
		mutations = append(mutations, strictITIPMutation{Name: "exclude " + pair[0] + " " + pair[1], Operation: "exclude", Pair: pair, Extended: extended, Expected: "exclusion " + pair[0] + "/" + pair[1]})
	}
	return mutations
}

func strictITIPMutationBody(table strictITIPTable, mutation strictITIPMutation, uid, organizer, attendee string) ([]byte, error) {
	var root *strictITIPNode
	var err error
	reverse := mutation.Extended == 2
	if mutation.Extended == 0 {
		root, err = strictITIPBuildBase(table, uid, organizer, attendee)
	} else {
		root, err = strictITIPBuildExtended(table, uid, organizer, attendee, reverse)
	}
	if err != nil {
		return nil, err
	}
	source := strictITIPSerialize(root)
	var mutated []byte
	switch mutation.Operation {
	case "exclude":
		root, err = strictITIPParse(source)
		if err != nil {
			return nil, err
		}
		for _, path := range mutation.Pair {
			rule := strictITIPRule{Path: path, Kind: "P"}
			template := strictITIPTemplateFor(table, rule, uid, organizer, attendee, reverse)
			if err = strictITIPAdd(root, rule, template); err != nil {
				return nil, err
			}
		}
		mutated = strictITIPSerialize(root)
	case "value":
		root, err = strictITIPParse(source)
		if err != nil {
			return nil, err
		}
		if err = strictITIPSetValue(root, mutation.Rule.Path, mutation.Value); err != nil {
			return nil, err
		}
		mutated = strictITIPSerialize(root)
	default:
		template := strictITIPTemplateFor(table, mutation.Rule, uid, organizer, attendee, reverse)
		mutated, err = strictITIPMutateBody(source, table, mutation.Rule, mutation.Operation, template)
	}
	if err != nil {
		return nil, err
	}
	parsed, err := strictITIPParse(mutated)
	if err != nil {
		return nil, err
	}
	violations := strictITIPValidate(parsed, table)
	found := false
	for _, violation := range violations {
		if strings.Contains(violation, mutation.Expected) {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("%s did not produce %q: %v", mutation.Name, mutation.Expected, violations)
	}
	return mutated, nil
}

func strictITIPCellBody(component, method, uid, organizer, attendee string) ([]byte, error) {
	if table, err := strictITIPTableFor(component, method); err == nil {
		root, err := strictITIPBuildBase(table, uid, organizer, attendee)
		if err != nil {
			return nil, err
		}
		return strictITIPSerialize(root), nil
	}
	table := strictITIPTable{Component: component, Method: method}
	root := &strictITIPNode{Name: "VCALENDAR"}
	for _, path := range []string{"VERSION", "PRODID", "METHOD"} {
		root.Properties = append(root.Properties, strictITIPProperty(table, path, uid, organizer, attendee))
	}
	root.Children = append(root.Children, strictITIPGenericComponent(table, component, uid, organizer, attendee, false))
	return strictITIPSerialize(root), nil
}
