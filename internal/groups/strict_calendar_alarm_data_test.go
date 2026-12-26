package groups

import (
	"context"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

var strictAlarmReferenceDurationPattern = regexp.MustCompile(`^[+-]?P(?:\d+W|\d+D(?:T(?:\d+H)?(?:\d+M)?(?:\d+S)?)?|T(?:\d+H)?(?:\d+M)?(?:\d+S)?)$`)

func strictAlarmReferenceProperties(node *strictFakeCalendarNode, name string) []strictExtensionContentProperty {
	var properties []strictExtensionContentProperty
	for _, property := range node.Properties {
		if property.Name == name {
			properties = append(properties, property)
		}
	}
	return properties
}

func strictAlarmReferenceCount(node *strictFakeCalendarNode, name string) int {
	return len(strictAlarmReferenceProperties(node, name))
}

func strictAlarmReferenceParent(node *strictFakeCalendarNode, name string) *strictExtensionContentProperty {
	properties := strictAlarmReferenceProperties(node, name)
	if len(properties) == 0 {
		return nil
	}
	return &properties[0]
}

func strictAlarmReferenceTrigger(alarm, parent *strictFakeCalendarNode, parentName string, trigger strictExtensionContentProperty) []string {
	valueType := strings.ToUpper(trigger.Parameters["VALUE"])
	if valueType == "" {
		valueType = "DURATION"
	}
	related := strings.ToUpper(trigger.Parameters["RELATED"])
	if valueType == "DATE-TIME" {
		var violations []string
		if related != "" {
			violations = append(violations, "VALARM/TRIGGER/RELATED")
		}
		if _, err := time.Parse("20060102T150405Z", trigger.Value); err != nil {
			violations = append(violations, "VALARM/TRIGGER/UTC")
		}
		return violations
	}
	if valueType != "DURATION" {
		return []string{"VALARM/TRIGGER/VALUE"}
	}
	var violations []string
	if !strictAlarmReferenceDurationPattern.MatchString(trigger.Value) || strings.HasSuffix(strings.ToUpper(trigger.Value), "T") {
		violations = append(violations, "VALARM/TRIGGER/DURATION")
	}
	if related != "" && related != "START" && related != "END" {
		violations = append(violations, "VALARM/TRIGGER/RELATED")
		return violations
	}
	if parent == nil || parentName != "VEVENT" && parentName != "VTODO" {
		return violations
	}
	if related == "END" {
		endName := "DTEND"
		if parentName == "VTODO" {
			endName = "DUE"
		}
		if strictAlarmReferenceCount(parent, endName) == 0 && (strictAlarmReferenceCount(parent, "DTSTART") == 0 || strictAlarmReferenceCount(parent, "DURATION") == 0) {
			violations = append(violations, "VALARM/TRIGGER/END")
		}
		return violations
	}
	if strictAlarmReferenceCount(parent, "DTSTART") == 0 {
		violations = append(violations, "VALARM/TRIGGER/START")
	}
	return violations
}

func strictAlarmReferenceAlarm(alarm, parent *strictFakeCalendarNode, parentName string) ([]string, bool) {
	var violations []string
	actions := strictAlarmReferenceProperties(alarm, "ACTION")
	if len(actions) != 1 {
		violations = append(violations, "VALARM/ACTION")
	}
	triggers := strictAlarmReferenceProperties(alarm, "TRIGGER")
	if len(triggers) != 1 {
		violations = append(violations, "VALARM/TRIGGER")
	}
	for _, trigger := range triggers {
		violations = append(violations, strictAlarmReferenceTrigger(alarm, parent, parentName, trigger)...)
	}
	durations := strictAlarmReferenceProperties(alarm, "DURATION")
	repeats := strictAlarmReferenceProperties(alarm, "REPEAT")
	if len(durations) > 1 {
		violations = append(violations, "VALARM/DURATION")
	}
	if len(repeats) > 1 {
		violations = append(violations, "VALARM/REPEAT")
	}
	if len(durations) == 0 && len(repeats) != 0 || len(repeats) == 0 && len(durations) != 0 {
		violations = append(violations, "VALARM/REPEAT-DURATION")
	}
	for _, repeat := range repeats {
		value, err := strconv.ParseInt(repeat.Value, 10, 64)
		if err != nil || value < 0 {
			violations = append(violations, "VALARM/REPEAT/VALUE")
		}
	}
	action := ""
	if len(actions) != 0 {
		action = strings.ToUpper(strings.TrimSpace(actions[0].Value))
	}
	fallback := false
	switch action {
	case "DISPLAY":
		if strictAlarmReferenceCount(alarm, "DESCRIPTION") != 1 {
			violations = append(violations, "VALARM/DISPLAY/DESCRIPTION")
		}
		for _, property := range []string{"SUMMARY", "ATTENDEE", "ATTACH"} {
			if strictAlarmReferenceCount(alarm, property) != 0 {
				violations = append(violations, "VALARM/DISPLAY/"+property)
			}
		}
	case "EMAIL":
		for _, property := range []string{"DESCRIPTION", "SUMMARY"} {
			if strictAlarmReferenceCount(alarm, property) != 1 {
				violations = append(violations, "VALARM/EMAIL/"+property)
			}
		}
		if strictAlarmReferenceCount(alarm, "ATTENDEE") == 0 {
			violations = append(violations, "VALARM/EMAIL/ATTENDEE")
		}
	case "AUDIO":
		attachments := strictAlarmReferenceProperties(alarm, "ATTACH")
		if len(attachments) > 1 {
			violations = append(violations, "VALARM/AUDIO/ATTACH")
		}
		for _, property := range []string{"DESCRIPTION", "SUMMARY", "ATTENDEE"} {
			if strictAlarmReferenceCount(alarm, property) != 0 {
				violations = append(violations, "VALARM/AUDIO/"+property)
			}
		}
		for _, attachment := range attachments {
			mediaType := strings.ToLower(attachment.Parameters["FMTTYPE"])
			if mediaType != "" && !strings.HasPrefix(mediaType, "audio/") {
				fallback = true
			}
		}
	}
	return violations, fallback
}

func strictAlarmReference(body []byte) ([]string, bool) {
	root := strictFakeCalendarParse(body)
	if root == nil || root.Name != "VCALENDAR" {
		return []string{"VCALENDAR/structure"}, false
	}
	var violations []string
	fallback := false
	var walk func(*strictFakeCalendarNode, *strictFakeCalendarNode, string)
	walk = func(node, parent *strictFakeCalendarNode, parentName string) {
		if node.Name == "VALARM" {
			switch parentName {
			case "VALARM":
				violations = append(violations, "VALARM/nested")
			case "VEVENT", "VTODO":
			default:
				violations = append(violations, "VALARM/placement")
			}
			alarmViolations, alarmFallback := strictAlarmReferenceAlarm(node, parent, parentName)
			violations = append(violations, alarmViolations...)
			fallback = fallback || alarmFallback
		}
		for _, child := range node.Children {
			walk(child, node, node.Name)
		}
	}
	walk(root, nil, "")
	return violations, fallback
}

func strictAlarmReferencePrecondition(body []byte, rejectFallback bool) string {
	violations, fallback := strictAlarmReference(body)
	if len(violations) != 0 || rejectFallback && fallback {
		return "valid-calendar-data"
	}
	return ""
}

func TestStrictAlarmProbeReference(t *testing.T) {
	for _, profile := range []struct {
		name         string
		enabled      map[string]bool
		wantProbes   int
		wantControls int
	}{
		{name: "all components", enabled: map[string]bool{"VEVENT": true, "VTODO": true, "VJOURNAL": true, "VFREEBUSY": true}, wantProbes: 32, wantControls: 7},
		{name: "event and todo", enabled: map[string]bool{"VEVENT": true, "VTODO": true}, wantProbes: 30, wantControls: 7},
		{name: "event only", enabled: map[string]bool{"VEVENT": true}, wantProbes: 28, wantControls: 5},
	} {
		t.Run(profile.name, func(t *testing.T) {
			uid := func(name string) string { return "urn:caldavtest:alarm:" + name }
			probes, err := strictAlarmCalendarProbes(profile.enabled, uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(probes) != profile.wantProbes {
				t.Fatalf("probe count = %d, want %d", len(probes), profile.wantProbes)
			}
			seen := map[string]bool{}
			for _, fixture := range probes {
				if seen[fixture.name] {
					t.Errorf("duplicate probe name %q", fixture.name)
				}
				seen[fixture.name] = true
				violations, fallback := strictAlarmReference(fixture.body)
				if len(violations) != 1 || fallback {
					t.Errorf("%s violations = %v fallback = %v, want exactly one violation and no fallback", fixture.name, violations, fallback)
				}
				if expected := map[string]string{
					"alarm-root-placement":             "VALARM/placement",
					"alarm-nested":                     "VALARM/nested",
					"alarm-vjournal-placement":         "VALARM/placement",
					"alarm-vfreebusy-placement":        "VALARM/placement",
					"alarm-todo-start-without-dtstart": "VALARM/TRIGGER/START",
					"alarm-todo-end-without-end":       "VALARM/TRIGGER/END",
					"alarm-event-end-without-end":      "VALARM/TRIGGER/END",
					"alarm-absolute-related":           "VALARM/TRIGGER/RELATED",
					"alarm-absolute-non-utc":           "VALARM/TRIGGER/UTC",
					"alarm-invalid-related":            "VALARM/TRIGGER/RELATED",
				}[fixture.name]; expected != "" && (len(violations) != 1 || violations[0] != expected) {
					t.Errorf("%s violations = %v, want %q", fixture.name, violations, expected)
				}
				baselineViolations, baselineFallback := strictAlarmReference(fixture.baseline)
				if len(baselineViolations) != 0 || baselineFallback {
					t.Errorf("%s baseline violations = %v fallback = %v, want none", fixture.name, baselineViolations, baselineFallback)
				}
				if ical.EqualUnordered(fixture.body, fixture.baseline) {
					t.Errorf("%s invalid body equals its baseline", fixture.name)
				}
			}
			controls := strictAlarmValidControls(profile.enabled, uid)
			if len(controls) != profile.wantControls {
				t.Fatalf("control count = %d, want %d", len(controls), profile.wantControls)
			}
			for _, control := range controls {
				violations, fallback := strictAlarmReference(control.body)
				if len(violations) != 0 || fallback {
					t.Errorf("%s violations = %v fallback = %v, want none", control.name, violations, fallback)
				}
			}
		})
	}
}

func TestStrictAlarmNonSoundReference(t *testing.T) {
	uid := func(name string) string { return "urn:caldavtest:alarm:" + name }
	spec := strictAlarmParentSpec("VEVENT", "AUDIO")
	spec.alarms[0].properties[2] = "ATTACH;FMTTYPE=text/plain:urn:caldavtest:not-a-sound"
	body := strictRequiredSerialize(strictAlarmBuild(uid("non-sound"), spec))
	violations, fallback := strictAlarmReference(body)
	if len(violations) != 0 || !fallback {
		t.Fatalf("non-sound AUDIO violations = %v fallback = %v, want no violation and fallback eligibility", violations, fallback)
	}
	if precondition := strictAlarmReferencePrecondition(body, false); precondition != "" {
		t.Fatalf("fallback-accepting precondition = %q", precondition)
	}
	if precondition := strictAlarmReferencePrecondition(body, true); precondition != "valid-calendar-data" {
		t.Fatalf("fallback-rejecting precondition = %q", precondition)
	}
}

func runStrictAlarmFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
	fake.componentMode = "absent"
	fake.validate = func(body []byte) string { return strictAlarmReferencePrecondition(body, false) }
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
	registerStrictAlarmData(runner)
	runner.RunSelected(context.Background(), []string{"19e.11-calendar-valarm"})
	return fake, results.Snapshot()
}

func TestStrictAlarmDataEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403 with non-sound accepted", want: harness.StatusPass, wantPuts: 104, wantDetail: "non-sound AUDIO accepted"},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 104, wantDetail: "non-sound AUDIO accepted"},
		{name: "folded and reordered responses", setup: func(fake *strictCalendarDataFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 104, wantDetail: "non-sound AUDIO accepted"},
		{name: "non-sound rejected", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string { return strictAlarmReferencePrecondition(body, true) }
		}, want: harness.StatusPass, wantPuts: 104, wantDetail: "non-sound AUDIO rejected"},
		{name: "event only advertisement", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "event-only"
		}, want: harness.StatusPass, wantPuts: 90, wantDetail: "VTODO variants skipped"},
		{name: "journal and freebusy not advertised", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "no-journal"
		}, want: harness.StatusPass, wantPuts: 98, wantDetail: "VJOURNAL variants skipped"},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 104, wantDetail: "target GET returned HTTP 200"},
		{name: "rejected invalid writes stored fail", setup: func(fake *strictCalendarDataFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 104, wantDetail: "target GET returned HTTP 200"},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 104, wantDetail: "valid-calendar-data"},
		{name: "wrong status fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 104, wantDetail: "want [403 409]"},
		{name: "valid control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control"},
		{name: "selective nested alarm acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				violations, fallback := strictAlarmReference(body)
				filtered := violations[:0]
				for _, violation := range violations {
					if violation != "VALARM/nested" {
						filtered = append(filtered, violation)
					}
				}
				if len(filtered) != 0 || fallback {
					return "valid-calendar-data"
				}
				return ""
			}
		}, want: harness.StatusFail, wantPuts: 104, wantDetail: "alarm-nested"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictAlarmFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("alarm result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts {
				t.Errorf("PUTs = %d, want %d", fake.puts, profile.wantPuts)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("alarm fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
