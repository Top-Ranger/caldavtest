package groups

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

const strictValueExpectedReferenceFingerprint = "e05255e724cc1675b92e20b7cdffb7e76f50b1a734e7610f439451e6edf578e4"

func strictValueReferenceRoles() strictValueRoles {
	return strictValueRoles{organizer: "mailto:alice@example.test", alternateOrganizer: "mailto:alice-alias@example.test", attendee: "mailto:bob@example.test", delegate: "mailto:bob-alias@example.test", otherOrganizer: "mailto:bob@example.test", owner: "mailto:alice@example.test"}
}

func TestStrictValueOrganizerAliasIsSameCalendarUser(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	roles := strictValueReferenceRoles()
	for _, profile := range profiles {
		for _, mutation := range profile.mutations {
			if mutation.name == "different-original-organizer" {
				t.Errorf("%s treats an alternate address of the same principal as a different organizer", profile.name)
			}
		}
		if profile.name != "vevent-request-context" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:organizer-alias", roles)
		if err != nil {
			t.Fatal(err)
		}
		root := strictITIPClone(chain.candidate.root)
		component := strictValueMainComponents(root, "VEVENT")[0]
		strictValueSetLine(component, "ORGANIZER:"+roles.alternateOrganizer)
		fixture := &strictValueFixture{table: profile.table, root: root, original: chain.original, roles: roles, kind: profile.kind}
		for _, violation := range strictValueAllViolations(fixture) {
			if strings.Contains(violation, "ORGANIZER original echo") {
				t.Errorf("same-principal organizer alias was rejected: %v", strictValueAllViolations(fixture))
			}
		}
	}
}

func TestStrictValueRSVPAllowsOrdinaryRequestReadings(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	roles := strictValueReferenceRoles()
	for _, profile := range profiles {
		if profile.kind != "rsvp" {
			continue
		}
		if len(profile.mutations) != 1 || profile.mutations[0].name != "invalid-rsvp-parameter" {
			t.Errorf("%s RSVP probes = %+v, want only invalid-rsvp-parameter", profile.name, profile.mutations)
		}
		if profile.name != "vevent-request-rsvp" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:rsvp-readings", roles)
		if err != nil {
			t.Fatal(err)
		}
		if sequence := strictValueComponentSequence(strictValueMainComponents(chain.candidate.root, "VEVENT")[0]); sequence != 7 {
			t.Errorf("RSVP control SEQUENCE = %d, want original value 7", sequence)
		}
		for _, reading := range []string{"higher-sequence", "without-rsvp"} {
			root := strictITIPClone(chain.candidate.root)
			component := strictValueMainComponents(root, "VEVENT")[0]
			if reading == "higher-sequence" {
				strictValueSetLine(component, "SEQUENCE:8")
			} else {
				for index, line := range component.Properties {
					if strictITIPPropertyName(line) == "ATTENDEE" {
						component.Properties[index] = strictValueRemoveParameter(line, "RSVP")
					}
				}
			}
			fixture := &strictValueFixture{table: profile.table, root: root, original: chain.original, roles: roles, kind: profile.kind}
			if violations := strictValueAllViolations(fixture); len(violations) != 0 {
				t.Errorf("%s reading was rejected: %v", reading, violations)
			}
		}
	}
}

func TestStrictValueDelegationAllowsOrdinaryRequestReadings(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	roles := strictValueReferenceRoles()
	for _, profile := range profiles {
		if profile.kind != "delegation" {
			continue
		}
		var names []string
		for _, mutation := range profile.mutations {
			names = append(names, mutation.name)
		}
		if got := strings.Join(names, ","); got != "wrong-sequence-echo,invalid-delegated-to,different-uid" {
			t.Errorf("%s delegation probes = %q", profile.name, got)
		}
		if profile.name != "vevent-request-delegation" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:delegation-readings", roles)
		if err != nil {
			t.Fatal(err)
		}
		if sequence := strictValueComponentSequence(strictValueMainComponents(chain.candidate.root, "VEVENT")[0]); sequence != 7 {
			t.Errorf("delegation control SEQUENCE = %d, want original value 7", sequence)
		}
		for _, reading := range []string{"without-delegated-to", "ordinary-higher-sequence"} {
			root := strictITIPClone(chain.candidate.root)
			component := strictValueMainComponents(root, "VEVENT")[0]
			for index, line := range component.Properties {
				if strictITIPPropertyName(line) == "ATTENDEE" {
					component.Properties[index] = strictValueRemoveParameter(line, "DELEGATED-TO")
				}
			}
			if reading == "ordinary-higher-sequence" {
				strictValueSetLine(component, "SEQUENCE:8")
			}
			fixture := &strictValueFixture{table: profile.table, root: root, original: chain.original, roles: roles, kind: profile.kind}
			if violations := strictValueAllViolations(fixture); len(violations) != 0 {
				t.Errorf("%s reading was rejected: %v", reading, violations)
			}
		}
		root := strictITIPClone(chain.candidate.root)
		component := strictValueMainComponents(root, "VEVENT")[0]
		strictValueSetLine(component, "SEQUENCE:8")
		fixture := &strictValueFixture{table: profile.table, root: root, original: chain.original, roles: roles, kind: profile.kind}
		if err := strictValueExpectedViolation(fixture, "SEQUENCE echo"); err != nil {
			t.Errorf("delegated higher sequence was accepted: %v", err)
		}
	}
}

func TestStrictValueAddCancelAllowUnknownUID(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range profiles {
		if profile.table.Method != "ADD" && profile.table.Method != "CANCEL" {
			continue
		}
		for _, mutation := range profile.mutations {
			if mutation.name == "different-uid" {
				t.Errorf("%s requires rejection of an uncorrelated %s", profile.name, profile.table.Method)
			}
		}
	}
}

func strictValueReferenceFingerprint(profiles []strictValueProfile) (string, error) {
	hash := sha256.New()
	roles := strictValueReferenceRoles()
	for _, profile := range profiles {
		if _, err := fmt.Fprintf(hash, "profile=%s kind=%s table=%s/%s\n", profile.name, profile.kind, profile.table.Component, profile.table.Method); err != nil {
			return "", err
		}
		if profile.kind == "freebusy-parameters" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:fingerprint:"+profile.name, roles)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(hash, "candidate=%s\n", strictITIPSerialize(chain.candidate.root)); err != nil {
			return "", err
		}
		for _, mutation := range profile.mutations {
			fixture, err := strictValueMutationFixture(chain, mutation)
			if err != nil {
				return "", fmt.Errorf("%s %s: %w", profile.name, mutation.name, err)
			}
			if _, err := fmt.Fprintf(hash, "mutation=%s outcome=%s expected=%s body=%s\n", mutation.name, mutation.outcome, mutation.expected, strictITIPSerialize(fixture.root)); err != nil {
				return "", err
			}
		}
	}
	for _, probe := range strictValueFreeBusyProbes() {
		root, _, err := strictValueFreeBusyProbeRoot("urn:caldavtest:value:fingerprint:"+probe.name, roles, probe)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(hash, "freebusy=%s outcome=%s expected=%s body=%s\n", probe.name, probe.outcome, probe.expected, strictITIPSerialize(root)); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func TestStrictValueReferenceProfiles(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 31 {
		t.Fatalf("profiles = %d, want 31", len(profiles))
	}
	tables := map[string]bool{}
	mutations := 0
	outcomes := map[strictValueOutcome]int{}
	roles := strictValueReferenceRoles()
	for _, profile := range profiles {
		tables[profile.table.Component+"/"+profile.table.Method] = true
		if profile.kind == "freebusy-parameters" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:reference:"+profile.name, roles)
		if err != nil {
			t.Errorf("%s build: %v", profile.name, err)
			continue
		}
		if err := strictValueValidateChain(chain, roles); err != nil {
			t.Errorf("%s control: %v", profile.name, err)
		}
		for _, mutation := range profile.mutations {
			mutations++
			outcomes[mutation.outcome]++
			fixture, err := strictValueMutationFixture(chain, mutation)
			if err != nil {
				t.Errorf("%s %s apply: %v", profile.name, mutation.name, err)
				continue
			}
			if err := strictValueExpectedViolation(fixture, mutation.expected); err != nil {
				t.Errorf("%s %s: %v", profile.name, mutation.name, err)
			}
		}
	}
	if len(tables) != 22 {
		t.Errorf("tables = %d, want 22", len(tables))
	}
	if mutations != 332 || outcomes[strictValueGeneral] != 316 || outcomes[strictValueStale] != 10 || outcomes[strictValueOrganizer] != 6 {
		t.Errorf("mutations = %d, outcomes = %v", mutations, outcomes)
	}
	fingerprint, err := strictValueReferenceFingerprint(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if fingerprint != strictValueExpectedReferenceFingerprint {
		t.Errorf("fingerprint = %s, want %s", fingerprint, strictValueExpectedReferenceFingerprint)
	}
}

func TestStrictValueRevisionTriggerScope(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	roles := strictValueReferenceRoles()
	var request, todo *strictValueChain
	for _, profile := range profiles {
		switch profile.name {
		case "vevent-request-context":
			request, err = strictValueBuildChain(profile, "urn:caldavtest:value:trigger:vevent", roles)
		case "vtodo-request-context":
			todo, err = strictValueBuildChain(profile, "urn:caldavtest:value:trigger:vtodo", roles)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if request == nil || todo == nil {
		t.Fatal("revision profiles not found")
	}
	summary := &strictValueFixture{table: request.profile.table, root: strictITIPClone(request.candidate.root), original: request.original, roles: roles, kind: request.profile.kind}
	component := strictValueMainComponents(summary.root, "VEVENT")[0]
	strictValueSetLine(component, "SEQUENCE:7")
	strictValueSetLine(component, "SUMMARY:Changed without revision trigger")
	for _, violation := range strictValueAllViolations(summary) {
		if strings.Contains(violation, "SEQUENCE increment") {
			t.Errorf("SUMMARY-only change invented a SEQUENCE increment: %v", strictValueAllViolations(summary))
		}
	}
	for _, probe := range []struct {
		name  string
		chain *strictValueChain
		line  string
	}{
		{name: "DTSTART", chain: request, line: "DTSTART:20260210T090000Z"},
		{name: "DTEND", chain: request, line: "DTEND:20260210T100000Z"},
		{name: "DURATION", chain: request, line: "DURATION:PT2H"},
		{name: "DUE", chain: todo, line: "DUE:20260210T090000Z"},
		{name: "RRULE", chain: request, line: "RRULE:FREQ=DAILY;COUNT=3"},
		{name: "RDATE", chain: request, line: "RDATE:20260210T090000Z"},
		{name: "EXDATE", chain: request, line: "EXDATE:20260210T090000Z"},
		{name: "STATUS", chain: request, line: "STATUS:CONFIRMED"},
	} {
		fixture := &strictValueFixture{table: probe.chain.profile.table, root: strictITIPClone(probe.chain.candidate.root), original: probe.chain.original, roles: roles, kind: probe.chain.profile.kind}
		for _, component := range strictValueMainComponents(fixture.root, fixture.table.Component) {
			strictValueSetLine(component, "SEQUENCE:7")
		}
		component := strictValueMainComponents(fixture.root, fixture.table.Component)[0]
		strictValueSetLine(component, probe.line)
		found := false
		for _, violation := range strictValueAllViolations(fixture) {
			found = found || strings.Contains(violation, "SEQUENCE increment")
		}
		if !found {
			t.Errorf("%s revision did not require SEQUENCE increment: %v", probe.name, strictValueAllViolations(fixture))
		}
	}
	for _, profile := range profiles {
		if profile.name != "vevent-request-context" {
			continue
		}
		chain, err := strictValueBuildChain(profile, "urn:caldavtest:value:trigger:stale", roles)
		if err != nil {
			t.Fatal(err)
		}
		mutation := profile.mutations[1]
		fixture, err := strictValueMutationFixture(chain, mutation)
		if err != nil {
			t.Fatal(err)
		}
		if !strictValueIsStale(fixture) {
			t.Fatal("wholly stale fixture was not classified as stale")
		}
		components := strictValueMainComponents(fixture.root, "VEVENT")
		strictValueSetLine(components[1], "SEQUENCE:8")
		if strictValueIsStale(fixture) {
			t.Error("mixed-valid recurrence set passed as stale")
		}
	}
}

func TestStrictValueFreeBusyParameterReferences(t *testing.T) {
	roles := strictValueReferenceRoles()
	if _, _, err := strictValueFreeBusyRoot("urn:caldavtest:value:freebusy:control", roles); err != nil {
		t.Fatal(err)
	}
	probes := strictValueFreeBusyProbes()
	if len(probes) != 14 {
		t.Fatalf("free-busy probes = %d, want 14", len(probes))
	}
	outcomes := map[strictValueOutcome]int{}
	for _, probe := range probes {
		outcomes[probe.outcome]++
		root, _, err := strictValueFreeBusyProbeRoot("urn:caldavtest:value:freebusy:"+probe.name, roles, probe)
		if err != nil {
			t.Errorf("%s build: %v", probe.name, err)
			continue
		}
		if err := strictValueValidateFreeBusyProbe(root, probe); err != nil {
			t.Errorf("%s: %v", probe.name, err)
		}
	}
	if outcomes[strictValueFreeBusy] != 11 || outcomes[strictValueAdaptive] != 3 {
		t.Errorf("free-busy outcomes = %v", outcomes)
	}
}

func TestStrictValueProfileInventory(t *testing.T) {
	profiles, err := strictValueProfiles()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, profile := range profiles {
		if seen[profile.name] {
			t.Errorf("duplicate profile %s", profile.name)
		}
		seen[profile.name] = true
		if strings.TrimSpace(profile.name) == "" {
			t.Error("empty profile name")
		}
	}
}
