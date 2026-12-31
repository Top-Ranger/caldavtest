package groups

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictTimeRangeZone          = "Caldavtest-Matrix-Plus0200"
	strictTimeRangeRequestZone   = "Caldavtest-Matrix-Minus0500"
	strictTimeRangeZoneOffset    = "+0200"
	strictTimeRangeRequestOffset = "-0500"
	strictTimeRangeZoneShift     = 7 * time.Hour
)

type strictTimeRangeFilterKind int

const (
	strictTimeRangeComponentFilter strictTimeRangeFilterKind = iota
	strictTimeRangePropertyFilter
	strictTimeRangeAlarmFilter
)

type strictTimeRangeProbe struct {
	name            string
	start           time.Time
	end             time.Time
	want            bool
	zone            bool
	floatingSame    bool
	shifted         bool
	matches         []string
	floatingMatches []string
	shiftedMatches  []string
}

type strictTimeRangeReportMode int

const (
	strictTimeRangeDefaultReport strictTimeRangeReportMode = iota
	strictTimeRangeSameZoneReport
	strictTimeRangeShiftedZoneReport
)

type strictTimeRangeResource struct {
	suffix string
	body   []byte
}

type strictTimeRangeDataKind int

const (
	strictTimeRangeExpandData strictTimeRangeDataKind = iota
	strictTimeRangeLimitData
)

type strictTimeRangeDataProbe struct {
	name    string
	kind    strictTimeRangeDataKind
	start   time.Time
	end     time.Time
	bounded bool
	want    []string
	verify  func(*harness.T, string, map[string]*strictXMLNode, *strictTimeRangeFixture)
}

type strictTimeRangeFixture struct {
	calendar  string
	variants  []string
	timezone  bool
	paths     map[string]string
	uids      map[string]string
	resources []string
}

type strictTimeRangeSpec struct {
	name      string
	component string
	property  string
	kind      strictTimeRangeFilterKind
	variants  []string
	adaptive  bool
	body      func(string, string) []byte
	match     func(time.Time, time.Time) bool
	oracle    func(time.Time, time.Time) []string
	probes    []strictTimeRangeProbe
	resources func(string, string) []strictTimeRangeResource
	data      []strictTimeRangeDataProbe
}

type strictTimeRangeExpandedComponent struct {
	component    string
	uid          string
	recurrenceID string
	start        string
	end          string
	due          string
	summary      string
}

var (
	strictTimeRangeZonedVariants = []string{"utc", "floating", "zoned"}
	strictTimeRangeUTCVariants   = []string{"utc"}
	strictTimeRangeDateVariants  = []string{"date"}
)

func strictTimeRangeKey(variant, suffix string) string {
	if suffix == "" {
		return variant
	}
	return variant + "/" + suffix
}

func strictTimeRangeAt(day, hour, minute int) time.Time {
	return time.Date(2026, time.June, day, hour, minute, 0, 0, time.UTC)
}

func strictTimeRangeValue(value time.Time, variant string) string {
	switch variant {
	case "utc":
		return value.Format("20060102T150405Z")
	case "floating":
		return value.Add(2 * time.Hour).Format("20060102T150405")
	case "zoned":
		return value.Add(2 * time.Hour).Format("20060102T150405")
	case "date":
		return value.Add(2 * time.Hour).Format("20060102")
	default:
		panic("unknown time-range variant " + variant)
	}
}

func strictTimeRangeProperty(name string, value time.Time, variant string) string {
	if variant == "date" {
		return name + ";VALUE=DATE:" + strictTimeRangeValue(value, variant)
	}
	if variant == "zoned" {
		return name + ";TZID=" + strictTimeRangeZone + ":" + strictTimeRangeValue(value, variant)
	}
	return name + ":" + strictTimeRangeValue(value, variant)
}

func strictTimeRangePeriod(name string, start, end time.Time, variant string) string {
	if variant == "zoned" {
		return name + ";TZID=" + strictTimeRangeZone + ":" + strictTimeRangeValue(start, variant) + "/" + strictTimeRangeValue(end, variant)
	}
	return name + ":" + strictTimeRangeValue(start, variant) + "/" + strictTimeRangeValue(end, variant)
}

func strictTimeRangeDocument(component, uid, variant string, lines []string) []byte {
	timezone := ""
	if variant == "zoned" {
		timezone = strictFilterTimezoneComponent(strictTimeRangeZone, strictTimeRangeZoneOffset)
	}
	content := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	if timezone != "" {
		content = append(content, strings.Split(strings.TrimSuffix(timezone, "\r\n"), "\r\n")...)
	}
	content = append(content, "BEGIN:"+component, "UID:"+uid, "DTSTAMP:20260101T000000Z")
	content = append(content, lines...)
	content = append(content, "END:"+component, "END:VCALENDAR", "")
	return []byte(strings.Join(content, "\r\n"))
}

func strictTimeRangeInstant(value time.Time) func(time.Time, time.Time) bool {
	return func(start, end time.Time) bool {
		return !value.Before(start) && value.Before(end)
	}
}

func strictTimeRangePeriodMatch(start, end time.Time, rangeStart, rangeEnd time.Time) bool {
	return rangeStart.Before(end) && rangeEnd.After(start)
}

func strictTimeRangeProbeAt(name string, start, end time.Time, want bool) strictTimeRangeProbe {
	return strictTimeRangeProbe{name: name, start: start, end: end, want: want}
}

func strictTimeRangeZoneProbe(name string, start, end time.Time, want, floatingSame, shifted bool) strictTimeRangeProbe {
	return strictTimeRangeProbe{name: name, start: start, end: end, want: want, zone: true, floatingSame: floatingSame, shifted: shifted}
}

func strictTimeRangeHrefProbe(name string, start, end time.Time, matches ...string) strictTimeRangeProbe {
	return strictTimeRangeProbe{name: name, start: start, end: end, matches: matches, floatingMatches: []string{}, shiftedMatches: []string{}}
}

func strictTimeRangeHrefZoneProbe(name string, start, end time.Time, matches, floatingMatches, shiftedMatches []string) strictTimeRangeProbe {
	return strictTimeRangeProbe{name: name, start: start, end: end, zone: true, matches: matches, floatingMatches: floatingMatches, shiftedMatches: shiftedMatches}
}

func strictTimeRangeFilter(spec *strictTimeRangeSpec, start, end time.Time) string {
	value := `<C:time-range start="` + start.Format("20060102T150405Z") + `" end="` + end.Format("20060102T150405Z") + `"/>`
	parent := `<C:comp-filter name="` + spec.component + `">`
	switch spec.kind {
	case strictTimeRangePropertyFilter:
		return `<C:comp-filter name="VCALENDAR">` + parent + `<C:prop-filter name="` + spec.property + `">` + value + `</C:prop-filter></C:comp-filter></C:comp-filter>`
	case strictTimeRangeAlarmFilter:
		return `<C:comp-filter name="VCALENDAR">` + parent + `<C:comp-filter name="VALARM">` + value + `</C:comp-filter></C:comp-filter></C:comp-filter>`
	default:
		return `<C:comp-filter name="VCALENDAR">` + parent + value + `</C:comp-filter></C:comp-filter>`
	}
}

func strictTimeRangeFrameProperty(lines []string, frame strictAllowedChangeFrame, wanted string) (string, map[string]string, bool) {
	for i := frame.start + 1; i < frame.end; i++ {
		name, value, parameters := strictAllowedChangeLineProperty(lines[i])
		if name != wanted {
			continue
		}
		values := map[string]string{}
		for _, parameter := range parameters[1:] {
			key, value, ok := strings.Cut(parameter, "=")
			if ok {
				values[strings.ToUpper(key)] = strings.Trim(value, `"`)
			}
		}
		return strings.TrimSpace(value), values, true
	}
	return "", nil, false
}

var strictTimeRangeDurationPattern = regexp.MustCompile(`^P(?:([0-9]+)W|(?:([0-9]+)D)?(?:T(?:([0-9]+)H)?(?:([0-9]+)M)?(?:([0-9]+)S)?)?)$`)

func strictTimeRangeDurationValue(value string) (time.Duration, bool) {
	matches := strictTimeRangeDurationPattern.FindStringSubmatch(value)
	if matches == nil || strings.HasSuffix(value, "T") {
		return 0, false
	}
	units := []time.Duration{7 * 24 * time.Hour, 24 * time.Hour, time.Hour, time.Minute, time.Second}
	var total time.Duration
	parts := 0
	for index, unit := range units {
		if matches[index+1] == "" {
			continue
		}
		number, err := strconv.Atoi(matches[index+1])
		if err != nil || number < 0 || time.Duration(number) > time.Duration(1<<63-1)/unit || total > time.Duration(1<<63-1)-time.Duration(number)*unit {
			return 0, false
		}
		total += time.Duration(number) * unit
		parts++
	}
	return total, parts > 0 && total > 0
}

func strictTimeRangeExpectExpandedEnd(t *harness.T, label string, index int, lines []string, frame strictAllowedChangeFrame, expected strictTimeRangeExpandedComponent) {
	name := "DTEND"
	value := expected.end
	if expected.due != "" {
		name = "DUE"
		value = expected.due
	}
	if value == "" {
		return
	}
	explicit, _, explicitFound := strictTimeRangeFrameProperty(lines, frame, name)
	durationValue, _, durationFound := strictTimeRangeFrameProperty(lines, frame, "DURATION")
	if explicitFound == durationFound {
		t.Errorf("%s: component %d has DTEND/DUE presence %t and DURATION presence %t, want exactly one", label, index, explicitFound, durationFound)
		return
	}
	if explicitFound {
		if explicit != value {
			t.Errorf("%s: component %d %s = %q, want %q", label, index, name, explicit, value)
		}
		if !strings.HasSuffix(explicit, "Z") {
			t.Errorf("%s: component %d %s is not UTC: %q", label, index, name, explicit)
		}
		return
	}
	duration, ok := strictTimeRangeDurationValue(durationValue)
	start, startErr := time.Parse("20060102T150405Z", expected.start)
	end, endErr := time.Parse("20060102T150405Z", value)
	if !ok || startErr != nil || endErr != nil || duration != end.Sub(start) {
		t.Errorf("%s: component %d DURATION = %q, want the effective end %s from %s", label, index, durationValue, value, expected.start)
	}
}

func strictTimeRangeExpectExpanded(t *harness.T, label, data string, want []strictTimeRangeExpandedComponent) {
	lines := ical.Unfold(data)
	var frames []strictAllowedChangeFrame
	roots := 0
	for _, frame := range strictAllowedChangeFrames(lines) {
		switch frame.name {
		case "VCALENDAR":
			roots++
		case "VTIMEZONE", "STANDARD", "DAYLIGHT":
			t.Errorf("%s: forbidden expanded component %s", label, frame.name)
		default:
			frames = append(frames, frame)
		}
	}
	if roots != 1 {
		t.Errorf("%s: VCALENDAR root count = %d, want one", label, roots)
	}
	if strings.Contains(strings.ToUpper(data), "TZID=") {
		t.Errorf("%s: expanded calendar data retains a TZID reference", label)
	}
	if len(frames) != len(want) {
		t.Errorf("%s: expanded component count = %d, want %d", label, len(frames), len(want))
		return
	}
	for i, expected := range want {
		frame := frames[i]
		if frame.name != expected.component {
			t.Errorf("%s: component %d = %s, want %s", label, i, frame.name, expected.component)
			continue
		}
		properties := []struct {
			name  string
			value string
		}{}
		for _, property := range []struct {
			name  string
			value string
		}{{"UID", expected.uid}, {"DTSTART", expected.start}, {"SUMMARY", expected.summary}} {
			if property.value != "" {
				properties = append(properties, property)
			}
		}
		for _, property := range properties {
			value, _, found := strictTimeRangeFrameProperty(lines, frame, property.name)
			if !found || value != property.value {
				t.Errorf("%s: component %d %s = %q, want %q", label, i, property.name, value, property.value)
			}
			if (property.name == "DTSTART" || property.name == "DTEND" || property.name == "DUE") && !strings.HasSuffix(value, "Z") {
				t.Errorf("%s: component %d %s is not UTC: %q", label, i, property.name, value)
			}
		}
		strictTimeRangeExpectExpandedEnd(t, label, i, lines, frame, expected)
		recurrenceID, _, found := strictTimeRangeFrameProperty(lines, frame, "RECURRENCE-ID")
		if recurrenceID != expected.recurrenceID || found != (expected.recurrenceID != "") {
			t.Errorf("%s: component %d RECURRENCE-ID = %q, want %q", label, i, recurrenceID, expected.recurrenceID)
		}
		if recurrenceID != "" && !strings.HasSuffix(recurrenceID, "Z") {
			t.Errorf("%s: component %d RECURRENCE-ID is not UTC: %q", label, i, recurrenceID)
		}
		for _, name := range []string{"RRULE", "RDATE", "EXDATE", "EXRULE"} {
			if _, _, found := strictTimeRangeFrameProperty(lines, frame, name); found {
				t.Errorf("%s: component %d retains %s", label, i, name)
			}
		}
	}
}

func strictTimeRangeRequireData(t *harness.T, label string, responses map[string]*strictXMLNode, path string, verify func(*harness.T, string, string)) {
	response := responses[strictHrefPath(path)]
	if response == nil {
		t.Errorf("%s: missing response %s", label, path)
		return
	}
	values := strictSuccessfulCalendarData(response)
	if len(values) != 1 {
		t.Errorf("%s: calendar-data count = %d, want one", label, len(values))
		return
	}
	verify(t, label, values[0])
}

func strictTimeRangeSpecByName(name string) *strictTimeRangeSpec {
	for _, spec := range strictTimeRangeSpecs() {
		if spec.name == name {
			return spec
		}
	}
	panic(fmt.Sprintf("unknown time-range spec %s", name))
}
