package groups

import (
	"context"
	"fmt"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictAvailabilityPriorityDayStart   = "20260202T000000Z"
	strictAvailabilityPriorityDayEnd     = "20260203T000000Z"
	strictAvailabilityPriorityOrderSlots = "TTTBBBBBBFFF"
)

type strictAvailabilityPriorityFixture struct {
	name      string
	priority  string
	busyType  string
	start     string
	end       string
	available [][2]string
}

type strictAvailabilityPriorityProfile struct {
	name       string
	components []strictAvailabilityPriorityFixture
	slots      string
}

func strictAvailabilityPriorityPair(name, lowerPriority, higherPriority string) strictAvailabilityPriorityProfile {
	return strictAvailabilityPriorityProfile{
		name: name,
		components: []strictAvailabilityPriorityFixture{
			{name: "higher", priority: higherPriority, busyType: "BUSY", start: "20260202T060000Z", end: "20260202T180000Z"},
			{name: "lower", priority: lowerPriority, busyType: "BUSY-TENTATIVE", start: strictAvailabilityPriorityDayStart, end: "20260202T120000Z"},
		},
		slots: strictAvailabilityPriorityOrderSlots,
	}
}

func strictAvailabilityPriorityTie(name, priority, firstType, secondType string) strictAvailabilityPriorityProfile {
	slots := "BBBBBBBBBBBB"
	if firstType == "BUSY-UNAVAILABLE" {
		slots = "UUUUUUUUUUUU"
	}
	return strictAvailabilityPriorityProfile{
		name: name,
		components: []strictAvailabilityPriorityFixture{
			{name: "first", priority: priority, busyType: firstType, start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
			{name: "second", priority: priority, busyType: secondType, start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
		},
		slots: slots,
	}
}

func strictAvailabilityPriorityProfiles() []strictAvailabilityPriorityProfile {
	profiles := []strictAvailabilityPriorityProfile{
		strictAvailabilityPriorityPair("order-absent-nine", "", "9"),
	}
	levels := []struct {
		name  string
		value string
	}{
		{name: "zero", value: "0"},
		{name: "nine", value: "9"},
		{name: "eight", value: "8"},
		{name: "seven", value: "7"},
		{name: "six", value: "6"},
		{name: "five", value: "5"},
		{name: "four", value: "4"},
		{name: "three", value: "3"},
		{name: "two", value: "2"},
		{name: "one", value: "1"},
	}
	for index := 0; index+1 < len(levels); index++ {
		profiles = append(profiles, strictAvailabilityPriorityPair("order-"+levels[index].name+"-"+levels[index+1].name, levels[index].value, levels[index+1].value))
	}
	profiles = append(profiles,
		strictAvailabilityPriorityTie("tie-busy-over-unavailable", "5", "BUSY", "BUSY-UNAVAILABLE"),
		strictAvailabilityPriorityTie("tie-unavailable-over-tentative", "5", "BUSY-UNAVAILABLE", "BUSY-TENTATIVE"),
		strictAvailabilityPriorityTie("tie-busy-over-tentative", "5", "BUSY", "BUSY-TENTATIVE"),
		strictAvailabilityPriorityProfile{
			name: "tie-default-unavailable",
			components: []strictAvailabilityPriorityFixture{
				{name: "first", priority: "5", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
				{name: "second", priority: "5", busyType: "BUSY-TENTATIVE", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
			},
			slots: "UUUUUUUUUUUU",
		},
		strictAvailabilityPriorityProfile{
			name: "tie-absent-zero",
			components: []strictAvailabilityPriorityFixture{
				{name: "first", busyType: "BUSY", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
				{name: "second", priority: "0", busyType: "BUSY-UNAVAILABLE", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
			},
			slots: "BBBBBBBBBBBB",
		},
		strictAvailabilityPriorityProfile{
			name: "complete-override",
			components: []strictAvailabilityPriorityFixture{
				{name: "higher", priority: "1", busyType: "BUSY", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd},
				{name: "lower", priority: "0", busyType: "BUSY-TENTATIVE", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd, available: [][2]string{{strictAvailabilityPriorityDayStart, strictAvailabilityPriorityDayEnd}}},
			},
			slots: "BBBBBBBBBBBB",
		},
		strictAvailabilityPriorityProfile{
			name: "complete-override-available",
			components: []strictAvailabilityPriorityFixture{
				{name: "higher", priority: "1", busyType: "BUSY-UNAVAILABLE", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd, available: [][2]string{{"20260202T060000Z", "20260202T120000Z"}}},
				{name: "lower", priority: "0", busyType: "BUSY-TENTATIVE", start: strictAvailabilityPriorityDayStart, end: strictAvailabilityPriorityDayEnd, available: [][2]string{{strictAvailabilityPriorityDayStart, "20260202T060000Z"}, {"20260202T120000Z", "20260202T180000Z"}}},
			},
			slots: "UUUFFFUUUUUU",
		},
	)
	return profiles
}

func strictAvailabilityPriorityDocument(uid string, fixture strictAvailabilityPriorityFixture) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VAVAILABILITY", "UID:" + uid, "DTSTAMP:20260101T000000Z"}
	if fixture.priority != "" {
		lines = append(lines, "PRIORITY:"+fixture.priority)
	}
	if fixture.busyType != "" {
		lines = append(lines, "BUSYTYPE:"+fixture.busyType)
	}
	if fixture.start != "" {
		lines = append(lines, "DTSTART:"+fixture.start)
	}
	if fixture.end != "" {
		lines = append(lines, "DTEND:"+fixture.end)
	}
	for index, interval := range fixture.available {
		lines = append(lines,
			"BEGIN:AVAILABLE",
			fmt.Sprintf("UID:%s-available-%d", uid, index),
			"DTSTAMP:20260101T000000Z",
			"DTSTART:"+interval[0],
			"DTEND:"+interval[1],
			"END:AVAILABLE",
		)
	}
	lines = append(lines, "END:VAVAILABILITY", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictAvailabilityPrioritySlots(slots string) []strictAvailabilityPeriod {
	if len(slots) != 12 {
		panic(fmt.Sprintf("availability priority slot count = %d, want 12", len(slots)))
	}
	dayStart := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	var periods []strictAvailabilityPeriod
	for index := 0; index < len(slots); index++ {
		kind := ""
		switch slots[index] {
		case 'F':
			continue
		case 'B':
			kind = "BUSY"
		case 'U':
			kind = "BUSY-UNAVAILABLE"
		case 'T':
			kind = "BUSY-TENTATIVE"
		default:
			panic(fmt.Sprintf("unknown availability priority slot %q", slots[index]))
		}
		start := dayStart.Add(time.Duration(index*2) * time.Hour)
		end := start.Add(2 * time.Hour)
		if len(periods) != 0 && periods[len(periods)-1].kind == kind && periods[len(periods)-1].end.Equal(start) {
			periods[len(periods)-1].end = end
			continue
		}
		periods = append(periods, strictAvailabilityPeriod{start: start, end: end, kind: kind})
	}
	return periods
}

func strictAvailabilityPriorityRun(ctx context.Context, t *harness.T) error {
	for _, profile := range strictAvailabilityPriorityProfiles() {
		calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-priority-"+profile.name)
		if err != nil {
			return err
		}
		for _, fixture := range profile.components {
			uid := fmt.Sprintf("availability-priority-%x-%s@caldavtest.local", t.Fixtures.RNG().Uint64(), fixture.name)
			body := strictAvailabilityPriorityDocument(uid, fixture)
			object := calendar + "/" + fixture.name + ".ics"
			label := "19g.9a " + profile.name + " " + fixture.name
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
		}
		if err := strictAvailabilityReport(ctx, t, calendar, strictAvailabilityPriorityDayStart, strictAvailabilityPriorityDayEnd, "19g.9a "+profile.name, strictAvailabilityPrioritySlots(profile.slots)); err != nil {
			return err
		}
	}
	return nil
}
