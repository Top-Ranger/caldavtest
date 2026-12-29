package groups

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictTimeRangeMatrixCaseID = "19d.26-time-range-component-matrix"

func runStrictTimeRangeMatrixCase(t *testing.T, fake *strictTimeRangeFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens:    map[string]bool{"calendar-access": true},
		HasCalendar:  true,
		CalendarHome: "/dav/",
		PlainHome:    "/dav/",
		Allow:        map[string]bool{},
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 33,
		FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second,
	})
	registerStrictFilters(runner)
	results := runner.RunSelected(context.Background(), []string{strictTimeRangeMatrixCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func TestStrictTimeRangeMatrixExpandedDurationControl(t *testing.T) {
	t.Parallel()
	fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{expandedDuration: true})
	result := runStrictTimeRangeMatrixCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.residual != 0 || !snapshot.baseline {
		t.Errorf("residual/baseline = %d/%t, want 0/true", snapshot.residual, snapshot.baseline)
	}
}

func TestStrictTimeRangeMatrixCompliant(t *testing.T) {
	t.Parallel()
	fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{})
	result := runStrictTimeRangeMatrixCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.residual != 0 || !snapshot.baseline {
		t.Errorf("residual/baseline = %d/%t, want 0/true", snapshot.residual, snapshot.baseline)
	}
}
