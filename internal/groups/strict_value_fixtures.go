package groups

import (
	"fmt"
	"strings"
)

func strictValueComponent(fixture *strictValueFixture, index int) (*strictITIPNode, error) {
	components := strictValueMainComponents(fixture.root, fixture.table.Component)
	if index < 0 || index >= len(components) {
		return nil, fmt.Errorf("component index %d not available", index)
	}
	return components[index], nil
}

func strictValueSetMutation(name string, outcome strictValueOutcome, expected, property, line string, index int) strictValueMutation {
	return strictValueMutation{name: name, outcome: outcome, expected: expected, apply: func(fixture *strictValueFixture) error {
		component, err := strictValueComponent(fixture, index)
		if err != nil {
			return err
		}
		if strictITIPPropertyName(line) != property {
			return fmt.Errorf("mutation property %s does not match %q", property, line)
		}
		strictValueSetLine(component, line)
		return nil
	}}
}

func strictValueRemoveMutation(name string, outcome strictValueOutcome, expected, property string, index int) strictValueMutation {
	return strictValueMutation{name: name, outcome: outcome, expected: expected, apply: func(fixture *strictValueFixture) error {
		component, err := strictValueComponent(fixture, index)
		if err != nil {
			return err
		}
		strictValueRemoveProperty(component, property)
		return nil
	}}
}

func strictValueSameUIDRequired(table strictITIPTable) bool {
	switch table.Component + "/" + table.Method {
	case "VEVENT/REQUEST", "VEVENT/REPLY", "VEVENT/CANCEL", "VEVENT/DECLINECOUNTER", "VTODO/REQUEST", "VTODO/REPLY", "VJOURNAL/CANCEL":
		return true
	}
	return false
}

func strictValueRevisionStatus(table strictITIPTable) string {
	switch table.Component {
	case "VTODO":
		return "STATUS:IN-PROCESS"
	case "VJOURNAL":
		return "STATUS:FINAL"
	default:
		return "STATUS:CONFIRMED"
	}
}

func strictValueNeutralStatus(table strictITIPTable) string {
	switch table.Component {
	case "VTODO":
		return "STATUS:NEEDS-ACTION"
	case "VJOURNAL":
		return "STATUS:DRAFT"
	default:
		return "STATUS:TENTATIVE"
	}
}

func strictValueIndependentMutations(table strictITIPTable, pair bool) []strictValueMutation {
	mutations := []strictValueMutation{
		strictValueSetMutation("floating-dtstamp", strictValueGeneral, "DTSTAMP UTC", "DTSTAMP", "DTSTAMP:20260202T000000", 0),
		strictValueSetMutation("tzid-dtstamp", strictValueGeneral, "DTSTAMP UTC", "DTSTAMP", "DTSTAMP;TZID=America/New_York:20260202T000000", 0),
		strictValueSetMutation("date-dtstamp", strictValueGeneral, "DTSTAMP UTC", "DTSTAMP", "DTSTAMP;VALUE=DATE:20260202", 0),
		strictValueSetMutation("malformed-dtstamp", strictValueGeneral, "DTSTAMP UTC", "DTSTAMP", "DTSTAMP:not-a-time", 0),
	}
	if rule, exists := strictValueRule(table, table.Component+"/SEQUENCE"); exists && rule.Presence != "0" {
		mutations = append(mutations,
			strictValueSetMutation("negative-sequence", strictValueGeneral, "SEQUENCE non-negative", "SEQUENCE", "SEQUENCE:-1", 0),
			strictValueSetMutation("malformed-sequence", strictValueGeneral, "SEQUENCE integer", "SEQUENCE", "SEQUENCE:abc", 0),
		)
		if table.Method == "ADD" {
			mutations = append(mutations, strictValueSetMutation("zero-sequence", strictValueGeneral, "SEQUENCE positive", "SEQUENCE", "SEQUENCE:0", 0))
		}
	}
	if rule, exists := strictValueRule(table, table.Component+"/RECURRENCE-ID"); exists && rule.Presence != "0" {
		index := 0
		if pair {
			index = 1
		}
		mutations = append(mutations,
			strictValueSetMutation("malformed-recurrence-id", strictValueGeneral, "RECURRENCE-ID syntax", "RECURRENCE-ID", "RECURRENCE-ID:not-a-time", index),
			strictValueSetMutation("date-recurrence-id", strictValueGeneral, "RECURRENCE-ID value type", "RECURRENCE-ID", "RECURRENCE-ID;VALUE=DATE:20260209", index),
			strictValueSetMutation("floating-recurrence-id", strictValueGeneral, "RECURRENCE-ID value type", "RECURRENCE-ID", "RECURRENCE-ID:20260209T090000", index),
			strictValueSetMutation("zoned-recurrence-id", strictValueGeneral, "RECURRENCE-ID value type", "RECURRENCE-ID", "RECURRENCE-ID;TZID=America/New_York:20260209T090000", index),
			strictValueSetMutation("invalid-recurrence-range", strictValueGeneral, "RECURRENCE-ID range", "RECURRENCE-ID", "RECURRENCE-ID;RANGE=THISANDPREVIOUS:20260209T090000Z", index),
		)
		if pair {
			mutations = append(mutations,
				strictValueSetMutation("off-instance-recurrence-id", strictValueGeneral, "RECURRENCE-ID instance", "RECURRENCE-ID", "RECURRENCE-ID:20260209T100000Z", index),
				strictValueSetMutation("before-start-recurrence-id", strictValueGeneral, "RECURRENCE-ID instance", "RECURRENCE-ID", "RECURRENCE-ID:20260201T090000Z", index),
			)
		}
	}
	if rule, exists := strictValueRule(table, table.Component+"/ORGANIZER"); exists && rule.Presence != "0" {
		mutations = append(mutations,
			strictValueSetMutation("invalid-organizer-address", strictValueGeneral, "ORGANIZER cal-address", "ORGANIZER", "ORGANIZER:http://exa mple.test/organizer", 0),
			strictValueMutation{name: "wrong-outbox-organizer", outcome: strictValueOrganizer, expected: "ORGANIZER owner", apply: func(fixture *strictValueFixture) error {
				component, err := strictValueComponent(fixture, 0)
				if err != nil {
					return err
				}
				strictValueSetLine(component, "ORGANIZER:"+fixture.roles.otherOrganizer)
				return nil
			}},
		)
	}
	if rule, exists := strictValueRule(table, table.Component+"/ATTENDEE"); exists && rule.Presence != "0" {
		mutations = append(mutations, strictValueSetMutation("invalid-attendee-address", strictValueGeneral, "ATTENDEE cal-address", "ATTENDEE", "ATTENDEE:http://exa mple.test/attendee", 0))
	}
	if pair && strictValueSameUIDRequired(table) {
		mutations = append(mutations, strictValueMutation{name: "different-component-uid", outcome: strictValueGeneral, expected: "UID consistency", apply: func(fixture *strictValueFixture) error {
			component, err := strictValueComponent(fixture, 1)
			if err != nil {
				return err
			}
			uid := strictITIPPropertyValue(strictValuePropertyLine(component, "UID"))
			strictValueSetLine(component, "UID:"+uid+"-different")
			return nil
		}})
	}
	return mutations
}

func strictValueContextMutations(table strictITIPTable, pair bool) []strictValueMutation {
	var mutations []strictValueMutation
	switch table.Method {
	case "PUBLISH", "REQUEST":
		if rule, exists := strictValueRule(table, table.Component+"/SEQUENCE"); exists && rule.Presence != "0" {
			mutations = append(mutations,
				strictValueMutation{name: "unchanged-sequence-revision", outcome: strictValueGeneral, expected: "SEQUENCE increment", apply: func(fixture *strictValueFixture) error {
					for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
						strictValueSetLine(component, "SEQUENCE:7")
						strictValueSetLine(component, strictValueRevisionStatus(fixture.table))
					}
					return nil
				}},
				strictValueMutation{name: "lower-sequence-revision", outcome: strictValueStale, expected: "stale revision", apply: func(fixture *strictValueFixture) error {
					for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
						strictValueSetLine(component, "SEQUENCE:6")
						strictValueSetLine(component, strictValueRevisionStatus(fixture.table))
					}
					return nil
				}},
				strictValueMutation{name: "older-dtstamp-revision", outcome: strictValueStale, expected: "stale revision", apply: func(fixture *strictValueFixture) error {
					for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
						strictValueSetLine(component, "SEQUENCE:7")
						strictValueSetLine(component, "DTSTAMP:20260201T000000Z")
						strictValueSetLine(component, strictValueRevisionStatus(fixture.table))
					}
					return nil
				}},
			)
		}
	case "ADD", "CANCEL":
		mutations = append(mutations,
			strictValueSetMutation("unchanged-sequence", strictValueGeneral, "SEQUENCE increment", "SEQUENCE", "SEQUENCE:7", 0),
			strictValueMutation{name: "different-uid", outcome: strictValueGeneral, expected: "UID echo", apply: func(fixture *strictValueFixture) error {
				component, err := strictValueComponent(fixture, 0)
				if err != nil {
					return err
				}
				strictValueSetLine(component, "UID:different-original-uid")
				return nil
			}},
		)
	case "REPLY", "COUNTER", "DECLINECOUNTER", "REFRESH":
		mutations = append(mutations,
			strictValueSetMutation("wrong-sequence-echo", strictValueGeneral, "SEQUENCE echo", "SEQUENCE", "SEQUENCE:8", 0),
			strictValueMutation{name: "different-uid", outcome: strictValueGeneral, expected: "UID echo", apply: func(fixture *strictValueFixture) error {
				component, err := strictValueComponent(fixture, 0)
				if err != nil {
					return err
				}
				strictValueSetLine(component, "UID:different-original-uid")
				return nil
			}},
		)
	}
	if table.Method == "REFRESH" && len(mutations) != 0 {
		mutations[0].name = "forbidden-sequence"
		mutations[0].expected = "SEQUENCE presence"
	}
	if table.Method == "REPLY" {
		mutations = append(mutations, strictValueRemoveMutation("optional-property-multiset", strictValueGeneral, "REPLY optional-property multiset", "COMMENT", 0))
	}
	if table.Method == "DECLINECOUNTER" {
		mutations = append(mutations,
			strictValueSetMutation("unknown-original-attendee", strictValueGeneral, "DECLINECOUNTER original-attendee subset", "ATTENDEE", "ATTENDEE:mailto:unknown@example.test", 0),
			strictValueMutation{name: "partial-attendee-removal", outcome: strictValueGeneral, expected: "DECLINECOUNTER original-attendee subset", apply: func(fixture *strictValueFixture) error {
				component, err := strictValueComponent(fixture, 0)
				if err != nil {
					return err
				}
				lines := strictValuePropertyLines(component, "ATTENDEE")
				if len(lines) < 2 {
					return fmt.Errorf("DECLINECOUNTER fixture has fewer than two attendees")
				}
				strictValueRemoveProperty(component, "ATTENDEE")
				component.Properties = append(component.Properties, lines[0])
				return nil
			}},
		)
	}
	return mutations
}

func strictValueRemoveParameter(line, name string) string {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) < 2 {
		return line
	}
	header := strictICalSplitUnquoted(parts[0], ';')
	kept := header[:1]
	for _, parameter := range header[1:] {
		parameterName, _, _ := strings.Cut(parameter, "=")
		if !strings.EqualFold(parameterName, name) {
			kept = append(kept, parameter)
		}
	}
	return strings.Join(kept, ";") + ":" + strings.Join(parts[1:], ":")
}

func strictValueParameterMutation(name, parameter, value, expected string) strictValueMutation {
	return strictValueMutation{name: name, outcome: strictValueGeneral, expected: expected, apply: func(fixture *strictValueFixture) error {
		for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
			for _, line := range strictValuePropertyLines(component, "ATTENDEE") {
				updated := strictValueSetParameter(line, parameter, value)
				for propertyIndex, property := range component.Properties {
					if property == line {
						component.Properties[propertyIndex] = updated
					}
				}
			}
		}
		return nil
	}}
}

func strictValueDelegationMutations() []strictValueMutation {
	return []strictValueMutation{
		strictValueSetMutation("wrong-sequence-echo", strictValueGeneral, "SEQUENCE echo", "SEQUENCE", "SEQUENCE:8", 0),
		strictValueParameterMutation("invalid-delegated-to", "DELEGATED-TO", "http://exa mple.test/delegate", "delegation DELEGATED-TO"),
		strictValueMutation{name: "missing-delegated-to", outcome: strictValueGeneral, expected: "delegation DELEGATED-TO", apply: func(fixture *strictValueFixture) error {
			for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
				for index, line := range component.Properties {
					if strictITIPPropertyName(line) == "ATTENDEE" {
						component.Properties[index] = strictValueRemoveParameter(line, "DELEGATED-TO")
					}
				}
			}
			return nil
		}},
		strictValueMutation{name: "different-uid", outcome: strictValueGeneral, expected: "UID echo", apply: func(fixture *strictValueFixture) error {
			component, err := strictValueComponent(fixture, 0)
			if err != nil {
				return err
			}
			strictValueSetLine(component, "UID:different-original-uid")
			return nil
		}},
	}
}

func strictValueRSVPMutations() []strictValueMutation {
	return []strictValueMutation{
		strictValueSetMutation("wrong-sequence-echo", strictValueGeneral, "SEQUENCE echo", "SEQUENCE", "SEQUENCE:8", 0),
		strictValueMutation{name: "missing-rsvp-parameter", outcome: strictValueGeneral, expected: "RSVP parameter", apply: func(fixture *strictValueFixture) error {
			for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
				for index, line := range component.Properties {
					if strictITIPPropertyName(line) == "ATTENDEE" {
						component.Properties[index] = strictValueRemoveParameter(line, "RSVP")
					}
				}
			}
			return nil
		}},
	}
}

func strictValueNormalizeSequenceMutations(table strictITIPTable, mutations []strictValueMutation) []strictValueMutation {
	if strictValueSequenceAllowed(table) {
		return mutations
	}
	for index := range mutations {
		if mutations[index].name == "wrong-sequence-echo" {
			mutations[index].name = "forbidden-sequence"
			mutations[index].expected = "SEQUENCE presence"
		}
	}
	return mutations
}

func strictValueOriginalDependentMutations(table strictITIPTable, mutations []strictValueMutation) []strictValueMutation {
	if rule, exists := strictValueRule(table, table.Component+"/ORGANIZER"); exists && rule.Presence != "0" {
		mutations = append(mutations, strictValueMutation{name: "different-original-organizer", outcome: strictValueGeneral, expected: "ORGANIZER original echo", apply: func(fixture *strictValueFixture) error {
			component, err := strictValueComponent(fixture, 0)
			if err != nil {
				return err
			}
			strictValueSetLine(component, "ORGANIZER:"+fixture.roles.alternateOrganizer)
			return nil
		}})
	}
	if table.Method == "REPLY" || table.Method == "REFRESH" || table.Method == "COUNTER" {
		if rule, exists := strictValueRule(table, table.Component+"/ATTENDEE"); exists && rule.Presence != "0" {
			mutations = append(mutations, strictValueSetMutation("different-original-attendee", strictValueGeneral, "ATTENDEE original echo", "ATTENDEE", "ATTENDEE:mailto:unknown@example.test", 0))
		}
	}
	return mutations
}

func strictValueProfiles() ([]strictValueProfile, error) {
	tables, err := strictITIPTables()
	if err != nil {
		return nil, err
	}
	var profiles []strictValueProfile
	for _, table := range tables {
		base := strings.ToLower(table.Component + "-" + table.Method)
		if table.Component == "VFREEBUSY" && table.Method == "REQUEST" {
			profiles = append(profiles, strictValueProfile{name: base + "-attendee-parameters", kind: "freebusy-parameters", table: table})
			continue
		}
		if table.Method == "PUBLISH" || table.Method == "REQUEST" {
			pair := strictValuePairFor(table, true)
			profiles = append(profiles, strictValueProfile{name: base + "-independent", kind: "independent", table: table, mutations: strictValueIndependentMutations(table, pair)})
		}
		if table.Component == "VFREEBUSY" && table.Method == "PUBLISH" {
			continue
		}
		kind := strings.ToLower(table.Method)
		pair := strictValuePairFor(table, false)
		mutations := strictValueContextMutations(table, pair)
		if table.Method != "PUBLISH" && table.Method != "REQUEST" {
			independent := strictValueIndependentMutations(table, pair)
			filtered := make([]strictValueMutation, 0, len(independent))
			for _, mutation := range independent {
				if mutation.name != "wrong-outbox-organizer" {
					filtered = append(filtered, mutation)
				}
			}
			mutations = append(filtered, mutations...)
		}
		profiles = append(profiles, strictValueProfile{name: base + "-context", kind: kind, table: table, mutations: strictValueOriginalDependentMutations(table, strictValueNormalizeSequenceMutations(table, mutations))})
		if table.Method == "REQUEST" && (table.Component == "VEVENT" || table.Component == "VTODO") {
			profiles = append(profiles,
				strictValueProfile{name: base + "-delegation", kind: "delegation", table: table, mutations: strictValueOriginalDependentMutations(table, strictValueDelegationMutations())},
				strictValueProfile{name: base + "-rsvp", kind: "rsvp", table: table, mutations: strictValueOriginalDependentMutations(table, strictValueRSVPMutations())},
			)
		}
	}
	return profiles, nil
}

func strictValueCandidateSequence(table strictITIPTable, kind string) int {
	if rule, exists := strictValueRule(table, table.Component+"/SEQUENCE"); !exists || rule.Presence == "0" {
		return -1
	}
	if strictValueEchoSequence(kind, table.Method) {
		return 7
	}
	return 8
}

func strictValueOriginalTable(table strictITIPTable) strictITIPTable {
	method := ""
	switch table.Method {
	case "REPLY", "REFRESH", "COUNTER", "CANCEL":
		method = "REQUEST"
	case "ADD":
		method = "PUBLISH"
	case "DECLINECOUNTER":
		method = "COUNTER"
	}
	if method == "" {
		return table
	}
	original, err := strictITIPTableFor(table.Component, method)
	if err != nil {
		original, err = strictITIPTableFor(table.Component, "PUBLISH")
		if err != nil {
			return table
		}
	}
	return original
}

func strictValueSequenceAllowed(table strictITIPTable) bool {
	rule, exists := strictValueRule(table, table.Component+"/SEQUENCE")
	return exists && rule.Presence != "0"
}

func strictValueCustomizeRoot(root *strictITIPNode, table strictITIPTable, stamp, kind string, roles strictValueRoles) {
	for _, component := range strictValueMainComponents(root, table.Component) {
		if rule, exists := strictValueRule(table, table.Component+"/STATUS"); exists && rule.Presence != "0" && table.Method != "CANCEL" {
			strictValueSetLine(component, strictValueNeutralStatus(table))
		}
		for index, line := range component.Properties {
			switch strictITIPPropertyName(line) {
			case "DTSTAMP":
				component.Properties[index] = "DTSTAMP:" + stamp
			case "ATTENDEE":
				if kind == "delegation" {
					component.Properties[index] = strictValueSetParameter(line, "DELEGATED-TO", roles.delegate)
				}
				if kind == "rsvp" {
					component.Properties[index] = strictValueSetParameter(line, "RSVP", "TRUE")
				}
			}
		}
	}
}

func strictValueMethodSecondOutbox(method string) bool {
	switch method {
	case "REPLY", "REFRESH", "COUNTER":
		return true
	}
	return false
}

func strictValueBuildChain(profile strictValueProfile, uid string, roles strictValueRoles) (*strictValueChain, error) {
	chain := &strictValueChain{profile: profile, roles: roles}
	if profile.kind == "independent" {
		sequence := 1
		if !strictValueSequenceAllowed(profile.table) {
			sequence = -1
		}
		candidate, err := strictValueBuildRoot(profile.table, uid, roles.organizer, roles.attendee, sequence, strictValuePairFor(profile.table, true))
		if err != nil {
			return nil, err
		}
		strictValueCustomizeRoot(candidate, profile.table, "20260202T000000Z", profile.kind, roles)
		chain.candidate = strictValueMessage{table: profile.table, root: candidate, secondOutbox: roles.secondOutbox}
		return chain, nil
	}
	originalTable := strictValueOriginalTable(profile.table)
	originalSequence := 7
	if !strictValueSequenceAllowed(originalTable) {
		originalSequence = -1
	}
	originalPair := strictValuePairFor(profile.table, false)
	if main, exists := strictValueRule(originalTable, originalTable.Component); !exists || main.Presence != "1+" {
		originalPair = false
	}
	original, err := strictValueBuildRoot(originalTable, uid, roles.organizer, roles.attendee, originalSequence, originalPair)
	if err != nil {
		return nil, err
	}
	candidate, err := strictValueBuildRoot(profile.table, uid, roles.organizer, roles.attendee, strictValueCandidateSequence(profile.table, profile.kind), strictValuePairFor(profile.table, false))
	if err != nil {
		return nil, err
	}
	strictValueCustomizeRoot(original, originalTable, "20260202T000000Z", "", roles)
	strictValueCustomizeRoot(candidate, profile.table, "20260203T000000Z", profile.kind, roles)
	if profile.table.Method == "REPLY" {
		for _, component := range strictValueMainComponents(original, originalTable.Component) {
			if rule, exists := strictValueRule(originalTable, originalTable.Component+"/COMMENT"); exists && rule.Presence != "0" {
				component.Properties = append(component.Properties, "COMMENT:Original comment")
			}
		}
		strictValueCopyOriginalProperties(candidate, original, profile.table)
	}
	if profile.table.Method == "DECLINECOUNTER" {
		for _, root := range []*strictITIPNode{original, candidate} {
			for _, component := range strictValueMainComponents(root, profile.table.Component) {
				component.Properties = append(component.Properties, "ATTENDEE:mailto:carol@example.test")
			}
		}
	}
	chain.setup = []strictValueMessage{{table: originalTable, root: original, secondOutbox: strictValueMethodSecondOutbox(originalTable.Method)}}
	chain.candidate = strictValueMessage{table: profile.table, root: candidate, secondOutbox: roles.secondOutbox}
	chain.original = original
	return chain, nil
}

func strictValueValidateChain(chain *strictValueChain, roles strictValueRoles) error {
	var previous *strictITIPNode
	for index, message := range chain.setup {
		fixture := &strictValueFixture{table: message.table, root: message.root, original: previous, roles: roles}
		if violations := strictValueAllViolations(fixture); len(violations) != 0 {
			return fmt.Errorf("%s setup %d has violations %v", chain.profile.name, index, violations)
		}
		previous = message.root
	}
	fixture := &strictValueFixture{table: chain.profile.table, root: chain.candidate.root, original: chain.original, roles: roles, kind: chain.profile.kind}
	if violations := strictValueAllViolations(fixture); len(violations) != 0 {
		return fmt.Errorf("%s candidate has violations %v", chain.profile.name, violations)
	}
	return nil
}

func strictValueMutationFixture(chain *strictValueChain, mutation strictValueMutation) (*strictValueFixture, error) {
	fixture := &strictValueFixture{table: chain.profile.table, root: strictITIPClone(chain.candidate.root), original: chain.original, roles: chain.roles, sequence: strictValueCandidateSequence(chain.profile.table, chain.profile.kind), kind: chain.profile.kind}
	if err := mutation.apply(fixture); err != nil {
		return nil, err
	}
	return fixture, nil
}
