package groups

import (
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictTimeRangeExpectedReportCount(spec *strictTimeRangeSpec) int {
	count := len(spec.probes) + len(spec.data)
	for _, probe := range spec.probes {
		if probe.zone {
			count += 2
		}
	}
	return count
}

func TestStrictTimeRangeMatrixInventory(t *testing.T) {
	t.Parallel()
	specs := strictTimeRangeSpecs()
	if len(specs) != 40 {
		t.Fatalf("spec count = %d, want 40", len(specs))
	}
	reports, puts, data, recurrence := 0, 0, 0, 0
	for _, spec := range specs {
		reports += strictTimeRangeExpectedReportCount(spec)
		resources := 1
		if spec.resources != nil {
			resources = 2
			recurrence++
		}
		puts += len(spec.variants) * resources
		data += len(spec.data)
	}
	if reports != 279 || puts != 106 || data != 18 || recurrence != 6 {
		t.Errorf("reports/puts/data/recurrence = %d/%d/%d/%d, want 279/106/18/6", reports, puts, data, recurrence)
	}
}

func TestStrictTimeRangeMatrixWire(t *testing.T) {
	t.Parallel()
	fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{})
	result := runStrictTimeRangeMatrixCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	reports := map[string]int{}
	puts := map[string]int{}
	timezoneReports, expansions, limits := 0, 0, 0
	for _, request := range fake.requests {
		if !strings.HasPrefix(request.path, "/dav/") {
			t.Errorf("%s path %q is outside the loopback calendar home", request.method, request.path)
		}
		switch request.method {
		case "MKCALENDAR":
			if !strings.Contains(string(request.body), "calendar-timezone") {
				t.Errorf("compliant MKCALENDAR %s omitted calendar-timezone", request.path)
			}
		case "PUT":
			spec, _, _, _ := strictTimeRangeFakeIdentify(request.path, request.body)
			if spec == nil {
				t.Errorf("PUT %s has an unidentified fixture", request.path)
				continue
			}
			puts[spec.name]++
			if contentType := request.header.Get("Content-Type"); contentType != "text/calendar; charset=utf-8" {
				t.Errorf("PUT %s Content-Type = %q", request.path, contentType)
			}
		case "REPORT":
			spec := strictTimeRangeFakeSpecForPath(request.path)
			if spec == nil {
				t.Errorf("REPORT %s has an unidentified calendar", request.path)
				continue
			}
			reports[spec.name]++
			if depth := request.header.Get("Depth"); depth != "1" {
				t.Errorf("REPORT %s Depth = %q, want 1", request.path, depth)
			}
			body := string(request.body)
			if strings.Contains(body, "<C:timezone>") {
				timezoneReports++
			}
			if strings.Contains(body, "<C:expand ") {
				expansions++
			}
			if strings.Contains(body, "<C:limit-recurrence-set ") {
				limits++
			}
			root, err := strictParseXML(request.body)
			if err != nil {
				t.Errorf("REPORT %s malformed XML: %v", request.path, err)
				continue
			}
			for _, name := range []string{"time-range", "expand", "limit-recurrence-set"} {
				node := strictXMLDescendant(root, caldavNamespace, name)
				for _, attribute := range []string{"start", "end"} {
					if value := strictTimeRangeFakeAttribute(node, attribute); value != "" && !strings.HasSuffix(value, "Z") {
						t.Errorf("REPORT %s %s %s = %q, want UTC", request.path, name, attribute, value)
					}
				}
			}
		}
	}
	expectedReports := map[string]int{}
	expectedPuts := map[string]int{}
	expectedTimezone, expectedExpansions, expectedLimits := 0, 0, 0
	for _, spec := range strictTimeRangeSpecs() {
		expectedReports[spec.name] = strictTimeRangeExpectedReportCount(spec)
		resources := 1
		if spec.resources != nil {
			resources = 2
		}
		expectedPuts[spec.name] = len(spec.variants) * resources
		for _, probe := range spec.probes {
			if probe.zone {
				expectedTimezone += 2
			}
		}
		for _, probe := range spec.data {
			if probe.kind == strictTimeRangeExpandData {
				expectedExpansions++
			} else {
				expectedLimits++
			}
		}
	}
	if !reflect.DeepEqual(reports, expectedReports) {
		t.Errorf("per-spec REPORT inventory differs: got %+v want %+v", reports, expectedReports)
	}
	if !reflect.DeepEqual(puts, expectedPuts) {
		t.Errorf("per-spec PUT inventory differs: got %+v want %+v", puts, expectedPuts)
	}
	if timezoneReports != expectedTimezone || expansions != expectedExpansions || limits != expectedLimits {
		t.Errorf("timezone/expand/limit REPORTs = %d/%d/%d, want %d/%d/%d", timezoneReports, expansions, limits, expectedTimezone, expectedExpansions, expectedLimits)
	}
}

func TestStrictTimeRangeMatrixRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerStrictFilters(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictTimeRangeMatrixCaseID {
				continue
			}
			found++
			if testCase.Group != "strict-filters" || testCase.Kind != harness.Positive || testCase.Run == nil || !reflect.DeepEqual(testCase.Requires, []string{"calendar-access"}) || testCase.RequiresFunc == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}
