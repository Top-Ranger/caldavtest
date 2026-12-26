package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictRequiredReferenceCount(node *strictFakeCalendarNode, name string) int {
	count := 0
	for _, property := range node.Properties {
		if property.Name == name {
			count++
		}
	}
	return count
}

func strictRequiredReferenceNodeViolations(node *strictFakeCalendarNode, method bool) []string {
	var violations []string
	require := func(property string) {
		if strictRequiredReferenceCount(node, property) != 1 {
			violations = append(violations, node.Name+"/"+property)
		}
	}
	switch node.Name {
	case "VEVENT":
		require("UID")
		require("DTSTAMP")
		if strictRequiredReferenceCount(node, "DTSTART") > 1 || !method && strictRequiredReferenceCount(node, "DTSTART") != 1 {
			violations = append(violations, "VEVENT/DTSTART")
		}
	case "VTODO", "VJOURNAL", "VFREEBUSY":
		require("UID")
		require("DTSTAMP")
	case "VTIMEZONE":
		require("TZID")
		observances := 0
		for _, child := range node.Children {
			if child.Name == "STANDARD" || child.Name == "DAYLIGHT" {
				observances++
			}
		}
		if observances == 0 {
			violations = append(violations, "VTIMEZONE/observances")
		}
	case "STANDARD", "DAYLIGHT":
		require("DTSTART")
		require("TZOFFSETFROM")
		require("TZOFFSETTO")
	}
	for _, child := range node.Children {
		violations = append(violations, strictRequiredReferenceNodeViolations(child, method)...)
	}
	return violations
}

func strictRequiredReferenceViolations(body []byte) []string {
	root := strictFakeCalendarParse(body)
	if root == nil || root.Name != "VCALENDAR" {
		return []string{"VCALENDAR/structure"}
	}
	var violations []string
	for _, property := range []string{"PRODID", "VERSION"} {
		if strictRequiredReferenceCount(root, property) != 1 {
			violations = append(violations, "VCALENDAR/"+property)
		}
	}
	if len(root.Children) == 0 {
		violations = append(violations, "VCALENDAR/components")
	}
	method := strictRequiredReferenceCount(root, "METHOD") > 0
	for _, child := range root.Children {
		violations = append(violations, strictRequiredReferenceNodeViolations(child, method)...)
	}
	return violations
}

func strictRequiredReferencePrecondition(body []byte) string {
	if len(strictRequiredReferenceViolations(body)) != 0 {
		return "valid-calendar-data"
	}
	return ""
}

func TestStrictRequiredCalendarProbeReference(t *testing.T) {
	for _, probe := range []struct {
		name       string
		components []string
		want       int
	}{
		{name: "all components", components: []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"}, want: 38},
		{name: "event only", components: []string{"VEVENT"}, want: 26},
	} {
		t.Run(probe.name, func(t *testing.T) {
			probes, err := strictRequiredCalendarProbes(probe.components, func(name string) string { return "urn:caldavtest:required:" + name })
			if err != nil {
				t.Fatal(err)
			}
			if len(probes) != probe.want {
				t.Fatalf("probe count = %d, want %d", len(probes), probe.want)
			}
			seen := map[string]bool{}
			for _, fixture := range probes {
				if seen[fixture.name] {
					t.Errorf("duplicate probe name %q", fixture.name)
				}
				seen[fixture.name] = true
				if violations := strictRequiredReferenceViolations(fixture.body); len(violations) != 1 {
					t.Errorf("%s violations = %v, want exactly one", fixture.name, violations)
				}
				if violations := strictRequiredReferenceViolations(fixture.baseline); len(violations) != 0 {
					t.Errorf("%s baseline violations = %v, want none", fixture.name, violations)
				}
				if ical.EqualUnordered(fixture.body, fixture.baseline) {
					t.Errorf("%s invalid body equals its baseline", fixture.name)
				}
			}
		})
	}
}

func TestStrictRequiredCalendarValidReference(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		body := strictRequiredSerialize(strictRequiredDocument(component, "urn:caldavtest:valid:"+component, false))
		if violations := strictRequiredReferenceViolations(body); len(violations) != 0 {
			t.Errorf("%s valid control violations = %v", component, violations)
		}
	}
	event := strictRequiredDocument("VEVENT", "urn:caldavtest:valid:alarm", false)
	parsedEvent := strictFakeCalendarParse(strictRequiredSerialize(event))
	alarm := parsedEvent.Children[0].Children[0]
	if alarm.Name != "VALARM" || strictRequiredReferenceCount(alarm, "UID") != 0 || strictRequiredReferenceCount(alarm, "DTSTAMP") != 0 {
		t.Errorf("VALARM control unexpectedly requires UID or DTSTAMP")
	}
	zone := strictRequiredDocument("VEVENT", "urn:caldavtest:valid:zone", true)
	parsedZone := strictFakeCalendarParse(strictRequiredSerialize(zone))
	timezone := parsedZone.Children[0]
	if strictRequiredReferenceCount(timezone, "UID") != 0 || strictRequiredReferenceCount(timezone, "DTSTAMP") != 0 {
		t.Errorf("VTIMEZONE control unexpectedly requires UID or DTSTAMP")
	}
	for _, observance := range timezone.Children {
		if strictRequiredReferenceCount(observance, "UID") != 0 || strictRequiredReferenceCount(observance, "DTSTAMP") != 0 {
			t.Errorf("%s control unexpectedly requires UID or DTSTAMP", observance.Name)
		}
	}
	if violations := strictRequiredReferenceViolations(strictRequiredSerialize(zone)); len(violations) != 0 {
		t.Errorf("timezone valid control violations = %v", violations)
	}
	conditional := strictRequiredDocument("VEVENT", "urn:caldavtest:valid:method", false)
	conditional.properties = append(conditional.properties, "METHOD:PUBLISH")
	if err := strictRequiredMutate(conditional, strictRequiredMutation{path: []string{"VCALENDAR", "VEVENT"}, property: "DTSTART", action: "remove-property"}); err != nil {
		t.Fatal(err)
	}
	if violations := strictRequiredReferenceViolations(strictRequiredSerialize(conditional)); len(violations) != 0 {
		t.Errorf("METHOD conditional DTSTART violations = %v, want none", violations)
	}
	duplicate := strictRequiredDocument("VEVENT", "urn:caldavtest:valid:method-duplicate", false)
	duplicate.properties = append(duplicate.properties, "METHOD:PUBLISH")
	if err := strictRequiredMutate(duplicate, strictRequiredMutation{path: []string{"VCALENDAR", "VEVENT"}, property: "DTSTART", action: "duplicate-property"}); err != nil {
		t.Fatal(err)
	}
	if violations := strictRequiredReferenceViolations(strictRequiredSerialize(duplicate)); len(violations) != 1 || violations[0] != "VEVENT/DTSTART" {
		t.Errorf("METHOD duplicate DTSTART violations = %v, want VEVENT/DTSTART", violations)
	}
}

func runStrictRequiredCalendarFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
	fake.componentMode = "absent"
	fake.validate = strictRequiredReferencePrecondition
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
	registerStrictRequiredCalendarData(runner)
	runner.RunSelected(context.Background(), []string{"19e.9-calendar-required-properties"})
	return fake, results.Snapshot()
}

func TestStrictRequiredCalendarDataEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403", want: harness.StatusPass, wantPuts: 119},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 119},
		{name: "folded and reordered responses", setup: func(fake *strictCalendarDataFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 119},
		{name: "event only advertisement", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "event-only"
		}, want: harness.StatusPass, wantPuts: 80, wantDetail: "VJOURNAL variants skipped"},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 119, wantDetail: "target GET returned HTTP 200"},
		{name: "rejected invalid writes stored fail", setup: func(fake *strictCalendarDataFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 119, wantDetail: "target GET returned HTTP 200"},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 119, wantDetail: "valid-calendar-data"},
		{name: "wrong status fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 119, wantDetail: "want [403 409]"},
		{name: "valid control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control"},
		{name: "selective duplicate PRODID acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				root := strictFakeCalendarParse(body)
				if root != nil && strictRequiredReferenceCount(root, "PRODID") > 1 {
					return ""
				}
				return strictRequiredReferencePrecondition(body)
			}
		}, want: harness.StatusFail, wantPuts: 119, wantDetail: "calendar-duplicate-prodid"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictRequiredCalendarFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("required calendar data result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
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
				t.Errorf("required calendar fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
