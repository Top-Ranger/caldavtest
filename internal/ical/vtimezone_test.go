package ical

import (
	"strings"
	"testing"
)

func TestValidateUTCOffset(t *testing.T) {
	valid := []string{"+0000", "-0500", "+0530", "-0330", "+052730", "-033015", "+2359", "-2359", "+000059"}
	for _, v := range valid {
		if err := ValidateUTCOffset(v); err != nil {
			t.Errorf("ValidateUTCOffset(%q) = %v, want nil", v, err)
		}
	}
	invalid := []string{
		"", "0500", "+500", "+05000", "+05:00", "+0a00", "+2400", "+0060", "+000060",
		"+12345", "-9999", " 0500", "+05 0",
	}
	for _, v := range invalid {
		if err := ValidateUTCOffset(v); err == nil {
			t.Errorf("ValidateUTCOffset(%q) = nil, want error", v)
		}
	}
}

func TestParseUTCOffsetSeconds(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"+0000", 0},
		{"-0000", 0},
		{"+0100", 3600},
		{"-0500", -18000},
		{"+0530", 19800},
		{"-0330", -12600},
		{"+000030", 30},
		{"-000030", -30},
		{"+052730", 19650},
		{"+2359", 86340},
	}
	for _, c := range cases {
		got, err := ParseUTCOffsetSeconds(c.value)
		if err != nil {
			t.Errorf("ParseUTCOffsetSeconds(%q) error = %v", c.value, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseUTCOffsetSeconds(%q) = %d, want %d", c.value, got, c.want)
		}
	}
	if _, err := ParseUTCOffsetSeconds("invalid"); err == nil {
		t.Error("ParseUTCOffsetSeconds(invalid) = nil error, want error")
	}
}

func TestFixedOffsetTimezone(t *testing.T) {
	tz := FixedOffsetTimezone("Test/Fixed", "+0530")
	body := CalendarWithTimezone(tz)
	s := string(body)
	if !strings.Contains(s, "BEGIN:VTIMEZONE") {
		t.Error("missing BEGIN:VTIMEZONE")
	}
	if !strings.Contains(s, "TZID:Test/Fixed") {
		t.Error("missing TZID:Test/Fixed")
	}
	if !strings.Contains(s, "BEGIN:STANDARD") {
		t.Error("missing BEGIN:STANDARD")
	}
	if !strings.Contains(s, "TZOFFSETFROM:+0530") {
		t.Error("missing TZOFFSETFROM:+0530")
	}
	if !strings.Contains(s, "TZOFFSETTO:+0530") {
		t.Error("missing TZOFFSETTO:+0530")
	}
	if got := ExtractTZID(body); got != "Test/Fixed" {
		t.Errorf("ExtractTZID = %q, want %q", got, "Test/Fixed")
	}
	if got := CountComponents(body, "VTIMEZONE"); got != 1 {
		t.Errorf("CountComponents(VTIMEZONE) = %d, want 1", got)
	}
	if got := CountComponents(body, "STANDARD"); got != 1 {
		t.Errorf("CountComponents(STANDARD) = %d, want 1", got)
	}
}

func TestSimpleDSTTimezone(t *testing.T) {
	tz := SimpleDSTTimezone("Test/DST", "+0100", "+0200")
	body := CalendarWithTimezone(tz)
	s := string(body)
	if !strings.Contains(s, "BEGIN:STANDARD") {
		t.Error("missing BEGIN:STANDARD")
	}
	if !strings.Contains(s, "BEGIN:DAYLIGHT") {
		t.Error("missing BEGIN:DAYLIGHT")
	}
	if !strings.Contains(s, "RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU") {
		t.Error("missing STANDARD RRULE")
	}
	if !strings.Contains(s, "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU") {
		t.Error("missing DAYLIGHT RRULE")
	}
	if got := CountComponents(body, "STANDARD"); got != 1 {
		t.Errorf("CountComponents(STANDARD) = %d, want 1", got)
	}
	if got := CountComponents(body, "DAYLIGHT"); got != 1 {
		t.Errorf("CountComponents(DAYLIGHT) = %d, want 1", got)
	}
}

func TestCalendarWithTimezoneAndEvent(t *testing.T) {
	tz := FixedOffsetTimezone("Custom/Zone", "+0545")
	event := Component("VEVENT", []Property{
		{Name: "UID", Value: "test-1@caldavtest.local"},
		{Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Name: "DTSTART", Params: "TZID=Custom/Zone", Value: "20260601T100000"},
		{Name: "DTEND", Params: "TZID=Custom/Zone", Value: "20260601T110000"},
	})
	body := CalendarWithTimezone(tz, event)
	s := string(body)
	if !strings.Contains(s, "BEGIN:VCALENDAR") {
		t.Error("missing BEGIN:VCALENDAR")
	}
	if !strings.Contains(s, "BEGIN:VTIMEZONE") {
		t.Error("missing BEGIN:VTIMEZONE")
	}
	if !strings.Contains(s, "BEGIN:VEVENT") {
		t.Error("missing BEGIN:VEVENT")
	}
	if !strings.Contains(s, "DTSTART;TZID=Custom/Zone:20260601T100000") {
		t.Error("missing DTSTART with TZID")
	}
	if err := Validate(body); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

func TestTimezoneWithOptionalProperties(t *testing.T) {
	tz := Timezone{
		TZID:    "Test/Optional",
		LastMod: "20260101T000000Z",
		TZURL:   "https://example.test/tz/Test-Optional.ics",
		Extra:   []Property{{Name: "X-CUSTOM", Value: "custom-value"}},
		Observances: []Observance{
			StandardObservance("19701101T020000", "+0000", "+0000",
				Property{Name: "TZNAME", Value: "Test & Zone"},
				Property{Name: "COMMENT", Value: "A comment"},
			),
		},
	}
	body := CalendarWithTimezone(tz)
	s := string(body)
	if !strings.Contains(s, "LAST-MODIFIED:20260101T000000Z") {
		t.Error("missing LAST-MODIFIED")
	}
	if !strings.Contains(s, "TZURL:https://example.test/tz/Test-Optional.ics") {
		t.Error("missing TZURL")
	}
	if !strings.Contains(s, "X-CUSTOM:custom-value") {
		t.Error("missing X-CUSTOM")
	}
	if !strings.Contains(s, "TZNAME:Test & Zone") {
		t.Error("missing TZNAME")
	}
	if !strings.Contains(s, "COMMENT:A comment") {
		t.Error("missing COMMENT")
	}
}

func TestMultipleObservances(t *testing.T) {
	tz := Timezone{
		TZID: "Test/Historical",
		Observances: []Observance{
			StandardObservance("19000101T000000", "-0500", "-0500",
				Property{Name: "TZNAME", Value: "LMT"},
			),
			StandardObservance("19180101T000000", "-0500", "-0500",
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU;UNTIL=20061105T060000Z"},
				Property{Name: "TZNAME", Value: "EST"},
			),
			DaylightObservance("19180101T000000", "-0500", "-0400",
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU;UNTIL=20061105T060000Z"},
				Property{Name: "TZNAME", Value: "EDT"},
			),
			StandardObservance("20071104T020000", "-0400", "-0500",
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"},
				Property{Name: "TZNAME", Value: "EST"},
			),
			DaylightObservance("20070311T020000", "-0500", "-0400",
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"},
				Property{Name: "TZNAME", Value: "EDT"},
			),
		},
	}
	body := CalendarWithTimezone(tz)
	if got := CountComponents(body, "STANDARD"); got != 3 {
		t.Errorf("CountComponents(STANDARD) = %d, want 3", got)
	}
	if got := CountComponents(body, "DAYLIGHT"); got != 2 {
		t.Errorf("CountComponents(DAYLIGHT) = %d, want 2", got)
	}
}

func TestExtractTZIDEmpty(t *testing.T) {
	body := Component("VCALENDAR", []Property{{Name: "VERSION", Value: "2.0"}})
	if got := ExtractTZID(body); got != "" {
		t.Errorf("ExtractTZID = %q, want empty", got)
	}
}

func TestCountComponentsZero(t *testing.T) {
	body := Component("VCALENDAR", []Property{{Name: "VERSION", Value: "2.0"}})
	if got := CountComponents(body, "VTIMEZONE"); got != 0 {
		t.Errorf("CountComponents(VTIMEZONE) = %d, want 0", got)
	}
}

func TestCalendarWithTimezones(t *testing.T) {
	tzA := FixedOffsetTimezone("Test/Multi/A", "+0200")
	tzB := FixedOffsetTimezone("Test/Multi/B", "-0500")
	body := CalendarWithTimezones([]Timezone{tzA, tzB})
	s := string(body)
	if !strings.Contains(s, "TZID:Test/Multi/A") {
		t.Error("missing TZID:Test/Multi/A")
	}
	if !strings.Contains(s, "TZID:Test/Multi/B") {
		t.Error("missing TZID:Test/Multi/B")
	}
	if got := CountComponents(body, "VTIMEZONE"); got != 2 {
		t.Errorf("CountComponents(VTIMEZONE) = %d, want 2", got)
	}
}

func TestNegativeDSTTimezone(t *testing.T) {
	tz := NegativeDSTTimezone("Test/Ireland", "+0100", "+0000")
	body := CalendarWithTimezone(tz)
	s := string(body)
	if !strings.Contains(s, "BEGIN:STANDARD") {
		t.Error("missing BEGIN:STANDARD")
	}
	if !strings.Contains(s, "BEGIN:DAYLIGHT") {
		t.Error("missing BEGIN:DAYLIGHT")
	}
	if !strings.Contains(s, "TZOFFSETTO:+0100") {
		t.Error("missing STANDARD TZOFFSETTO:+0100")
	}
	if !strings.Contains(s, "TZOFFSETTO:+0000") {
		t.Error("missing DAYLIGHT TZOFFSETTO:+0000")
	}
	if !strings.Contains(s, "TZNAME:IST") {
		t.Error("missing TZNAME:IST")
	}
	if !strings.Contains(s, "TZNAME:GMT") {
		t.Error("missing TZNAME:GMT")
	}
}
