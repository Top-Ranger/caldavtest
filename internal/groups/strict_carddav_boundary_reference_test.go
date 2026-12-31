package groups

import (
	"bytes"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"caldavtest/internal/ical"
)

type strictBoundaryReferenceProperty struct {
	name   string
	base   string
	params map[string]string
	value  string
}

var (
	strictBoundaryReferenceLanguage   = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)
	strictBoundaryReferenceInteger    = regexp.MustCompile(`^[+-]?[0-9]+$`)
	strictBoundaryReferenceFloat      = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)$`)
	strictBoundaryReferenceDate       = regexp.MustCompile(`^([0-9]{8}|[0-9]{4}-[0-9]{2}|[0-9]{4}|--[0-9]{4}|---[0-9]{2})$`)
	strictBoundaryReferenceDateTime   = regexp.MustCompile(`^([0-9]{8}T[0-9]{6}|--[0-9]{4}T[0-9]{4}|---[0-9]{2}T[0-9]{2})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryReferenceTime       = regexp.MustCompile(`^([0-9]{6}|[0-9]{4}|[0-9]{2}|-[0-9]{4}|-[0-9]{2}|--[0-9]{2})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryReferenceComplete   = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryReferenceV3Fraction = regexp.MustCompile(`^(.*T[0-9]{2}:?[0-9]{2}:?[0-9]{2})[,\.]([0-9]+)(.*)$`)
)

func strictBoundaryReferenceSplitQuoted(value string, separator byte) []string {
	var parts []string
	start := 0
	quoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
		case '"':
			quoted = !quoted
		default:
			if value[i] == separator && !quoted {
				parts = append(parts, value[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, value[start:])
}

func strictBoundaryReferenceProperties(body []byte, version string) ([]strictBoundaryReferenceProperty, error) {
	for i, value := range body {
		if value == '\n' && (i == 0 || body[i-1] != '\r') {
			return nil, fmt.Errorf("bare LF")
		}
	}
	lines := ical.Unfold(string(body))
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 3 || !strings.EqualFold(lines[0], "BEGIN:VCARD") || !strings.EqualFold(lines[len(lines)-1], "END:VCARD") {
		return nil, fmt.Errorf("invalid VCARD boundaries")
	}
	var properties []strictBoundaryReferenceProperty
	for _, line := range lines[1 : len(lines)-1] {
		colon := strings.Index(line, ":")
		if colon <= 0 {
			return nil, fmt.Errorf("invalid content line %q", line)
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
				return nil, fmt.Errorf("invalid parameter %q", encoded)
			}
			value = strings.TrimSpace(value)
			if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
				value = value[1 : len(value)-1]
			}
			property.params[strings.ToUpper(name)] = value
		}
		properties = append(properties, property)
	}
	count := func(name string) int {
		count := 0
		for _, property := range properties {
			if property.base == name {
				count++
			}
		}
		return count
	}
	logicalCount := func(name string) int {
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
	if count("VERSION") == 0 || count("FN") == 0 || version == "3.0" && count("N") == 0 || version == "4.0" && count("VERSION") != 1 {
		return nil, fmt.Errorf("required property cardinality mismatch")
	}
	if version == "4.0" && (len(properties) == 0 || properties[0].base != "VERSION") {
		return nil, fmt.Errorf("VERSION is not second")
	}
	for _, property := range properties {
		if property.base == "VERSION" && property.value != version {
			return nil, fmt.Errorf("wrong VERSION %q", property.value)
		}
	}
	if version == "4.0" {
		for _, name := range []string{"UID", "N", "BDAY", "ANNIVERSARY", "GENDER", "REV", "KIND"} {
			if logicalCount(name) > 1 {
				return nil, fmt.Errorf("%s logical cardinality exceeds one", name)
			}
		}
	}
	return properties, nil
}

func strictBoundaryReferenceList(value, version string, compound bool) error {
	for _, item := range strictMalformedCardReferenceSplit(value, ',') {
		if err := strictMalformedCardReferenceText(item, version, compound); err != nil {
			return err
		}
	}
	return nil
}

func strictBoundaryReferenceFields(value, version string, lists bool, expected int) error {
	fields := strictMalformedCardReferenceSplit(value, ';')
	if len(fields) != expected {
		return fmt.Errorf("field count = %d, want %d", len(fields), expected)
	}
	for _, field := range fields {
		if lists {
			if err := strictBoundaryReferenceList(field, version, true); err != nil {
				return err
			}
		} else if err := strictMalformedCardReferenceText(field, version, true); err != nil {
			return err
		}
	}
	return nil
}

func strictBoundaryReferenceFieldsRange(value, version string, lists bool, minimum, maximum int) error {
	fields := strictMalformedCardReferenceSplit(value, ';')
	if len(fields) < minimum || len(fields) > maximum {
		return fmt.Errorf("field count = %d, want %d..%d", len(fields), minimum, maximum)
	}
	for _, field := range fields {
		if lists {
			if err := strictBoundaryReferenceList(field, version, true); err != nil {
				return err
			}
		} else if err := strictMalformedCardReferenceText(field, version, true); err != nil {
			return err
		}
	}
	return nil
}

func strictBoundaryReferenceRange(value string, minimum, maximum int) error {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return fmt.Errorf("component %q outside %d..%d", value, minimum, maximum)
	}
	return nil
}

func strictBoundaryReferenceOffset(value string) error {
	if value == "" || value == "Z" {
		return nil
	}
	value = strings.ReplaceAll(value, ":", "")
	if len(value) != 3 && len(value) != 5 {
		return fmt.Errorf("invalid offset %q", value)
	}
	if err := strictBoundaryReferenceRange(value[1:3], 0, 23); err != nil {
		return err
	}
	if len(value) == 5 {
		return strictBoundaryReferenceRange(value[3:5], 0, 59)
	}
	return nil
}

func strictBoundaryReferenceDateValue(value string) error {
	switch {
	case len(value) == 8:
		_, err := time.Parse("20060102", value)
		return err
	case len(value) == 7 && value[4] == '-':
		return strictBoundaryReferenceRange(value[5:7], 1, 12)
	case len(value) == 4:
		return strictBoundaryReferenceRange(value, 0, 9999)
	case strings.HasPrefix(value, "---"):
		return strictBoundaryReferenceRange(value[3:5], 1, 31)
	case strings.HasPrefix(value, "--"):
		if err := strictBoundaryReferenceRange(value[2:4], 1, 12); err != nil {
			return err
		}
		return strictBoundaryReferenceRange(value[4:6], 1, 31)
	default:
		return fmt.Errorf("invalid date %q", value)
	}
}

func strictBoundaryReferenceTimeValue(value string) error {
	match := strictBoundaryReferenceTime.FindStringSubmatch(value)
	if match == nil {
		return fmt.Errorf("invalid time %q", value)
	}
	if err := strictBoundaryReferenceOffset(match[2]); err != nil {
		return err
	}
	encoded := match[1]
	var fields []string
	var limits [][2]int
	switch {
	case len(encoded) == 6 && encoded[0] != '-':
		fields = []string{encoded[0:2], encoded[2:4], encoded[4:6]}
		limits = [][2]int{{0, 23}, {0, 59}, {0, 60}}
	case len(encoded) == 4 && encoded[0] != '-':
		fields = []string{encoded[0:2], encoded[2:4]}
		limits = [][2]int{{0, 23}, {0, 59}}
	case len(encoded) == 2:
		fields = []string{encoded}
		limits = [][2]int{{0, 23}}
	case len(encoded) == 3 && encoded[0] == '-' && encoded[1] != '-':
		fields = []string{encoded[1:3]}
		limits = [][2]int{{0, 59}}
	case len(encoded) == 5 && encoded[0] == '-' && encoded[1] != '-':
		fields = []string{encoded[1:3], encoded[3:5]}
		limits = [][2]int{{0, 59}, {0, 60}}
	case len(encoded) == 4 && strings.HasPrefix(encoded, "--"):
		fields = []string{encoded[2:4]}
		limits = [][2]int{{0, 60}}
	default:
		return fmt.Errorf("invalid time %q", value)
	}
	for i, field := range fields {
		limit := limits[i]
		if err := strictBoundaryReferenceRange(field, limit[0], limit[1]); err != nil {
			return err
		}
	}
	return nil
}

func strictBoundaryReferenceDateTimeValue(value string) error {
	match := strictBoundaryReferenceDateTime.FindStringSubmatch(value)
	if match == nil {
		return fmt.Errorf("invalid date-time %q", value)
	}
	if err := strictBoundaryReferenceOffset(match[2]); err != nil {
		return err
	}
	parts := strings.SplitN(match[1], "T", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid date-time %q", value)
	}
	if err := strictBoundaryReferenceDateValue(parts[0]); err != nil {
		return err
	}
	return strictBoundaryReferenceTimeValue(parts[1])
}

func strictBoundaryReferenceTemporal(value, version, expected string) error {
	if version == "3.0" {
		if strings.ContainsAny(value, ",.") {
			match := strictBoundaryReferenceV3Fraction.FindStringSubmatch(value)
			if match == nil {
				return fmt.Errorf("invalid vCard 3 fractional seconds %q", value)
			}
			value = match[1] + match[3]
		}
		layouts := []string{"2006-01-02", "20060102"}
		if expected == "date-time" {
			layouts = []string{"2006-01-02T15:04:05Z07:00", "20060102T150405Z0700", "20060102T150405Z07", "2006-01-02T15:04:05", "20060102T150405"}
		}
		for _, layout := range layouts {
			if _, err := time.Parse(layout, value); err == nil {
				return nil
			}
		}
		return fmt.Errorf("invalid vCard 3 temporal value %q", value)
	}
	switch expected {
	case "date":
		if !strictBoundaryReferenceDate.MatchString(value) {
			return fmt.Errorf("invalid date %q", value)
		}
		return strictBoundaryReferenceDateValue(value)
	case "date-time":
		return strictBoundaryReferenceDateTimeValue(value)
	case "timestamp":
		if !strictBoundaryReferenceComplete.MatchString(value) {
			return fmt.Errorf("incomplete timestamp %q", value)
		}
		return strictBoundaryReferenceDateTimeValue(value)
	case "time":
		return strictBoundaryReferenceTimeValue(value)
	case "date-and-or-time":
		if strictBoundaryReferenceDate.MatchString(value) {
			return strictBoundaryReferenceDateValue(value)
		}
		if strictBoundaryReferenceDateTime.MatchString(value) {
			return strictBoundaryReferenceDateTimeValue(value)
		}
		if strings.HasPrefix(value, "T") {
			return strictBoundaryReferenceTimeValue(strings.TrimPrefix(value, "T"))
		}
	}
	return fmt.Errorf("invalid vCard 4 %s value %q", expected, value)
}

func strictBoundaryReferenceURI(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" {
		return fmt.Errorf("invalid URI %q", value)
	}
	return nil
}

func strictBoundaryReferenceValue(property strictBoundaryReferenceProperty, version string) error {
	name := property.base
	value := property.value
	valueType := strings.ToLower(property.params["VALUE"])
	switch name {
	case "VERSION":
		return nil
	case "UID":
		if version == "3.0" || valueType == "text" {
			return strictMalformedCardReferenceText(value, version, false)
		}
		return strictBoundaryReferenceURI(value)
	case "FN", "TITLE", "ROLE", "NOTE", "PRODID", "MAILER", "SORT-STRING", "LABEL", "EMAIL":
		return strictMalformedCardReferenceText(value, version, false)
	case "NICKNAME", "CATEGORIES":
		return strictBoundaryReferenceList(value, version, false)
	case "N":
		if version == "4.0" {
			return strictBoundaryReferenceFields(value, version, true, 5)
		}
		return strictBoundaryReferenceFieldsRange(value, version, true, 1, 5)
	case "ADR":
		if version == "4.0" {
			return strictBoundaryReferenceFields(value, version, true, 7)
		}
		return strictBoundaryReferenceFieldsRange(value, version, true, 1, 7)
	case "ORG":
		fields := strictMalformedCardReferenceSplit(value, ';')
		if len(fields) == 0 {
			return fmt.Errorf("empty ORG")
		}
		return strictBoundaryReferenceFields(value, version, false, len(fields))
	case "BDAY", "ANNIVERSARY":
		if valueType == "text" {
			return strictMalformedCardReferenceText(value, version, false)
		}
		expected := "date-and-or-time"
		if version == "3.0" {
			expected = "date"
			if valueType == "date-time" {
				expected = "date-time"
			}
		}
		return strictBoundaryReferenceTemporal(value, version, expected)
	case "REV":
		expected := "timestamp"
		if version == "3.0" {
			expected = "date-time"
			if valueType == "date" {
				expected = "date"
			}
		}
		return strictBoundaryReferenceTemporal(value, version, expected)
	case "LANG":
		if !strictBoundaryReferenceLanguage.MatchString(value) {
			return fmt.Errorf("invalid language tag %q", value)
		}
		return nil
	case "TZ":
		if version == "3.0" || valueType == "utc-offset" {
			return strictBoundaryReferenceOffset(value)
		}
		if valueType == "uri" {
			return strictBoundaryReferenceURI(value)
		}
		return strictMalformedCardReferenceText(value, version, false)
	case "GEO":
		if version == "4.0" && strings.HasPrefix(value, "geo:") {
			value = strings.TrimPrefix(value, "geo:")
		}
		separator := ";"
		if version == "4.0" {
			separator = ","
		}
		parts := strings.Split(value, separator)
		if len(parts) != 2 {
			return fmt.Errorf("invalid GEO value")
		}
		for _, part := range parts {
			if !strictBoundaryReferenceFloat.MatchString(part) {
				return fmt.Errorf("invalid GEO float %q", part)
			}
			if _, err := strconv.ParseFloat(part, 64); err != nil {
				return err
			}
		}
		return nil
	case "URL", "FBURL", "CALADRURI", "CALURI", "LOGO", "IMPP", "MEMBER", "SOURCE":
		return strictBoundaryReferenceURI(value)
	case "TEL":
		if valueType == "uri" {
			return strictBoundaryReferenceURI(value)
		}
		return strictMalformedCardReferenceText(value, version, false)
	case "KIND", "CLASS":
		if value == "" {
			return fmt.Errorf("empty %s", name)
		}
		return nil
	case "CLIENTPIDMAP":
		source, uri, found := strings.Cut(value, ";")
		if !found || !strictBoundaryReferenceInteger.MatchString(source) {
			return fmt.Errorf("invalid CLIENTPIDMAP")
		}
		parsed, err := strconv.Atoi(source)
		if err != nil || parsed <= 0 {
			return fmt.Errorf("invalid CLIENTPIDMAP source")
		}
		return strictBoundaryReferenceURI(uri)
	case "GENDER":
		fields := strictMalformedCardReferenceSplit(value, ';')
		if len(fields) > 2 {
			return fmt.Errorf("invalid GENDER field count")
		}
		if err := strictBoundaryReferenceFields(value, version, false, len(fields)); err != nil {
			return err
		}
		sex := strings.ToUpper(fields[0])
		if sex != "" && sex != "M" && sex != "F" && sex != "O" && sex != "N" && sex != "U" {
			return fmt.Errorf("invalid GENDER sex %q", sex)
		}
		return nil
	}
	switch valueType {
	case "boolean":
		if !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
			return fmt.Errorf("invalid boolean %q", value)
		}
		return nil
	case "integer":
		if !strictBoundaryReferenceInteger.MatchString(value) {
			return fmt.Errorf("invalid integer %q", value)
		}
		_, err := strconv.ParseInt(value, 10, 64)
		return err
	case "float":
		if !strictBoundaryReferenceFloat.MatchString(value) {
			return fmt.Errorf("invalid float %q", value)
		}
		_, err := strconv.ParseFloat(value, 64)
		return err
	case "uri":
		return strictBoundaryReferenceURI(value)
	case "language-tag":
		if !strictBoundaryReferenceLanguage.MatchString(value) {
			return fmt.Errorf("invalid language tag %q", value)
		}
		return nil
	case "date", "time", "date-time", "date-and-or-time", "timestamp":
		return strictBoundaryReferenceTemporal(value, version, valueType)
	default:
		return strictMalformedCardReferenceText(value, version, false)
	}
}

func strictBoundaryReferenceValidate(t *testing.T, fixture strictBoundaryFixture) []strictBoundaryReferenceProperty {
	t.Helper()
	for _, line := range bytes.Split(fixture.body, []byte("\r\n")) {
		if len(line) > 75 || !utf8.Valid(line) {
			t.Errorf("%s physical line length/UTF-8 = %d/%v", fixture.name, len(line), utf8.Valid(line))
		}
	}
	properties, err := strictBoundaryReferenceProperties(fixture.body, fixture.version)
	if err != nil {
		t.Errorf("%s reference structure: %v", fixture.name, err)
		return nil
	}
	sources := map[string]bool{}
	for _, property := range properties {
		if property.base == "CLIENTPIDMAP" {
			source, _, _ := strings.Cut(property.value, ";")
			sources[source] = true
		}
	}
	for _, property := range properties {
		if err := strictBoundaryReferenceValue(property, fixture.version); err != nil {
			t.Errorf("%s %s: %v", fixture.name, property.name, err)
		}
		if pref := property.params["PREF"]; pref != "" {
			value, err := strconv.Atoi(pref)
			if err != nil || value < 1 || value > 100 {
				t.Errorf("%s invalid PREF %q", fixture.name, pref)
			}
		}
		if language := property.params["LANGUAGE"]; language != "" && !strictBoundaryReferenceLanguage.MatchString(language) {
			t.Errorf("%s invalid LANGUAGE %q", fixture.name, language)
		}
		for _, pid := range strings.Split(property.params["PID"], ",") {
			if pid == "" {
				continue
			}
			source, _, _ := strings.Cut(pid, ".")
			if !sources[source] {
				t.Errorf("%s PID %q has no CLIENTPIDMAP", fixture.name, pid)
			}
		}
	}
	return properties
}

func strictBoundaryReferencePropertiesNamed(properties []strictBoundaryReferenceProperty, name string) []strictBoundaryReferenceProperty {
	var selected []strictBoundaryReferenceProperty
	for _, property := range properties {
		if property.base == name {
			selected = append(selected, property)
		}
	}
	return selected
}

func TestStrictBoundaryFixtureReference(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		fixtures := strictBoundaryFixtures(version, func(name string) string { return "3df403f4-5924-4bb7-b077-3c711d9eb34b" })
		for _, fixture := range fixtures {
			properties := strictBoundaryReferenceValidate(t, fixture)
			switch fixture.name {
			case "v30-minimal", "v40-minimal":
				if version == "4.0" && len(strictBoundaryReferencePropertiesNamed(properties, "N")) != 0 {
					t.Errorf("%s optional N is present", fixture.name)
				}
			case "v30-cardinality", "v40-cardinality":
				prefs := map[string]bool{}
				for _, property := range properties {
					if property.params["PREF"] != "" {
						prefs[property.params["PREF"]] = true
					}
				}
				if version == "3.0" && len(prefs) != 0 {
					t.Errorf("%s unexpectedly uses vCard 4 PREF: %v", fixture.name, prefs)
				}
				if version == "4.0" {
					if !prefs["1"] || !prefs["100"] {
						t.Errorf("%s PREF boundaries = %v", fixture.name, prefs)
					}
					if len(strictBoundaryReferencePropertiesNamed(properties, "FN")) != 2 || len(strictBoundaryReferencePropertiesNamed(properties, "N")) != 2 {
						t.Error("vCard 4 ALTID alternatives are missing")
					}
					if len(strictBoundaryReferencePropertiesNamed(properties, "CLIENTPIDMAP")) != 2 || len(strictBoundaryReferencePropertiesNamed(properties, "LANG")) != 3 {
						t.Error("vCard 4 PID or language boundaries are missing")
					}
				}
			case "v30-structured", "v40-structured":
				addresses := strictBoundaryReferencePropertiesNamed(properties, "ADR")
				if len(addresses) != 2 || len(strictBoundaryReferencePropertiesNamed(properties, "ORG")) != 1 {
					t.Errorf("%s structured coverage is incomplete", fixture.name)
				}
				if version == "4.0" && len(strictBoundaryReferencePropertiesNamed(properties, "GENDER")) != 1 {
					t.Error("vCard 4 GENDER boundary is missing")
				}
			}
		}
	}
}

func strictBoundaryReferenceFold(line string) []string {
	var lines []string
	for len(line) > 0 {
		width := 74
		if len(lines) == 0 {
			width = 75
		}
		if width > len(line) {
			width = len(line)
		}
		if width < len(line) {
			for width > 0 && !utf8.RuneStart(line[width]) {
				width--
			}
		}
		chunk := line[:width]
		if len(lines) > 0 {
			chunk = " " + chunk
		}
		lines = append(lines, chunk)
		line = line[width:]
	}
	return lines
}

func strictBoundaryReferenceNormalizeLine(line, version string) string {
	parts := strictBoundaryReferenceSplitQuoted(line, ':')
	if len(parts) < 2 {
		return line
	}
	nameAndParameters := strictBoundaryReferenceSplitQuoted(parts[0], ';')
	nameAndParameters[0] = strings.ToLower(nameAndParameters[0])
	base := strings.ToUpper(nameAndParameters[0])
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		base = base[dot+1:]
	}
	for left, right := 1, len(nameAndParameters)-1; left < right; left, right = left+1, right-1 {
		nameAndParameters[left], nameAndParameters[right] = nameAndParameters[right], nameAndParameters[left]
	}
	for i := 1; i < len(nameAndParameters); i++ {
		name, value, found := strings.Cut(nameAndParameters[i], "=")
		if !found {
			continue
		}
		upper := strings.ToUpper(name)
		name = strings.ToLower(name)
		switch upper {
		case "TYPE":
			values := strictBoundaryReferenceSplitQuoted(value, ',')
			for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
				values[left], values[right] = values[right], values[left]
			}
			for i := range values {
				values[i] = strings.ToUpper(values[i])
			}
			value = strings.Join(values, ",")
		case "VALUE", "CALSCALE", "MEDIATYPE":
			value = strings.ToUpper(value)
		case "LANGUAGE":
			value = strings.ToUpper(value)
		case "PREF":
			if value == "1" {
				value = "01"
			}
		}
		nameAndParameters[i] = name + "=" + value
	}
	value := strings.Join(parts[1:], ":")
	switch base {
	case "LANG", "X-CALDAVTEST-BOOLEAN", "KIND":
		value = strings.ToUpper(value)
	case "CLASS":
		value = strings.ToLower(value)
	case "X-CALDAVTEST-INTEGER":
		value = strings.ReplaceAll(value, "+0010", "10")
	case "X-CALDAVTEST-FLOAT":
		value = strings.ReplaceAll(value, "-0.0", "0")
	case "GEO":
		value = strings.ReplaceAll(value, "0.0;0", "0;0.0")
		value = strings.ReplaceAll(value, "37.386013", "37.3860130")
		value = strings.ReplaceAll(value, "-122.082932", "-122.0829320")
	case "REV":
		if version == "3.0" {
			value = strings.ReplaceAll(value, "1995-10-31T22:27:10Z", "1995-10-31T22:27:10+00:00")
			if value == "19960811T123456,33Z" {
				value = "19960811T123456,330Z"
			}
		} else {
			value = strings.ReplaceAll(value, "19951031T222710Z", "19951031T222710+0000")
			if value == "19961022T140000-05" {
				value = "19961022T140000-0500"
			}
		}
	}
	return strings.Join(nameAndParameters, ";") + ":" + value
}

func strictBoundaryReferenceNormalize(body []byte, version, mode string) []byte {
	lines := ical.Unfold(string(body))
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 3 {
		return body
	}
	interior := append([]string(nil), lines[1:len(lines)-1]...)
	switch mode {
	case "drop-property":
		kept := interior[:0]
		for _, line := range interior {
			if !strings.HasPrefix(strings.ToUpper(line), "X-CALDAVTEST-TEXT") {
				kept = append(kept, line)
			}
		}
		interior = kept
	case "duplicate-n":
		var duplicated []string
		for _, line := range interior {
			duplicated = append(duplicated, line)
			if strings.HasPrefix(strings.ToUpper(line), "N:") || strings.HasPrefix(strings.ToUpper(line), "N;") {
				duplicated = append(duplicated, line)
			}
		}
		interior = duplicated
	case "mutate-org":
		for i, line := range interior {
			interior[i] = strings.ReplaceAll(line, "Marketing", "Sales")
		}
	case "drop-parameter":
		for i, line := range interior {
			parts := strictBoundaryReferenceSplitQuoted(line, ';')
			kept := parts[:1]
			for _, part := range parts[1:] {
				if !strings.HasPrefix(strings.ToUpper(part), "LANGUAGE=") {
					kept = append(kept, part)
				}
			}
			interior[i] = strings.Join(kept, ";")
		}
	case "mutate-language":
		for i, line := range interior {
			interior[i] = strings.ReplaceAll(line, "LANGUAGE=en", "LANGUAGE=de")
		}
	case "mutate-date":
		for i, line := range interior {
			interior[i] = strings.NewReplacer("1996-04-15", "1996-04-16", "19960415", "19960416").Replace(line)
		}
	case "wrong-version":
		if version == "4.0" {
			for i, line := range interior {
				interior[i] = strings.ReplaceAll(line, "VERSION:4.0", "VERSION:3.0")
			}
		}
	}
	if mode == "semantic" {
		for i, line := range interior {
			interior[i] = strictBoundaryReferenceNormalizeLine(line, version)
		}
	}
	if mode == "move-version" || mode == "semantic" {
		start := 0
		if mode == "semantic" && version == "4.0" {
			start = 1
		}
		for left, right := start, len(interior)-1; left < right; left, right = left+1, right-1 {
			interior[left], interior[right] = interior[right], interior[left]
		}
		if mode == "move-version" {
			for i, line := range interior {
				if strings.HasPrefix(strings.ToUpper(line), "VERSION:") {
					interior = append(interior[:i], interior[i+1:]...)
					interior = append(interior, line)
					break
				}
			}
		}
	}
	ordered := []string{lines[0]}
	ordered = append(ordered, interior...)
	ordered = append(ordered, lines[len(lines)-1])
	if mode == "unfolded" {
		return []byte(strings.Join(ordered, "\r\n") + "\r\n")
	}
	var folded []string
	for _, line := range ordered {
		folded = append(folded, strictBoundaryReferenceFold(line)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func TestStrictBoundarySemanticNormalization(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		for _, fixture := range strictBoundaryFixtures(version, func(name string) string { return "3df403f4-5924-4bb7-b077-3c711d9eb34b" }) {
			expected, err := strictBoundaryParseDocument(fixture.body, version)
			if err != nil {
				t.Fatalf("%s expected parse: %v", fixture.name, err)
			}
			normalized := strictBoundaryReferenceNormalize(fixture.body, version, "semantic")
			actual, err := strictBoundaryParseDocument(normalized, version)
			if err != nil {
				t.Errorf("%s normalized parse: %v", fixture.name, err)
				continue
			}
			want := strictBoundaryCanonicalProperties(expected)
			got := strictBoundaryCanonicalProperties(actual)
			if !reflect.DeepEqual(want, got) {
				missing, extra := strictBoundaryPropertyDiff(want, got)
				t.Errorf("%s normalization changed semantics: missing=%v extra=%v", fixture.name, missing, extra)
			}
		}
	}
}
