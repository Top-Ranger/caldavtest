package groups

import (
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictTimeRangeLimitExpectation struct {
	suffix       string
	component    string
	uid          string
	recurrenceID string
	rangeValue   string
	recurring    bool
}

type strictTimeRangeExpansionExpectation struct {
	suffix     string
	components []strictTimeRangeExpandedComponent
}

func strictTimeRangeRecurrenceID(value time.Time, variant, rangeValue string) string {
	name := "RECURRENCE-ID"
	if rangeValue != "" {
		name += ";RANGE=" + rangeValue
	}
	return strictTimeRangeProperty(name, value, variant)
}

func strictTimeRangeRecurrenceResources(component, uid, variant string, master, override []string) []strictTimeRangeResource {
	return []strictTimeRangeResource{
		{suffix: "master", body: strictTimeRangeDocument(component, uid, variant, master)},
		{suffix: "override", body: strictTimeRangeDocument(component, uid, variant, override)},
	}
}

func strictTimeRangeExpansionVerifier(want func(string, string) []strictTimeRangeExpansionExpectation) func(*harness.T, string, map[string]*strictXMLNode, *strictTimeRangeFixture) {
	return func(t *harness.T, label string, responses map[string]*strictXMLNode, fixture *strictTimeRangeFixture) {
		for _, variant := range fixture.variants {
			uid := fixture.uids[strictTimeRangeKey(variant, "master")]
			for _, expected := range want(variant, uid) {
				key := strictTimeRangeKey(variant, expected.suffix)
				path := fixture.paths[key]
				strictTimeRangeRequireData(t, label+" "+key, responses, path, func(t *harness.T, dataLabel, data string) {
					strictTimeRangeExpectExpanded(t, dataLabel, data, expected.components)
				})
			}
		}
	}
}

func strictTimeRangeLimitVerifier(want func(string, string) []strictTimeRangeLimitExpectation) func(*harness.T, string, map[string]*strictXMLNode, *strictTimeRangeFixture) {
	return func(t *harness.T, label string, responses map[string]*strictXMLNode, fixture *strictTimeRangeFixture) {
		for _, variant := range fixture.variants {
			uid := fixture.uids[strictTimeRangeKey(variant, "master")]
			for _, expected := range want(variant, uid) {
				key := strictTimeRangeKey(variant, expected.suffix)
				path := fixture.paths[key]
				strictTimeRangeRequireData(t, label+" "+key, responses, path, func(t *harness.T, dataLabel, data string) {
					lines := ical.Unfold(data)
					var targets []strictAllowedChangeFrame
					for _, frame := range strictAllowedChangeFrames(lines) {
						switch frame.name {
						case "VCALENDAR", "VTIMEZONE", "STANDARD", "DAYLIGHT":
							continue
						}
						if frame.name != expected.component {
							t.Errorf("%s: unexpected component %s", dataLabel, frame.name)
							continue
						}
						targets = append(targets, frame)
					}
					if len(targets) != 1 {
						t.Errorf("%s: %s component count = %d, want one", dataLabel, expected.component, len(targets))
						return
					}
					frame := targets[0]
					uid, _, found := strictTimeRangeFrameProperty(lines, frame, "UID")
					if !found || uid != expected.uid {
						t.Errorf("%s: UID = %q, want %q", dataLabel, uid, expected.uid)
					}
					recurrenceID, parameters, found := strictTimeRangeFrameProperty(lines, frame, "RECURRENCE-ID")
					if recurrenceID != expected.recurrenceID || found != (expected.recurrenceID != "") {
						t.Errorf("%s: RECURRENCE-ID = %q, want %q", dataLabel, recurrenceID, expected.recurrenceID)
					}
					if rangeValue := parameters["RANGE"]; rangeValue != expected.rangeValue {
						t.Errorf("%s: RECURRENCE-ID RANGE = %q, want %q", dataLabel, rangeValue, expected.rangeValue)
					}
					_, _, rule := strictTimeRangeFrameProperty(lines, frame, "RRULE")
					if rule != expected.recurring {
						t.Errorf("%s: RRULE presence = %t, want %t", dataLabel, rule, expected.recurring)
					}
				})
			}
		}
	}
}

func strictTimeRangeEventRecurrence(uid, variant string) []strictTimeRangeResource {
	start := strictTimeRangeAt(1, 9, 0)
	end := strictTimeRangeAt(1, 10, 0)
	original := strictTimeRangeAt(2, 9, 0)
	excluded := strictTimeRangeAt(3, 9, 0)
	moved := strictTimeRangeAt(5, 12, 0)
	movedEnd := strictTimeRangeAt(5, 13, 0)
	return strictTimeRangeRecurrenceResources("VEVENT", uid, variant,
		[]string{
			strictTimeRangeProperty("DTSTART", start, variant),
			strictTimeRangeProperty("DTEND", end, variant),
			"RRULE:FREQ=DAILY;COUNT=4",
			strictTimeRangeProperty("EXDATE", excluded, variant),
			"SUMMARY:Recurrence master",
		},
		[]string{
			strictTimeRangeRecurrenceID(original, variant, ""),
			strictTimeRangeProperty("DTSTART", moved, variant),
			strictTimeRangeProperty("DTEND", movedEnd, variant),
			"SUMMARY:Moved override",
		})
}

func strictTimeRangeEventRecurrenceOracle(rangeStart, rangeEnd time.Time) []string {
	instances := []struct {
		suffix     string
		start, end time.Time
	}{
		{suffix: "master", start: strictTimeRangeAt(1, 9, 0), end: strictTimeRangeAt(1, 10, 0)},
		{suffix: "master", start: strictTimeRangeAt(4, 9, 0), end: strictTimeRangeAt(4, 10, 0)},
		{suffix: "override", start: strictTimeRangeAt(5, 12, 0), end: strictTimeRangeAt(5, 13, 0)},
	}
	var matches []string
	for _, instance := range instances {
		if strictTimeRangePeriodMatch(instance.start, instance.end, rangeStart, rangeEnd) && !strictTimeRangeContains(matches, instance.suffix) {
			matches = append(matches, instance.suffix)
		}
	}
	return matches
}

func strictTimeRangeEventEndOracle(rangeStart, rangeEnd time.Time) []string {
	instances := []struct {
		suffix string
		end    time.Time
	}{
		{suffix: "master", end: strictTimeRangeAt(1, 10, 0)},
		{suffix: "master", end: strictTimeRangeAt(4, 10, 0)},
		{suffix: "override", end: strictTimeRangeAt(5, 13, 0)},
	}
	var matches []string
	for _, instance := range instances {
		if !instance.end.Before(rangeStart) && instance.end.Before(rangeEnd) && !strictTimeRangeContains(matches, instance.suffix) {
			matches = append(matches, instance.suffix)
		}
	}
	return matches
}

func strictTimeRangeEventExpansion(uid string, ordinaryOnly, movedOnly bool) []strictTimeRangeExpansionExpectation {
	initial := strictTimeRangeExpandedComponent{component: "VEVENT", uid: uid, start: strictTimeRangeAt(1, 9, 0).Format("20060102T150405Z"), end: strictTimeRangeAt(1, 10, 0).Format("20060102T150405Z"), summary: "Recurrence master"}
	ordinary := strictTimeRangeExpandedComponent{component: "VEVENT", uid: uid, recurrenceID: strictTimeRangeAt(4, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(4, 9, 0).Format("20060102T150405Z"), end: strictTimeRangeAt(4, 10, 0).Format("20060102T150405Z"), summary: "Recurrence master"}
	moved := strictTimeRangeExpandedComponent{component: "VEVENT", uid: uid, recurrenceID: strictTimeRangeAt(2, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(5, 12, 0).Format("20060102T150405Z"), end: strictTimeRangeAt(5, 13, 0).Format("20060102T150405Z"), summary: "Moved override"}
	if ordinaryOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "master", components: []strictTimeRangeExpandedComponent{ordinary}}}
	}
	if movedOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}}}
	}
	return []strictTimeRangeExpansionExpectation{
		{suffix: "master", components: []strictTimeRangeExpandedComponent{initial, ordinary}},
		{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}},
	}
}

func strictTimeRangeEventLimit(uid, variant string, includeOverride bool, rangeValue string) []strictTimeRangeLimitExpectation {
	want := []strictTimeRangeLimitExpectation{{suffix: "master", component: "VEVENT", uid: uid, recurring: true}}
	if includeOverride {
		want = append(want, strictTimeRangeLimitExpectation{suffix: "override", component: "VEVENT", uid: uid, recurrenceID: strictTimeRangeValue(strictTimeRangeAt(2, 9, 0), variant), rangeValue: rangeValue})
	}
	return want
}

func strictTimeRangeEventRecurrenceSpecs() []*strictTimeRangeSpec {
	empty := []string{}
	master := []string{"master"}
	override := []string{"override"}
	both := []string{"master", "override"}
	component := &strictTimeRangeSpec{
		name: "vevent-recurrence", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeEventRecurrence,
		oracle:    strictTimeRangeEventRecurrenceOracle,
		probes: []strictTimeRangeProbe{
			strictTimeRangeHrefZoneProbe("initial", strictTimeRangeAt(1, 9, 0), strictTimeRangeAt(1, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("original-override", strictTimeRangeAt(2, 9, 0), strictTimeRangeAt(2, 10, 0), empty, empty, empty),
			strictTimeRangeHrefProbe("excluded", strictTimeRangeAt(3, 9, 0), strictTimeRangeAt(3, 10, 0), empty...),
			strictTimeRangeHrefZoneProbe("ordinary", strictTimeRangeAt(4, 9, 0), strictTimeRangeAt(4, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("moved", strictTimeRangeAt(5, 12, 0), strictTimeRangeAt(5, 13, 0), override, empty, empty),
		},
	}
	component.data = []strictTimeRangeDataProbe{
		{name: "expand-all", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(1, 0, 0), end: strictTimeRangeAt(6, 0, 0), want: both, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeEventExpansion(uid, false, false)
		})},
		{name: "expand-original", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(2, 9, 0), end: strictTimeRangeAt(2, 10, 0), bounded: true, want: empty},
		{name: "expand-ordinary", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(4, 9, 0), end: strictTimeRangeAt(4, 10, 0), bounded: true, want: master, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeEventExpansion(uid, true, false)
		})},
		{name: "expand-moved", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(5, 12, 0), end: strictTimeRangeAt(5, 13, 0), bounded: true, want: override, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeEventExpansion(uid, false, true)
		})},
		{name: "limit-original", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(2, 9, 0), end: strictTimeRangeAt(2, 10, 0), want: both, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			return strictTimeRangeEventLimit(uid, variant, true, "")
		})},
		{name: "limit-current", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(5, 12, 0), end: strictTimeRangeAt(5, 13, 0), want: both, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			return strictTimeRangeEventLimit(uid, variant, true, "")
		})},
		{name: "limit-ordinary", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(4, 9, 0), end: strictTimeRangeAt(4, 10, 0), want: master, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			return strictTimeRangeEventLimit(uid, variant, false, "")
		})},
		{name: "limit-outside", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(10, 9, 0), end: strictTimeRangeAt(10, 10, 0), want: master, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			return strictTimeRangeEventLimit(uid, variant, false, "")
		})},
	}
	effectiveEnd := &strictTimeRangeSpec{
		name: "vevent-recurrence-effective-end", component: "VEVENT", property: "DTEND", kind: strictTimeRangePropertyFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeEventRecurrence,
		oracle:    strictTimeRangeEventEndOracle,
		probes: []strictTimeRangeProbe{
			strictTimeRangeHrefZoneProbe("initial-end", strictTimeRangeAt(1, 10, 0), strictTimeRangeAt(1, 11, 0), master, empty, empty),
			strictTimeRangeHrefProbe("original-end", strictTimeRangeAt(2, 10, 0), strictTimeRangeAt(2, 11, 0), empty...),
			strictTimeRangeHrefProbe("excluded-end", strictTimeRangeAt(3, 10, 0), strictTimeRangeAt(3, 11, 0), empty...),
			strictTimeRangeHrefZoneProbe("ordinary-end", strictTimeRangeAt(4, 10, 0), strictTimeRangeAt(4, 11, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("moved-end", strictTimeRangeAt(5, 13, 0), strictTimeRangeAt(5, 14, 0), override, empty, empty),
		},
	}
	return []*strictTimeRangeSpec{component, effectiveEnd}
}

func strictTimeRangeTodoRecurrence(uid, variant string) []strictTimeRangeResource {
	start := strictTimeRangeAt(1, 9, 0)
	original := strictTimeRangeAt(2, 9, 0)
	moved := strictTimeRangeAt(4, 12, 0)
	return strictTimeRangeRecurrenceResources("VTODO", uid, variant,
		[]string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT2H", "RRULE:FREQ=DAILY;COUNT=3", "SUMMARY:Todo recurrence master"},
		[]string{strictTimeRangeRecurrenceID(original, variant, ""), strictTimeRangeProperty("DTSTART", moved, variant), "DURATION:PT1H", "SUMMARY:Todo moved override"})
}

func strictTimeRangeTodoRecurrenceOracle(rangeStart, rangeEnd time.Time) []string {
	instances := []struct {
		suffix     string
		start, end time.Time
	}{
		{suffix: "master", start: strictTimeRangeAt(1, 9, 0), end: strictTimeRangeAt(1, 11, 0)},
		{suffix: "master", start: strictTimeRangeAt(3, 9, 0), end: strictTimeRangeAt(3, 11, 0)},
		{suffix: "override", start: strictTimeRangeAt(4, 12, 0), end: strictTimeRangeAt(4, 13, 0)},
	}
	var matches []string
	for _, instance := range instances {
		if !rangeStart.After(instance.end) && rangeEnd.After(instance.start) && !strictTimeRangeContains(matches, instance.suffix) {
			matches = append(matches, instance.suffix)
		}
	}
	return matches
}

func strictTimeRangeTodoDueOracle(rangeStart, rangeEnd time.Time) []string {
	instances := []struct {
		suffix string
		due    time.Time
	}{
		{suffix: "master", due: strictTimeRangeAt(1, 11, 0)},
		{suffix: "master", due: strictTimeRangeAt(3, 11, 0)},
		{suffix: "override", due: strictTimeRangeAt(4, 13, 0)},
	}
	var matches []string
	for _, instance := range instances {
		if !instance.due.Before(rangeStart) && instance.due.Before(rangeEnd) && !strictTimeRangeContains(matches, instance.suffix) {
			matches = append(matches, instance.suffix)
		}
	}
	return matches
}

func strictTimeRangeTodoExpansion(uid string, ordinaryOnly, movedOnly bool) []strictTimeRangeExpansionExpectation {
	initial := strictTimeRangeExpandedComponent{component: "VTODO", uid: uid, start: strictTimeRangeAt(1, 9, 0).Format("20060102T150405Z"), due: strictTimeRangeAt(1, 11, 0).Format("20060102T150405Z"), summary: "Todo recurrence master"}
	ordinary := strictTimeRangeExpandedComponent{component: "VTODO", uid: uid, recurrenceID: strictTimeRangeAt(3, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(3, 9, 0).Format("20060102T150405Z"), due: strictTimeRangeAt(3, 11, 0).Format("20060102T150405Z"), summary: "Todo recurrence master"}
	moved := strictTimeRangeExpandedComponent{component: "VTODO", uid: uid, recurrenceID: strictTimeRangeAt(2, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(4, 12, 0).Format("20060102T150405Z"), due: strictTimeRangeAt(4, 13, 0).Format("20060102T150405Z"), summary: "Todo moved override"}
	if ordinaryOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "master", components: []strictTimeRangeExpandedComponent{ordinary}}}
	}
	if movedOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}}}
	}
	return []strictTimeRangeExpansionExpectation{
		{suffix: "master", components: []strictTimeRangeExpandedComponent{initial, ordinary}},
		{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}},
	}
}

func strictTimeRangeTodoRecurrenceSpecs() []*strictTimeRangeSpec {
	empty := []string{}
	master := []string{"master"}
	override := []string{"override"}
	both := []string{"master", "override"}
	component := &strictTimeRangeSpec{
		name: "vtodo-recurrence", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeTodoRecurrence,
		oracle:    strictTimeRangeTodoRecurrenceOracle,
		probes: []strictTimeRangeProbe{
			strictTimeRangeHrefZoneProbe("initial", strictTimeRangeAt(1, 9, 0), strictTimeRangeAt(1, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("original-override", strictTimeRangeAt(2, 9, 0), strictTimeRangeAt(2, 10, 0), empty, empty, empty),
			strictTimeRangeHrefZoneProbe("ordinary", strictTimeRangeAt(3, 9, 0), strictTimeRangeAt(3, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("moved", strictTimeRangeAt(4, 12, 0), strictTimeRangeAt(4, 13, 0), override, empty, empty),
			strictTimeRangeHrefProbe("start-at-effective-due", strictTimeRangeAt(1, 11, 0), strictTimeRangeAt(1, 12, 0), master...),
		},
	}
	component.data = []strictTimeRangeDataProbe{
		{name: "expand-all", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(1, 0, 0), end: strictTimeRangeAt(5, 0, 0), want: both, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeTodoExpansion(uid, false, false)
		})},
		{name: "expand-original", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(2, 9, 0), end: strictTimeRangeAt(2, 10, 0), bounded: true, want: empty},
		{name: "expand-ordinary", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(3, 9, 0), end: strictTimeRangeAt(3, 10, 0), bounded: true, want: master, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeTodoExpansion(uid, true, false)
		})},
		{name: "expand-moved", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(4, 12, 0), end: strictTimeRangeAt(4, 13, 0), bounded: true, want: override, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeTodoExpansion(uid, false, true)
		})},
	}
	effectiveDue := &strictTimeRangeSpec{
		name: "vtodo-recurrence-effective-due", component: "VTODO", property: "DUE", kind: strictTimeRangePropertyFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeTodoRecurrence,
		oracle:    strictTimeRangeTodoDueOracle,
		probes: []strictTimeRangeProbe{
			strictTimeRangeHrefZoneProbe("initial-due", strictTimeRangeAt(1, 11, 0), strictTimeRangeAt(1, 12, 0), master, empty, empty),
			strictTimeRangeHrefProbe("original-due", strictTimeRangeAt(2, 11, 0), strictTimeRangeAt(2, 12, 0), empty...),
			strictTimeRangeHrefZoneProbe("ordinary-due", strictTimeRangeAt(3, 11, 0), strictTimeRangeAt(3, 12, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("moved-due", strictTimeRangeAt(4, 13, 0), strictTimeRangeAt(4, 14, 0), override, empty, empty),
		},
	}
	return []*strictTimeRangeSpec{component, effectiveDue}
}

func strictTimeRangeJournalRecurrence(uid, variant string) []strictTimeRangeResource {
	start := strictTimeRangeAt(1, 9, 0)
	original := strictTimeRangeAt(2, 9, 0)
	moved := strictTimeRangeAt(4, 12, 0)
	return strictTimeRangeRecurrenceResources("VJOURNAL", uid, variant,
		[]string{strictTimeRangeProperty("DTSTART", start, variant), "RRULE:FREQ=DAILY;COUNT=3", "SUMMARY:Journal recurrence master"},
		[]string{strictTimeRangeRecurrenceID(original, variant, ""), strictTimeRangeProperty("DTSTART", moved, variant), "SUMMARY:Journal moved override"})
}

func strictTimeRangeJournalRecurrenceOracle(rangeStart, rangeEnd time.Time) []string {
	instances := []struct {
		suffix string
		start  time.Time
	}{
		{suffix: "master", start: strictTimeRangeAt(1, 9, 0)},
		{suffix: "master", start: strictTimeRangeAt(3, 9, 0)},
		{suffix: "override", start: strictTimeRangeAt(4, 12, 0)},
	}
	var matches []string
	for _, instance := range instances {
		if !instance.start.Before(rangeStart) && instance.start.Before(rangeEnd) && !strictTimeRangeContains(matches, instance.suffix) {
			matches = append(matches, instance.suffix)
		}
	}
	return matches
}

func strictTimeRangeJournalExpansion(uid string, ordinaryOnly, movedOnly bool) []strictTimeRangeExpansionExpectation {
	initial := strictTimeRangeExpandedComponent{component: "VJOURNAL", uid: uid, start: strictTimeRangeAt(1, 9, 0).Format("20060102T150405Z"), summary: "Journal recurrence master"}
	ordinary := strictTimeRangeExpandedComponent{component: "VJOURNAL", uid: uid, recurrenceID: strictTimeRangeAt(3, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(3, 9, 0).Format("20060102T150405Z"), summary: "Journal recurrence master"}
	moved := strictTimeRangeExpandedComponent{component: "VJOURNAL", uid: uid, recurrenceID: strictTimeRangeAt(2, 9, 0).Format("20060102T150405Z"), start: strictTimeRangeAt(4, 12, 0).Format("20060102T150405Z"), summary: "Journal moved override"}
	if ordinaryOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "master", components: []strictTimeRangeExpandedComponent{ordinary}}}
	}
	if movedOnly {
		return []strictTimeRangeExpansionExpectation{{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}}}
	}
	return []strictTimeRangeExpansionExpectation{
		{suffix: "master", components: []strictTimeRangeExpandedComponent{initial, ordinary}},
		{suffix: "override", components: []strictTimeRangeExpandedComponent{moved}},
	}
}

func strictTimeRangeJournalRecurrenceSpec() *strictTimeRangeSpec {
	empty := []string{}
	master := []string{"master"}
	override := []string{"override"}
	both := []string{"master", "override"}
	spec := &strictTimeRangeSpec{
		name: "vjournal-recurrence", component: "VJOURNAL", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeJournalRecurrence,
		oracle:    strictTimeRangeJournalRecurrenceOracle,
		probes: []strictTimeRangeProbe{
			strictTimeRangeHrefZoneProbe("initial", strictTimeRangeAt(1, 9, 0), strictTimeRangeAt(1, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("original-override", strictTimeRangeAt(2, 9, 0), strictTimeRangeAt(2, 10, 0), empty, empty, empty),
			strictTimeRangeHrefZoneProbe("ordinary", strictTimeRangeAt(3, 9, 0), strictTimeRangeAt(3, 10, 0), master, empty, empty),
			strictTimeRangeHrefZoneProbe("moved", strictTimeRangeAt(4, 12, 0), strictTimeRangeAt(4, 13, 0), override, empty, empty),
		},
	}
	spec.data = []strictTimeRangeDataProbe{
		{name: "expand-all", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(1, 0, 0), end: strictTimeRangeAt(5, 0, 0), want: both, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeJournalExpansion(uid, false, false)
		})},
		{name: "expand-original", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(2, 9, 0), end: strictTimeRangeAt(2, 10, 0), bounded: true, want: empty},
		{name: "expand-ordinary", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(3, 9, 0), end: strictTimeRangeAt(3, 10, 0), bounded: true, want: master, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeJournalExpansion(uid, true, false)
		})},
		{name: "expand-moved", kind: strictTimeRangeExpandData, start: strictTimeRangeAt(4, 12, 0), end: strictTimeRangeAt(4, 13, 0), bounded: true, want: override, verify: strictTimeRangeExpansionVerifier(func(variant, uid string) []strictTimeRangeExpansionExpectation {
			return strictTimeRangeJournalExpansion(uid, false, true)
		})},
	}
	return spec
}

func strictTimeRangeRangeRecurrence(uid, variant string) []strictTimeRangeResource {
	start := strictTimeRangeAt(1, 9, 0)
	end := strictTimeRangeAt(1, 10, 0)
	original := strictTimeRangeAt(2, 9, 0)
	moved := strictTimeRangeAt(5, 12, 0)
	movedEnd := strictTimeRangeAt(5, 13, 0)
	return strictTimeRangeRecurrenceResources("VEVENT", uid, variant,
		[]string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DTEND", end, variant), "RRULE:FREQ=DAILY;COUNT=4", "SUMMARY:Range recurrence master"},
		[]string{strictTimeRangeRecurrenceID(original, variant, "THISANDFUTURE"), strictTimeRangeProperty("DTSTART", moved, variant), strictTimeRangeProperty("DTEND", movedEnd, variant), "SUMMARY:Range moved override"})
}

func strictTimeRangeRangeRecurrenceSpec() *strictTimeRangeSpec {
	master := []string{"master"}
	both := []string{"master", "override"}
	spec := &strictTimeRangeSpec{
		name: "vevent-recurrence-thisandfuture", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
		resources: strictTimeRangeRangeRecurrence,
		oracle:    func(rangeStart, rangeEnd time.Time) []string { return nil },
	}
	spec.data = []strictTimeRangeDataProbe{
		{name: "limit-before-range", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(1, 9, 0), end: strictTimeRangeAt(1, 10, 0), want: master, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			want := strictTimeRangeEventLimit(uid, variant, false, "")
			want[0].recurring = true
			return want
		})},
		{name: "limit-later-original", kind: strictTimeRangeLimitData, start: strictTimeRangeAt(4, 9, 0), end: strictTimeRangeAt(4, 10, 0), want: both, verify: strictTimeRangeLimitVerifier(func(variant, uid string) []strictTimeRangeLimitExpectation {
			return strictTimeRangeEventLimit(uid, variant, true, "THISANDFUTURE")
		})},
	}
	return spec
}

func strictTimeRangeContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func strictTimeRangeRecurrenceSpecs() []*strictTimeRangeSpec {
	specs := strictTimeRangeEventRecurrenceSpecs()
	specs = append(specs, strictTimeRangeTodoRecurrenceSpecs()...)
	specs = append(specs, strictTimeRangeJournalRecurrenceSpec())
	specs = append(specs, strictTimeRangeRangeRecurrenceSpec())
	return specs
}
