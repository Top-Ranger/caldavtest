package groups

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const strictValueCaseID = "19e.18-itip-value-consistency-matrix"

type strictValueOutcome string

const (
	strictValueGeneral   strictValueOutcome = "general"
	strictValueOrganizer strictValueOutcome = "organizer"
	strictValueFreeBusy  strictValueOutcome = "freebusy"
	strictValueStale     strictValueOutcome = "stale"
	strictValueAdaptive  strictValueOutcome = "adaptive"
)

type strictValueRoles struct {
	organizer           string
	alternateOrganizer  string
	attendee            string
	delegate            string
	otherOrganizer      string
	owner               string
	secondOutbox        bool
	secondOutboxPresent bool
}

type strictValueFixture struct {
	table    strictITIPTable
	root     *strictITIPNode
	original *strictITIPNode
	roles    strictValueRoles
	sequence int
	kind     string
}

type strictValueMutation struct {
	name     string
	outcome  strictValueOutcome
	expected string
	apply    func(*strictValueFixture) error
}

type strictValueProfile struct {
	name      string
	kind      string
	table     strictITIPTable
	mutations []strictValueMutation
}

type strictValueMessage struct {
	table           strictITIPTable
	root            *strictITIPNode
	secondOutbox    bool
	freeBusyControl bool
}

type strictValueChain struct {
	profile   strictValueProfile
	setup     []strictValueMessage
	candidate strictValueMessage
	original  *strictITIPNode
	roles     strictValueRoles
}

func strictValueRule(table strictITIPTable, path string) (strictITIPRule, bool) {
	for _, rule := range table.Rules {
		if rule.Path == path {
			return rule, true
		}
	}
	return strictITIPRule{}, false
}

func strictValueMainComponents(root *strictITIPNode, component string) []*strictITIPNode {
	var components []*strictITIPNode
	for _, child := range root.Children {
		if child.Name == component {
			components = append(components, child)
		}
	}
	return components
}

func strictValuePropertyLine(node *strictITIPNode, name string) string {
	for _, line := range node.Properties {
		if strictITIPPropertyName(line) == name {
			return line
		}
	}
	return ""
}

func strictValuePropertyLines(node *strictITIPNode, name string) []string {
	var lines []string
	for _, line := range node.Properties {
		if strictITIPPropertyName(line) == name {
			lines = append(lines, line)
		}
	}
	return lines
}

func strictValueSetLine(node *strictITIPNode, line string) {
	name := strictITIPPropertyName(line)
	for index, existing := range node.Properties {
		if strictITIPPropertyName(existing) == name {
			node.Properties[index] = line
			return
		}
	}
	node.Properties = append(node.Properties, line)
}

func strictValueRemoveProperty(node *strictITIPNode, name string) {
	kept := node.Properties[:0]
	for _, line := range node.Properties {
		if strictITIPPropertyName(line) != name {
			kept = append(kept, line)
		}
	}
	node.Properties = kept
}

func strictValueSetSequence(root *strictITIPNode, table strictITIPTable, sequence int) error {
	rule, exists := strictValueRule(table, table.Component+"/SEQUENCE")
	if !exists || rule.Presence == "0" {
		if sequence >= 0 {
			return fmt.Errorf("%s %s forbids SEQUENCE", table.Component, table.Method)
		}
		return nil
	}
	if sequence < 0 && strictITIPRequired(rule.Presence) {
		return fmt.Errorf("%s %s requires SEQUENCE", table.Component, table.Method)
	}
	for _, component := range strictValueMainComponents(root, table.Component) {
		strictValueRemoveProperty(component, "SEQUENCE")
		if sequence >= 0 {
			component.Properties = append(component.Properties, "SEQUENCE:"+strconv.Itoa(sequence))
		}
	}
	return nil
}

func strictValueEnsureAttendee(root *strictITIPNode, table strictITIPTable, attendee string) error {
	rule, exists := strictValueRule(table, table.Component+"/ATTENDEE")
	if !exists || rule.Presence == "0" || attendee == "" {
		return nil
	}
	for _, component := range strictValueMainComponents(root, table.Component) {
		if strictITIPPropertyCount(component, "ATTENDEE") != 0 {
			continue
		}
		line := "ATTENDEE:" + attendee
		if table.Method == "REPLY" {
			line = "ATTENDEE;PARTSTAT=ACCEPTED:" + attendee
		}
		component.Properties = append(component.Properties, line)
	}
	return nil
}

func strictValuePairFor(table strictITIPTable, _ bool) bool {
	main, mainOK := strictValueRule(table, table.Component)
	recurrence, recurrenceOK := strictValueRule(table, table.Component+"/RECURRENCE-ID")
	rrule, rruleOK := strictValueRule(table, table.Component+"/RRULE")
	return mainOK && recurrenceOK && rruleOK && main.Presence == "1+" && recurrence.Presence != "0" && rrule.Presence != "0"
}

func strictValueBuildRoot(table strictITIPTable, uid, organizer, attendee string, sequence int, pair bool) (*strictITIPNode, error) {
	root, err := strictITIPBuildBase(table, uid, organizer, attendee)
	if err != nil {
		return nil, err
	}
	if err := strictValueSetSequence(root, table, sequence); err != nil {
		return nil, err
	}
	if err := strictValueEnsureAttendee(root, table, attendee); err != nil {
		return nil, err
	}
	components := strictValueMainComponents(root, table.Component)
	if len(components) == 0 {
		return nil, fmt.Errorf("%s %s has no main component", table.Component, table.Method)
	}
	if recurrence, exists := strictValueRule(table, table.Component+"/RECURRENCE-ID"); exists && recurrence.Presence != "0" {
		if rule, allowed := strictValueRule(table, table.Component+"/DTSTART"); allowed && rule.Presence != "0" {
			for _, component := range components {
				if strictValuePropertyLine(component, "DTSTART") == "" {
					component.Properties = append(component.Properties, "DTSTART:20260202T090000Z")
				}
			}
		}
	}
	if pair {
		master := components[0]
		if strictValuePropertyLine(master, "DTSTART") == "" {
			if rule, exists := strictValueRule(table, table.Component+"/DTSTART"); exists && rule.Presence != "0" {
				master.Properties = append(master.Properties, "DTSTART:20260202T090000Z")
			}
		}
		if strictITIPPropertyCount(master, "RRULE") == 0 {
			master.Properties = append(master.Properties, "RRULE:FREQ=WEEKLY;COUNT=3")
		}
		override := strictITIPClone(master)
		strictValueRemoveProperty(override, "RRULE")
		strictValueRemoveProperty(override, "RDATE")
		strictValueRemoveProperty(override, "EXDATE")
		strictValueSetLine(override, "RECURRENCE-ID:20260209T090000Z")
		if strictValuePropertyLine(override, "DTSTART") != "" {
			strictValueSetLine(override, "DTSTART:20260209T090000Z")
		}
		root.Children = append(root.Children, override)
	}
	if violations := strictITIPValidate(root, table); len(violations) != 0 {
		return nil, fmt.Errorf("%s %s value control violations: %v", table.Component, table.Method, violations)
	}
	return root, nil
}

func strictValueCopyOriginalProperties(candidate, original *strictITIPNode, table strictITIPTable) {
	candidateComponents := strictValueMainComponents(candidate, table.Component)
	originalComponents := strictValueMainComponents(original, table.Component)
	for index, component := range candidateComponents {
		if index >= len(originalComponents) {
			break
		}
		for _, line := range originalComponents[index].Properties {
			name := strictITIPPropertyName(line)
			switch name {
			case "UID", "DTSTAMP", "SEQUENCE", "ORGANIZER", "ATTENDEE", "RECURRENCE-ID", "REQUEST-STATUS":
				continue
			}
			rule, exists := strictValueRule(table, table.Component+"/"+name)
			if !exists || rule.Presence == "0" || strictITIPPropertyCount(component, name) != 0 {
				continue
			}
			component.Properties = append(component.Properties, line)
		}
	}
}

func strictValueParameter(line, name string) (string, bool) {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) < 2 {
		return "", false
	}
	for _, parameter := range strictICalSplitUnquoted(parts[0], ';')[1:] {
		parameterName, value, ok := strings.Cut(parameter, "=")
		if ok && strings.EqualFold(strings.TrimSpace(parameterName), name) {
			return strings.Trim(strings.TrimSpace(value), "\""), true
		}
	}
	return "", false
}

func strictValueSetParameter(line, name, value string) string {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) < 2 {
		return line
	}
	header := strictICalSplitUnquoted(parts[0], ';')
	parameters := []string{}
	for _, parameter := range header[1:] {
		parameterName, _, ok := strings.Cut(parameter, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(parameterName), name) {
			parameters = append(parameters, parameter)
		}
	}
	if strings.ContainsAny(value, " \t\r\n:;,\"") {
		value = "\"" + value + "\""
	}
	parameters = append(parameters, name+"="+value)
	return strings.Join(append([]string{header[0]}, parameters...), ";") + ":" + strings.Join(parts[1:], ":")
}

func strictValueValidCalAddress(line string) bool {
	value := strings.TrimSpace(strictITIPPropertyValue(line))
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.IsAbs() && u.Scheme != "" && (u.Scheme != "mailto" || strings.Contains(u.Opaque, "@") || strings.Contains(u.Path, "@"))
}

func strictValueUTCStamp(line string) bool {
	if _, present := strictValueParameter(line, "TZID"); present {
		return false
	}
	if value, present := strictValueParameter(line, "VALUE"); present && !strings.EqualFold(value, "DATE-TIME") {
		return false
	}
	value := strictITIPPropertyValue(line)
	parsed, err := time.Parse("20060102T150405Z", value)
	return err == nil && parsed.Location() == time.UTC && len(value) == 16
}

func strictValueComponentSequence(component *strictITIPNode) int {
	line := strictValuePropertyLine(component, "SEQUENCE")
	if line == "" {
		return 0
	}
	sequence, _ := strconv.Atoi(strictITIPPropertyValue(line))
	return sequence
}

func strictValueTimeForm(line string) string {
	value := strictITIPPropertyValue(line)
	if valueValue, ok := strictValueParameter(line, "VALUE"); ok && strings.EqualFold(valueValue, "DATE") {
		return "DATE"
	}
	if _, ok := strictValueParameter(line, "TZID"); ok {
		return "TZID"
	}
	if strings.HasSuffix(value, "Z") {
		return "UTC"
	}
	return "FLOATING"
}

func strictValueRecurrenceInstance(component *strictITIPNode, line string) bool {
	value := strictITIPPropertyValue(line)
	for _, name := range []string{"DTSTART", "RDATE", "EXDATE"} {
		for _, candidate := range strictValuePropertyLines(component, name) {
			candidateValue := strictITIPPropertyValue(candidate)
			for _, item := range strings.Split(candidateValue, ",") {
				if item == value || strings.Contains(item, "/") && strings.Split(item, "/")[0] == value {
					return true
				}
			}
		}
	}
	return false
}

func strictValueOriginalComponent(candidate *strictITIPNode, original *strictITIPNode, index int) *strictITIPNode {
	components := strictValueMainComponents(original, candidate.Name)
	if len(components) == 0 {
		return nil
	}
	recurrence := strictValuePropertyLine(candidate, "RECURRENCE-ID")
	if recurrence != "" {
		value := strictITIPPropertyValue(recurrence)
		for _, component := range components {
			if strictITIPPropertyValue(strictValuePropertyLine(component, "RECURRENCE-ID")) == value {
				return component
			}
		}
	}
	if index < len(components) {
		return components[index]
	}
	return components[0]
}

func strictValueRevisionTrigger(before, after *strictITIPNode) bool {
	for _, name := range []string{"DTSTART", "DTEND", "DURATION", "DUE", "RRULE", "RDATE", "EXDATE", "STATUS"} {
		beforeLines := strictValuePropertyLines(before, name)
		afterLines := strictValuePropertyLines(after, name)
		if strings.Join(beforeLines, "\n") != strings.Join(afterLines, "\n") {
			return true
		}
	}
	return false
}

func strictValueEchoSequence(kind, method string) bool {
	if kind == "delegation" || kind == "rsvp" {
		return true
	}
	switch method {
	case "REPLY", "REFRESH", "COUNTER", "DECLINECOUNTER":
		return true
	}
	return false
}

func strictValueAllViolations(fixture *strictValueFixture) []string {
	violations := strictITIPValidate(fixture.root, fixture.table)
	components := strictValueMainComponents(fixture.root, fixture.table.Component)
	for index, component := range components {
		dtstamp := strictValuePropertyLine(component, "DTSTAMP")
		if dtstamp != "" && !strictValueUTCStamp(dtstamp) {
			violations = append(violations, "DTSTAMP UTC")
		}
		sequenceLine := strictValuePropertyLine(component, "SEQUENCE")
		if sequenceLine != "" {
			sequence, err := strconv.Atoi(strictITIPPropertyValue(sequenceLine))
			if err != nil {
				violations = append(violations, "SEQUENCE integer")
			} else if sequence < 0 {
				violations = append(violations, "SEQUENCE non-negative")
			} else if fixture.table.Method == "ADD" && sequence <= 0 {
				violations = append(violations, "SEQUENCE positive")
			}
		}
		for _, name := range []string{"ORGANIZER", "ATTENDEE"} {
			for _, line := range strictValuePropertyLines(component, name) {
				if !strictValueValidCalAddress(line) {
					violations = append(violations, name+" cal-address")
				}
				if name == "ATTENDEE" && fixture.kind == "delegation" {
					delegate, present := strictValueParameter(line, "DELEGATED-TO")
					if !present || !strictValueValidCalAddress("ATTENDEE:"+delegate) {
						violations = append(violations, "delegation DELEGATED-TO")
					}
				}
				if name == "ATTENDEE" && fixture.kind == "rsvp" {
					rsvp, present := strictValueParameter(line, "RSVP")
					if !present || !strings.EqualFold(rsvp, "TRUE") {
						violations = append(violations, "RSVP parameter")
					}
				}
			}
		}
		organizer := strictValuePropertyLine(component, "ORGANIZER")
		if organizer != "" && fixture.kind == "independent" && fixture.roles.owner != "" && strictITIPPropertyValue(organizer) != fixture.roles.owner && strictITIPPropertyValue(organizer) != fixture.roles.alternateOrganizer {
			violations = append(violations, "ORGANIZER owner")
		}
		recurrence := strictValuePropertyLine(component, "RECURRENCE-ID")
		if recurrence != "" {
			rule, allowed := strictValueRule(fixture.table, fixture.table.Component+"/RECURRENCE-ID")
			if !allowed || rule.Presence == "0" {
				violations = append(violations, "RECURRENCE-ID forbidden")
			}
			formLine := strictValuePropertyLine(component, "DTSTART")
			instance := strictValueRecurrenceInstance(component, recurrence)
			if fixture.original != nil {
				original := strictValueOriginalComponent(component, fixture.original, index)
				if original != nil {
					if formLine == "" {
						formLine = strictValuePropertyLine(original, "DTSTART")
						if formLine == "" {
							formLine = strictValuePropertyLine(original, "RECURRENCE-ID")
						}
					}
					if !instance {
						instance = strictValueRecurrenceInstance(original, recurrence) || strictITIPPropertyValue(strictValuePropertyLine(original, "RECURRENCE-ID")) == strictITIPPropertyValue(recurrence)
					}
				}
			}
			if formLine != "" && strictValueTimeForm(recurrence) != strictValueTimeForm(formLine) {
				violations = append(violations, "RECURRENCE-ID value type")
			}
			if !instance {
				violations = append(violations, "RECURRENCE-ID instance")
			}
			if rang, present := strictValueParameter(recurrence, "RANGE"); present && !strings.EqualFold(rang, "THISANDFUTURE") {
				violations = append(violations, "RECURRENCE-ID range")
			}
			value := strictITIPPropertyValue(recurrence)
			layout := "20060102T150405Z"
			switch strictValueTimeForm(recurrence) {
			case "DATE":
				layout = "20060102"
			case "FLOATING", "TZID":
				layout = "20060102T150405"
			}
			if _, err := time.Parse(layout, value); err != nil {
				violations = append(violations, "RECURRENCE-ID syntax")
			}
		}
		if fixture.original != nil {
			original := strictValueOriginalComponent(component, fixture.original, index)
			if original != nil {
				originalOrganizer := strictValuePropertyLine(original, "ORGANIZER")
				if organizer != "" && originalOrganizer != "" && strictITIPPropertyValue(organizer) != strictITIPPropertyValue(originalOrganizer) && fixture.kind != "independent" {
					violations = append(violations, "ORGANIZER original echo")
				}
				if strictValueSequenceAllowed(fixture.table) {
					beforeSequence := strictValueComponentSequence(original)
					afterSequence := strictValueComponentSequence(component)
					if strictValueEchoSequence(fixture.kind, fixture.table.Method) {
						if beforeSequence != afterSequence {
							violations = append(violations, "SEQUENCE echo")
						}
					} else if fixture.table.Method == "ADD" || fixture.table.Method == "CANCEL" {
						if afterSequence <= beforeSequence {
							violations = append(violations, "SEQUENCE increment")
						}
					} else if (fixture.table.Method == "PUBLISH" || fixture.table.Method == "REQUEST") && strictValueRevisionTrigger(original, component) && afterSequence <= beforeSequence {
						violations = append(violations, "SEQUENCE increment")
					}
				}
			}
		}
	}
	if fixture.original != nil {
		originalComponents := strictValueMainComponents(fixture.original, fixture.table.Component)
		for index, component := range components {
			if index >= len(originalComponents) {
				break
			}
			if strictITIPPropertyValue(strictValuePropertyLine(component, "UID")) != strictITIPPropertyValue(strictValuePropertyLine(originalComponents[index], "UID")) {
				violations = append(violations, "UID echo")
			}
		}
	}
	if strictValueSameUIDRequired(fixture.table) {
		uid := ""
		for _, component := range components {
			value := strictITIPPropertyValue(strictValuePropertyLine(component, "UID"))
			if uid == "" {
				uid = value
			} else if value != uid {
				violations = append(violations, "UID consistency")
			}
		}
	}
	if fixture.original != nil && (fixture.table.Method == "REPLY" || fixture.table.Method == "REFRESH" || fixture.table.Method == "COUNTER") {
		for index, component := range components {
			original := strictValueOriginalComponent(component, fixture.original, index)
			if original != nil && !strictValueAttendeesEqual(component, original) {
				violations = append(violations, "ATTENDEE original echo")
				break
			}
		}
	}
	if fixture.original != nil && fixture.table.Method == "REPLY" {
		originalComponents := strictValueMainComponents(fixture.original, fixture.table.Component)
		for index, component := range components {
			if index >= len(originalComponents) {
				break
			}
			before := strictValueOptionalProperties(originalComponents[index])
			after := strictValueOptionalProperties(component)
			if strings.Join(before, "\n") != strings.Join(after, "\n") {
				violations = append(violations, "REPLY optional-property multiset")
			}
		}
	}
	if fixture.original != nil && fixture.table.Method == "DECLINECOUNTER" {
		for index, component := range components {
			original := strictValueOriginalComponent(component, fixture.original, index)
			if original != nil && !strictValueAttendeesEqual(component, original) {
				violations = append(violations, "DECLINECOUNTER original-attendee subset")
				break
			}
		}
	}
	return violations
}

func strictValueAttendeesEqual(first, second *strictITIPNode) bool {
	var firstValues, secondValues []string
	for _, line := range strictValuePropertyLines(first, "ATTENDEE") {
		firstValues = append(firstValues, strictITIPPropertyValue(line))
	}
	for _, line := range strictValuePropertyLines(second, "ATTENDEE") {
		secondValues = append(secondValues, strictITIPPropertyValue(line))
	}
	sort.Strings(firstValues)
	sort.Strings(secondValues)
	return strings.Join(firstValues, "\n") == strings.Join(secondValues, "\n")
}

func strictValueOptionalProperties(component *strictITIPNode) []string {
	var lines []string
	for _, line := range component.Properties {
		switch strictITIPPropertyName(line) {
		case "UID", "DTSTAMP", "SEQUENCE", "ORGANIZER", "ATTENDEE", "RECURRENCE-ID", "REQUEST-STATUS":
			continue
		}
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return lines
}

func strictValueIsStale(fixture *strictValueFixture) bool {
	if fixture.original == nil || fixture.table.Method != "PUBLISH" && fixture.table.Method != "REQUEST" {
		return false
	}
	components := strictValueMainComponents(fixture.root, fixture.table.Component)
	if len(components) == 0 {
		return false
	}
	for index, component := range components {
		original := strictValueOriginalComponent(component, fixture.original, index)
		if original == nil || !strictValueRevisionTrigger(original, component) {
			return false
		}
		beforeSequence := strictValueComponentSequence(original)
		afterSequence := strictValueComponentSequence(component)
		beforeStamp := strictITIPPropertyValue(strictValuePropertyLine(original, "DTSTAMP"))
		afterStamp := strictITIPPropertyValue(strictValuePropertyLine(component, "DTSTAMP"))
		lower := afterSequence < beforeSequence
		older := afterSequence == beforeSequence && afterStamp < beforeStamp
		if !lower && !older {
			return false
		}
	}
	return true
}

func strictValueExpectedViolation(fixture *strictValueFixture, expected string) error {
	if expected == "stale revision" {
		if !strictValueIsStale(fixture) {
			return fmt.Errorf("fixture is not wholly stale")
		}
		return nil
	}
	violations := strictValueAllViolations(fixture)
	for _, violation := range violations {
		if strings.Contains(violation, expected) {
			return nil
		}
	}
	return fmt.Errorf("expected %q, got %v", expected, violations)
}
