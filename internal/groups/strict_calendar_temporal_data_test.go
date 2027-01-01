package groups

import (
	"bytes"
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

type strictTemporalValue struct {
	typeName string
	form     string
	time     time.Time
}

var strictTemporalDurationPattern = regexp.MustCompile(`^([+-])?P(?:(\d+)W|(?:(\d+)D(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?|T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?))$`)

func strictTemporalProperty(node *strictFakeCalendarNode, name string) *strictExtensionContentProperty {
	for i := range node.Properties {
		if node.Properties[i].Name == name {
			return &node.Properties[i]
		}
	}
	return nil
}

func strictTemporalParseValue(property *strictExtensionContentProperty) (strictTemporalValue, error) {
	value := strictTemporalValue{typeName: "DATE-TIME"}
	valueType := strings.ToUpper(property.Parameters["VALUE"])
	if valueType == "DATE" {
		value.typeName = "DATE"
	} else if valueType != "" && valueType != "DATE-TIME" {
		return value, strconv.ErrSyntax
	}
	if value.typeName == "DATE" {
		parsed, err := time.Parse("20060102", property.Value)
		value.time = parsed
		value.form = "DATE"
		return value, err
	}
	if strings.HasSuffix(property.Value, "Z") {
		parsed, err := time.Parse("20060102T150405Z", property.Value)
		value.time = parsed
		value.form = "UTC"
		return value, err
	}
	parsed, err := time.Parse("20060102T150405", property.Value)
	value.time = parsed
	value.form = "FLOATING"
	if property.Parameters["TZID"] != "" {
		value.form = "ZONED"
	}
	return value, err
}

func strictTemporalCompare(start, end *strictExtensionContentProperty) (int, bool, string) {
	startValue, err := strictTemporalParseValue(start)
	if err != nil {
		return 0, false, "/value"
	}
	endValue, err := strictTemporalParseValue(end)
	if err != nil {
		return 0, false, "/value"
	}
	if startValue.typeName != endValue.typeName {
		return 0, false, "/type"
	}
	if startValue.form != endValue.form {
		return 0, false, "/form"
	}
	if startValue.form == "ZONED" {
		return 0, false, ""
	}
	switch {
	case startValue.time.Before(endValue.time):
		return -1, true, ""
	case startValue.time.After(endValue.time):
		return 1, true, ""
	default:
		return 0, true, ""
	}
}

func strictTemporalDurationViolation(value string) string {
	matches := strictTemporalDurationPattern.FindStringSubmatch(value)
	if matches == nil {
		return "malformed"
	}
	emptyDayTime := matches[3] != "" && strings.Contains(value, "T") && matches[4] == "" && matches[5] == "" && matches[6] == ""
	emptyTime := matches[3] == "" && matches[2] == "" && matches[7] == "" && matches[8] == "" && matches[9] == ""
	if emptyDayTime || emptyTime {
		return "malformed"
	}
	total := 0
	for i, multiplier := range []int{0, 0, 604800, 86400, 3600, 60, 1, 3600, 60, 1} {
		if i <= 1 || matches[i] == "" {
			continue
		}
		number, err := strconv.Atoi(matches[i])
		if err != nil {
			return "malformed"
		}
		total += number * multiplier
	}
	if matches[1] == "-" || total <= 0 {
		return "nonpositive"
	}
	return ""
}

func strictTemporalReferenceNodeViolations(node *strictFakeCalendarNode) []string {
	if node.Name != "VEVENT" && node.Name != "VTODO" {
		return nil
	}
	var violations []string
	start := strictTemporalProperty(node, "DTSTART")
	endName := "DTEND"
	if node.Name == "VTODO" {
		endName = "DUE"
	}
	end := strictTemporalProperty(node, endName)
	duration := strictTemporalProperty(node, "DURATION")
	if end != nil && duration != nil {
		violations = append(violations, node.Name+"/"+endName+"-DURATION/exclusion")
	}
	if start != nil && end != nil {
		comparison, comparable, violation := strictTemporalCompare(start, end)
		if violation != "" {
			violations = append(violations, node.Name+"/"+endName+violation)
		} else if comparable && (node.Name == "VEVENT" && comparison >= 0 || node.Name == "VTODO" && comparison > 0) {
			violations = append(violations, node.Name+"/"+endName+"/order")
		}
	}
	if duration != nil {
		if violation := strictTemporalDurationViolation(duration.Value); violation != "" {
			violations = append(violations, node.Name+"/DURATION/"+violation)
		} else if start != nil {
			startValue, err := strictTemporalParseValue(start)
			if err == nil && startValue.typeName == "DATE" && strings.Contains(duration.Value, "T") {
				violations = append(violations, node.Name+"/DURATION/date-form")
			}
		}
	}
	return violations
}

func strictTemporalReferenceViolations(body []byte) []string {
	root := strictFakeCalendarParse(body)
	if root == nil {
		return []string{"VCALENDAR/structure"}
	}
	var violations []string
	for _, child := range root.Children {
		violations = append(violations, strictTemporalReferenceNodeViolations(child)...)
	}
	return violations
}

func strictTemporalReferencePrecondition(body []byte) string {
	if len(strictTemporalReferenceViolations(body)) != 0 {
		return "valid-calendar-data"
	}
	return ""
}

func strictTemporalReferenceEquality(body []byte, component, endName string) bool {
	root := strictFakeCalendarParse(body)
	if root == nil {
		return false
	}
	for _, node := range root.Children {
		if node.Name != component {
			continue
		}
		start := strictTemporalProperty(node, "DTSTART")
		end := strictTemporalProperty(node, endName)
		if start == nil || end == nil {
			continue
		}
		comparison, comparable, violation := strictTemporalCompare(start, end)
		if violation == "" && comparable && comparison == 0 {
			return true
		}
	}
	return false
}

func TestStrictTemporalDateProbeReference(t *testing.T) {
	for _, probe := range []struct {
		name         string
		components   []string
		wantProbes   int
		wantControls int
	}{
		{name: "event and todo", components: []string{"VEVENT", "VTODO"}, wantProbes: 25, wantControls: 4},
		{name: "event only", components: []string{"VEVENT"}, wantProbes: 16, wantControls: 3},
	} {
		t.Run(probe.name, func(t *testing.T) {
			uid := func(name string) string { return "urn:caldavtest:temporal:" + name }
			probes, err := strictTemporalDateProbes(probe.components, uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(probes) != probe.wantProbes {
				t.Fatalf("probe count = %d, want %d", len(probes), probe.wantProbes)
			}
			for _, fixture := range probes {
				if violations := strictTemporalReferenceViolations(fixture.body); len(violations) != 1 {
					t.Errorf("%s violations = %v, want exactly one", fixture.name, violations)
				}
				if violations := strictTemporalReferenceViolations(fixture.baseline); len(violations) != 0 {
					t.Errorf("%s baseline violations = %v, want none", fixture.name, violations)
				}
				if ical.EqualUnordered(fixture.body, fixture.baseline) {
					t.Errorf("%s invalid body equals its baseline", fixture.name)
				}
			}
			controls, err := strictTemporalValidControls(probe.components, uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(controls) != probe.wantControls {
				t.Fatalf("control count = %d, want %d", len(controls), probe.wantControls)
			}
			for _, control := range controls {
				if violations := strictTemporalReferenceViolations(control.body); len(violations) != 0 {
					t.Errorf("%s violations = %v, want none", control.name, violations)
				}
			}
		})
	}
}

func TestStrictTemporalDueEqualityReference(t *testing.T) {
	uid := func(name string) string { return "urn:caldavtest:temporal:" + name }
	control, err := strictTemporalControlBody("due-equality", strictTemporalTodoSpec(), uid, strictTemporalReplaceMutation("VTODO", "DUE", "DUE:20260601T100000Z"))
	if err != nil {
		t.Fatal(err)
	}
	if violations := strictTemporalReferenceViolations(control.body); len(violations) != 0 {
		t.Errorf("DUE equality unambiguous violations = %v, want conflict only", violations)
	}
	if !strictTemporalReferenceEquality(control.body, "VTODO", "DUE") {
		t.Errorf("DUE equality conflict was not detected")
	}
	for _, probe := range []struct {
		value string
		want  string
	}{
		{value: "P15DT5H0M20S"},
		{value: "+P1D"},
		{value: "P1W"},
		{value: "PT1M"},
		{value: "P1W2D", want: "malformed"},
		{value: "PT1S2H", want: "malformed"},
	} {
		if got := strictTemporalDurationViolation(probe.value); got != probe.want {
			t.Errorf("duration %q violation = %q, want %q", probe.value, got, probe.want)
		}
	}
}

func TestStrictTemporalSemanticDurationEquality(t *testing.T) {
	body := func(duration string) []byte {
		return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:duration@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDURATION:" + duration + "\r\nSUMMARY:Duration\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}
	for _, probe := range []struct {
		expected string
		actual   string
	}{
		{expected: "P1D", actual: "+P1D"},
		{expected: "P1D", actual: "PT24H"},
		{expected: "P1W", actual: "P7D"},
		{expected: "PT1H", actual: "PT60M"},
		{expected: "P1DT2H", actual: "PT26H"},
		{expected: "P100000000000000000000D", actual: "PT2400000000000000000000H"},
	} {
		equal, err := strictTemporalSemanticEqual(body(probe.expected), body(probe.actual))
		if err != nil || !equal {
			t.Errorf("DURATION %q versus %q: equal = %v, err = %v", probe.expected, probe.actual, equal, err)
		}
	}
	if equal, err := strictTemporalSemanticEqual(body("P1D"), body("P2D")); err != nil || equal {
		t.Errorf("different durations: equal = %v, err = %v", equal, err)
	}
	for _, value := range []string{"-P1D", "PT0S", "P", "PT", "P1DT", "P1W2D", "PT1H2"} {
		if _, err := strictTemporalSemanticEqual(body("P1D"), body(value)); err == nil {
			t.Errorf("invalid stored DURATION %q was accepted", value)
		}
	}
	mutated := bytes.Replace(body("P1D"), []byte("SUMMARY:Duration"), []byte("SUMMARY:Changed"), 1)
	if equal, err := strictTemporalSemanticEqual(body("P1D"), mutated); err != nil || equal {
		t.Errorf("non-DURATION mutation: equal = %v, err = %v", equal, err)
	}
}

func runStrictTemporalFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
	fake.componentMode = "absent"
	fake.validate = strictTemporalReferencePrecondition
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
	registerStrictTemporalData(runner)
	runner.RunSelected(context.Background(), []string{"19e.10a-calendar-date-duration"})
	return fake, results.Snapshot()
}

func TestStrictTemporalDataEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403 with DUE equality accepted", want: harness.StatusPass, wantPuts: 80, wantDetail: "DUE equality accepted"},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 80, wantDetail: "DUE equality accepted"},
		{name: "folded and reordered responses", setup: func(fake *strictCalendarDataFake) {
			fake.responseVariations = true
		}, want: harness.StatusPass, wantPuts: 80, wantDetail: "DUE equality accepted"},
		{name: "DUE equality rejected", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				if strictTemporalReferenceEquality(body, "VTODO", "DUE") {
					return "valid-calendar-data"
				}
				return strictTemporalReferencePrecondition(body)
			}
		}, want: harness.StatusPass, wantPuts: 80, wantDetail: "DUE equality rejected"},
		{name: "event only advertisement", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "event-only"
		}, want: harness.StatusPass, wantPuts: 51, wantDetail: "VTODO variants skipped"},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 80, wantDetail: "target GET returned HTTP 200"},
		{name: "rejected invalid writes stored fail", setup: func(fake *strictCalendarDataFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 80, wantDetail: "target GET returned HTTP 200"},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 80, wantDetail: "valid-calendar-data"},
		{name: "wrong status fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 400
		}, want: harness.StatusFail, wantPuts: 80, wantDetail: "want [403 409]"},
		{name: "valid control rejection fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func([]byte) string { return "valid-calendar-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control"},
		{name: "selective DTEND equality acceptance fails", setup: func(fake *strictCalendarDataFake) {
			fake.validate = func(body []byte) string {
				if strictTemporalReferenceEquality(body, "VEVENT", "DTEND") {
					return ""
				}
				return strictTemporalReferencePrecondition(body)
			}
		}, want: harness.StatusFail, wantPuts: 80, wantDetail: "event-dtend-equal"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictTemporalFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("temporal result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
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
				t.Errorf("temporal fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
