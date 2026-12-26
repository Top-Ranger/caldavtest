package groups

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	strictJCalValueIntegerPattern  = regexp.MustCompile(`^[+-]?[0-9]+$`)
	strictJCalValueFloatPattern    = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)
	strictJCalValueDurationPattern = regexp.MustCompile(`^[+-]?P(?:[0-9]+W|[0-9]+D(?:T(?:[0-9]+H(?:[0-9]+M(?:[0-9]+S)?)?|[0-9]+M(?:[0-9]+S)?|[0-9]+S))?|T(?:[0-9]+H(?:[0-9]+M(?:[0-9]+S)?)?|[0-9]+M(?:[0-9]+S)?|[0-9]+S))$`)
	strictJCalValueWeekdayPattern  = regexp.MustCompile(`^([+-]?[0-9]{1,2})?(SU|MO|TU|WE|TH|FR|SA)$`)
)

func strictJCalValueDefaultType(name string) string {
	switch strings.ToUpper(name) {
	case "VERSION", "PRODID", "CALSCALE", "UID", "SUMMARY", "DESCRIPTION", "COMMENT", "CATEGORIES", "RESOURCES", "REQUEST-STATUS", "ACTION", "STATUS", "TZID", "TZNAME", "CONTACT", "LOCATION", "CLASS", "TRANSP", "RELATED-TO":
		return "text"
	case "DTSTAMP", "DTSTART", "DTEND", "DUE", "COMPLETED", "CREATED", "LAST-MODIFIED", "RECURRENCE-ID", "EXDATE", "RDATE":
		return "date-time"
	case "DURATION", "TRIGGER":
		return "duration"
	case "ATTENDEE", "ORGANIZER":
		return "cal-address"
	case "ATTACH", "URL", "TZURL":
		return "uri"
	case "GEO":
		return "float"
	case "PERCENT-COMPLETE", "PRIORITY", "SEQUENCE", "REPEAT":
		return "integer"
	case "FREEBUSY":
		return "period"
	case "RRULE":
		return "recur"
	case "TZOFFSETFROM", "TZOFFSETTO":
		return "utc-offset"
	}
	return ""
}

func strictJCalValueText(value string) (string, error) {
	var decoded strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] != '\\' {
			if value[index] == ',' || value[index] == ';' {
				return "", fmt.Errorf("unescaped TEXT delimiter %q", value[index])
			}
			decoded.WriteByte(value[index])
			continue
		}
		index++
		if index >= len(value) {
			return "", fmt.Errorf("trailing TEXT escape")
		}
		switch value[index] {
		case '\\', ';', ',':
			decoded.WriteByte(value[index])
		case 'n', 'N':
			decoded.WriteByte('\n')
		default:
			return "", fmt.Errorf("invalid TEXT escape \\%c", value[index])
		}
	}
	return decoded.String(), nil
}

func strictJCalValueDate(value string) (string, error) {
	parsed, err := time.Parse("20060102", value)
	if err != nil {
		return "", fmt.Errorf("invalid DATE %q", value)
	}
	return parsed.Format("2006-01-02"), nil
}

func strictJCalValueDateTime(value string) (string, error) {
	if strings.HasSuffix(value, "Z") {
		parsed, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			return "", fmt.Errorf("invalid UTC DATE-TIME %q", value)
		}
		return parsed.Format("2006-01-02T15:04:05Z"), nil
	}
	parsed, err := time.Parse("20060102T150405", value)
	if err != nil {
		return "", fmt.Errorf("invalid floating DATE-TIME %q", value)
	}
	return parsed.Format("2006-01-02T15:04:05"), nil
}

func strictJCalValueTime(value string) (string, error) {
	if strings.HasSuffix(value, "Z") {
		parsed, err := time.Parse("150405Z", value)
		if err != nil {
			return "", fmt.Errorf("invalid UTC TIME %q", value)
		}
		return parsed.Format("15:04:05Z"), nil
	}
	parsed, err := time.Parse("150405", value)
	if err != nil {
		return "", fmt.Errorf("invalid floating TIME %q", value)
	}
	return parsed.Format("15:04:05"), nil
}

func strictJCalValueOffset(value string) (string, error) {
	if strings.Contains(value, ":") {
		return "", fmt.Errorf("plain UTC offset must use basic format %q", value)
	}
	sign := ""
	if strings.HasPrefix(value, "+") {
		sign = "+"
	} else if strings.HasPrefix(value, "-") {
		sign = "-"
	} else {
		return "", fmt.Errorf("UTC offset lacks a sign %q", value)
	}
	digits := strings.ReplaceAll(value[1:], ":", "")
	if len(digits) != 4 && len(digits) != 6 {
		return "", fmt.Errorf("invalid UTC offset %q", value)
	}
	hour, hourErr := strconv.Atoi(digits[0:2])
	minute, minuteErr := strconv.Atoi(digits[2:4])
	second := 0
	var secondErr error
	if len(digits) == 6 {
		second, secondErr = strconv.Atoi(digits[4:6])
	}
	if hourErr != nil || minuteErr != nil || secondErr != nil || hour > 23 || minute > 59 || second > 59 || hour == 0 && minute == 0 && second == 0 && sign == "-" {
		return "", fmt.Errorf("invalid UTC offset %q", value)
	}
	result := sign + digits[0:2] + ":" + digits[2:4]
	if len(digits) == 6 {
		result += ":" + digits[4:6]
	}
	return result, nil
}

func strictJCalValueExtendedOffset(value string) (string, error) {
	parts := strings.Split(value, ":")
	if len(parts) != 2 && len(parts) != 3 || len(parts[0]) != 3 || !strings.HasPrefix(parts[0], "+") && !strings.HasPrefix(parts[0], "-") || len(parts[1]) != 2 || len(parts) == 3 && len(parts[2]) != 2 {
		return "", fmt.Errorf("jCal UTC offset must use extended format %q", value)
	}
	return strictJCalValueOffset(strings.Join(parts, ""))
}

func strictJCalValueDuration(value string, positive bool) error {
	if !strictJCalValueDurationPattern.MatchString(value) {
		return fmt.Errorf("invalid duration %q", value)
	}
	nonzero := false
	for index := 0; index < len(value); index++ {
		if value[index] >= '1' && value[index] <= '9' {
			nonzero = true
			break
		}
	}
	if !nonzero {
		return fmt.Errorf("duration %q is zero", value)
	}
	if positive && strings.HasPrefix(value, "-") {
		return fmt.Errorf("duration %q is not positive", value)
	}
	return nil
}

func strictJCalValueNumber(value any, integer bool) (string, error) {
	number, ok := value.(json.Number)
	if !ok {
		return "", fmt.Errorf("numeric value has type %T", value)
	}
	rational, ok := new(big.Rat).SetString(number.String())
	if !ok {
		return "", fmt.Errorf("invalid JSON number %q", number.String())
	}
	if integer {
		if !rational.IsInt() || !rational.Num().IsInt64() || rational.Num().Int64() < -2147483648 || rational.Num().Int64() > 2147483647 {
			return "", fmt.Errorf("JSON number %q is not an RFC 5545 integer", number.String())
		}
	}
	return rational.RatString(), nil
}

func strictJCalValuePlainNumber(value string, integer bool) (json.Number, error) {
	if integer && !strictJCalValueIntegerPattern.MatchString(value) || !integer && !strictJCalValueFloatPattern.MatchString(value) {
		return "", fmt.Errorf("invalid RFC 5545 numeric value %q", value)
	}
	number := json.Number(value)
	if _, err := strictJCalValueNumber(number, integer); err != nil {
		return "", err
	}
	return number, nil
}

func strictJCalValueRecurNumber(value string) (any, error) {
	number, err := strictJCalValuePlainNumber(value, true)
	if err != nil {
		return nil, err
	}
	return number, nil
}

func strictJCalValueRecurNumbers(value string) (any, error) {
	parts := strings.Split(value, ",")
	if len(parts) == 1 {
		return strictJCalValueRecurNumber(parts[0])
	}
	values := make([]any, 0, len(parts))
	for _, part := range parts {
		number, err := strictJCalValueRecurNumber(part)
		if err != nil {
			return nil, err
		}
		values = append(values, number)
	}
	return values, nil
}

func strictJCalValueRecurStrings(value string) any {
	parts := strings.Split(value, ",")
	if len(parts) == 1 {
		return parts[0]
	}
	values := make([]any, 0, len(parts))
	for _, part := range parts {
		values = append(values, part)
	}
	return values
}

func strictJCalValueRecurInteger(value any) (int64, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, fmt.Errorf("RECUR integer has type %T", value)
	}
	canonical, err := strictJCalValueNumber(number, true)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.ParseInt(canonical, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid RECUR integer %q", number)
	}
	return parsed, nil
}

func strictJCalValueRecurNumberList(value any) ([]int64, error) {
	values, ok := value.([]any)
	if !ok {
		values = []any{value}
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("empty RECUR numeric list")
	}
	numbers := make([]int64, 0, len(values))
	for _, value := range values {
		number, err := strictJCalValueRecurInteger(value)
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, number)
	}
	return numbers, nil
}

func strictJCalValueRecurStringList(value any) ([]string, error) {
	if text, ok := value.(string); ok {
		return []string{text}, nil
	}
	values, ok := value.([]any)
	if !ok || len(values) == 0 {
		return nil, fmt.Errorf("invalid RECUR string list %v", value)
	}
	strings := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("RECUR list value has type %T", value)
		}
		strings = append(strings, text)
	}
	return strings, nil
}

func strictJCalValueValidWeekday(value string) bool {
	switch value {
	case "SU", "MO", "TU", "WE", "TH", "FR", "SA":
		return true
	}
	return false
}

func strictJCalValueValidFrequency(value string) bool {
	switch value {
	case "SECONDLY", "MINUTELY", "HOURLY", "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
		return true
	}
	return false
}

func strictJCalValueValidateRecur(object map[string]any) error {
	frequencyValue, exists := object["freq"]
	if !exists {
		return fmt.Errorf("RECUR lacks FREQ")
	}
	frequency, ok := frequencyValue.(string)
	if !ok || !strictJCalValueValidFrequency(frequency) {
		return fmt.Errorf("invalid RECUR FREQ %v", frequencyValue)
	}
	if value, exists := object["count"]; exists {
		count, err := strictJCalValueRecurInteger(value)
		if err != nil || count <= 0 {
			return fmt.Errorf("invalid RECUR COUNT %v", value)
		}
		if _, until := object["until"]; until {
			return fmt.Errorf("RECUR combines COUNT and UNTIL")
		}
	}
	if value, exists := object["interval"]; exists {
		interval, err := strictJCalValueRecurInteger(value)
		if err != nil || interval <= 0 {
			return fmt.Errorf("invalid RECUR INTERVAL %v", value)
		}
	}
	if value, exists := object["wkst"]; exists {
		weekday, ok := value.(string)
		if !ok || !strictJCalValueValidWeekday(weekday) {
			return fmt.Errorf("invalid RECUR WKST %v", value)
		}
	}
	ranges := []struct {
		name    string
		minimum int64
		maximum int64
		signed  bool
	}{
		{name: "bysecond", minimum: 0, maximum: 60},
		{name: "byminute", minimum: 0, maximum: 59},
		{name: "byhour", minimum: 0, maximum: 23},
		{name: "bymonthday", minimum: 1, maximum: 31, signed: true},
		{name: "byyearday", minimum: 1, maximum: 366, signed: true},
		{name: "byweekno", minimum: 1, maximum: 53, signed: true},
		{name: "bymonth", minimum: 1, maximum: 12},
		{name: "bysetpos", minimum: 1, maximum: 366, signed: true},
	}
	for _, bounds := range ranges {
		name := bounds.name
		value, exists := object[name]
		if !exists {
			continue
		}
		numbers, err := strictJCalValueRecurNumberList(value)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, number := range numbers {
			if bounds.signed {
				magnitude := number
				if magnitude < 0 {
					magnitude = -magnitude
				}
				if number == 0 || magnitude < bounds.minimum || magnitude > bounds.maximum {
					return fmt.Errorf("RECUR %s value %d is out of range", name, number)
				}
			} else if number < bounds.minimum || number > bounds.maximum {
				return fmt.Errorf("RECUR %s value %d is out of range", name, number)
			}
		}
	}
	if _, exists := object["bymonthday"]; exists && frequency == "WEEKLY" {
		return fmt.Errorf("RECUR BYMONTHDAY is invalid with WEEKLY")
	}
	if _, exists := object["byyearday"]; exists && (frequency == "DAILY" || frequency == "WEEKLY" || frequency == "MONTHLY") {
		return fmt.Errorf("RECUR BYYEARDAY is invalid with %s", frequency)
	}
	if _, exists := object["byweekno"]; exists && frequency != "YEARLY" {
		return fmt.Errorf("RECUR BYWEEKNO requires YEARLY")
	}
	if value, exists := object["byday"]; exists {
		weekdays, err := strictJCalValueRecurStringList(value)
		if err != nil {
			return err
		}
		for _, weekday := range weekdays {
			if !strictJCalValueWeekdayPattern.MatchString(weekday) {
				return fmt.Errorf("invalid RECUR BYDAY value %q", weekday)
			}
			prefix := weekday[:len(weekday)-2]
			if prefix == "" {
				continue
			}
			ordinal, err := strconv.Atoi(prefix)
			if err != nil || ordinal == 0 || ordinal > 53 || ordinal < -53 {
				return fmt.Errorf("invalid RECUR BYDAY ordinal %q", weekday)
			}
			if frequency != "MONTHLY" && frequency != "YEARLY" {
				return fmt.Errorf("numeric RECUR BYDAY requires MONTHLY or YEARLY")
			}
			if _, exists := object["byweekno"]; frequency == "YEARLY" && exists {
				return fmt.Errorf("numeric RECUR BYDAY is invalid with BYWEEKNO")
			}
		}
	}
	if _, exists := object["bysetpos"]; exists {
		companion := false
		for _, name := range []string{"bysecond", "byminute", "byhour", "byday", "bymonthday", "byyearday", "byweekno", "bymonth"} {
			if _, exists := object[name]; exists {
				companion = true
				break
			}
		}
		if !companion {
			return fmt.Errorf("RECUR BYSETPOS lacks a companion rule part")
		}
	}
	return nil
}

func strictJCalValuePlainRecur(value string) (map[string]any, error) {
	result := map[string]any{}
	for _, part := range strings.Split(value, ";") {
		name, encoded, found := strings.Cut(part, "=")
		name = strings.ToUpper(strings.TrimSpace(name))
		if !found || name == "" || encoded == "" {
			return nil, fmt.Errorf("invalid RECUR part %q", part)
		}
		if _, exists := result[strings.ToLower(name)]; exists {
			return nil, fmt.Errorf("duplicate RECUR part %s", name)
		}
		key := strings.ToLower(name)
		switch name {
		case "FREQ", "WKST":
			result[key] = encoded
		case "UNTIL":
			if strings.Contains(encoded, "T") {
				converted, err := strictJCalValueDateTime(encoded)
				if err != nil {
					return nil, err
				}
				result[key] = converted
			} else {
				converted, err := strictJCalValueDate(encoded)
				if err != nil {
					return nil, err
				}
				result[key] = converted
			}
		case "COUNT", "INTERVAL":
			number, err := strictJCalValueRecurNumber(encoded)
			if err != nil {
				return nil, err
			}
			result[key] = number
		case "BYSECOND", "BYMINUTE", "BYHOUR", "BYMONTHDAY", "BYYEARDAY", "BYWEEKNO", "BYMONTH", "BYSETPOS":
			numbers, err := strictJCalValueRecurNumbers(encoded)
			if err != nil {
				return nil, err
			}
			result[key] = numbers
		case "BYDAY":
			result[key] = strictJCalValueRecurStrings(encoded)
		default:
			result[key] = encoded
		}
	}
	if err := strictJCalValueValidateRecur(result); err != nil {
		return nil, err
	}
	return result, nil
}

func strictJCalValuePlainValues(name, valueType, value string, parameters map[string][]string) ([]any, error) {
	switch name {
	case "GEO":
		if valueType != "float" {
			return nil, fmt.Errorf("GEO type = %q, want float", valueType)
		}
		parts := strictBoundarySplit(value, ';')
		if len(parts) != 2 {
			return nil, fmt.Errorf("GEO requires two coordinates")
		}
		latitude, err := strictJCalValuePlainNumber(parts[0], false)
		if err != nil {
			return nil, err
		}
		longitude, err := strictJCalValuePlainNumber(parts[1], false)
		if err != nil {
			return nil, err
		}
		latitudeValue, _ := strconv.ParseFloat(parts[0], 64)
		longitudeValue, _ := strconv.ParseFloat(parts[1], 64)
		if latitudeValue < -90 || latitudeValue > 90 || longitudeValue < -180 || longitudeValue > 180 {
			return nil, fmt.Errorf("GEO coordinates are out of range")
		}
		return []any{[]any{latitude, longitude}}, nil
	case "REQUEST-STATUS":
		if valueType != "text" {
			return nil, fmt.Errorf("REQUEST-STATUS type = %q, want text", valueType)
		}
		parts := strictBoundarySplit(value, ';')
		if len(parts) != 2 && len(parts) != 3 {
			return nil, fmt.Errorf("REQUEST-STATUS requires two or three fields")
		}
		values := make([]any, 0, len(parts))
		for _, part := range parts {
			decoded, err := strictJCalValueText(part)
			if err != nil {
				return nil, err
			}
			values = append(values, decoded)
		}
		return []any{values}, nil
	case "CATEGORIES", "RESOURCES":
		if valueType != "text" {
			return nil, fmt.Errorf("%s type = %q, want text", name, valueType)
		}
		fallthrough
	case "EXDATE", "RDATE", "FREEBUSY":
		parts := strictBoundarySplit(value, ',')
		var values []any
		for _, part := range parts {
			converted, err := strictJCalValueSingleValues(name, valueType, part, parameters)
			if err != nil {
				return nil, err
			}
			values = append(values, converted...)
		}
		return values, nil
	}
	return strictJCalValueSingleValues(name, valueType, value, parameters)
}

func strictJCalValueSingleValues(name, valueType, value string, parameters map[string][]string) ([]any, error) {
	switch valueType {
	case "text":
		converted, err := strictJCalValueText(value)
		return []any{converted}, err
	case "binary":
		if encoding := parameters["ENCODING"]; len(encoding) != 1 || !strings.EqualFold(encoding[0], "BASE64") {
			return nil, fmt.Errorf("BINARY ENCODING = %v, want BASE64", encoding)
		}
		if _, err := base64.StdEncoding.DecodeString(value); err != nil {
			return nil, fmt.Errorf("invalid base64 BINARY value: %w", err)
		}
		return []any{value}, nil
	case "boolean":
		if strings.EqualFold(value, "TRUE") {
			return []any{true}, nil
		}
		if strings.EqualFold(value, "FALSE") {
			return []any{false}, nil
		}
		return nil, fmt.Errorf("invalid BOOLEAN %q", value)
	case "cal-address", "uri":
		return []any{value}, nil
	case "duration":
		if err := strictJCalValueDuration(value, name == "DURATION"); err != nil {
			return nil, err
		}
		return []any{value}, nil
	case "date":
		converted, err := strictJCalValueDate(value)
		return []any{converted}, err
	case "date-time":
		converted, err := strictJCalValueDateTime(value)
		return []any{converted}, err
	case "float":
		number, err := strictJCalValuePlainNumber(value, false)
		return []any{number}, err
	case "integer":
		number, err := strictJCalValuePlainNumber(value, true)
		return []any{number}, err
	case "period":
		start, end, found := strings.Cut(value, "/")
		if !found || start == "" || end == "" || strings.Contains(end, "/") {
			return nil, fmt.Errorf("invalid PERIOD %q", value)
		}
		convertedStart, err := strictJCalValueDateTime(start)
		if err != nil {
			return nil, err
		}
		convertedEnd, err := strictJCalValueDateTime(end)
		if err != nil {
			if durationErr := strictJCalValueDuration(end, true); durationErr != nil {
				return nil, fmt.Errorf("invalid PERIOD end %q", end)
			}
			convertedEnd = end
		}
		return []any{[]any{convertedStart, convertedEnd}}, nil
	case "recur":
		converted, err := strictJCalValuePlainRecur(value)
		return []any{converted}, err
	case "time":
		converted, err := strictJCalValueTime(value)
		return []any{converted}, err
	case "utc-offset":
		converted, err := strictJCalValueOffset(value)
		return []any{converted}, err
	case "unknown":
		return []any{value}, nil
	default:
		return []any{value}, nil
	}
}

func strictJCalValuePlainProperty(line string) (strictJCalStructuredProperty, error) {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return strictJCalStructuredProperty{}, fmt.Errorf("content line has no value delimiter")
	}
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	name := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
	if name == "" {
		return strictJCalStructuredProperty{}, fmt.Errorf("empty property name")
	}
	parameters := map[string][]string{}
	for _, encoded := range nameAndParameters[1:] {
		parameterName, value, found := strings.Cut(encoded, "=")
		if !found {
			return strictJCalStructuredProperty{}, fmt.Errorf("malformed parameter on %s", name)
		}
		parameterName = strings.ToUpper(strings.TrimSpace(parameterName))
		for _, item := range strictICalSplitUnquoted(value, ',') {
			item = strings.TrimSpace(item)
			if len(item) >= 2 && strings.HasPrefix(item, `"`) && strings.HasSuffix(item, `"`) {
				item = item[1 : len(item)-1]
			}
			parameters[parameterName] = append(parameters[parameterName], item)
		}
	}
	valueType := strictJCalValueDefaultType(name)
	if explicit := parameters["VALUE"]; len(explicit) != 0 {
		if len(explicit) != 1 {
			return strictJCalStructuredProperty{}, fmt.Errorf("%s has duplicate VALUE parameters", name)
		}
		if strings.EqualFold(explicit[0], "UNKNOWN") {
			return strictJCalStructuredProperty{}, fmt.Errorf("%s uses the reserved VALUE=UNKNOWN", name)
		}
		valueType = strings.ToLower(explicit[0])
	}
	if valueType == "" {
		valueType = "unknown"
	}
	delete(parameters, "VALUE")
	values, err := strictJCalValuePlainValues(name, valueType, strings.Join(parts[1:], ":"), parameters)
	if err != nil {
		return strictJCalStructuredProperty{}, fmt.Errorf("%s: %w", name, err)
	}
	if valueType == "binary" {
		delete(parameters, "ENCODING")
	}
	convertedParameters := map[string]any{}
	for parameterName, values := range parameters {
		converted := make([]any, 0, len(values))
		for _, value := range values {
			converted = append(converted, value)
		}
		if len(converted) == 1 {
			convertedParameters[strings.ToLower(parameterName)] = converted[0]
		} else {
			convertedParameters[strings.ToLower(parameterName)] = converted
		}
	}
	return strictJCalStructuredProperty{Name: strings.ToLower(name), Parameters: convertedParameters, Type: valueType, Values: values}, nil
}

func strictJCalValuePlainComponent(body []byte) (strictJCalStructuredComponent, error) {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		return strictJCalStructuredComponent{}, err
	}
	var stack []*strictJCalStructuredComponent
	var root *strictJCalStructuredComponent
	for _, raw := range lines {
		line := string(raw)
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			name := strings.ToLower(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			if name == "" {
				return strictJCalStructuredComponent{}, fmt.Errorf("empty component name")
			}
			component := &strictJCalStructuredComponent{Name: name}
			stack = append(stack, component)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if len(stack) == 0 {
				return strictJCalStructuredComponent{}, fmt.Errorf("unexpected END:%s", trimmed[len("END:"):])
			}
			name := strings.ToLower(strings.TrimSpace(trimmed[len("END:"):]))
			component := stack[len(stack)-1]
			if component.Name != name {
				return strictJCalStructuredComponent{}, fmt.Errorf("component %s ends with %s", component.Name, name)
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				if root != nil {
					return strictJCalStructuredComponent{}, fmt.Errorf("multiple root components")
				}
				root = component
			} else {
				parent := stack[len(stack)-1]
				parent.Components = append(parent.Components, *component)
			}
			continue
		}
		if len(stack) == 0 {
			return strictJCalStructuredComponent{}, fmt.Errorf("property outside a component")
		}
		property, err := strictJCalValuePlainProperty(line)
		if err != nil {
			return strictJCalStructuredComponent{}, err
		}
		component := stack[len(stack)-1]
		component.Properties = append(component.Properties, property)
	}
	if len(stack) != 0 || root == nil {
		return strictJCalStructuredComponent{}, fmt.Errorf("unterminated or missing root component")
	}
	if root.Name != "vcalendar" {
		return strictJCalStructuredComponent{}, fmt.Errorf("root component = %q, want vcalendar", root.Name)
	}
	return *root, nil
}

func strictJCalValueCanonicalAny(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return strconv.Quote(typed), nil
	case bool:
		return strconv.FormatBool(typed), nil
	case json.Number:
		return strictJCalValueNumber(typed, false)
	case []any:
		var elements []string
		for _, element := range typed {
			canonical, err := strictJCalValueCanonicalAny(element)
			if err != nil {
				return "", err
			}
			elements = append(elements, canonical)
		}
		return "[" + strings.Join(elements, ",") + "]", nil
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var elements []string
		for _, key := range keys {
			canonical, err := strictJCalValueCanonicalAny(typed[key])
			if err != nil {
				return "", err
			}
			elements = append(elements, strconv.Quote(key)+":"+canonical)
		}
		return "{" + strings.Join(elements, ",") + "}", nil
	default:
		return "", fmt.Errorf("unsupported JSON value type %T", value)
	}
}

func strictJCalValueCanonicalParameters(parameters map[string]any) (string, error) {
	keys := make([]string, 0, len(parameters))
	for key := range parameters {
		if key == "" || key != strings.ToLower(key) || key == "value" {
			return "", fmt.Errorf("invalid jCal parameter %q", key)
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var elements []string
	for _, key := range keys {
		value := parameters[key]
		if array, ok := value.([]any); ok {
			if len(array) == 0 {
				return "", fmt.Errorf("empty parameter %s", key)
			}
			var values []string
			for _, element := range array {
				text, ok := element.(string)
				if !ok {
					return "", fmt.Errorf("parameter %s has non-string value %T", key, element)
				}
				values = append(values, text)
			}
			sort.Strings(values)
			if len(values) == 1 {
				value = values[0]
			} else {
				array = make([]any, 0, len(values))
				for _, text := range values {
					array = append(array, text)
				}
				value = array
			}
		}
		canonical, err := strictJCalValueCanonicalAny(value)
		if err != nil {
			return "", err
		}
		elements = append(elements, strconv.Quote(key)+":"+canonical)
	}
	return "{" + strings.Join(elements, ",") + "}", nil
}

func strictJCalValueCanonicalDate(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("DATE has type %T", value)
	}
	parsed, err := time.Parse("2006-01-02", text)
	if err != nil {
		return "", fmt.Errorf("invalid jCal DATE %q", text)
	}
	return parsed.Format("2006-01-02"), nil
}

func strictJCalValueCanonicalDateTime(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("DATE-TIME has type %T", value)
	}
	if strings.HasSuffix(text, "Z") {
		parsed, err := time.Parse("2006-01-02T15:04:05Z", text)
		if err != nil {
			return "", fmt.Errorf("invalid jCal UTC DATE-TIME %q", text)
		}
		return parsed.Format("2006-01-02T15:04:05Z"), nil
	}
	parsed, err := time.Parse("2006-01-02T15:04:05", text)
	if err != nil {
		return "", fmt.Errorf("invalid jCal floating DATE-TIME %q", text)
	}
	return parsed.Format("2006-01-02T15:04:05"), nil
}

func strictJCalValueCanonicalTime(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("TIME has type %T", value)
	}
	if strings.HasSuffix(text, "Z") {
		parsed, err := time.Parse("15:04:05Z", text)
		if err != nil {
			return "", fmt.Errorf("invalid jCal UTC TIME %q", text)
		}
		return parsed.Format("15:04:05Z"), nil
	}
	parsed, err := time.Parse("15:04:05", text)
	if err != nil {
		return "", fmt.Errorf("invalid jCal floating TIME %q", text)
	}
	return parsed.Format("15:04:05"), nil
}

func strictJCalValueCanonicalRecurValue(name string, value any) (string, error) {
	switch name {
	case "freq", "wkst", "until":
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("RECUR %s has type %T", name, value)
		}
		if name == "until" {
			if strings.Contains(text, "T") {
				return strictJCalValueCanonicalDateTime(text)
			}
			return strictJCalValueCanonicalDate(text)
		}
		return strconv.Quote(text), nil
	case "count", "interval":
		return strictJCalValueNumber(value, true)
	case "bysecond", "byminute", "byhour", "bymonthday", "byyearday", "byweekno", "bymonth", "bysetpos":
		array, ok := value.([]any)
		if !ok {
			return strictJCalValueNumber(value, true)
		}
		var values []string
		for _, element := range array {
			canonical, err := strictJCalValueNumber(element, true)
			if err != nil {
				return "", err
			}
			values = append(values, canonical)
		}
		sort.Strings(values)
		if len(values) == 1 {
			return values[0], nil
		}
		return "[" + strings.Join(values, ",") + "]", nil
	case "byday":
		array, ok := value.([]any)
		if !ok {
			text, ok := value.(string)
			if !ok {
				return "", fmt.Errorf("RECUR byday has type %T", value)
			}
			return strconv.Quote(text), nil
		}
		var values []string
		for _, element := range array {
			text, ok := element.(string)
			if !ok {
				return "", fmt.Errorf("RECUR byday has non-string value %T", element)
			}
			values = append(values, text)
		}
		sort.Strings(values)
		if len(values) == 1 {
			return strconv.Quote(values[0]), nil
		}
		quoted := make([]string, 0, len(values))
		for _, value := range values {
			quoted = append(quoted, strconv.Quote(value))
		}
		return "[" + strings.Join(quoted, ",") + "]", nil
	default:
		return strictJCalValueCanonicalAny(value)
	}
}

func strictJCalValueCanonicalRecur(value any) (string, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return "", fmt.Errorf("RECUR value has type %T", value)
	}
	if err := strictJCalValueValidateRecur(object); err != nil {
		return "", err
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		if key == "" || key != strings.ToLower(key) {
			return "", fmt.Errorf("invalid RECUR key %q", key)
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var parts []string
	for _, key := range keys {
		canonical, err := strictJCalValueCanonicalRecurValue(key, object[key])
		if err != nil {
			return "", err
		}
		parts = append(parts, strconv.Quote(key)+":"+canonical)
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func strictJCalValueUnorderedValues(property strictJCalStructuredProperty) bool {
	switch property.Name {
	case "categories", "resources", "exdate", "rdate", "freebusy":
		return true
	}
	return false
}

func strictJCalValueCanonicalList(values []string, unordered bool) string {
	if unordered {
		sort.Strings(values)
	}
	return "[" + strings.Join(values, ",") + "]"
}

func strictJCalValueCanonicalGEO(property strictJCalStructuredProperty) (string, error) {
	if property.Type != "float" || len(property.Values) != 1 {
		return "", fmt.Errorf("GEO requires one float coordinate array")
	}
	coordinates, ok := property.Values[0].([]any)
	if !ok || len(coordinates) != 2 {
		return "", fmt.Errorf("GEO value = %v, want two coordinates", property.Values[0])
	}
	latitude, err := strictJCalValueNumber(coordinates[0], false)
	if err != nil {
		return "", err
	}
	longitude, err := strictJCalValueNumber(coordinates[1], false)
	if err != nil {
		return "", err
	}
	latitudeValue, _ := strconv.ParseFloat(coordinates[0].(json.Number).String(), 64)
	longitudeValue, _ := strconv.ParseFloat(coordinates[1].(json.Number).String(), 64)
	if latitudeValue < -90 || latitudeValue > 90 || longitudeValue < -180 || longitudeValue > 180 {
		return "", fmt.Errorf("GEO coordinates are out of range")
	}
	return "[" + latitude + "," + longitude + "]", nil
}

func strictJCalValueCanonicalRequestStatus(property strictJCalStructuredProperty) (string, error) {
	if property.Type != "text" || len(property.Values) != 1 {
		return "", fmt.Errorf("REQUEST-STATUS requires one text array")
	}
	values, ok := property.Values[0].([]any)
	if !ok || len(values) != 2 && len(values) != 3 {
		return "", fmt.Errorf("REQUEST-STATUS value = %v, want two or three fields", property.Values[0])
	}
	canonical := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("REQUEST-STATUS field has type %T", value)
		}
		canonical = append(canonical, strconv.Quote(text))
	}
	return "[" + strings.Join(canonical, ",") + "]", nil
}

func strictJCalValueCanonicalPeriod(value any) (string, error) {
	array, ok := value.([]any)
	if !ok || len(array) != 2 {
		return "", fmt.Errorf("PERIOD value = %v, want two elements", value)
	}
	start, err := strictJCalValueCanonicalDateTime(array[0])
	if err != nil {
		return "", err
	}
	end, endErr := strictJCalValueCanonicalDateTime(array[1])
	if endErr == nil {
		if strings.HasSuffix(start, "Z") != strings.HasSuffix(end, "Z") {
			return "", fmt.Errorf("PERIOD endpoints use different time forms")
		}
		layout := "2006-01-02T15:04:05"
		if strings.HasSuffix(start, "Z") {
			layout = "2006-01-02T15:04:05Z"
		}
		startTime, _ := time.Parse(layout, start)
		endTime, _ := time.Parse(layout, end)
		if !startTime.Before(endTime) {
			return "", fmt.Errorf("PERIOD start %q is not before end %q", start, end)
		}
		end = strconv.Quote(end)
	} else {
		text, ok := array[1].(string)
		if !ok || strictJCalValueDuration(text, true) != nil {
			return "", fmt.Errorf("invalid PERIOD end %v", array[1])
		}
		end = strconv.Quote(text)
	}
	return "[" + strconv.Quote(start) + "," + end + "]", nil
}

func strictJCalValueCanonicalValues(property strictJCalStructuredProperty) (string, error) {
	if property.Name == "geo" {
		return strictJCalValueCanonicalGEO(property)
	}
	if property.Name == "request-status" {
		return strictJCalValueCanonicalRequestStatus(property)
	}
	values := property.Values
	if len(values) != 1 && !strictJCalValueUnorderedValues(property) {
		return "", fmt.Errorf("%s value count = %d, want one", property.Name, len(values))
	}
	switch property.Type {
	case "binary":
		if len(values) != 1 {
			return "", fmt.Errorf("BINARY value count = %d", len(values))
		}
		text, ok := values[0].(string)
		if !ok {
			return "", fmt.Errorf("BINARY value has type %T", values[0])
		}
		decoded, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return "", fmt.Errorf("invalid BINARY base64: %w", err)
		}
		return strconv.Quote(base64.StdEncoding.EncodeToString(decoded)), nil
	case "boolean":
		if len(values) != 1 {
			return "", fmt.Errorf("BOOLEAN value count = %d", len(values))
		}
		value, ok := values[0].(bool)
		if !ok {
			return "", fmt.Errorf("BOOLEAN value has type %T", values[0])
		}
		return strconv.FormatBool(value), nil
	case "integer", "float":
		integer := property.Type == "integer"
		var canonical []string
		for _, value := range values {
			number, err := strictJCalValueNumber(value, integer)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, number)
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "period":
		var canonical []string
		for _, value := range values {
			encoded, err := strictJCalValueCanonicalPeriod(value)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, encoded)
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "recur":
		if len(values) != 1 {
			return "", fmt.Errorf("RECUR value count = %d", len(values))
		}
		return strictJCalValueCanonicalRecur(values[0])
	case "date":
		var canonical []string
		for _, value := range values {
			converted, err := strictJCalValueCanonicalDate(value)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, strconv.Quote(converted))
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "date-time":
		var canonical []string
		for _, value := range values {
			converted, err := strictJCalValueCanonicalDateTime(value)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, strconv.Quote(converted))
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "time":
		var canonical []string
		for _, value := range values {
			converted, err := strictJCalValueCanonicalTime(value)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, strconv.Quote(converted))
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "utc-offset":
		var canonical []string
		for _, value := range values {
			text, ok := value.(string)
			if !ok {
				return "", fmt.Errorf("UTC-OFFSET value has type %T", value)
			}
			converted, err := strictJCalValueExtendedOffset(text)
			if err != nil {
				return "", err
			}
			canonical = append(canonical, strconv.Quote(converted))
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "duration":
		var canonical []string
		for _, value := range values {
			text, ok := value.(string)
			if !ok || strictJCalValueDuration(text, property.Name == "duration") != nil {
				return "", fmt.Errorf("invalid DURATION %v", value)
			}
			canonical = append(canonical, strconv.Quote(text))
		}
		return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
	case "unknown":
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return "", fmt.Errorf("unknown value has type %T", value)
			}
		}
	}
	var canonical []string
	for _, value := range values {
		encoded, err := strictJCalValueCanonicalAny(value)
		if err != nil {
			return "", err
		}
		canonical = append(canonical, encoded)
	}
	return strictJCalValueCanonicalList(canonical, strictJCalValueUnorderedValues(property)), nil
}

func strictJCalValueCanonicalProperty(property strictJCalStructuredProperty) (string, error) {
	if property.Name == "" || property.Name != strings.ToLower(property.Name) {
		return "", fmt.Errorf("invalid property name %q", property.Name)
	}
	if property.Type == "" || property.Type != strings.ToLower(property.Type) {
		return "", fmt.Errorf("invalid property type %q", property.Type)
	}
	parameters, err := strictJCalValueCanonicalParameters(property.Parameters)
	if err != nil {
		return "", fmt.Errorf("%s: %w", property.Name, err)
	}
	values, err := strictJCalValueCanonicalValues(property)
	if err != nil {
		return "", fmt.Errorf("%s: %w", property.Name, err)
	}
	return property.Name + parameters + property.Type + values, nil
}

func strictJCalValueCanonicalComponent(component strictJCalStructuredComponent) (string, error) {
	if component.Name == "" || component.Name != strings.ToLower(component.Name) {
		return "", fmt.Errorf("invalid component name %q", component.Name)
	}
	properties := make([]string, 0, len(component.Properties))
	for _, property := range component.Properties {
		canonical, err := strictJCalValueCanonicalProperty(property)
		if err != nil {
			return "", err
		}
		properties = append(properties, canonical)
	}
	sort.Strings(properties)
	components := make([]string, 0, len(component.Components))
	for _, child := range component.Components {
		canonical, err := strictJCalValueCanonicalComponent(child)
		if err != nil {
			return "", err
		}
		components = append(components, canonical)
	}
	sort.Strings(components)
	return component.Name + "{" + strings.Join(properties, ",") + "}{" + strings.Join(components, ",") + "}", nil
}

func strictJCalValueEqual(first, second strictJCalStructuredComponent) (bool, error) {
	canonicalFirst, err := strictJCalValueCanonicalComponent(first)
	if err != nil {
		return false, err
	}
	canonicalSecond, err := strictJCalValueCanonicalComponent(second)
	if err != nil {
		return false, err
	}
	return canonicalFirst == canonicalSecond, nil
}
