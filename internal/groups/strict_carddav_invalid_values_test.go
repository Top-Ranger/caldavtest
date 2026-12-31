package groups

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"caldavtest/internal/ical"
)

var strictInvalidCardToken = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func strictInvalidCardReferenceProperties(body []byte) []strictBoundaryReferenceProperty {
	lines := ical.Unfold(string(body))
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var properties []strictBoundaryReferenceProperty
	for _, line := range lines[1 : len(lines)-1] {
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		nameAndParameters := strictBoundaryReferenceSplitQuoted(line[:colon], ';')
		property := strictBoundaryReferenceProperty{name: strings.ToUpper(nameAndParameters[0]), params: map[string]string{}, value: line[colon+1:]}
		property.base = property.name
		if dot := strings.LastIndex(property.base, "."); dot >= 0 {
			property.base = property.base[dot+1:]
		}
		for _, encoded := range nameAndParameters[1:] {
			name, value, found := strings.Cut(encoded, "=")
			if !found {
				continue
			}
			value = strings.TrimSpace(value)
			if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
				value = value[1 : len(value)-1]
			}
			property.params[strings.ToUpper(name)] = value
		}
		properties = append(properties, property)
	}
	return properties
}

func strictInvalidCardReferenceCount(properties []strictBoundaryReferenceProperty, name string) int {
	count := 0
	for _, property := range properties {
		if property.base == name {
			count++
		}
	}
	return count
}

func strictInvalidCardReferenceLogicalCount(properties []strictBoundaryReferenceProperty, name string) int {
	count := 0
	seen := map[string]bool{}
	for _, property := range properties {
		if property.base != name {
			continue
		}
		altid := property.params["ALTID"]
		if altid != "" {
			if seen[altid] {
				continue
			}
			seen[altid] = true
		}
		count++
	}
	return count
}

func strictInvalidCardReferenceCategory(body []byte, version string) string {
	properties := strictInvalidCardReferenceProperties(body)
	versionCount := strictInvalidCardReferenceCount(properties, "VERSION")
	if versionCount == 0 {
		return "required/version"
	}
	if version == "4.0" && versionCount > 1 {
		return "cardinality"
	}
	for i, property := range properties {
		if property.base == "VERSION" && property.value != version || version == "4.0" && i == 0 && property.base != "VERSION" {
			return "required/version"
		}
	}
	if version == "4.0" && (len(properties) == 0 || properties[0].base != "VERSION") {
		return "required/version"
	}
	fnCount := strictInvalidCardReferenceCount(properties, "FN")
	if fnCount == 0 {
		return "required/fn"
	}
	nCount := strictInvalidCardReferenceCount(properties, "N")
	if version == "3.0" && nCount == 0 {
		return "required/n"
	}
	if version == "4.0" {
		for _, name := range []string{"UID", "N", "BDAY", "ANNIVERSARY", "GENDER", "REV", "KIND"} {
			if strictInvalidCardReferenceLogicalCount(properties, name) > 1 {
				return "cardinality"
			}
		}
	}
	for _, property := range properties {
		switch property.base {
		case "N":
			if version == "4.0" {
				if err := strictBoundaryReferenceFields(property.value, version, true, 5); err != nil {
					return "structure"
				}
			} else if err := strictBoundaryReferenceFieldsRange(property.value, version, true, 1, 5); err != nil {
				return "structure"
			}
		case "ADR":
			if version == "4.0" {
				if err := strictBoundaryReferenceFields(property.value, version, true, 7); err != nil {
					return "structure"
				}
			} else if err := strictBoundaryReferenceFieldsRange(property.value, version, true, 1, 7); err != nil {
				return "structure"
			}
		case "ORG":
			if err := strictBoundaryReferenceValue(property, version); err != nil {
				return "structure"
			}
		case "CLIENTPIDMAP":
			if !strings.Contains(property.value, ";") {
				return "structure"
			}
		}
	}
	sources := map[string]bool{}
	for _, property := range properties {
		if property.base == "CLIENTPIDMAP" {
			source, _, _ := strings.Cut(property.value, ";")
			sources[source] = true
		}
	}
	single := map[string]bool{"UID": true, "N": true, "BDAY": true, "ANNIVERSARY": true, "GENDER": true, "REV": true, "KIND": true}
	for _, property := range properties {
		if pref := property.params["PREF"]; pref != "" {
			value, err := strconv.Atoi(pref)
			if single[property.base] || err != nil || value < 1 || value > 100 {
				return "parameter"
			}
		}
		if pid := property.params["PID"]; pid != "" {
			if single[property.base] || property.base == "CLIENTPIDMAP" {
				return "parameter"
			}
			for _, value := range strings.Split(pid, ",") {
				parts := strings.Split(value, ".")
				if len(parts) > 2 {
					return "parameter"
				}
				for _, part := range parts {
					number, err := strconv.Atoi(part)
					if err != nil || number <= 0 {
						return "parameter"
					}
				}
				if !sources[parts[0]] {
					return "parameter"
				}
			}
		}
		if language := property.params["LANGUAGE"]; language != "" && !strictBoundaryReferenceLanguage.MatchString(language) {
			return "parameter"
		}
		if types := property.params["TYPE"]; types != "" {
			for _, value := range strings.Split(types, ",") {
				if !strictInvalidCardToken.MatchString(value) {
					return "parameter"
				}
			}
		}
		if sortAs := property.params["SORT-AS"]; property.base == "N" && sortAs != "" {
			if len(strings.Split(sortAs, ",")) > len(strictMalformedCardReferenceSplit(property.value, ';')) {
				return "parameter"
			}
		}
	}
	for _, property := range properties {
		switch property.base {
		case "BDAY", "ANNIVERSARY", "REV":
			if err := strictBoundaryReferenceValue(property, version); err != nil {
				return "temporal"
			}
		case "KIND":
			if !strictInvalidCardToken.MatchString(property.value) {
				return "kind"
			}
		case "GENDER":
			if err := strictBoundaryReferenceValue(property, version); err != nil {
				return "gender"
			}
		}
	}
	for _, property := range properties {
		if property.base == "CLASS" && !strictInvalidCardToken.MatchString(property.value) {
			return "value"
		}
		if err := strictBoundaryReferenceValue(property, version); err != nil {
			return "value"
		}
	}
	return ""
}

func strictInvalidCardReferencePrecondition(body []byte, version string) string {
	if strictInvalidCardReferenceCategory(body, version) != "" {
		return "valid-address-data"
	}
	return ""
}

func strictInvalidCardReferenceAccept(category string) func([]byte, string) string {
	return func(body []byte, version string) string {
		if strictInvalidCardReferenceCategory(body, version) == category {
			return ""
		}
		return strictInvalidCardReferencePrecondition(body, version)
	}
}

func TestStrictInvalidCardProbeReference(t *testing.T) {
	categories := map[string]bool{}
	for _, version := range []string{"3.0", "4.0"} {
		uid := func(name string) string { return "3df403f4-5924-4bb7-b077-3c711d9eb34b" }
		probes := strictInvalidCardProbes(version, uid)
		want := 13
		if version == "4.0" {
			want = 50
		}
		if len(probes) != want {
			t.Errorf("vCard %s probe count = %d, want %d", version, len(probes), want)
		}
		seen := map[string]bool{}
		for _, probe := range probes {
			if seen[probe.name] {
				t.Errorf("duplicate probe %q", probe.name)
			}
			seen[probe.name] = true
			categories[probe.category] = true
			if category := strictInvalidCardReferenceCategory(probe.body, version); category != probe.category {
				t.Errorf("%s category = %q, want %q", probe.name, category, probe.category)
			}
			if category := strictInvalidCardReferenceCategory(probe.baseline, version); category != "" {
				t.Errorf("%s baseline category = %q", probe.name, category)
			}
		}
		controls := strictInvalidCardControls(version, uid)
		wantControls := 6
		if version == "4.0" {
			wantControls = 18
		}
		if len(controls) != wantControls {
			t.Errorf("vCard %s control count = %d, want %d", version, len(controls), wantControls)
		}
		for _, control := range controls {
			if category := strictInvalidCardReferenceCategory(control.body, version); category != "" {
				t.Errorf("%s control category = %q", control.name, category)
			}
			if _, err := strictBoundaryParseDocument(control.body, version); err != nil {
				t.Errorf("%s control parse: %v", control.name, err)
			}
		}
		adaptive := strictInvalidCardAdaptiveProbes(version, uid)
		wantAdaptive := 4
		if version == "4.0" {
			wantAdaptive = 3
		}
		if len(adaptive) != wantAdaptive {
			t.Errorf("vCard %s adaptive count = %d, want %d", version, len(adaptive), wantAdaptive)
		}
		for _, probe := range adaptive {
			if category := strictInvalidCardReferenceCategory(probe.fixture.body, version); category != "" {
				t.Errorf("%s adaptive category = %q", probe.fixture.name, category)
			}
			if _, err := strictBoundaryParseDocument(probe.fixture.body, version); err != nil {
				t.Errorf("%s adaptive parse: %v", probe.fixture.name, err)
			}
		}
	}
	for _, category := range []string{"required/version", "required/fn", "required/n", "cardinality", "structure", "parameter", "temporal", "kind", "gender", "value"} {
		if !categories[category] {
			t.Errorf("category %q is not covered", category)
		}
	}
}
