package groups

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"caldavtest/internal/harness"
)

type strictBoundaryProperty struct {
	name      string
	base      string
	params    map[string][]string
	kind      string
	value     string
	canonical string
}

type strictBoundaryDocument struct {
	version    string
	properties []strictBoundaryProperty
}

type strictBoundaryTemporal struct {
	form     string
	year     string
	month    string
	day      string
	hour     string
	minute   string
	second   string
	fraction string
	offset   string
}

var (
	strictBoundaryIntegerPattern     = regexp.MustCompile(`^[+-]?[0-9]+$`)
	strictBoundaryFloatPattern       = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)$`)
	strictBoundaryLanguagePattern    = regexp.MustCompile(`^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`)
	strictBoundaryV4DateComplete     = regexp.MustCompile(`^([0-9]{4})([0-9]{2})([0-9]{2})$`)
	strictBoundaryV4DateYearMonth    = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})$`)
	strictBoundaryV4DateYear         = regexp.MustCompile(`^([0-9]{4})$`)
	strictBoundaryV4DateMonthDay     = regexp.MustCompile(`^--([0-9]{2})([0-9]{2})$`)
	strictBoundaryV4DateDay          = regexp.MustCompile(`^---([0-9]{2})$`)
	strictBoundaryV4DateTimeComplete = regexp.MustCompile(`^([0-9]{8})T([0-9]{6})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryV4DateTimeMonthDay = regexp.MustCompile(`^--([0-9]{4})T([0-9]{4})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryV4DateTimeDay      = regexp.MustCompile(`^---([0-9]{2})T([0-9]{2})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryV4Time             = regexp.MustCompile(`^([0-9]{6}|[0-9]{4}|[0-9]{2}|-[0-9]{4}|-[0-9]{2}|--[0-9]{2})(Z|[+-][0-9]{2}([0-9]{2})?)?$`)
	strictBoundaryV3Fraction         = regexp.MustCompile(`^(.*T[0-9]{2}:?[0-9]{2}:?[0-9]{2})[,\.]([0-9]+)(.*)$`)
	strictBoundaryV3Offset           = regexp.MustCompile(`^[+-][0-9]{2}:[0-9]{2}$`)
	strictBoundaryV4Offset           = regexp.MustCompile(`^[+-][0-9]{4}$`)
)

func strictBoundaryJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func strictBoundaryText(value, version string, compound bool) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			if i+1 >= len(value) {
				return "", fmt.Errorf("trailing backslash")
			}
			i++
			switch value[i] {
			case '\\', ';', ',':
				decoded.WriteByte(value[i])
			case 'n', 'N':
				decoded.WriteByte('\n')
			default:
				return "", fmt.Errorf("invalid escape \\%c", value[i])
			}
		case ',':
			return "", fmt.Errorf("unescaped comma in single text value")
		case ';':
			if compound || version == "3.0" {
				return "", fmt.Errorf("unescaped semicolon")
			}
			decoded.WriteByte(';')
		case '\r', '\n':
			return "", fmt.Errorf("literal newline")
		default:
			decoded.WriteByte(value[i])
		}
	}
	return decoded.String(), nil
}

func strictBoundarySplit(value string, separator byte) []string {
	var parts []string
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == separator {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	return append(parts, value[start:])
}

func strictBoundaryTextList(value, version string, compound bool) ([]string, error) {
	var values []string
	for _, encoded := range strictBoundarySplit(value, ',') {
		decoded, err := strictBoundaryText(encoded, version, compound)
		if err != nil {
			return nil, err
		}
		values = append(values, decoded)
	}
	return values, nil
}

func strictBoundaryFields(value, version string, lists bool) ([][]string, error) {
	encodedFields := strictBoundarySplit(value, ';')
	fields := make([][]string, 0, len(encodedFields))
	for _, field := range encodedFields {
		if lists {
			values, err := strictBoundaryTextList(field, version, true)
			if err != nil {
				return nil, err
			}
			fields = append(fields, values)
			continue
		}
		decoded, err := strictBoundaryText(field, version, true)
		if err != nil {
			return nil, err
		}
		fields = append(fields, []string{decoded})
	}
	return fields, nil
}

func strictBoundaryInteger(value string) (string, error) {
	if !strictBoundaryIntegerPattern.MatchString(value) {
		return "", fmt.Errorf("invalid integer %q", value)
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(parsed, 10), nil
}

func strictBoundaryFloat(value string) (string, error) {
	if !strictBoundaryFloatPattern.MatchString(value) {
		return "", fmt.Errorf("invalid float %q", value)
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return "", err
	}
	if parsed == 0 {
		parsed = 0
	}
	return strconv.FormatFloat(parsed, 'g', -1, 64), nil
}

func strictBoundaryLanguage(value string) (string, error) {
	if !strictBoundaryLanguagePattern.MatchString(value) {
		return "", fmt.Errorf("invalid language tag %q", value)
	}
	return strings.ToLower(value), nil
}

func strictBoundaryURI(value string) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) && (value[i+1] == '\\' || value[i+1] == ',' || value[i+1] == ';') {
			i++
			decoded.WriteByte(value[i])
			continue
		}
		decoded.WriteByte(value[i])
	}
	value = decoded.String()
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" {
		return "", fmt.Errorf("invalid absolute URI %q", value)
	}
	return value, nil
}

func strictBoundaryOffset(value string) (string, error) {
	if value == "" {
		return "na", nil
	}
	if value == "Z" {
		return "0", nil
	}
	value = strings.ReplaceAll(value, ":", "")
	if len(value) != 3 && len(value) != 5 || value[0] != '+' && value[0] != '-' {
		return "", fmt.Errorf("invalid UTC offset %q", value)
	}
	hour, err := strconv.Atoi(value[1:3])
	if err != nil || hour > 23 {
		return "", fmt.Errorf("invalid offset hour")
	}
	minute := 0
	if len(value) == 5 {
		minute, err = strconv.Atoi(value[3:5])
		if err != nil || minute > 59 {
			return "", fmt.Errorf("invalid offset minute")
		}
	}
	offset := hour*60 + minute
	if value[0] == '-' {
		offset = -offset
	}
	return strconv.Itoa(offset), nil
}

func strictBoundaryDateNumber(value string, minimum, maximum int) (int, error) {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("invalid temporal component %q", value)
	}
	return parsed, nil
}

func strictBoundaryMakeTemporal(form, year, month, day, hour, minute, second, zone string) (strictBoundaryTemporal, error) {
	var temporal strictBoundaryTemporal
	if year != "" {
		if len(year) != 4 {
			return temporal, fmt.Errorf("invalid year %q", year)
		}
		if _, err := strictBoundaryDateNumber(year, 0, 9999); err != nil {
			return temporal, err
		}
	}
	if month != "" {
		if _, err := strictBoundaryDateNumber(month, 1, 12); err != nil {
			return temporal, err
		}
	}
	if day != "" {
		if _, err := strictBoundaryDateNumber(day, 1, 31); err != nil {
			return temporal, err
		}
	}
	if hour != "" {
		if _, err := strictBoundaryDateNumber(hour, 0, 23); err != nil {
			return temporal, err
		}
	}
	if minute != "" {
		if _, err := strictBoundaryDateNumber(minute, 0, 59); err != nil {
			return temporal, err
		}
	}
	if second != "" {
		if _, err := strictBoundaryDateNumber(second, 0, 60); err != nil {
			return temporal, err
		}
	}
	if year != "" && month != "" && day != "" {
		y, _ := strconv.Atoi(year)
		m, _ := strconv.Atoi(month)
		d, _ := strconv.Atoi(day)
		date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if date.Year() != y || int(date.Month()) != m || date.Day() != d {
			return temporal, fmt.Errorf("invalid calendar date %s-%s-%s", year, month, day)
		}
	}
	offset, err := strictBoundaryOffset(zone)
	if err != nil {
		return temporal, err
	}
	return strictBoundaryTemporal{form: form, year: year, month: month, day: day, hour: hour, minute: minute, second: second, offset: offset}, nil
}

func (temporal strictBoundaryTemporal) canonical() string {
	return strings.Join([]string{temporal.form, temporal.year, temporal.month, temporal.day, temporal.hour, temporal.minute, temporal.second, temporal.fraction, temporal.offset}, "|")
}

func strictBoundaryParseV4Date(value string) (strictBoundaryTemporal, error) {
	if match := strictBoundaryV4DateComplete.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date", match[1], match[2], match[3], "", "", "", "")
	}
	if match := strictBoundaryV4DateYearMonth.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date", match[1], match[2], "", "", "", "", "")
	}
	if match := strictBoundaryV4DateYear.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date", match[1], "", "", "", "", "", "")
	}
	if match := strictBoundaryV4DateMonthDay.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date", "", match[1], match[2], "", "", "", "")
	}
	if match := strictBoundaryV4DateDay.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date", "", "", match[1], "", "", "", "")
	}
	return strictBoundaryTemporal{}, fmt.Errorf("invalid vCard 4 date %q", value)
}

func strictBoundaryParseV4Time(value string) (strictBoundaryTemporal, error) {
	match := strictBoundaryV4Time.FindStringSubmatch(value)
	if match == nil {
		return strictBoundaryTemporal{}, fmt.Errorf("invalid vCard 4 time %q", value)
	}
	encoded := match[1]
	var hour, minute, second string
	switch {
	case len(encoded) == 6 && encoded[0] != '-':
		hour, minute, second = encoded[0:2], encoded[2:4], encoded[4:6]
	case len(encoded) == 4 && encoded[0] != '-':
		hour, minute = encoded[0:2], encoded[2:4]
	case len(encoded) == 2:
		hour = encoded
	case len(encoded) == 3 && encoded[0] == '-' && encoded[1] != '-':
		minute = encoded[1:3]
	case len(encoded) == 5 && encoded[0] == '-' && encoded[1] != '-':
		minute, second = encoded[1:3], encoded[3:5]
	case len(encoded) == 4 && strings.HasPrefix(encoded, "--"):
		second = encoded[2:4]
	default:
		return strictBoundaryTemporal{}, fmt.Errorf("invalid vCard 4 time %q", value)
	}
	return strictBoundaryMakeTemporal("time", "", "", "", hour, minute, second, match[2])
}

func strictBoundaryParseV4DateTime(value string) (strictBoundaryTemporal, error) {
	if match := strictBoundaryV4DateTimeComplete.FindStringSubmatch(value); match != nil {
		date, encoded := match[1], match[2]
		return strictBoundaryMakeTemporal("date-time", date[0:4], date[4:6], date[6:8], encoded[0:2], encoded[2:4], encoded[4:6], match[3])
	}
	if match := strictBoundaryV4DateTimeMonthDay.FindStringSubmatch(value); match != nil {
		date, encoded := match[1], match[2]
		return strictBoundaryMakeTemporal("date-time", "", date[0:2], date[2:4], encoded[0:2], encoded[2:4], "", match[3])
	}
	if match := strictBoundaryV4DateTimeDay.FindStringSubmatch(value); match != nil {
		return strictBoundaryMakeTemporal("date-time", "", "", match[1], match[2], "", "", match[3])
	}
	return strictBoundaryTemporal{}, fmt.Errorf("invalid vCard 4 date-time %q", value)
}

func strictBoundaryParseV3Temporal(value, expected string) (strictBoundaryTemporal, error) {
	fraction := ""
	if strings.ContainsAny(value, ",.") {
		match := strictBoundaryV3Fraction.FindStringSubmatch(value)
		if match == nil {
			return strictBoundaryTemporal{}, fmt.Errorf("invalid vCard 3 fractional seconds %q", value)
		}
		fraction = strings.TrimRight(match[2], "0")
		if fraction == "" {
			fraction = "0"
		}
		value = match[1] + match[3]
	}
	if expected == "date" {
		var err error
		for _, layout := range []string{"2006-01-02", "20060102"} {
			var parsed time.Time
			parsed, err = time.Parse(layout, value)
			if err == nil {
				temporal, makeErr := strictBoundaryMakeTemporal("date", fmt.Sprintf("%04d", parsed.Year()), fmt.Sprintf("%02d", int(parsed.Month())), fmt.Sprintf("%02d", parsed.Day()), "", "", "", "")
				temporal.fraction = fraction
				return temporal, makeErr
			}
		}
		return strictBoundaryTemporal{}, err
	}
	if expected != "date-time" {
		return strictBoundaryTemporal{}, fmt.Errorf("unsupported vCard 3 temporal type %q", expected)
	}
	layouts := []struct {
		layout string
		zoned  bool
	}{
		{layout: "2006-01-02T15:04:05Z07:00", zoned: true},
		{layout: "20060102T150405Z0700", zoned: true},
		{layout: "20060102T150405Z07", zoned: true},
		{layout: "2006-01-02T15:04:05"},
		{layout: "20060102T150405"},
	}
	var err error
	for _, candidate := range layouts {
		var parsed time.Time
		parsed, err = time.Parse(candidate.layout, value)
		if err != nil {
			continue
		}
		zone := ""
		if candidate.zoned {
			zone = parsed.Format("Z07:00")
		}
		temporal, makeErr := strictBoundaryMakeTemporal("date-time", fmt.Sprintf("%04d", parsed.Year()), fmt.Sprintf("%02d", int(parsed.Month())), fmt.Sprintf("%02d", parsed.Day()), fmt.Sprintf("%02d", parsed.Hour()), fmt.Sprintf("%02d", parsed.Minute()), fmt.Sprintf("%02d", parsed.Second()), zone)
		temporal.fraction = fraction
		return temporal, makeErr
	}
	return strictBoundaryTemporal{}, err
}

func strictBoundaryParseTemporal(value, version, expected string) (string, error) {
	value = strings.ReplaceAll(value, `\,`, `,`)
	if version == "3.0" {
		temporal, err := strictBoundaryParseV3Temporal(value, expected)
		if err != nil {
			return "", err
		}
		return temporal.canonical(), nil
	}
	var temporal strictBoundaryTemporal
	var err error
	switch expected {
	case "date":
		temporal, err = strictBoundaryParseV4Date(value)
	case "time":
		temporal, err = strictBoundaryParseV4Time(value)
	case "date-time":
		temporal, err = strictBoundaryParseV4DateTime(value)
	case "timestamp":
		if !strictBoundaryV4DateTimeComplete.MatchString(value) {
			return "", fmt.Errorf("timestamp is not complete %q", value)
		}
		temporal, err = strictBoundaryParseV4DateTime(value)
		temporal.form = "timestamp"
	case "date-and-or-time":
		if strings.HasPrefix(value, "T") {
			temporal, err = strictBoundaryParseV4Time(strings.TrimPrefix(value, "T"))
		} else if strings.Contains(value, "T") {
			temporal, err = strictBoundaryParseV4DateTime(value)
		} else {
			temporal, err = strictBoundaryParseV4Date(value)
		}
	default:
		return "", fmt.Errorf("unsupported temporal type %q", expected)
	}
	if err != nil {
		return "", err
	}
	return temporal.canonical(), nil
}

func strictBoundaryParameterValue(name, value string) (string, error) {
	switch name {
	case "TYPE", "VALUE", "CALSCALE", "MEDIATYPE", "LANGUAGE":
		return strings.ToLower(value), nil
	case "PREF":
		parsed, err := strictBoundaryInteger(value)
		if err != nil {
			return "", err
		}
		number, _ := strconv.Atoi(parsed)
		if number < 1 || number > 100 {
			return "", fmt.Errorf("PREF outside 1..100")
		}
		return parsed, nil
	case "LABEL":
		var decoded strings.Builder
		for i := 0; i < len(value); i++ {
			if value[i] == '\\' && i+1 < len(value) && (value[i+1] == 'n' || value[i+1] == 'N') {
				i++
				decoded.WriteByte('\n')
				continue
			}
			decoded.WriteByte(value[i])
		}
		return decoded.String(), nil
	default:
		return value, nil
	}
}

func strictBoundaryParametersCanonical(parameters map[string][]string) string {
	keys := make([]string, 0, len(parameters))
	for key := range parameters {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var canonical strings.Builder
	for _, key := range keys {
		for _, value := range parameters[key] {
			canonical.WriteString(key)
			canonical.WriteByte('=')
			canonical.WriteString(strconv.Quote(value))
			canonical.WriteByte(';')
		}
	}
	return canonical.String()
}

func strictBoundaryParseContentLine(line, version string) (strictBoundaryProperty, error) {
	var property strictBoundaryProperty
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return property, fmt.Errorf("content line has no value delimiter")
	}
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	property.name = strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
	property.base = property.name
	if dot := strings.LastIndex(property.base, "."); dot >= 0 {
		property.base = property.base[dot+1:]
	}
	if property.base == "" {
		return property, fmt.Errorf("empty property name")
	}
	property.params = map[string][]string{}
	for _, encoded := range nameAndParameters[1:] {
		name, value, found := strings.Cut(encoded, "=")
		if !found {
			return property, fmt.Errorf("malformed parameter on %s", property.name)
		}
		name = strings.ToUpper(strings.TrimSpace(name))
		var values []string
		for _, item := range strictICalSplitUnquoted(value, ',') {
			item = strings.TrimSpace(item)
			if strings.HasPrefix(item, `"`) || strings.HasSuffix(item, `"`) {
				if len(item) < 2 || !strings.HasPrefix(item, `"`) || !strings.HasSuffix(item, `"`) {
					return property, fmt.Errorf("unbalanced parameter quote on %s", name)
				}
				item = item[1 : len(item)-1]
			}
			canonical, err := strictBoundaryParameterValue(name, item)
			if err != nil {
				return property, err
			}
			values = append(values, canonical)
		}
		if name == "TYPE" {
			sort.Strings(values)
		}
		property.params[name] = append(property.params[name], values...)
	}
	kind, value, err := strictBoundaryCanonicalValue(property.base, version, property.params, strings.Join(parts[1:], ":"))
	if err != nil {
		return property, fmt.Errorf("%s: %w", property.name, err)
	}
	property.kind = kind
	property.value = value
	property.canonical = property.name + "|" + strictBoundaryParametersCanonical(property.params) + "|" + kind + "|" + value
	return property, nil
}

func strictBoundaryCanonicalValue(name, version string, parameters map[string][]string, value string) (string, string, error) {
	valueType := ""
	if values := parameters["VALUE"]; len(values) > 0 {
		valueType = values[0]
	}
	text := func() (string, string, error) {
		decoded, err := strictBoundaryText(value, version, false)
		return "text", decoded, err
	}
	switch name {
	case "VERSION":
		if value != version {
			return "", "", fmt.Errorf("VERSION %q does not match %q", value, version)
		}
		return "version", value, nil
	case "UID":
		if version == "3.0" || valueType == "text" {
			return text()
		}
		canonical, err := strictBoundaryURI(value)
		return "uri", canonical, err
	case "FN", "TITLE", "ROLE", "NOTE", "PRODID", "MAILER", "SORT-STRING", "LABEL", "EMAIL":
		return text()
	case "NICKNAME", "CATEGORIES":
		values, err := strictBoundaryTextList(value, version, false)
		return name, strictBoundaryJSON(values), err
	case "N", "ADR":
		fields, err := strictBoundaryFields(value, version, true)
		maximum := 5
		if name == "ADR" {
			maximum = 7
		}
		if err == nil {
			if version == "4.0" {
				if len(fields) != maximum {
					err = fmt.Errorf("%s field count = %d, want %d", name, len(fields), maximum)
				}
			} else if len(fields) > maximum {
				err = fmt.Errorf("%s field count = %d, want at most %d", name, len(fields), maximum)
			}
		}
		return name, strictBoundaryJSON(fields), err
	case "ORG":
		fields, err := strictBoundaryFields(value, version, false)
		if err == nil && len(fields) == 0 {
			err = fmt.Errorf("ORG has no components")
		}
		return name, strictBoundaryJSON(fields), err
	case "BDAY", "ANNIVERSARY":
		if valueType == "text" {
			return text()
		}
		expected := "date-and-or-time"
		if version == "3.0" {
			expected = "date"
			if valueType == "date-time" {
				expected = "date-time"
			}
		}
		canonical, err := strictBoundaryParseTemporal(value, version, expected)
		return "temporal", canonical, err
	case "REV":
		expected := "timestamp"
		if version == "3.0" {
			expected = "date-time"
			if valueType == "date" {
				expected = "date"
			}
		}
		canonical, err := strictBoundaryParseTemporal(value, version, expected)
		return "temporal", canonical, err
	case "LANG":
		canonical, err := strictBoundaryLanguage(value)
		return "language-tag", canonical, err
	case "TZ":
		if version == "3.0" || valueType == "utc-offset" {
			if version == "3.0" && !strictBoundaryV3Offset.MatchString(value) || version == "4.0" && !strictBoundaryV4Offset.MatchString(value) {
				return "", "", fmt.Errorf("invalid UTC offset %q", value)
			}
			canonical, err := strictBoundaryOffset(value)
			return "utc-offset", canonical, err
		}
		if valueType == "uri" {
			canonical, err := strictBoundaryURI(value)
			return "uri", canonical, err
		}
		return text()
	case "GEO":
		if version == "3.0" {
			parts := strings.Split(value, ";")
			if len(parts) != 2 {
				return "", "", fmt.Errorf("GEO requires two floats")
			}
			latitude, err := strictBoundaryFloat(parts[0])
			if err != nil {
				return "", "", err
			}
			longitude, err := strictBoundaryFloat(parts[1])
			if err != nil {
				return "", "", err
			}
			return "geo-float", latitude + ";" + longitude, nil
		}
		if strings.HasPrefix(strings.ToLower(value), "geo:") {
			parts := strings.Split(value[len("geo:"):], ",")
			if len(parts) != 2 {
				return "", "", fmt.Errorf("geo URI requires two coordinates")
			}
			latitude, err := strictBoundaryFloat(parts[0])
			if err != nil {
				return "", "", err
			}
			longitude, err := strictBoundaryFloat(parts[1])
			if err != nil {
				return "", "", err
			}
			return "geo-uri", latitude + "," + longitude, nil
		}
		canonical, err := strictBoundaryURI(value)
		return "uri", canonical, err
	case "PHOTO":
		if version == "3.0" && valueType != "uri" {
			if valueType != "" && valueType != "binary" {
				return "", "", fmt.Errorf("invalid PHOTO value type %q", valueType)
			}
			encodings := parameters["ENCODING"]
			if len(encodings) != 1 || !strings.EqualFold(encodings[0], "b") {
				return "", "", fmt.Errorf("inline vCard 3 PHOTO requires ENCODING=b")
			}
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				return "", "", fmt.Errorf("invalid PHOTO base64: %w", err)
			}
			return "binary", base64.StdEncoding.EncodeToString(decoded), nil
		}
		canonical, err := strictBoundaryURI(value)
		return "uri", canonical, err
	case "URL", "FBURL", "CALADRURI", "CALURI", "LOGO", "IMPP", "MEMBER", "SOURCE", "SOUND":
		canonical, err := strictBoundaryURI(value)
		return "uri", canonical, err
	case "KEY", "RELATED":
		if valueType == "" || valueType == "uri" {
			canonical, err := strictBoundaryURI(value)
			return "uri", canonical, err
		}
		return text()
	case "TEL":
		if valueType == "uri" {
			canonical, err := strictBoundaryURI(value)
			return "uri", canonical, err
		}
		return text()
	case "KIND", "CLASS":
		if value == "" {
			return "", "", fmt.Errorf("empty %s value", name)
		}
		return strings.ToLower(name), strings.ToLower(value), nil
	case "CLIENTPIDMAP":
		source, uri, found := strings.Cut(value, ";")
		if !found {
			return "", "", fmt.Errorf("CLIENTPIDMAP requires source and URI")
		}
		canonicalSource, err := strictBoundaryInteger(source)
		if err != nil {
			return "", "", err
		}
		if canonicalSource == "0" || strings.HasPrefix(canonicalSource, "-") {
			return "", "", fmt.Errorf("CLIENTPIDMAP source is not positive")
		}
		canonicalURI, err := strictBoundaryURI(uri)
		return "clientpidmap", canonicalSource + ";" + canonicalURI, err
	case "GENDER":
		fields, err := strictBoundaryFields(value, version, false)
		if err == nil && len(fields) > 2 {
			err = fmt.Errorf("GENDER has too many components")
		}
		if err == nil {
			sex := strings.ToUpper(fields[0][0])
			if sex != "" && sex != "M" && sex != "F" && sex != "O" && sex != "N" && sex != "U" {
				err = fmt.Errorf("invalid GENDER sex %q", sex)
			}
			fields[0][0] = sex
		}
		return "gender", strictBoundaryJSON(fields), err
	}
	switch valueType {
	case "boolean":
		if !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
			return "", "", fmt.Errorf("invalid boolean %q", value)
		}
		return "boolean", strings.ToLower(value), nil
	case "integer":
		canonical, err := strictBoundaryInteger(value)
		return "integer", canonical, err
	case "float":
		canonical, err := strictBoundaryFloat(value)
		return "float", canonical, err
	case "uri":
		canonical, err := strictBoundaryURI(value)
		return "uri", canonical, err
	case "language-tag":
		canonical, err := strictBoundaryLanguage(value)
		return "language-tag", canonical, err
	case "utc-offset":
		canonical, err := strictBoundaryOffset(value)
		return "utc-offset", canonical, err
	case "date", "time", "date-time", "date-and-or-time", "timestamp":
		canonical, err := strictBoundaryParseTemporal(value, version, valueType)
		return "temporal", canonical, err
	default:
		return text()
	}
}

func strictBoundaryLogicalCount(properties []strictBoundaryProperty, name string) int {
	count := 0
	alternatives := map[string]bool{}
	for _, property := range properties {
		if property.base != name {
			continue
		}
		altid := strings.Join(property.params["ALTID"], "\x00")
		if altid != "" {
			key := name + "\x00" + altid
			if alternatives[key] {
				continue
			}
			alternatives[key] = true
		}
		count++
	}
	return count
}

func strictBoundaryActualCount(properties []strictBoundaryProperty, name string) int {
	count := 0
	for _, property := range properties {
		if property.base == name {
			count++
		}
	}
	return count
}

func strictBoundaryParseDocumentMode(body []byte, version string, xmlNormalized bool) (strictBoundaryDocument, error) {
	var document strictBoundaryDocument
	lines, err := strictPayloadLogicalLinesMode(body, xmlNormalized)
	if err != nil {
		return document, err
	}
	for _, line := range lines {
		if !utf8.Valid(line) {
			return document, fmt.Errorf("logical content line is not valid UTF-8")
		}
	}
	if len(lines) < 3 || !strings.EqualFold(strings.TrimSpace(string(lines[0])), "BEGIN:VCARD") || !strings.EqualFold(strings.TrimSpace(string(lines[len(lines)-1])), "END:VCARD") {
		return document, fmt.Errorf("invalid VCARD structure")
	}
	document.version = version
	for _, raw := range lines[1 : len(lines)-1] {
		property, err := strictBoundaryParseContentLine(string(raw), version)
		if err != nil {
			return document, err
		}
		if property.base == "BEGIN" || property.base == "END" {
			return document, fmt.Errorf("unexpected component boundary")
		}
		document.properties = append(document.properties, property)
	}
	versionCount := strictBoundaryActualCount(document.properties, "VERSION")
	if versionCount == 0 {
		return document, fmt.Errorf("VERSION is missing")
	}
	if version == "4.0" && versionCount != 1 {
		return document, fmt.Errorf("vCard 4 VERSION cardinality is not one")
	}
	if version == "4.0" && (len(document.properties) == 0 || document.properties[0].base != "VERSION") {
		return document, fmt.Errorf("VERSION is not immediately after BEGIN:VCARD")
	}
	fnCount := strictBoundaryActualCount(document.properties, "FN")
	if fnCount == 0 {
		return document, fmt.Errorf("FN is missing")
	}
	if version == "3.0" {
		if strictBoundaryActualCount(document.properties, "N") == 0 {
			return document, fmt.Errorf("vCard 3 N is missing")
		}
	} else {
		for _, name := range []string{"UID", "N", "BDAY", "ANNIVERSARY", "GENDER", "REV", "KIND"} {
			if strictBoundaryLogicalCount(document.properties, name) > 1 {
				return document, fmt.Errorf("vCard 4 %s logical cardinality exceeds one", name)
			}
		}
	}
	return document, nil
}

func strictBoundaryParseDocument(body []byte, version string) (strictBoundaryDocument, error) {
	return strictBoundaryParseDocumentMode(body, version, false)
}

func strictBoundaryCanonicalProperties(document strictBoundaryDocument) []string {
	properties := make([]string, 0, len(document.properties))
	for _, property := range document.properties {
		properties = append(properties, property.canonical)
	}
	sort.Strings(properties)
	return properties
}

func strictBoundaryComparisonCanonicalProperty(property strictBoundaryProperty, version string) string {
	if version != "3.0" || property.base != "N" && property.base != "ADR" {
		return property.canonical
	}
	var fields [][]string
	if json.Unmarshal([]byte(property.value), &fields) != nil {
		return property.canonical
	}
	for len(fields) > 1 {
		last := fields[len(fields)-1]
		empty := len(last) != 0
		for _, value := range last {
			empty = empty && value == ""
		}
		if !empty {
			break
		}
		fields = fields[:len(fields)-1]
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return property.canonical
	}
	return property.name + "|" + strictBoundaryParametersCanonical(property.params) + "|" + property.kind + "|" + string(encoded)
}

func strictBoundaryComparisonCanonicalProperties(document strictBoundaryDocument) []string {
	properties := make([]string, 0, len(document.properties))
	for _, property := range document.properties {
		properties = append(properties, strictBoundaryComparisonCanonicalProperty(property, document.version))
	}
	sort.Strings(properties)
	return properties
}

func strictBoundaryPropertyDiff(want, got []string) ([]string, []string) {
	wantCounts := map[string]int{}
	gotCounts := map[string]int{}
	for _, property := range want {
		wantCounts[property]++
	}
	for _, property := range got {
		gotCounts[property]++
	}
	var missing, extra []string
	for property, count := range wantCounts {
		if gotCounts[property] < count {
			for i := gotCounts[property]; i < count; i++ {
				missing = append(missing, property)
			}
		}
	}
	for property, count := range gotCounts {
		if wantCounts[property] < count {
			for i := wantCounts[property]; i < count; i++ {
				extra = append(extra, property)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

func strictBoundaryStoredCanonicalProperties(expected, actual strictBoundaryDocument) []string {
	properties := make([]string, 0, len(actual.properties))
	added := map[string]bool{}
	for _, property := range actual.properties {
		if (property.base == "REV" || property.base == "PRODID") && strictBoundaryActualCount(expected.properties, property.base) == 0 && !added[property.base] {
			added[property.base] = true
			continue
		}
		properties = append(properties, strictBoundaryComparisonCanonicalProperty(property, actual.version))
	}
	sort.Strings(properties)
	return properties
}

func strictBoundaryCompareMode(t *harness.T, label string, expectedBody, actualBody []byte, version string, xmlNormalized bool) bool {
	expected, err := strictBoundaryParseDocument(expectedBody, version)
	if err != nil {
		t.Errorf("%s: invalid expected fixture: %v", label, err)
		return false
	}
	actual, err := strictBoundaryParseDocumentMode(actualBody, version, xmlNormalized)
	if err != nil {
		t.Errorf("%s: invalid returned vCard: %v", label, err)
		return false
	}
	want := strictBoundaryComparisonCanonicalProperties(expected)
	got := strictBoundaryStoredCanonicalProperties(expected, actual)
	if reflect.DeepEqual(want, got) {
		return true
	}
	missing, extra := strictBoundaryPropertyDiff(want, got)
	t.Errorf("%s: semantic properties differ; missing=%v extra=%v", label, missing, extra)
	return false
}

func strictBoundaryCompare(t *harness.T, label string, expectedBody, actualBody []byte, version string) bool {
	return strictBoundaryCompareMode(t, label, expectedBody, actualBody, version, false)
}

func strictBoundaryCompareXML(t *harness.T, label string, expectedBody, actualBody []byte, version string) bool {
	return strictBoundaryCompareMode(t, label, expectedBody, actualBody, version, true)
}
