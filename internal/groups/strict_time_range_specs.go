package groups

import (
	"strings"
	"time"
)

func strictTimeRangeIntervalProbes(start, end time.Time, startAtEnd, endAtStart, shifted bool) []strictTimeRangeProbe {
	return []strictTimeRangeProbe{
		strictTimeRangeZoneProbe("start-at-start", start, start.Add(time.Hour), true, false, shifted),
		strictTimeRangeProbeAt("end-at-start", start.Add(-time.Hour), start, endAtStart),
		strictTimeRangeProbeAt("start-at-end", end, end.Add(time.Hour), startAtEnd),
		strictTimeRangeProbeAt("outside-after", end.Add(2*time.Hour), end.Add(3*time.Hour), false),
	}
}

func strictTimeRangeInstantProbes(value time.Time, startInclusive, endInclusive bool) []strictTimeRangeProbe {
	return []strictTimeRangeProbe{
		strictTimeRangeZoneProbe("start-at-value", value, value.Add(time.Hour), startInclusive, false, false),
		strictTimeRangeProbeAt("end-at-value", value.Add(-time.Hour), value, endInclusive),
		strictTimeRangeProbeAt("outside-after", value.Add(2*time.Hour), value.Add(3*time.Hour), false),
		strictTimeRangeProbeAt("outside-before", value.Add(-3*time.Hour), value.Add(-2*time.Hour), false),
	}
}

func strictTimeRangeFalseProbes(value time.Time) []strictTimeRangeProbe {
	return []strictTimeRangeProbe{
		strictTimeRangeZoneProbe("arbitrary-range", value, value.Add(time.Hour), false, false, false),
		strictTimeRangeProbeAt("another-range", value.Add(24*time.Hour), value.Add(25*time.Hour), false),
	}
}

func strictTimeRangeEventSpecs() []*strictTimeRangeSpec {
	start := strictTimeRangeAt(1, 9, 0)
	end := strictTimeRangeAt(1, 10, 0)
	durationEnd := start.Add(2 * time.Hour)
	dateStart := strictTimeRangeAt(3, 0, 0).Add(-2 * time.Hour)
	return []*strictTimeRangeSpec{
		{
			name: "vevent-dtend", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DTEND", end, variant), "SUMMARY:DTEND"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return strictTimeRangePeriodMatch(start, end, rangeStart, rangeEnd)
			},
			probes: strictTimeRangeIntervalProbes(start, end, false, false, false),
		},
		{
			name: "vevent-duration", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT2H", "SUMMARY:DURATION"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return strictTimeRangePeriodMatch(start, durationEnd, rangeStart, rangeEnd)
			},
			probes: strictTimeRangeIntervalProbes(start, durationEnd, false, false, false),
		},
		{
			name: "vevent-zero-duration", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants, adaptive: true,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT0S", "SUMMARY:Zero DURATION"})
			},
			match:  strictTimeRangeInstant(start),
			probes: strictTimeRangeInstantProbes(start, true, false),
		},
		{
			name: "vevent-date-time-no-end", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "SUMMARY:DATE-TIME without end"})
			},
			match:  strictTimeRangeInstant(start),
			probes: strictTimeRangeInstantProbes(start, true, false),
		},
		{
			name: "vevent-date-no-end", component: "VEVENT", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeDateVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", dateStart, variant), "SUMMARY:DATE without end"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return rangeStart.Before(dateStart.Add(24*time.Hour)) && rangeEnd.After(dateStart)
			},
			probes: strictTimeRangeIntervalProbes(dateStart, dateStart.Add(24*time.Hour), false, false, true),
		},
	}
}

func strictTimeRangeTodoSpecs() []*strictTimeRangeSpec {
	start := strictTimeRangeAt(5, 9, 0)
	due := strictTimeRangeAt(5, 11, 0)
	durationDue := start.Add(2 * time.Hour)
	completed := strictTimeRangeAt(7, 12, 0)
	created := strictTimeRangeAt(7, 10, 0)
	onlyCompleted := strictTimeRangeAt(8, 12, 0)
	onlyCreated := strictTimeRangeAt(9, 10, 0)
	dueOnly := strictTimeRangeAt(10, 11, 0)
	return []*strictTimeRangeSpec{
		{
			name: "vtodo-start-duration", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT2H", "SUMMARY:START+DURATION"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return !rangeStart.After(durationDue) && (rangeEnd.After(start) || !rangeEnd.Before(durationDue))
			},
			probes: append(strictTimeRangeIntervalProbes(start, durationDue, true, false, false), strictTimeRangeProbeAt("end-at-duration", start, durationDue, true)),
		},
		{
			name: "vtodo-start-due", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DUE", due, variant), "SUMMARY:START+DUE"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return (rangeStart.Before(due) || !rangeStart.After(start)) && (rangeEnd.After(start) || !rangeEnd.Before(due))
			},
			probes: append(strictTimeRangeIntervalProbes(start, due, false, false, false), strictTimeRangeProbeAt("end-at-due", start, due, true)),
		},
		{
			name: "vtodo-start-only", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "SUMMARY:START only"})
			},
			match:  func(rangeStart, rangeEnd time.Time) bool { return !rangeStart.After(start) && rangeEnd.After(start) },
			probes: strictTimeRangeInstantProbes(start, true, false),
		},
		{
			name: "vtodo-due-only", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{strictTimeRangeProperty("DUE", dueOnly, variant), "SUMMARY:DUE only"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return rangeStart.Before(dueOnly) && !rangeEnd.Before(dueOnly)
			},
			probes: []strictTimeRangeProbe{
				strictTimeRangeZoneProbe("around-due", dueOnly.Add(-time.Hour), dueOnly.Add(time.Hour), true, false, false),
				strictTimeRangeProbeAt("start-at-due", dueOnly, dueOnly.Add(time.Hour), false),
				strictTimeRangeProbeAt("end-at-due", dueOnly.Add(-time.Hour), dueOnly, true),
				strictTimeRangeProbeAt("before-due", dueOnly.Add(-3*time.Hour), dueOnly.Add(-2*time.Hour), false),
				strictTimeRangeProbeAt("after-due", dueOnly.Add(2*time.Hour), dueOnly.Add(3*time.Hour), false),
			},
		},
		{
			name: "vtodo-completed-created", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{"COMPLETED:" + completed.Format("20060102T150405Z"), "CREATED:" + created.Format("20060102T150405Z"), "SUMMARY:COMPLETED+CREATED"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return (!rangeStart.After(created) || !rangeStart.After(completed)) && (!rangeEnd.Before(created) || !rangeEnd.Before(completed))
			},
			probes: []strictTimeRangeProbe{
				strictTimeRangeZoneProbe("start-at-completed", completed, completed.Add(time.Hour), true, false, false),
				strictTimeRangeProbeAt("between-created-completed", created.Add(time.Hour), completed.Add(-time.Hour), true),
				strictTimeRangeProbeAt("start-after-both", completed.Add(time.Hour), completed.Add(2*time.Hour), false),
				strictTimeRangeProbeAt("end-at-created", created.Add(-time.Hour), created, true),
				strictTimeRangeProbeAt("end-before-created", created.Add(-3*time.Hour), created.Add(-2*time.Hour), false),
			},
		},
		{
			name: "vtodo-completed-only", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{"COMPLETED:" + onlyCompleted.Format("20060102T150405Z"), "SUMMARY:COMPLETED only"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return !rangeStart.After(onlyCompleted) && !rangeEnd.Before(onlyCompleted)
			},
			probes: strictTimeRangeInstantProbes(onlyCompleted, true, true),
		},
		{
			name: "vtodo-created-only", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{"CREATED:" + onlyCreated.Format("20060102T150405Z"), "SUMMARY:CREATED only"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool { return rangeEnd.After(onlyCreated) },
			probes: []strictTimeRangeProbe{
				strictTimeRangeZoneProbe("around-created", onlyCreated.Add(-time.Hour), onlyCreated.Add(time.Hour), true, false, true),
				strictTimeRangeProbeAt("end-at-created", onlyCreated.Add(-time.Hour), onlyCreated, false),
				strictTimeRangeProbeAt("start-after-created", onlyCreated.Add(2*time.Hour), onlyCreated.Add(3*time.Hour), true),
				strictTimeRangeProbeAt("before-created", onlyCreated.Add(-3*time.Hour), onlyCreated.Add(-2*time.Hour), false),
			},
		},
		{
			name: "vtodo-no-temporal-properties", component: "VTODO", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VTODO", uid, variant, []string{"SUMMARY:No temporal properties"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool { return true },
			probes: []strictTimeRangeProbe{
				strictTimeRangeZoneProbe("far-past", strictTimeRangeAt(1, 0, 0), strictTimeRangeAt(1, 1, 0), true, true, true),
				strictTimeRangeProbeAt("far-future", strictTimeRangeAt(20, 0, 0), strictTimeRangeAt(20, 1, 0), true),
			},
		},
	}
}

func strictTimeRangeJournalSpecs() []*strictTimeRangeSpec {
	start := strictTimeRangeAt(12, 9, 0)
	dateStart := strictTimeRangeAt(13, 0, 0).Add(-2 * time.Hour)
	return []*strictTimeRangeSpec{
		{
			name: "vjournal-date-time", component: "VJOURNAL", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VJOURNAL", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), "SUMMARY:JOURNAL DATE-TIME"})
			},
			match:  func(rangeStart, rangeEnd time.Time) bool { return !rangeStart.After(start) && rangeEnd.After(start) },
			probes: strictTimeRangeInstantProbes(start, true, false),
		},
		{
			name: "vjournal-date", component: "VJOURNAL", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeDateVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VJOURNAL", uid, variant, []string{strictTimeRangeProperty("DTSTART", dateStart, variant), "SUMMARY:JOURNAL DATE"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return rangeStart.Before(dateStart.Add(24*time.Hour)) && rangeEnd.After(dateStart)
			},
			probes: strictTimeRangeIntervalProbes(dateStart, dateStart.Add(24*time.Hour), false, false, true),
		},
		{
			name: "vjournal-no-start", component: "VJOURNAL", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VJOURNAL", uid, variant, []string{"SUMMARY:No DTSTART"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool { return false }, probes: strictTimeRangeFalseProbes(start),
		},
	}
}

func strictTimeRangeFreeBusySpecs() []*strictTimeRangeSpec {
	start := strictTimeRangeAt(15, 9, 0)
	end := strictTimeRangeAt(15, 10, 0)
	periodStart := strictTimeRangeAt(16, 9, 0)
	periodEnd := strictTimeRangeAt(16, 10, 0)
	secondStart := strictTimeRangeAt(16, 14, 0)
	secondEnd := strictTimeRangeAt(16, 15, 0)
	return []*strictTimeRangeSpec{
		{
			name: "vfreebusy-start-end", component: "VFREEBUSY", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VFREEBUSY", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DTEND", end, variant), strictTimeRangePeriod("FREEBUSY", secondStart, secondEnd, variant), "COMMENT:DTSTART+DTEND"})
			},
			match:  func(rangeStart, rangeEnd time.Time) bool { return !rangeStart.After(end) && rangeEnd.After(start) },
			probes: append(strictTimeRangeIntervalProbes(start, end, true, false, false), strictTimeRangeProbeAt("freebusy-period-ignored", secondStart, secondEnd, false)),
		},
		{
			name: "vfreebusy-periods", component: "VFREEBUSY", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VFREEBUSY", uid, variant, []string{
					"FREEBUSY;FBTYPE=FREE:" + strictTimeRangeValue(periodStart, variant) + "/" + strictTimeRangeValue(periodEnd, variant),
					"FREEBUSY;FBTYPE=BUSY-TENTATIVE:" + strictTimeRangeValue(secondStart, variant) + "/" + strictTimeRangeValue(secondEnd, variant),
					"COMMENT:FREEBUSY periods",
				})
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				return strictTimeRangePeriodMatch(periodStart, periodEnd, rangeStart, rangeEnd) || strictTimeRangePeriodMatch(secondStart, secondEnd, rangeStart, rangeEnd)
			},
			probes: append(strictTimeRangeIntervalProbes(periodStart, periodEnd, false, false, false), strictTimeRangeProbeAt("second-period", secondStart, secondEnd, true)),
		},
		{
			name: "vfreebusy-no-periods", component: "VFREEBUSY", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VFREEBUSY", uid, variant, []string{"COMMENT:No periods"})
			},
			match: func(rangeStart, rangeEnd time.Time) bool { return false }, probes: strictTimeRangeFalseProbes(start),
		},
		{
			name: "vfreebusy-duration-ignored", component: "VFREEBUSY", kind: strictTimeRangeComponentFilter, variants: strictTimeRangeUTCVariants, adaptive: true,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument("VFREEBUSY", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DTEND", end, variant), "DURATION:PT10H", "COMMENT:Ignored DURATION"})
			},
			match:  func(rangeStart, rangeEnd time.Time) bool { return !rangeStart.After(end) && rangeEnd.After(start) },
			probes: strictTimeRangeIntervalProbes(start, end, true, false, false),
		},
	}
}

func strictTimeRangeAlarmSpecs() []*strictTimeRangeSpec {
	parentStart := strictTimeRangeAt(18, 9, 0)
	parentEnd := strictTimeRangeAt(18, 10, 0)
	absolute := strictTimeRangeAt(18, 12, 0)
	relativeStart := parentStart.Add(-15 * time.Minute)
	relativeEnd := parentEnd.Add(15 * time.Minute)
	repeatInitial := parentStart.Add(-15 * time.Minute)
	alarm := func(trigger string, repeat bool) []string {
		lines := []string{"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:Alarm", trigger}
		if repeat {
			lines = append(lines, "REPEAT:2", "DURATION:PT1H")
		}
		return append(lines, "END:VALARM")
	}
	return []*strictTimeRangeSpec{
		{
			name: "valarm-absolute", component: "VEVENT", kind: strictTimeRangeAlarmFilter, variants: strictTimeRangeUTCVariants,
			body: func(uid, variant string) []byte {
				lines := []string{strictTimeRangeProperty("DTSTART", parentStart, variant), strictTimeRangeProperty("DTEND", parentEnd, variant), "SUMMARY:Absolute alarm"}
				lines = append(lines, alarm("TRIGGER;VALUE=DATE-TIME:"+absolute.Format("20060102T150405Z"), false)...)
				return strictTimeRangeDocument("VEVENT", uid, variant, lines)
			},
			match: strictTimeRangeInstant(absolute), probes: strictTimeRangeInstantProbes(absolute, true, false),
		},
		{
			name: "valarm-relative-start", component: "VEVENT", kind: strictTimeRangeAlarmFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				lines := []string{strictTimeRangeProperty("DTSTART", parentStart, variant), strictTimeRangeProperty("DTEND", parentEnd, variant), "SUMMARY:Relative start alarm"}
				lines = append(lines, alarm("TRIGGER:-PT15M", false)...)
				return strictTimeRangeDocument("VEVENT", uid, variant, lines)
			},
			match: strictTimeRangeInstant(relativeStart), probes: strictTimeRangeInstantProbes(relativeStart, true, false),
		},
		{
			name: "valarm-relative-end", component: "VTODO", kind: strictTimeRangeAlarmFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				lines := []string{strictTimeRangeProperty("DTSTART", parentStart, variant), strictTimeRangeProperty("DUE", parentEnd, variant), "SUMMARY:Relative end alarm"}
				lines = append(lines, alarm("TRIGGER;RELATED=END:PT15M", false)...)
				return strictTimeRangeDocument("VTODO", uid, variant, lines)
			},
			match: strictTimeRangeInstant(relativeEnd), probes: strictTimeRangeInstantProbes(relativeEnd, true, false),
		},
		{
			name: "valarm-repeat", component: "VEVENT", kind: strictTimeRangeAlarmFilter, variants: strictTimeRangeZonedVariants,
			body: func(uid, variant string) []byte {
				lines := []string{strictTimeRangeProperty("DTSTART", parentStart, variant), strictTimeRangeProperty("DTEND", parentEnd, variant), "SUMMARY:Repeating alarm"}
				lines = append(lines, alarm("TRIGGER:-PT15M", true)...)
				return strictTimeRangeDocument("VEVENT", uid, variant, lines)
			},
			match: func(rangeStart, rangeEnd time.Time) bool {
				for i := 0; i <= 2; i++ {
					trigger := repeatInitial.Add(time.Duration(i) * time.Hour)
					if !trigger.Before(rangeStart) && trigger.Before(rangeEnd) {
						return true
					}
				}
				return false
			},
			probes: []strictTimeRangeProbe{
				strictTimeRangeZoneProbe("initial-trigger", repeatInitial, repeatInitial.Add(time.Hour), true, false, false),
				strictTimeRangeProbeAt("second-trigger", repeatInitial.Add(time.Hour), repeatInitial.Add(2*time.Hour), true),
				strictTimeRangeProbeAt("third-trigger", repeatInitial.Add(2*time.Hour), repeatInitial.Add(3*time.Hour), true),
				strictTimeRangeProbeAt("after-repetitions", repeatInitial.Add(4*time.Hour), repeatInitial.Add(5*time.Hour), false),
			},
		},
	}
}

func strictTimeRangePropertySpecs() []*strictTimeRangeSpec {
	value := strictTimeRangeAt(20, 10, 0)
	start := strictTimeRangeAt(20, 8, 0)
	end := strictTimeRangeAt(20, 12, 0)
	stamp := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	property := func(name, component string, variants []string, lines func(string) []string, match time.Time) *strictTimeRangeSpec {
		filterName := strings.ToUpper(strings.TrimSuffix(name, "-effective"))
		return &strictTimeRangeSpec{
			name: "property-" + name, component: component, property: filterName, kind: strictTimeRangePropertyFilter, variants: variants,
			body: func(uid, variant string) []byte {
				return strictTimeRangeDocument(component, uid, variant, lines(variant))
			},
			match: strictTimeRangeInstant(match), probes: strictTimeRangeInstantProbes(match, true, false),
		}
	}
	specs := []*strictTimeRangeSpec{
		property("dtstart", "VEVENT", strictTimeRangeZonedVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", value, variant), strictTimeRangeProperty("DTEND", end, variant)}
		}, value),
		property("dtend", "VEVENT", strictTimeRangeZonedVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DTEND", value, variant)}
		}, value),
		property("dtend-effective", "VEVENT", strictTimeRangeZonedVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT4H"}
		}, end),
		property("dtstamp", "VEVENT", strictTimeRangeUTCVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant)}
		}, stamp),
		property("last-modified", "VEVENT", strictTimeRangeUTCVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant), "LAST-MODIFIED:" + value.Format("20060102T150405Z")}
		}, value),
		property("due", "VTODO", strictTimeRangeZonedVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant), strictTimeRangeProperty("DUE", value, variant)}
		}, value),
		property("due-effective", "VTODO", strictTimeRangeZonedVariants, func(variant string) []string {
			return []string{strictTimeRangeProperty("DTSTART", start, variant), "DURATION:PT4H"}
		}, end),
		property("completed", "VTODO", strictTimeRangeUTCVariants, func(variant string) []string {
			return []string{"COMPLETED:" + value.Format("20060102T150405Z")}
		}, value),
		property("created", "VTODO", strictTimeRangeUTCVariants, func(variant string) []string {
			return []string{"CREATED:" + value.Format("20060102T150405Z")}
		}, value),
	}
	absent := &strictTimeRangeSpec{
		name: "property-absent", component: "VEVENT", property: "DTEND", kind: strictTimeRangePropertyFilter, variants: strictTimeRangeZonedVariants,
		body: func(uid, variant string) []byte {
			return strictTimeRangeDocument("VEVENT", uid, variant, []string{strictTimeRangeProperty("DTSTART", start, variant)})
		},
		match: func(rangeStart, rangeEnd time.Time) bool { return false }, probes: strictTimeRangeFalseProbes(value),
	}
	return append(specs, absent)
}

func strictTimeRangeSpecs() []*strictTimeRangeSpec {
	var specs []*strictTimeRangeSpec
	specs = append(specs, strictTimeRangeEventSpecs()...)
	specs = append(specs, strictTimeRangeTodoSpecs()...)
	specs = append(specs, strictTimeRangeJournalSpecs()...)
	specs = append(specs, strictTimeRangeFreeBusySpecs()...)
	specs = append(specs, strictTimeRangeAlarmSpecs()...)
	specs = append(specs, strictTimeRangePropertySpecs()...)
	specs = append(specs, strictTimeRangeRecurrenceSpecs()...)
	return specs
}
