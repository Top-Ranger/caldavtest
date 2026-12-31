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

func runStrictAvailabilityPriorityCase(t *testing.T, fake *strictAvailabilityPriorityFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{"19g.9a-priority-busytype"}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictAvailabilityPriorityExpectClean(t *testing.T, fake *strictAvailabilityPriorityFake) strictAvailabilityPrioritySnapshot {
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

func strictAvailabilityPriorityPeriodsEqual(a, b []strictAvailabilityPeriod) bool {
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

func TestStrictAvailabilityPriorityReferenceMatrix(t *testing.T) {
	profiles := strictAvailabilityPriorityProfiles()
	if len(profiles) != 17 {
		t.Fatalf("profile count = %d, want 17", len(profiles))
	}
	queryStart := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	queryEnd := queryStart.Add(24 * time.Hour)
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			objects := map[string][]byte{}
			for _, fixture := range profile.components {
				uid := "reference-" + profile.name + "-" + fixture.name + "@caldavtest.local"
				body := strictAvailabilityPriorityDocument(uid, fixture)
				if err := strictAvailabilityValidateDocument(body, 1); err != nil {
					t.Fatalf("invalid fixture: %v", err)
				}
				objects["/calendar/"+fixture.name+".ics"] = body
			}
			got, err := strictAvailabilityPriorityReferencePeriods("/calendar", objects, queryStart, queryEnd, strictAvailabilityPriorityReferenceOptions{})
			if err != nil {
				t.Fatal(err)
			}
			want := strictAvailabilityPrioritySlots(profile.slots)
			if !strictAvailabilityPriorityPeriodsEqual(got, want) {
				t.Errorf("periods = %+v, want %+v", got, want)
			}
		})
	}
}

func TestStrictAvailabilityPriorityCompliant(t *testing.T) {
	fake := newStrictAvailabilityPriorityFake("")
	result := runStrictAvailabilityPriorityCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictAvailabilityPriorityExpectClean(t, fake)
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
	if reports != 17 || puts != 34 {
		t.Errorf("REPORT/PUT counts = %d/%d, want 17/34", reports, puts)
	}
}

func TestStrictAvailabilityPriorityFaultMatrix(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		want   harness.Status
		detail string
	}{
		{name: "fixture refused", fault: "fixture-refused", want: harness.StatusSkip},
		{name: "ignored report", fault: "ignore-report", want: harness.StatusFail, detail: "order-absent-nine"},
		{name: "reverse priority", fault: "reverse-priority", want: harness.StatusFail, detail: "order-absent-nine"},
		{name: "wrong equal-priority tie", fault: "wrong-tie", want: harness.StatusFail, detail: "tie-busy-over-unavailable"},
		{name: "missing complete-override elision", fault: "no-elision", want: harness.StatusFail, detail: "complete-override"},
		{name: "wrong default BUSYTYPE", fault: "default-busytype", want: harness.StatusFail, detail: "tie-default-unavailable"},
		{name: "storage mutation", fault: "storage-mutation", want: harness.StatusFail, detail: "order-absent-nine"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityPriorityFake(test.fault)
			result := runStrictAvailabilityPriorityCase(t, fake)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictAvailabilityPriorityExpectClean(t, fake)
		})
	}
}
