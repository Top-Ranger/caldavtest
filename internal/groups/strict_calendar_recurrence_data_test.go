package groups

import (
	"context"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictRecurrenceParts(value string) (map[string][]string, []string) {
	parts := map[string][]string{}
	var violations []string
	for _, part := range strings.Split(value, ";") {
		name, partValue, found := strings.Cut(part, "=")
		name = strings.ToUpper(name)
		if !found || name == "" || partValue == "" {
			violations = append(violations, "malformed")
			continue
		}
		parts[name] = append(parts[name], partValue)
	}
	keys := make([]string, 0, len(parts))
	for name := range parts {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		if len(parts[name]) > 1 {
			violations = append(violations, "duplicate-"+name)
		}
	}
	freq := parts["FREQ"]
	if len(freq) == 0 {
		violations = append(violations, "missing-FREQ")
	} else if len(freq) == 1 {
		valid := map[string]bool{"SECONDLY": true, "MINUTELY": true, "HOURLY": true, "DAILY": true, "WEEKLY": true, "MONTHLY": true, "YEARLY": true}
		if !valid[freq[0]] {
			violations = append(violations, "invalid-FREQ")
		}
	}
	for _, name := range []string{"COUNT", "INTERVAL"} {
		if len(parts[name]) == 1 && !strictRecurrencePositive(parts[name][0]) {
			violations = append(violations, "invalid-"+name)
		}
	}
	if len(parts["COUNT"]) != 0 && len(parts["UNTIL"]) != 0 {
		violations = append(violations, "COUNT-UNTIL")
	}
	return parts, violations
}

func strictRecurrencePositive(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	number, err := strconv.Atoi(value)
	return err == nil && number > 0
}

func strictRecurrenceRuleValue(value string) (strictTemporalValue, error) {
	property := strictExtensionContentProperty{Value: value, Parameters: map[string]string{}}
	if len(value) == 8 {
		property.Parameters["VALUE"] = "DATE"
	}
	return strictTemporalParseValue(&property)
}

func strictRecurrenceUntilViolation(start *strictExtensionContentProperty, parts map[string][]string) string {
	values := parts["UNTIL"]
	if len(values) != 1 {
		return ""
	}
	until, err := strictRecurrenceRuleValue(values[0])
	if err != nil {
		return "/UNTIL/value"
	}
	startValue, err := strictTemporalParseValue(start)
	if err != nil {
		return ""
	}
	if startValue.typeName != until.typeName {
		return "/UNTIL/type"
	}
	switch startValue.form {
	case "UTC", "ZONED":
		if until.form != "UTC" {
			return "/UNTIL/form"
		}
	case "FLOATING":
		if until.form != "FLOATING" {
			return "/UNTIL/form"
		}
	}
	return ""
}

func strictRecurrenceRuleViolations(root *strictFakeCalendarNode) []string {
	var violations []string
	for _, node := range root.Children {
		rrule := strictTemporalProperty(node, "RRULE")
		if rrule == nil {
			continue
		}
		parts, partViolations := strictRecurrenceParts(rrule.Value)
		for _, violation := range partViolations {
			violations = append(violations, node.Name+"/RRULE/"+violation)
		}
		if start := strictTemporalProperty(node, "DTSTART"); start != nil {
			if violation := strictRecurrenceUntilViolation(start, parts); violation != "" {
				violations = append(violations, node.Name+"/RRULE"+violation)
			}
		}
	}
	return violations
}

func strictRecurrenceValueKey(value strictTemporalValue) string {
	return value.typeName + "|" + value.form + "|" + value.time.Format("20060102T150405")
}

func strictRecurrenceReferenceSet(master *strictFakeCalendarNode) (map[string]bool, bool) {
	startProperty := strictTemporalProperty(master, "DTSTART")
	if startProperty == nil {
		return nil, false
	}
	start, err := strictTemporalParseValue(startProperty)
	if err != nil || start.form == "ZONED" {
		return nil, false
	}
	set := map[string]bool{strictRecurrenceValueKey(start): true}
	rrule := strictTemporalProperty(master, "RRULE")
	if rrule != nil {
		parts, violations := strictRecurrenceParts(rrule.Value)
		if len(violations) != 0 || len(parts["FREQ"]) != 1 || parts["FREQ"][0] != "DAILY" {
			return nil, false
		}
		interval := 1
		if len(parts["INTERVAL"]) == 1 {
			interval, err = strconv.Atoi(parts["INTERVAL"][0])
			if err != nil || interval <= 0 {
				return nil, false
			}
		}
		count := 0
		if len(parts["COUNT"]) == 1 {
			count, err = strconv.Atoi(parts["COUNT"][0])
			if err != nil || count <= 0 || count > 1000 {
				return nil, false
			}
		}
		var until *strictTemporalValue
		if len(parts["UNTIL"]) == 1 {
			value, err := strictRecurrenceRuleValue(parts["UNTIL"][0])
			if err != nil {
				return nil, false
			}
			until = &value
		}
		if count == 0 && until == nil {
			return nil, false
		}
		for i := 0; i < 1000; i++ {
			if count != 0 && i >= count {
				break
			}
			current := start
			current.time = start.time.AddDate(0, 0, i*interval)
			if until != nil && current.time.After(until.time) {
				break
			}
			set[strictRecurrenceValueKey(current)] = true
			if until == nil && i == 999 {
				return nil, false
			}
		}
	}
	for _, property := range master.Properties {
		if property.Name != "RDATE" {
			continue
		}
		for _, text := range strings.Split(property.Value, ",") {
			candidate := property
			candidate.Value = text
			value, err := strictTemporalParseValue(&candidate)
			if err != nil {
				continue
			}
			set[strictRecurrenceValueKey(value)] = true
		}
	}
	return set, true
}

func strictRecurrenceReferenceViolations(body []byte) []string {
	violations := strictTemporalReferenceViolations(body)
	root := strictFakeCalendarParse(body)
	if root == nil {
		return violations
	}
	violations = append(violations, strictRecurrenceRuleViolations(root)...)
	masters := map[string]*strictFakeCalendarNode{}
	for _, node := range root.Children {
		if strictTemporalProperty(node, "RECURRENCE-ID") != nil {
			continue
		}
		uid := strictTemporalProperty(node, "UID")
		if uid != nil && strictTemporalProperty(node, "DTSTART") != nil {
			masters[uid.Value] = node
		}
	}
	for _, node := range root.Children {
		rid := strictTemporalProperty(node, "RECURRENCE-ID")
		if rid == nil {
			continue
		}
		if value := rid.Parameters["RANGE"]; value != "" && !strings.EqualFold(value, "THISANDFUTURE") {
			violations = append(violations, node.Name+"/RECURRENCE-ID/RANGE")
		}
		uid := strictTemporalProperty(node, "UID")
		if uid == nil {
			continue
		}
		master := masters[uid.Value]
		if master == nil {
			continue
		}
		start := strictTemporalProperty(master, "DTSTART")
		_, comparable, violation := strictTemporalCompare(start, rid)
		if violation != "" {
			violations = append(violations, node.Name+"/RECURRENCE-ID"+violation)
			continue
		}
		if !comparable {
			continue
		}
		set, ok := strictRecurrenceReferenceSet(master)
		if !ok {
			continue
		}
		value, err := strictTemporalParseValue(rid)
		if err == nil && !set[strictRecurrenceValueKey(value)] {
			violations = append(violations, node.Name+"/RECURRENCE-ID/set")
		}
	}
	return violations
}

func strictRecurrenceReferencePrecondition(body []byte) string {
	if len(strictRecurrenceReferenceViolations(body)) != 0 {
		return "valid-calendar-data"
	}
	return ""
}

func TestStrictRecurrenceProbeReference(t *testing.T) {
	for _, probe := range []struct {
		name         string
		components   []string
		wantProbes   int
		wantControls int
	}{
		{name: "all recurring components", components: []string{"VEVENT", "VTODO", "VJOURNAL"}, wantProbes: 66, wantControls: 9},
		{name: "event and todo", components: []string{"VEVENT", "VTODO"}, wantProbes: 44, wantControls: 6},
		{name: "event only", components: []string{"VEVENT"}, wantProbes: 22, wantControls: 3},
	} {
		t.Run(probe.name, func(t *testing.T) {
			uid := func(name string) string { return "urn:caldavtest:recurrence:" + name }
			probes, err := strictRecurrenceCalendarProbes(probe.components, uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(probes) != probe.wantProbes {
				t.Fatalf("probe count = %d, want %d", len(probes), probe.wantProbes)
			}
			seen := map[string]bool{}
			for _, fixture := range probes {
				if seen[fixture.name] {
					t.Errorf("duplicate probe name %q", fixture.name)
				}
				seen[fixture.name] = true
				if violations := strictRecurrenceReferenceViolations(fixture.body); len(violations) != 1 {
					t.Errorf("%s violations = %v, want exactly one", fixture.name, violations)
				}
				if violations := strictRecurrenceReferenceViolations(fixture.baseline); len(violations) != 0 {
					t.Errorf("%s baseline violations = %v, want none", fixture.name, violations)
				}
				if ical.EqualUnordered(fixture.body, fixture.baseline) {
					t.Errorf("%s invalid body equals its baseline", fixture.name)
				}
			}
			controls, err := strictRecurrenceValidControls(probe.components, uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(controls) != probe.wantControls {
				t.Fatalf("control count = %d, want %d", len(controls), probe.wantControls)
			}
			for _, control := range controls {
				if violations := strictRecurrenceReferenceViolations(control.body); len(violations) != 0 {
					t.Errorf("%s violations = %v, want none", control.name, violations)
				}
			}
		})
	}
}

func runStrictRecurrenceFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
	fake.componentMode = "absent"
	fake.validate = strictRecurrenceReferencePrecondition
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, Allow: map[string]bool{"MKCALENDAR": true},
		HasCalendar: true, CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictRecurrenceData(runner)
	runner.RunSelected(context.Background(), []string{"19e.10b-calendar-recurrence"})
	return fake, results.Snapshot()
}

func TestStrictRecurrenceDataEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403", want: harness.StatusPass, wantPuts: 207, wantDetail: "override-only"},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 207, wantDetail: "override-only"},
		{name: "folded and reordered responses", setup: func(fake *strictCalendarDataFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 207, wantDetail: "override-only"},
		{name: "event only advertisement", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "event-only"
		}, want: harness.StatusPass, wantPuts: 69, wantDetail: "VTODO variants skipped"},
		{name: "journal not advertised", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "no-journal"
		}, want: harness.StatusPass, wantPuts: 138, wantDetail: "VJOURNAL variants skipped"},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 207, wantDetail: "target GET returned HTTP 200"},
		{name: "rejected invalid writes stored fail", setup: func(fake *strictCalendarDataFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 207, wantDetail: "target GET returned HTTP 200"},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 207, wantDetail: "valid-calendar-data"},
		{name: "wrong status fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 207, wantDetail: "want [403 409]"},
		{name: "valid control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control"},
		{name: "selective RANGE parameter acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				violations := strictRecurrenceReferenceViolations(body)
				filtered := violations[:0]
				for _, violation := range violations {
					if violation != "VEVENT/RECURRENCE-ID/RANGE" {
						filtered = append(filtered, violation)
					}
				}
				if len(filtered) != 0 {
					return "valid-calendar-data"
				}
				return ""
			}
		}, want: harness.StatusFail, wantPuts: 207, wantDetail: "vevent-recurrence-range-parameter"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictRecurrenceFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("recurrence result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			if strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != probe.wantPuts {
				t.Errorf("PUTs = %d, want %d", fake.puts, probe.wantPuts)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("recurrence fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
