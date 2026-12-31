package groups

import (
	"fmt"
	"net/url"
	"strings"
)

type strictValueFreeBusyProbe struct {
	name     string
	outcome  strictValueOutcome
	expected string
	params   string
}

func strictValueFreeBusyProbes() []strictValueFreeBusyProbe {
	return []strictValueFreeBusyProbe{
		{name: "cn-space-unquoted", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: "CN=John Doe"},
		{name: "cn-comma-unquoted", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: "CN=Doe,John"},
		{name: "cn-unterminated-quote", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: `CN="John Doe`},
		{name: "cn-semicolon-unquoted", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: "CN=John;Doe"},
		{name: "role-empty", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: "ROLE="},
		{name: "rsvp-not-boolean", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter value", params: "RSVP=MAYBE"},
		{name: "cutype-empty", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter syntax", params: "CUTYPE="},
		{name: "member-invalid-uri", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter value", params: `MEMBER="http://exa mple.test/member"`},
		{name: "delegated-to-invalid-uri", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter value", params: `DELEGATED-TO="mailto:delegate example.test"`},
		{name: "sent-by-invalid-uri", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter value", params: `SENT-BY="http://exa mple.test/sent-by"`},
		{name: "dir-invalid-uri", outcome: strictValueFreeBusy, expected: "ATTENDEE parameter value", params: `DIR="http://exa mple.test/dir"`},
		{name: "cn-example-conflict", outcome: strictValueAdaptive, expected: "adaptive CN", params: `CN="John Doe"`},
		{name: "role-chair-example-conflict", outcome: strictValueAdaptive, expected: "adaptive ROLE", params: "ROLE=CHAIR"},
		{name: "cn-role-chair-example-conflict", outcome: strictValueAdaptive, expected: "adaptive CN ROLE", params: `CN="John Doe";ROLE=CHAIR`},
	}
}

func strictValueFreeBusyRoot(uid string, roles strictValueRoles) (*strictITIPNode, strictITIPTable, error) {
	table, err := strictITIPTableFor("VFREEBUSY", "REQUEST")
	if err != nil {
		return nil, table, err
	}
	root, err := strictValueBuildRoot(table, uid, roles.organizer, roles.attendee, -1, false)
	if err != nil {
		return nil, table, err
	}
	strictValueCustomizeRoot(root, table, "20260202T000000Z", "freebusy-parameters", roles)
	fixture := &strictValueFixture{table: table, root: root, roles: roles, kind: "freebusy-parameters"}
	if violations := strictValueAllViolations(fixture); len(violations) != 0 {
		return nil, table, fmt.Errorf("free-busy control violations: %v", violations)
	}
	if violations := strictValueFreeBusyParameterViolations(root); len(violations) != 0 {
		return nil, table, fmt.Errorf("free-busy parameter control violations: %v", violations)
	}
	return root, table, nil
}

func strictValueFreeBusyProbeRoot(uid string, roles strictValueRoles, probe strictValueFreeBusyProbe) (*strictITIPNode, strictITIPTable, error) {
	root, table, err := strictValueFreeBusyRoot(uid, roles)
	if err != nil {
		return nil, table, err
	}
	for _, component := range strictValueMainComponents(root, "VFREEBUSY") {
		for index, line := range component.Properties {
			if strictITIPPropertyName(line) == "ATTENDEE" {
				component.Properties[index] = "ATTENDEE;" + probe.params + ":" + strictITIPPropertyValue(line)
			}
		}
	}
	return root, table, nil
}

func strictValueFreeBusyParameterViolations(root *strictITIPNode) []string {
	var violations []string
	for _, component := range strictValueMainComponents(root, "VFREEBUSY") {
		for _, line := range component.Properties {
			if strictITIPPropertyName(line) != "ATTENDEE" {
				continue
			}
			parts := strictICalSplitUnquoted(line, ':')
			if len(parts) < 2 {
				violations = append(violations, "ATTENDEE parameter syntax")
				continue
			}
			header := strictICalSplitUnquoted(parts[0], ';')
			for _, parameter := range header[1:] {
				name, value, ok := strings.Cut(parameter, "=")
				name = strings.ToUpper(strings.TrimSpace(name))
				value = strings.TrimSpace(value)
				if !ok || name == "" || value == "" {
					violations = append(violations, "ATTENDEE parameter syntax")
					continue
				}
				quoted := strings.HasPrefix(value, "\"")
				if quoted && (len(value) < 2 || !strings.HasSuffix(value, "\"")) || !quoted && strings.ContainsAny(value, " \t\r\n:;,\"") {
					violations = append(violations, "ATTENDEE parameter syntax")
					continue
				}
				unquoted := strings.Trim(value, "\"")
				if name == "RSVP" && !strings.EqualFold(unquoted, "TRUE") && !strings.EqualFold(unquoted, "FALSE") {
					violations = append(violations, "ATTENDEE parameter value")
				}
				switch name {
				case "MEMBER", "DELEGATED-TO", "DELEGATED-FROM", "SENT-BY", "DIR":
					for _, item := range strings.Split(unquoted, ",") {
						u, err := url.Parse(strings.TrimSpace(item))
						if err != nil || !u.IsAbs() || strings.ContainsAny(item, " \t\r\n") {
							violations = append(violations, "ATTENDEE parameter value")
						}
					}
				}
			}
		}
	}
	return violations
}

func strictValueFreeBusyAdaptive(root *strictITIPNode) bool {
	if len(strictValueFreeBusyParameterViolations(root)) != 0 {
		return false
	}
	for _, component := range strictValueMainComponents(root, "VFREEBUSY") {
		for _, line := range strictValuePropertyLines(component, "ATTENDEE") {
			cn, hasCN := strictValueParameter(line, "CN")
			role, hasRole := strictValueParameter(line, "ROLE")
			if hasCN && strings.TrimSpace(cn) != "" || hasRole && strings.EqualFold(role, "CHAIR") {
				return true
			}
		}
	}
	return false
}

func strictValueValidateFreeBusyProbe(root *strictITIPNode, probe strictValueFreeBusyProbe) error {
	violations := strictValueFreeBusyParameterViolations(root)
	if probe.outcome == strictValueAdaptive {
		if len(violations) != 0 || !strictValueFreeBusyAdaptive(root) {
			return fmt.Errorf("adaptive probe has violations %v", violations)
		}
		return nil
	}
	for _, violation := range violations {
		if strings.Contains(violation, probe.expected) {
			return nil
		}
	}
	return fmt.Errorf("expected %q, got %v", probe.expected, violations)
}
