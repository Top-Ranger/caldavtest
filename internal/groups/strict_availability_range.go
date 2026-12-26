package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAvailabilityRangeValue struct {
	value string
	tzid  string
}

type strictAvailabilityRangeZone struct {
	tzid   string
	offset string
}

type strictAvailabilityRangeAvailable struct {
	uid          string
	start        strictAvailabilityRangeValue
	end          *strictAvailabilityRangeValue
	duration     *strictAvailabilityRangeValue
	recurrenceID *strictAvailabilityRangeValue
	rrule        string
	rdate        []strictAvailabilityRangeValue
	exdate       []strictAvailabilityRangeValue
}

type strictAvailabilityRangeFixture struct {
	priority  string
	start     *strictAvailabilityRangeValue
	end       *strictAvailabilityRangeValue
	duration  *strictAvailabilityRangeValue
	busyType  string
	available []strictAvailabilityRangeAvailable
	zones     []strictAvailabilityRangeZone
}

type strictAvailabilityRangeDocumentSpec struct {
	name    string
	fixture strictAvailabilityRangeFixture
}

type strictAvailabilityRangeQuerySpec struct {
	name  string
	start string
	end   string
	want  []strictAvailabilityPeriod
}

type strictAvailabilityRangeProfile struct {
	name      string
	documents []strictAvailabilityRangeDocumentSpec
	queries   []strictAvailabilityRangeQuerySpec
}

func strictAvailabilityRangeProp(value, tzid string) *strictAvailabilityRangeValue {
	return &strictAvailabilityRangeValue{value: value, tzid: tzid}
}

func strictAvailabilityRangeFixtureUTC(start, end, duration string) strictAvailabilityRangeFixture {
	fixture := strictAvailabilityRangeFixture{busyType: "BUSY-UNAVAILABLE"}
	if start != "" {
		fixture.start = strictAvailabilityRangeProp(start, "")
	}
	if end != "" {
		fixture.end = strictAvailabilityRangeProp(end, "")
	}
	if duration != "" {
		fixture.duration = strictAvailabilityRangeProp(duration, "")
	}
	return fixture
}

func strictAvailabilityRangeAvailableUTC(uid, start, end string) strictAvailabilityRangeAvailable {
	available := strictAvailabilityRangeAvailable{uid: uid, start: strictAvailabilityRangeValue{value: start}}
	if end != "" {
		available.end = strictAvailabilityRangeProp(end, "")
	}
	return available
}

func strictAvailabilityRangeAvailableZone(uid, tzid, start, end string) strictAvailabilityRangeAvailable {
	available := strictAvailabilityRangeAvailable{uid: uid, start: strictAvailabilityRangeValue{value: start, tzid: tzid}}
	if end != "" {
		available.end = strictAvailabilityRangeProp(end, tzid)
	}
	return available
}

func strictAvailabilityRangeRecurring(uid, start, end, rule string) strictAvailabilityRangeAvailable {
	available := strictAvailabilityRangeAvailableUTC(uid, start, end)
	available.rrule = rule
	return available
}

func strictAvailabilityRangeRecurringZone(uid, tzid, start, end, rule string) strictAvailabilityRangeAvailable {
	available := strictAvailabilityRangeAvailableZone(uid, tzid, start, end)
	available.rrule = rule
	return available
}

func strictAvailabilityRangePeriods(values ...string) []strictAvailabilityPeriod {
	if len(values)%3 != 0 {
		panic("availability range period triples are incomplete")
	}
	periods := make([]strictAvailabilityPeriod, 0, len(values)/3)
	for index := 0; index < len(values); index += 3 {
		periods = append(periods, strictAvailabilityMustPeriod(values[index], values[index+1], values[index+2]))
	}
	return periods
}

func strictAvailabilityRangeQuery(name, start, end string, want []strictAvailabilityPeriod) strictAvailabilityRangeQuerySpec {
	return strictAvailabilityRangeQuerySpec{name: name, start: start, end: end, want: want}
}

func strictAvailabilityRangeSingleProfile(name string, fixture strictAvailabilityRangeFixture, queries ...strictAvailabilityRangeQuerySpec) strictAvailabilityRangeProfile {
	return strictAvailabilityRangeProfile{name: name, documents: []strictAvailabilityRangeDocumentSpec{{name: "availability", fixture: fixture}}, queries: queries}
}

func strictAvailabilityRangeProfiles() []strictAvailabilityRangeProfile {
	bounded := strictAvailabilityRangeFixtureUTC("20260202T060000Z", "20260202T180000Z", "")
	profiles := []strictAvailabilityRangeProfile{
		strictAvailabilityRangeSingleProfile("bounded-start-end", bounded,
			strictAvailabilityRangeQuery("inside", "20260202T080000Z", "20260202T100000Z", strictAvailabilityRangePeriods("20260202T080000Z", "20260202T100000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("before", "20260202T000000Z", "20260202T060000Z", nil),
			strictAvailabilityRangeQuery("after", "20260202T180000Z", "20260203T000000Z", nil),
			strictAvailabilityRangeQuery("start-boundary", "20260202T060000Z", "20260202T080000Z", strictAvailabilityRangePeriods("20260202T060000Z", "20260202T080000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("end-boundary", "20260202T160000Z", "20260202T180000Z", strictAvailabilityRangePeriods("20260202T160000Z", "20260202T180000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("spanning", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T060000Z", "20260202T180000Z", "BUSY-UNAVAILABLE")),
		),
		strictAvailabilityRangeSingleProfile("bounded-duration", strictAvailabilityRangeFixtureUTC("20260202T060000Z", "", "PT12H"),
			strictAvailabilityRangeQuery("inside", "20260202T080000Z", "20260202T100000Z", strictAvailabilityRangePeriods("20260202T080000Z", "20260202T100000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("before", "20260202T000000Z", "20260202T060000Z", nil),
			strictAvailabilityRangeQuery("after", "20260202T180000Z", "20260203T000000Z", nil),
			strictAvailabilityRangeQuery("spanning", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T060000Z", "20260202T180000Z", "BUSY-UNAVAILABLE")),
		),
		strictAvailabilityRangeSingleProfile("unbounded-end", strictAvailabilityRangeFixtureUTC("20260202T060000Z", "", ""),
			strictAvailabilityRangeQuery("before", "20260202T000000Z", "20260202T060000Z", nil),
			strictAvailabilityRangeQuery("at-start", "20260202T060000Z", "20260202T080000Z", strictAvailabilityRangePeriods("20260202T060000Z", "20260202T080000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("after", "20260202T180000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T180000Z", "20260203T000000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("spanning", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T060000Z", "20260203T000000Z", "BUSY-UNAVAILABLE")),
		),
		strictAvailabilityRangeSingleProfile("unbounded-start", strictAvailabilityRangeFixtureUTC("", "20260202T180000Z", ""),
			strictAvailabilityRangeQuery("before", "20260202T000000Z", "20260202T060000Z", strictAvailabilityRangePeriods("20260202T000000Z", "20260202T060000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("at-end", "20260202T160000Z", "20260202T180000Z", strictAvailabilityRangePeriods("20260202T160000Z", "20260202T180000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("after", "20260202T180000Z", "20260203T000000Z", nil),
			strictAvailabilityRangeQuery("spanning", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T000000Z", "20260202T180000Z", "BUSY-UNAVAILABLE")),
		),
		strictAvailabilityRangeSingleProfile("unbounded-both", strictAvailabilityRangeFixtureUTC("", "", ""),
			strictAvailabilityRangeQuery("early", "20260202T000000Z", "20260202T060000Z", strictAvailabilityRangePeriods("20260202T000000Z", "20260202T060000Z", "BUSY-UNAVAILABLE")),
			strictAvailabilityRangeQuery("spanning", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods("20260202T000000Z", "20260203T000000Z", "BUSY-UNAVAILABLE")),
		),
	}
	plus0530 := strictAvailabilityRangeZone{tzid: "Caldavtest-Availability-Plus0530", offset: "+0530"}
	minus0400 := strictAvailabilityRangeZone{tzid: "Caldavtest-Availability-Minus0400", offset: "-0400"}
	profiles = append(profiles,
		strictAvailabilityRangeSingleProfile("timezone-fixed-zone", strictAvailabilityRangeFixture{
			start: strictAvailabilityRangeProp("20260202T000000", plus0530.tzid), end: strictAvailabilityRangeProp("20260203T000000", plus0530.tzid), busyType: "BUSY-UNAVAILABLE", zones: []strictAvailabilityRangeZone{plus0530},
			available: []strictAvailabilityRangeAvailable{strictAvailabilityRangeAvailableZone("zone-available", plus0530.tzid, "20260202T090000", "20260202T170000")},
		}, strictAvailabilityRangeQuery("utc-query", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods(
			"20260202T000000Z", "20260202T033000Z", "BUSY-UNAVAILABLE",
			"20260202T113000Z", "20260202T183000Z", "BUSY-UNAVAILABLE",
		))),
		strictAvailabilityRangeSingleProfile("timezone-multiple-zones", strictAvailabilityRangeFixture{
			start: strictAvailabilityRangeProp("20260201T000000", plus0530.tzid), end: strictAvailabilityRangeProp("20260203T120000", plus0530.tzid), busyType: "BUSY-UNAVAILABLE", zones: []strictAvailabilityRangeZone{plus0530, minus0400},
			available: []strictAvailabilityRangeAvailable{strictAvailabilityRangeAvailableZone("zone-available", minus0400.tzid, "20260202T090000", "20260202T170000")},
		}, strictAvailabilityRangeQuery("utc-query", "20260202T000000Z", "20260203T000000Z", strictAvailabilityRangePeriods(
			"20260202T000000Z", "20260202T130000Z", "BUSY-UNAVAILABLE",
			"20260202T210000Z", "20260203T000000Z", "BUSY-UNAVAILABLE",
		))),
		strictAvailabilityRangeSingleProfile("timezone-recurring", strictAvailabilityRangeFixture{
			start: strictAvailabilityRangeProp("20260202T000000", plus0530.tzid), end: strictAvailabilityRangeProp("20260204T000000", plus0530.tzid), busyType: "BUSY-UNAVAILABLE", zones: []strictAvailabilityRangeZone{plus0530},
			available: []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurringZone("zone-recurring", plus0530.tzid, "20260202T090000", "20260202T100000", "FREQ=DAILY;COUNT=2")},
		}, strictAvailabilityRangeQuery("utc-query", "20260202T000000Z", "20260204T000000Z", strictAvailabilityRangePeriods(
			"20260202T000000Z", "20260202T033000Z", "BUSY-UNAVAILABLE",
			"20260202T043000Z", "20260203T033000Z", "BUSY-UNAVAILABLE",
			"20260203T043000Z", "20260203T183000Z", "BUSY-UNAVAILABLE",
		))),
	)
	daily := strictAvailabilityRangeFixtureUTC("20260202T000000Z", "20260205T000000Z", "")
	daily.available = []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurring("daily", "20260202T090000Z", "20260202T100000Z", "FREQ=DAILY;COUNT=3")}
	weekly := strictAvailabilityRangeFixtureUTC("20260202T000000Z", "20260212T000000Z", "")
	weekly.available = []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurring("weekly", "20260202T090000Z", "20260202T100000Z", "FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=5")}
	until := strictAvailabilityRangeFixtureUTC("20260202T000000Z", "20260207T000000Z", "")
	untilAvailable := strictAvailabilityRangeRecurring("until", "20260202T090000Z", "20260202T100000Z", "FREQ=DAILY;UNTIL=20260204T090000Z")
	untilAvailable.rdate = []strictAvailabilityRangeValue{{value: "20260205T090000Z"}, {value: "20260206T090000Z"}}
	untilAvailable.exdate = []strictAvailabilityRangeValue{{value: "20260203T090000Z"}}
	until.available = []strictAvailabilityRangeAvailable{untilAvailable}
	override := strictAvailabilityRangeFixtureUTC("20260202T000000Z", "20260205T000000Z", "")
	overrideMaster := strictAvailabilityRangeRecurring("shared", "20260202T090000Z", "20260202T100000Z", "FREQ=DAILY;COUNT=3")
	overrideReplacement := strictAvailabilityRangeAvailableUTC("shared", "20260203T120000Z", "20260203T130000Z")
	overrideReplacement.recurrenceID = strictAvailabilityRangeProp("20260203T090000Z", "")
	override.available = []strictAvailabilityRangeAvailable{overrideMaster, overrideReplacement}
	monthly := strictAvailabilityRangeFixtureUTC("20260201T000000Z", "20260501T000000Z", "")
	monthly.available = []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurring("monthly", "20260202T090000Z", "20260202T100000Z", "FREQ=MONTHLY;COUNT=3")}
	yearly := strictAvailabilityRangeFixtureUTC("20260101T000000Z", "20280101T000000Z", "")
	yearly.available = []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurring("yearly", "20260202T090000Z", "20260202T100000Z", "FREQ=YEARLY;COUNT=2")}
	profiles = append(profiles,
		strictAvailabilityRangeSingleProfile("recurrence-daily-count", daily,
			strictAvailabilityRangeQuery("all-instances", "20260202T000000Z", "20260205T000000Z", strictAvailabilityRangePeriods(
				"20260202T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE",
				"20260202T100000Z", "20260203T090000Z", "BUSY-UNAVAILABLE",
				"20260203T100000Z", "20260204T090000Z", "BUSY-UNAVAILABLE",
				"20260204T100000Z", "20260205T000000Z", "BUSY-UNAVAILABLE",
			))),
		strictAvailabilityRangeSingleProfile("recurrence-weekly-byday", weekly,
			strictAvailabilityRangeQuery("all-instances", "20260202T000000Z", "20260212T000000Z", strictAvailabilityRangePeriods(
				"20260202T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE",
				"20260202T100000Z", "20260204T090000Z", "BUSY-UNAVAILABLE",
				"20260204T100000Z", "20260206T090000Z", "BUSY-UNAVAILABLE",
				"20260206T100000Z", "20260209T090000Z", "BUSY-UNAVAILABLE",
				"20260209T100000Z", "20260211T090000Z", "BUSY-UNAVAILABLE",
				"20260211T100000Z", "20260212T000000Z", "BUSY-UNAVAILABLE",
			))),
		strictAvailabilityRangeSingleProfile("recurrence-until-rdate-exdate", until,
			strictAvailabilityRangeQuery("clipped-query", "20260203T000000Z", "20260207T000000Z", strictAvailabilityRangePeriods(
				"20260203T000000Z", "20260204T090000Z", "BUSY-UNAVAILABLE",
				"20260204T100000Z", "20260205T090000Z", "BUSY-UNAVAILABLE",
				"20260205T100000Z", "20260206T090000Z", "BUSY-UNAVAILABLE",
				"20260206T100000Z", "20260207T000000Z", "BUSY-UNAVAILABLE",
			))),
		strictAvailabilityRangeSingleProfile("recurrence-override", override,
			strictAvailabilityRangeQuery("clipped-override", "20260203T123000Z", "20260204T093000Z", strictAvailabilityRangePeriods(
				"20260203T130000Z", "20260204T090000Z", "BUSY-UNAVAILABLE",
			))),
		strictAvailabilityRangeProfile{
			name: "recurrence-parent-clipping",
			documents: []strictAvailabilityRangeDocumentSpec{
				{name: "higher", fixture: func() strictAvailabilityRangeFixture {
					fixture := strictAvailabilityRangeFixtureUTC("20260202T093000Z", "20260204T093000Z", "")
					fixture.priority = "1"
					fixture.available = []strictAvailabilityRangeAvailable{strictAvailabilityRangeRecurring("clipped", "20260202T090000Z", "20260202T100000Z", "FREQ=DAILY;COUNT=3")}
					return fixture
				}()},
				{name: "lower", fixture: func() strictAvailabilityRangeFixture {
					fixture := strictAvailabilityRangeFixtureUTC("20260202T000000Z", "20260205T000000Z", "")
					fixture.busyType = "BUSY"
					fixture.start = strictAvailabilityRangeProp("20260202T000000Z", "")
					fixture.end = strictAvailabilityRangeProp("20260205T000000Z", "")
					fixture.priority = "0"
					return fixture
				}()},
			},
			queries: []strictAvailabilityRangeQuerySpec{strictAvailabilityRangeQuery("clipped-instances", "20260202T000000Z", "20260205T000000Z", strictAvailabilityRangePeriods(
				"20260202T000000Z", "20260202T093000Z", "BUSY",
				"20260202T100000Z", "20260203T090000Z", "BUSY-UNAVAILABLE",
				"20260203T100000Z", "20260204T090000Z", "BUSY-UNAVAILABLE",
				"20260204T093000Z", "20260205T000000Z", "BUSY",
			))},
		},
		strictAvailabilityRangeSingleProfile("recurrence-monthly", monthly,
			strictAvailabilityRangeQuery("all-instances", "20260201T000000Z", "20260501T000000Z", strictAvailabilityRangePeriods(
				"20260201T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE",
				"20260202T100000Z", "20260302T090000Z", "BUSY-UNAVAILABLE",
				"20260302T100000Z", "20260402T090000Z", "BUSY-UNAVAILABLE",
				"20260402T100000Z", "20260501T000000Z", "BUSY-UNAVAILABLE",
			))),
		strictAvailabilityRangeSingleProfile("recurrence-yearly", yearly,
			strictAvailabilityRangeQuery("all-instances", "20260101T000000Z", "20280101T000000Z", strictAvailabilityRangePeriods(
				"20260101T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE",
				"20260202T100000Z", "20270202T090000Z", "BUSY-UNAVAILABLE",
				"20270202T100000Z", "20280101T000000Z", "BUSY-UNAVAILABLE",
			))),
	)
	return profiles
}

func strictAvailabilityRangePropertyLine(name string, value *strictAvailabilityRangeValue) string {
	if value == nil {
		return ""
	}
	if value.tzid != "" {
		return name + ";TZID=" + value.tzid + ":" + value.value
	}
	return name + ":" + value.value
}

func strictAvailabilityRangeDocument(uid string, fixture strictAvailabilityRangeFixture) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	for _, zone := range fixture.zones {
		lines = append(lines,
			"BEGIN:VTIMEZONE",
			"TZID:"+zone.tzid,
			"BEGIN:STANDARD",
			"DTSTART:19700101T000000",
			"TZOFFSETFROM:"+zone.offset,
			"TZOFFSETTO:"+zone.offset,
			"TZNAME:"+zone.tzid,
			"END:STANDARD",
			"END:VTIMEZONE",
		)
	}
	lines = append(lines, "BEGIN:VAVAILABILITY", "UID:"+uid, "DTSTAMP:20260101T000000Z")
	if fixture.priority != "" {
		lines = append(lines, "PRIORITY:"+fixture.priority)
	}
	if fixture.busyType != "" {
		lines = append(lines, "BUSYTYPE:"+fixture.busyType)
	}
	for _, property := range []struct {
		name  string
		value *strictAvailabilityRangeValue
	}{{"DTSTART", fixture.start}, {"DTEND", fixture.end}, {"DURATION", fixture.duration}} {
		if line := strictAvailabilityRangePropertyLine(property.name, property.value); line != "" {
			lines = append(lines, line)
		}
	}
	for index, available := range fixture.available {
		availableUID := available.uid
		if availableUID == "" {
			availableUID = fmt.Sprintf("%s-available-%d", uid, index)
		}
		lines = append(lines, "BEGIN:AVAILABLE", "UID:"+availableUID, "DTSTAMP:20260101T000000Z")
		if line := strictAvailabilityRangePropertyLine("RECURRENCE-ID", available.recurrenceID); line != "" {
			lines = append(lines, line)
		}
		start := available.start
		lines = append(lines, strictAvailabilityRangePropertyLine("DTSTART", &start))
		for _, property := range []struct {
			name  string
			value *strictAvailabilityRangeValue
		}{{"DTEND", available.end}, {"DURATION", available.duration}} {
			if line := strictAvailabilityRangePropertyLine(property.name, property.value); line != "" {
				lines = append(lines, line)
			}
		}
		if available.rrule != "" {
			lines = append(lines, "RRULE:"+available.rrule)
		}
		for _, value := range available.rdate {
			value := value
			lines = append(lines, strictAvailabilityRangePropertyLine("RDATE", &value))
		}
		for _, value := range available.exdate {
			value := value
			lines = append(lines, strictAvailabilityRangePropertyLine("EXDATE", &value))
		}
		lines = append(lines, "END:AVAILABLE")
	}
	lines = append(lines, "END:VAVAILABILITY", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictAvailabilityRangeOffsetSeconds(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) != 5 && len(value) != 7 || value[0] != '+' && value[0] != '-' {
		return 0, fmt.Errorf("invalid UTC offset %q", value)
	}
	hours, hourErr := strconv.Atoi(value[1:3])
	minutes, minuteErr := strconv.Atoi(value[3:5])
	seconds := 0
	var secondsErr error
	if len(value) == 7 {
		seconds, secondsErr = strconv.Atoi(value[5:7])
	}
	if hourErr != nil || minuteErr != nil || secondsErr != nil || hours > 23 || minutes > 59 || seconds > 59 {
		return 0, fmt.Errorf("invalid UTC offset %q", value)
	}
	offset := hours*3600 + minutes*60 + seconds
	if value[0] == '-' {
		offset = -offset
	}
	return offset, nil
}

func strictAvailabilityRangeValidateZones(body []byte) error {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return err
	}
	zones := map[string]bool{}
	for _, child := range root.children {
		if child.name != "VTIMEZONE" {
			continue
		}
		tzidProperties := strictAvailabilityProperties(child, "TZID")
		if len(tzidProperties) != 1 || strings.TrimSpace(tzidProperties[0].value) == "" {
			return fmt.Errorf("VTIMEZONE requires one nonempty TZID")
		}
		tzid := strings.ToUpper(strings.TrimSpace(tzidProperties[0].value))
		if zones[tzid] {
			return fmt.Errorf("duplicate VTIMEZONE %s", tzid)
		}
		observances := 0
		for _, observance := range child.children {
			observances++
			for _, name := range []string{"DTSTART", "TZOFFSETFROM", "TZOFFSETTO"} {
				properties := strictAvailabilityProperties(observance, name)
				if len(properties) != 1 || strings.TrimSpace(properties[0].value) == "" {
					return fmt.Errorf("VTIMEZONE %s requires one %s", tzid, name)
				}
			}
			for _, name := range []string{"TZOFFSETFROM", "TZOFFSETTO"} {
				if _, err := strictAvailabilityRangeOffsetSeconds(strictAvailabilityProperties(observance, name)[0].value); err != nil {
					return err
				}
			}
		}
		if observances == 0 {
			return fmt.Errorf("VTIMEZONE %s has no observance", tzid)
		}
		zones[tzid] = true
	}
	var walk func(*strictAvailabilityComponent, bool) error
	walk = func(component *strictAvailabilityComponent, inZone bool) error {
		inZone = inZone || component.name == "VTIMEZONE"
		for _, property := range component.properties {
			tzid := strings.ToUpper(strings.TrimSpace(property.parameters["TZID"]))
			if tzid != "" && !zones[tzid] {
				return fmt.Errorf("TZID %s has no VTIMEZONE", tzid)
			}
			if inZone || tzid != "" {
				continue
			}
			switch property.name {
			case "DTSTART", "DTEND", "RECURRENCE-ID", "RDATE", "EXDATE":
				for _, value := range strings.Split(property.value, ",") {
					if !strings.HasSuffix(strings.TrimSpace(value), "Z") {
						return fmt.Errorf("%s value %q is neither UTC nor TZID-qualified", property.name, value)
					}
				}
			}
		}
		for _, child := range component.children {
			if err := walk(child, inZone); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, false)
}

func strictAvailabilityRangeRun(ctx context.Context, t *harness.T) error {
	for _, profile := range strictAvailabilityRangeProfiles() {
		calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-range-"+profile.name)
		if err != nil {
			return err
		}
		for _, document := range profile.documents {
			uid := fmt.Sprintf("availability-range-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			body := strictAvailabilityRangeDocument(uid, document.fixture)
			if err := strictAvailabilityValidateDocument(body, 1); err != nil {
				return fmt.Errorf("19g.9b %s fixture: %w", profile.name, err)
			}
			if err := strictAvailabilityRangeValidateZones(body); err != nil {
				return fmt.Errorf("19g.9b %s fixture timezone: %w", profile.name, err)
			}
			object := calendar + "/" + document.name + ".ics"
			label := "19g.9b " + profile.name + " " + document.name
			if err := strictAvailabilityPut(ctx, t, object, body, label); err != nil {
				return err
			}
			stored, err := strictAvailabilityGet(ctx, t, object, label)
			if err != nil {
				return err
			}
			if !strictAvailabilitySameDocument(body, stored) {
				t.Errorf("%s stored object differs", label)
				return fmt.Errorf("%s stored object differs", label)
			}
			if err := strictAvailabilityValidateDocument(stored, 1); err != nil {
				t.Errorf("%s stored object: %v", label, err)
				return err
			}
			if err := strictAvailabilityRangeValidateZones(stored); err != nil {
				t.Errorf("%s stored timezone: %v", label, err)
				return err
			}
		}
		for _, query := range profile.queries {
			if err := strictAvailabilityReport(ctx, t, calendar, query.start, query.end, "19g.9b "+profile.name+" "+query.name, query.want); err != nil {
				return err
			}
		}
	}
	return nil
}
