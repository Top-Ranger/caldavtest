package groups

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func strictTimeRangeTestStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func strictTimeRangeTestEqual(left, right []string) bool {
	return reflect.DeepEqual(strictTimeRangeTestStrings(left), strictTimeRangeTestStrings(right))
}

func TestStrictTimeRangeLiteralProbeOracle(t *testing.T) {
	t.Parallel()
	for _, spec := range strictTimeRangeSpecs() {
		spec := spec
		t.Run(spec.name, func(t *testing.T) {
			t.Parallel()
			for _, probe := range spec.probes {
				probe := probe
				t.Run(probe.name, func(t *testing.T) {
					t.Parallel()
					if spec.resources == nil {
						if got := spec.match(probe.start, probe.end); got != probe.want {
							t.Errorf("default match = %t, want %t", got, probe.want)
						}
					} else if got := spec.oracle(probe.start, probe.end); !strictTimeRangeTestEqual(got, probe.matches) {
						t.Errorf("default hrefs = %q, want %q", got, probe.matches)
					}
					if !probe.zone {
						return
					}
					start := probe.start.Add(-strictTimeRangeZoneShift)
					end := probe.end.Add(-strictTimeRangeZoneShift)
					if spec.resources == nil {
						if got := spec.match(start, end); got != probe.floatingSame {
							t.Errorf("floating match = %t, want %t", got, probe.floatingSame)
						}
					} else if got := spec.oracle(start, end); !strictTimeRangeTestEqual(got, probe.floatingMatches) {
						t.Errorf("floating hrefs = %q, want %q", got, probe.floatingMatches)
					}
					start = probe.start.Add(strictTimeRangeZoneShift)
					end = probe.end.Add(strictTimeRangeZoneShift)
					if spec.resources == nil {
						if got := spec.match(start, end); got != probe.shifted {
							t.Errorf("shifted match = %t, want %t", got, probe.shifted)
						}
					} else if got := spec.oracle(start, end); !strictTimeRangeTestEqual(got, probe.shiftedMatches) {
						t.Errorf("shifted hrefs = %q, want %q", got, probe.shiftedMatches)
					}
				})
			}
		})
	}
}

func TestStrictTimeRangeVariantFormatting(t *testing.T) {
	t.Parallel()
	value := strictTimeRangeAt(1, 9, 0)
	for _, test := range []struct {
		variant  string
		value    string
		property string
	}{
		{variant: "utc", value: "20260601T090000Z", property: "DTSTART:20260601T090000Z"},
		{variant: "floating", value: "20260601T110000", property: "DTSTART:20260601T110000"},
		{variant: "zoned", value: "20260601T110000", property: "DTSTART;TZID=" + strictTimeRangeZone + ":20260601T110000"},
		{variant: "date", value: "20260601", property: "DTSTART;VALUE=DATE:20260601"},
	} {
		if got := strictTimeRangeValue(value, test.variant); got != test.value {
			t.Errorf("%s value = %q, want %q", test.variant, got, test.value)
		}
		if got := strictTimeRangeProperty("DTSTART", value, test.variant); got != test.property {
			t.Errorf("%s property = %q, want %q", test.variant, got, test.property)
		}
	}
}

func TestStrictTimeRangeFixtureConformance(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, spec := range strictTimeRangeSpecs() {
		if seen[spec.name] {
			t.Errorf("duplicate spec %s", spec.name)
		}
		seen[spec.name] = true
		if spec.property != "" && spec.property != strings.ToUpper(spec.property) {
			t.Errorf("%s property filter %q is not uppercase", spec.name, spec.property)
		}
		for _, variant := range spec.variants {
			uid := "strict-time-range-" + spec.name + "-" + variant + "-1@caldavtest.local"
			var resources []strictTimeRangeResource
			if spec.resources != nil {
				resources = spec.resources(uid, variant)
			} else {
				resources = []strictTimeRangeResource{{body: spec.body(uid, variant)}}
			}
			for _, resource := range resources {
				body := string(resource.body)
				if strings.Count(body, "UID:") != 1 {
					t.Errorf("%s/%s%s UID count = %d, want one", spec.name, variant, resource.suffix, strings.Count(body, "UID:"))
				}
				if strings.Count(body, "DTSTAMP:") != 1 {
					t.Errorf("%s/%s%s DTSTAMP count = %d, want one", spec.name, variant, resource.suffix, strings.Count(body, "DTSTAMP:"))
				}
				if spec.component == "VFREEBUSY" && strings.Contains(body, "SUMMARY:") {
					t.Errorf("%s/%s contains invalid VFREEBUSY SUMMARY", spec.name, variant)
				}
				if spec.component == "VFREEBUSY" && strings.Contains(body, "DURATION:") && !spec.adaptive {
					t.Errorf("%s/%s contains invalid unconditional VFREEBUSY DURATION", spec.name, variant)
				}
				if variant != "utc" && (spec.name == "property-dtstamp" || spec.name == "property-last-modified" || spec.name == "property-completed" || spec.name == "property-created" || spec.name == "valarm-absolute" || spec.component == "VFREEBUSY") {
					t.Errorf("%s unexpectedly has non-UTC variant %s", spec.name, variant)
				}
			}
		}
	}
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY", "VALARM"} {
		found := false
		for _, spec := range strictTimeRangeSpecs() {
			if spec.component == component || spec.kind == strictTimeRangeAlarmFilter && component == "VALARM" {
				found = true
			}
		}
		if !found {
			t.Errorf("component %s has no spec", component)
		}
	}
}

func TestStrictTimeRangeExpectedHrefs(t *testing.T) {
	t.Parallel()
	for _, spec := range strictTimeRangeSpecs() {
		fixture := &strictTimeRangeFixture{variants: append([]string(nil), spec.variants...), paths: map[string]string{}, uids: map[string]string{}}
		for _, variant := range spec.variants {
			suffixes := []string{""}
			if spec.resources != nil {
				suffixes = []string{"master", "override"}
			}
			for _, suffix := range suffixes {
				key := strictTimeRangeKey(variant, suffix)
				fixture.paths[key] = "/calendar/" + key + ".ics"
				fixture.uids[key] = "uid-" + key
			}
		}
		for _, probe := range spec.probes {
			for _, mode := range []strictTimeRangeReportMode{strictTimeRangeDefaultReport, strictTimeRangeSameZoneReport, strictTimeRangeShiftedZoneReport} {
				want := strictTimeRangeExpected(fixture, spec, probe, mode)
				seen := map[string]bool{}
				for _, href := range want {
					if href == "" {
						t.Errorf("%s/%s mode %d has an empty expected href", spec.name, probe.name, mode)
					}
					if seen[href] {
						t.Errorf("%s/%s mode %d has duplicate expected href %s", spec.name, probe.name, mode, href)
					}
					seen[href] = true
				}
			}
		}
		for _, probe := range spec.data {
			want := strictTimeRangeExpectedData(fixture, probe)
			if len(want) != len(spec.variants)*len(probe.want) {
				t.Errorf("%s/%s expected href count = %d, want %d", spec.name, probe.name, len(want), len(spec.variants)*len(probe.want))
			}
		}
	}
}

func TestStrictTimeRangeExpansionExpectations(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		expansion  []strictTimeRangeExpansionExpectation
		component  string
		starts     []string
		recurrence []string
	}{
		{name: "VEVENT", expansion: strictTimeRangeEventExpansion("event-uid", false, false), component: "VEVENT", starts: []string{"20260601T090000Z", "20260604T090000Z", "20260605T120000Z"}, recurrence: []string{"", "20260604T090000Z", "20260602T090000Z"}},
		{name: "VTODO", expansion: strictTimeRangeTodoExpansion("todo-uid", false, false), component: "VTODO", starts: []string{"20260601T090000Z", "20260603T090000Z", "20260604T120000Z"}, recurrence: []string{"", "20260603T090000Z", "20260602T090000Z"}},
		{name: "VJOURNAL", expansion: strictTimeRangeJournalExpansion("journal-uid", false, false), component: "VJOURNAL", starts: []string{"20260601T090000Z", "20260603T090000Z", "20260604T120000Z"}, recurrence: []string{"", "20260603T090000Z", "20260602T090000Z"}},
	} {
		var components []strictTimeRangeExpandedComponent
		for _, expectation := range test.expansion {
			components = append(components, expectation.components...)
		}
		if len(components) != 3 {
			t.Errorf("%s expanded count = %d, want three", test.name, len(components))
			continue
		}
		for index, component := range components {
			if component.component != test.component || component.start != test.starts[index] || component.recurrenceID != test.recurrence[index] {
				t.Errorf("%s component %d = %+v", test.name, index, component)
			}
			if component.start != strings.TrimSuffix(component.start, "Z")+"Z" || !strings.HasSuffix(component.start, "Z") {
				t.Errorf("%s component %d start is not UTC", test.name, index)
			}
			if index > 0 && component.start < components[index-1].start {
				t.Errorf("%s expanded components are not sorted", test.name)
			}
		}
	}
}

func TestStrictTimeRangeDurationValue(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{value: "PT2H", want: 2 * time.Hour, ok: true},
		{value: "P1DT2H", want: 26 * time.Hour, ok: true},
		{value: "P2W", want: 14 * 24 * time.Hour, ok: true},
		{value: "PT0H30M", want: 30 * time.Minute, ok: true},
		{value: "PT15S", want: 15 * time.Second, ok: true},
		{value: "PT0S", ok: false},
		{value: "P", ok: false},
		{value: "PT", ok: false},
		{value: "P1DT", ok: false},
		{value: "P1H", ok: false},
		{value: "P1W2D", ok: false},
		{value: "-PT1H", ok: false},
		{value: "PT1.5H", ok: false},
		{value: "PT1X", ok: false},
	} {
		got, ok := strictTimeRangeDurationValue(test.value)
		if got != test.want || ok != test.ok {
			t.Errorf("DURATION %q = %s/%t, want %s/%t", test.value, got, ok, test.want, test.ok)
		}
	}
}

func TestStrictTimeRangeZoneShift(t *testing.T) {
	t.Parallel()
	if strictTimeRangeZoneShift != 7*time.Hour {
		t.Fatalf("zone shift = %s, want 7h", strictTimeRangeZoneShift)
	}
}
