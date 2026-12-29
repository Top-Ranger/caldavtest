package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictForkRollbackFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{
			"version-control": true, "checkout-in-place": true, "version-history": true,
			"working-resource": true, "2": true,
		},
		HasVersioning: true,
		PlainHome:     "/home/",
	}
}

func runStrictForkRollbackCase(t *testing.T, fake *strictForkRollbackFake, features *discovery.Features, profiles ...strictForkRollbackProfile) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: owner, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 60 * time.Second,
	})
	if len(profiles) == 0 {
		registerVersioning(runner)
	} else {
		runner.Register(harness.Group{Name: "versioning", Cases: []harness.Case{{
			ID: strictForkRollbackCaseID, Group: "versioning", Kind: harness.Negative,
			Run: func(ctx context.Context, t *harness.T) error {
				return strictForkRollbackRunProfiles(ctx, t, profiles)
			},
		}}})
	}
	results := runner.RunSelected(context.Background(), []string{strictForkRollbackCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictForkRollbackOptions(t *testing.T, options strictForkRollbackFakeOptions, profiles ...strictForkRollbackProfile) (harness.Result, *strictForkRollbackFake) {
	t.Helper()
	fake := newStrictForkRollbackFake(options)
	result := runStrictForkRollbackCase(t, fake, strictForkRollbackFeatures(), profiles...)
	strictForkRollbackCheckCounters(t, fake)
	return result, fake
}

func strictForkRollbackProfileNamed(t *testing.T, name string) strictForkRollbackProfile {
	t.Helper()
	for _, profile := range strictForkRollbackProfiles {
		if profile.name == name {
			return profile
		}
	}
	t.Fatalf("unknown profile %q", name)
	return strictForkRollbackProfile{}
}

func strictForkRollbackExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	actual := result.Detail
	if status == harness.StatusFail || status == harness.StatusError {
		actual = strings.Split(actual, "; notes:")[0]
	}
	if result.Status != status || detail != "" && !strings.Contains(actual, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func TestStrictForkRollbackCompliantDefault(t *testing.T) {
	t.Parallel()
	result, fake := runStrictForkRollbackOptions(t, strictForkRollbackFakeOptions{})
	strictForkRollbackExpectResult(t, result, harness.StatusPass, "completed 14 applicable")
	strictForkRollbackWire(t, fake)
	strictForkRollbackFakeClean(t, fake)
}

func TestStrictForkRollbackRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerVersioning(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictForkRollbackCaseID {
				continue
			}
			matches++
			if registered.Group != "versioning" || registered.Kind != harness.Negative || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "version-control,checkout-in-place,version-history" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.14a cases, want one", matches)
	}
}
