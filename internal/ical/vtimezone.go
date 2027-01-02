package ical

import (
	"fmt"
	"strings"
)

type Observance struct {
	Kind       string
	Properties []Property
}

type Timezone struct {
	TZID        string
	LastMod     string
	TZURL       string
	Observances []Observance
	Extra       []Property
}

func (o Observance) component() []byte {
	return Component(o.Kind, o.Properties)
}

func (tz Timezone) component() []byte {
	props := []Property{{Name: "TZID", Value: tz.TZID}}
	if tz.LastMod != "" {
		props = append(props, Property{Name: "LAST-MODIFIED", Value: tz.LastMod})
	}
	if tz.TZURL != "" {
		props = append(props, Property{Name: "TZURL", Value: tz.TZURL})
	}
	props = append(props, tz.Extra...)
	parent := Component("VTIMEZONE", props)
	children := make([][]byte, 0, len(tz.Observances))
	for _, obs := range tz.Observances {
		children = append(children, obs.component())
	}
	return Nest(parent, children...)
}

func CalendarWithTimezone(tz Timezone, components ...[]byte) []byte {
	return CalendarWithTimezones([]Timezone{tz}, components...)
}

func CalendarWithTimezones(tzs []Timezone, components ...[]byte) []byte {
	vcal := Component("VCALENDAR", []Property{
		{Name: "VERSION", Value: "2.0"},
		{Name: "PRODID", Value: "-//caldavtest//EN"},
	})
	children := make([][]byte, 0, len(tzs)+len(components))
	for _, tz := range tzs {
		children = append(children, tz.component())
	}
	children = append(children, components...)
	return Nest(vcal, children...)
}

func StandardObservance(dtstart, offsetFrom, offsetTo string, extra ...Property) Observance {
	props := []Property{
		{Name: "DTSTART", Value: dtstart},
		{Name: "TZOFFSETFROM", Value: offsetFrom},
		{Name: "TZOFFSETTO", Value: offsetTo},
	}
	props = append(props, extra...)
	return Observance{Kind: "STANDARD", Properties: props}
}

func DaylightObservance(dtstart, offsetFrom, offsetTo string, extra ...Property) Observance {
	props := []Property{
		{Name: "DTSTART", Value: dtstart},
		{Name: "TZOFFSETFROM", Value: offsetFrom},
		{Name: "TZOFFSETTO", Value: offsetTo},
	}
	props = append(props, extra...)
	return Observance{Kind: "DAYLIGHT", Properties: props}
}

func FixedOffsetTimezone(tzid, offset string) Timezone {
	return Timezone{
		TZID: tzid,
		Observances: []Observance{
			StandardObservance("19700101T000000", offset, offset),
		},
	}
}

func SimpleDSTTimezone(tzid, stdOffset, dstOffset string) Timezone {
	return Timezone{
		TZID: tzid,
		Observances: []Observance{
			StandardObservance("19701025T030000", dstOffset, stdOffset,
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU"},
				Property{Name: "TZNAME", Value: "STD"},
			),
			DaylightObservance("19700329T020000", stdOffset, dstOffset,
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"},
				Property{Name: "TZNAME", Value: "DST"},
			),
		},
	}
}

func NegativeDSTTimezone(tzid, stdOffset, dstOffset string) Timezone {
	return Timezone{
		TZID: tzid,
		Observances: []Observance{
			StandardObservance("19700329T010000", dstOffset, stdOffset,
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"},
				Property{Name: "TZNAME", Value: "IST"},
			),
			DaylightObservance("19701025T020000", stdOffset, dstOffset,
				Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU"},
				Property{Name: "TZNAME", Value: "GMT"},
			),
		},
	}
}

func ValidateUTCOffset(value string) error {
	if len(value) != 5 && len(value) != 7 {
		return fmt.Errorf("UTC offset %q must be 5 or 7 characters", value)
	}
	if value[0] != '+' && value[0] != '-' {
		return fmt.Errorf("UTC offset %q must start with + or -", value)
	}
	for i := 1; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return fmt.Errorf("UTC offset %q contains non-digit at position %d", value, i)
		}
	}
	hours := int(value[1]-'0')*10 + int(value[2]-'0')
	minutes := int(value[3]-'0')*10 + int(value[4]-'0')
	if hours > 23 {
		return fmt.Errorf("UTC offset %q has hours %d > 23", value, hours)
	}
	if minutes > 59 {
		return fmt.Errorf("UTC offset %q has minutes %d > 59", value, minutes)
	}
	if len(value) == 7 {
		seconds := int(value[5]-'0')*10 + int(value[6]-'0')
		if seconds > 59 {
			return fmt.Errorf("UTC offset %q has seconds %d > 59", value, seconds)
		}
	}
	return nil
}

func ParseUTCOffsetSeconds(value string) (int, error) {
	if err := ValidateUTCOffset(value); err != nil {
		return 0, err
	}
	sign := 1
	if value[0] == '-' {
		sign = -1
	}
	hours := int(value[1]-'0')*10 + int(value[2]-'0')
	minutes := int(value[3]-'0')*10 + int(value[4]-'0')
	seconds := 0
	if len(value) == 7 {
		seconds = int(value[5]-'0')*10 + int(value[6]-'0')
	}
	return sign * (hours*3600 + minutes*60 + seconds), nil
}

func ExtractTZID(body []byte) string {
	for _, line := range Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		if val, ok := strings.CutPrefix(trimmed, "TZID:"); ok {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func CountComponents(body []byte, name string) int {
	count := 0
	upper := "BEGIN:" + strings.ToUpper(name)
	for _, line := range Unfold(string(body)) {
		if strings.ToUpper(strings.TrimSpace(line)) == upper {
			count++
		}
	}
	return count
}
