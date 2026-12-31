package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func runStrictAvailabilityRangeCase(t *testing.T, fake *strictAvailabilityRangeFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: strictAvailabilityFeatures(), Seed: 41,
		FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerStrictAvailability(runner)
	results := runner.RunSelected(context.Background(), []string{"19g.9b-time-range-recurrence"}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictAvailabilityRangeExpectClean(t *testing.T, fake *strictAvailabilityRangeFake) strictAvailabilityRangeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.calendars != 0 || snapshot.objects != 0 {
		t.Errorf("residual state: calendars=%d objects=%d", snapshot.calendars, snapshot.objects)
	}
	return snapshot
}

func strictAvailabilityRangePeriodsEqual(a, b []strictAvailabilityPeriod) bool {
	a = strictAvailabilityCanonicalPeriods(a)
	b = strictAvailabilityCanonicalPeriods(b)
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if !a[index].start.Equal(b[index].start) || !a[index].end.Equal(b[index].end) || a[index].kind != b[index].kind {
			return false
		}
	}
	return true
}

func TestStrictAvailabilityRangeReferenceMatrix(t *testing.T) {
	profiles := strictAvailabilityRangeProfiles()
	if len(profiles) != 15 {
		t.Fatalf("profile count = %d, want 15", len(profiles))
	}
	documents := 0
	queries := 0
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			objects := map[string][]byte{}
			for _, document := range profile.documents {
				documents++
				uid := "reference-" + profile.name + "-" + document.name + "@caldavtest.local"
				body := strictAvailabilityRangeDocument(uid, document.fixture)
				if err := strictAvailabilityValidateDocument(body, 1); err != nil {
					t.Fatalf("invalid fixture: %v", err)
				}
				if err := strictAvailabilityRangeValidateZones(body); err != nil {
					t.Fatalf("invalid fixture zones: %v", err)
				}
				objects["/calendar/"+document.name+".ics"] = body
			}
			for _, query := range profile.queries {
				queries++
				start, err := strictAvailabilityParseTime(query.start)
				if err != nil {
					t.Fatal(err)
				}
				end, err := strictAvailabilityParseTime(query.end)
				if err != nil {
					t.Fatal(err)
				}
				got, err := strictAvailabilityRangeReferencePeriods("/calendar", objects, start, end, strictAvailabilityRangeReferenceOptions{})
				if err != nil {
					t.Fatal(err)
				}
				if !strictAvailabilityRangePeriodsEqual(got, query.want) {
					t.Errorf("%s periods = %+v, want %+v", query.name, got, query.want)
				}
			}
		})
	}
	if documents != 16 || queries != 30 {
		t.Errorf("document/query counts = %d/%d, want 16/30", documents, queries)
	}
}

func TestStrictAvailabilityRangeBoundaryClassifier(t *testing.T) {
	body := strictAvailabilityRangeDocument("boundary@caldavtest.local", strictAvailabilityRangeFixtureUTC("20260202T060000Z", "20260202T180000Z", ""))
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		t.Fatal(err)
	}
	var parent *strictAvailabilityComponent
	for _, child := range root.children {
		if child.name == "VAVAILABILITY" {
			parent = child
		}
	}
	if parent == nil {
		t.Fatal("VAVAILABILITY is missing")
	}
	for _, test := range []struct {
		name      string
		start     string
		end       string
		strict    bool
		inclusive bool
	}{
		{name: "touch before", start: "20260202T000000Z", end: "20260202T060000Z", strict: false, inclusive: true},
		{name: "touch after", start: "20260202T180000Z", end: "20260203T000000Z", strict: false, inclusive: true},
		{name: "positive start", start: "20260202T060000Z", end: "20260202T080000Z", strict: true, inclusive: true},
		{name: "positive end", start: "20260202T160000Z", end: "20260202T180000Z", strict: true, inclusive: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			start, _ := strictAvailabilityParseTime(test.start)
			end, _ := strictAvailabilityParseTime(test.end)
			_, strictOverlap, err := strictAvailabilityRangeReferenceParent(parent, map[string]int{}, start, end, strictAvailabilityRangeReferenceOptions{})
			if err != nil {
				t.Fatal(err)
			}
			_, inclusiveOverlap, err := strictAvailabilityRangeReferenceParent(parent, map[string]int{}, start, end, strictAvailabilityRangeReferenceOptions{inclusiveBounds: true})
			if err != nil {
				t.Fatal(err)
			}
			if strictOverlap != test.strict || inclusiveOverlap != test.inclusive {
				t.Errorf("strict/inclusive overlap = %v/%v, want %v/%v", strictOverlap, inclusiveOverlap, test.strict, test.inclusive)
			}
		})
	}
}

func TestStrictAvailabilityRangeRequestClipping(t *testing.T) {
	var profile strictAvailabilityRangeProfile
	for _, candidate := range strictAvailabilityRangeProfiles() {
		if candidate.name == "recurrence-override" {
			profile = candidate
		}
	}
	if profile.name == "" {
		t.Fatal("recurrence override profile is missing")
	}
	objects := map[string][]byte{}
	for _, document := range profile.documents {
		body := strictAvailabilityRangeDocument("request-clip@caldavtest.local", document.fixture)
		objects["/calendar/"+document.name+".ics"] = body
	}
	query := profile.queries[0]
	start, _ := strictAvailabilityParseTime(query.start)
	end, _ := strictAvailabilityParseTime(query.end)
	components, err := strictAvailabilityRangeReferenceComponents("/calendar", objects, start, end, strictAvailabilityRangeReferenceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 1 {
		t.Fatalf("component count = %d, want one", len(components))
	}
	want := strictAvailabilityRangePeriods(
		"20260203T123000Z", "20260203T130000Z", "",
		"20260204T090000Z", "20260204T093000Z", "",
	)
	if !strictAvailabilityRangePeriodsEqual(components[0].available, want) {
		t.Errorf("clipped instances = %+v, want %+v", components[0].available, want)
	}
}

func TestStrictAvailabilityRangeZoneValidation(t *testing.T) {
	profile := strictAvailabilityRangeProfiles()[5]
	body := strictAvailabilityRangeDocument("zone@caldavtest.local", profile.documents[0].fixture)
	if err := strictAvailabilityRangeValidateZones(body); err != nil {
		t.Fatalf("valid zones rejected: %v", err)
	}
	lines := strings.Split(string(body), "\r\n")
	var withoutZone []string
	inZone := false
	for _, line := range lines {
		if line == "BEGIN:VTIMEZONE" {
			inZone = true
			continue
		}
		if line == "END:VTIMEZONE" {
			inZone = false
			continue
		}
		if !inZone {
			withoutZone = append(withoutZone, line)
		}
	}
	if err := strictAvailabilityRangeValidateZones([]byte(strings.Join(withoutZone, "\r\n"))); err == nil {
		t.Errorf("missing VTIMEZONE was accepted")
	}
	withoutOffset := []byte(strings.Replace(string(body), "TZOFFSETTO:+0530\r\n", "", 1))
	if err := strictAvailabilityRangeValidateZones(withoutOffset); err == nil {
		t.Errorf("missing TZOFFSETTO was accepted")
	}
	invalidOffset := []byte(strings.Replace(string(body), "TZOFFSETTO:+0530", "TZOFFSETTO:+2460", 1))
	if err := strictAvailabilityRangeValidateZones(invalidOffset); err == nil {
		t.Errorf("invalid UTC offset was accepted")
	}
}

func TestStrictAvailabilityRangeCompliant(t *testing.T) {
	fake := newStrictAvailabilityRangeFake("")
	result := runStrictAvailabilityRangeCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictAvailabilityRangeExpectClean(t, fake)
	reports := 0
	puts := 0
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, "REPORT ") {
			reports++
		}
		if strings.HasPrefix(request, "PUT ") {
			puts++
		}
	}
	if reports != 30 || puts != 16 {
		t.Errorf("REPORT/PUT counts = %d/%d, want 30/16", reports, puts)
	}
}

func TestStrictAvailabilityRangeFaultMatrix(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		want   harness.Status
		detail string
	}{
		{name: "fixture refused", fault: "fixture-refused", want: harness.StatusSkip},
		{name: "ignored report", fault: "ignore-report", want: harness.StatusFail, detail: "bounded-start-end"},
		{name: "zero boundary period", fault: "wrong-boundary", want: harness.StatusFail, detail: "bounded-start-end before"},
		{name: "wrong timezone offset", fault: "wrong-offset", want: harness.StatusFail, detail: "timezone-fixed-zone"},
		{name: "ignored recurrence", fault: "ignore-recurrence", want: harness.StatusFail, detail: "recurrence-daily-count"},
		{name: "ignored override", fault: "ignore-override", want: harness.StatusFail, detail: "recurrence-override"},
		{name: "ignored parent clipping", fault: "ignore-parent-clip", want: harness.StatusFail, detail: "recurrence-parent-clipping"},
		{name: "ignored request clipping", fault: "ignore-query-clip", want: harness.StatusFail, detail: "recurrence-override"},
		{name: "storage mutation", fault: "storage-mutation", want: harness.StatusFail, detail: "recurrence-daily-count"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityRangeFake(test.fault)
			result := runStrictAvailabilityRangeCase(t, fake)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictAvailabilityRangeExpectClean(t, fake)
		})
	}
}

func TestStrictAvailabilityRangeRecurrenceLimits(t *testing.T) {
	start := time.Date(2026, 2, 2, 9, 0, 0, 0, time.UTC)
	if _, err := strictAvailabilityRangeReferenceCandidates(start, "FREQ=DAILY", map[string]int{}); err == nil {
		t.Errorf("unbounded recurrence was accepted")
	}
	if _, err := strictAvailabilityRangeReferenceCandidates(start, "FREQ=DAILY;COUNT=0", map[string]int{}); err == nil {
		t.Errorf("zero COUNT was accepted")
	}
	if _, err := strictAvailabilityRangeReferenceCandidates(start, "FREQ=DAILY;COUNT=2;UNTIL=20260204T090000Z", map[string]int{}); err == nil {
		t.Errorf("COUNT with UNTIL was accepted")
	}
}
