package groups

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictLimitFakeOpenSources(fake *strictLimitFake) {
	fake.sourceLimits = map[string]map[string]string{}
	for _, target := range strictLimitPropertyNames {
		fake.sourceLimits[target] = map[string]string{}
	}
}

func runStrictLimitRejectionFakeCase(t *testing.T, setup func(*strictLimitFake)) (*strictLimitFake, []harness.Result) {
	t.Helper()
	fake := newStrictLimitFake()
	strictLimitFakeOpenSources(fake)
	if setup != nil {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictLimitRejection(runner)
	runner.RunSelected(context.Background(), []string{"19d.28a-collection-limit-rejection"})
	return fake, results.Snapshot()
}

func strictLimitTestState(t *testing.T) *strictCalendarLimitState {
	t.Helper()
	min, err := strictLimitDateValue("20260101T000000Z")
	if err != nil {
		t.Fatal(err)
	}
	max, err := strictLimitDateValue("20260102T000000Z")
	if err != nil {
		t.Fatal(err)
	}
	return &strictCalendarLimitState{
		Values: map[string]string{},
		Numbers: map[string]int{
			"max-resource-size": 4096, "max-instances": 4, "max-attendees-per-instance": 2,
		},
		Dates: map[string]time.Time{"min-date-time": min, "max-date-time": max},
	}
}

func TestStrictLimitRejectionViolationTable(t *testing.T) {
	state := strictLimitTestState(t)
	harnessT := &harness.T{}
	for _, target := range strictLimitPropertyNames {
		variants := []string{"explicit"}
		if target == "min-date-time" || target == "max-date-time" {
			variants = append(variants, "overridden")
		}
		for _, variant := range variants {
			body, ok := strictLimitOverBody(harnessT, state, target, variant, "uid-"+target+"-"+variant)
			if !ok {
				t.Errorf("%s %s fixture could not be built", target, variant)
				continue
			}
			violations := strictLimitProbeViolations(state, body)
			if len(violations) != 1 || !violations[target] {
				t.Errorf("%s %s violations = %v, want only %s", target, variant, violations, target)
			}
		}
	}
	min := state.Dates["min-date-time"]
	max := state.Dates["max-date-time"]
	for _, probe := range []struct {
		name string
		body []byte
	}{
		{name: "unoverridden before minimum", body: strictLimitDocument("before", min, min.Add(-time.Second), nil, "FREQ=SECONDLY;COUNT=2", 0)},
		{name: "unoverridden after maximum", body: strictLimitDocument("after", max.Add(-time.Second), max.Add(time.Second), nil, "FREQ=SECONDLY;COUNT=2", 0)},
	} {
		if violations := strictLimitProbeViolations(state, probe.body); len(violations) != 0 {
			t.Errorf("%s violations = %v, want none", probe.name, violations)
		}
	}
}

func TestStrictLimitExtremeDateFixtures(t *testing.T) {
	harnessT := &harness.T{}
	minState := strictLimitTestState(t)
	minState.Dates["min-date-time"] = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	minState.Dates["max-date-time"] = minState.Dates["min-date-time"].Add(24 * time.Hour)
	if _, ok := strictLimitOverBody(harnessT, minState, "min-date-time", "explicit", "uid"); ok {
		t.Errorf("minimum-date fixture crossed below year 1")
	}
	maxState := strictLimitTestState(t)
	maxState.Dates["max-date-time"] = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	maxState.Dates["min-date-time"] = maxState.Dates["max-date-time"].Add(-24 * time.Hour)
	if _, ok := strictLimitOverBody(harnessT, maxState, "max-date-time", "explicit", "uid"); ok {
		t.Errorf("maximum-date fixture crossed above year 9999")
	}
	safeState := strictLimitTestState(t)
	safeState.Dates = map[string]time.Time{"max-date-time": time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, ok := strictLimitSafeDocument(safeState, "uid", 0); ok {
		t.Errorf("safe fixture crossed below year 1")
	}
}

func TestStrictLimitRejectionEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name          string
		setup         func(*strictLimitFake)
		want          harness.Status
		wantDetail    string
		wantPuts      int
		wantTransfers int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 31, wantTransfers: 10},
		{name: "whitespace responses", setup: func(fake *strictLimitFake) { fake.whitespace = true }, want: harness.StatusPass, wantPuts: 31, wantTransfers: 10},
		{name: "maximum exact rejection does not affect over-limit rules", setup: func(fake *strictLimitFake) { fake.maxExactReject = true }, want: harness.StatusPass, wantPuts: 31, wantTransfers: 10},
		{name: "wrong precondition", setup: func(fake *strictLimitFake) { fake.fault = "wrong-precondition" }, want: harness.StatusFail, wantTransfers: 10},
		{name: "wrong status", setup: func(fake *strictLimitFake) { fake.fault = "wrong-status" }, want: harness.StatusFail, wantTransfers: 10},
		{name: "accepted invalid writes", setup: func(fake *strictLimitFake) { fake.acceptInvalid = true }, want: harness.StatusFail, wantTransfers: 10},
		{name: "corrupt overwrite after rejection", setup: func(fake *strictLimitFake) { fake.fault = "corrupt-on-reject" }, want: harness.StatusFail, wantTransfers: 10},
		{name: "accepted invalid transfers", setup: func(fake *strictLimitFake) { fake.acceptTransfers = true }, want: harness.StatusFail, wantPuts: 31, wantTransfers: 10},
		{name: "MOVE removes source after rejection", setup: func(fake *strictLimitFake) { fake.fault = "move-on-reject" }, want: harness.StatusFail, wantPuts: 31, wantTransfers: 10},
		{name: "incompatible sources skip transfers", setup: func(fake *strictLimitFake) {
			for _, target := range strictLimitPropertyNames {
				fake.sourceLimits[target] = map[string]string{}
				for name, value := range fake.limits {
					fake.sourceLimits[target][name] = value
				}
			}
		}, want: harness.StatusPass, wantDetail: "source calendar violations", wantPuts: 21, wantTransfers: 0},
		{name: "source normalization skips size transfers", setup: func(fake *strictLimitFake) { fake.normalizeSource = true }, want: harness.StatusPass, wantDetail: "source normalization removed", wantPuts: 31, wantTransfers: 8},
		{name: "no advertised limits skips", setup: func(fake *strictLimitFake) { fake.limits = map[string]string{} }, want: harness.StatusSkip, wantDetail: "does not advertise"},
		{name: "single advertised limit", setup: func(fake *strictLimitFake) {
			fake.limits = map[string]string{"max-attendees-per-instance": "2"}
		}, want: harness.StatusPass, wantPuts: 5, wantTransfers: 2},
		{name: "unsafe fixture cap skips", setup: func(fake *strictLimitFake) {
			fake.limits = map[string]string{"max-resource-size": strconv.Itoa(strictLimitSizeFixtureCap + 1)}
		}, want: harness.StatusSkip, wantDetail: "no safe isolated"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictLimitRejectionFakeCase(t, probe.setup)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("limit rejection result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if probe.wantPuts != 0 && fake.puts != probe.wantPuts {
				t.Errorf("PUT count = %d, want %d", fake.puts, probe.wantPuts)
			}
			if fake.transfers != probe.wantTransfers {
				t.Errorf("transfer count = %d, want %d", fake.transfers, probe.wantTransfers)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("limit rejection fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
