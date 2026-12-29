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

func strictAutoVersionFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{
			"version-control":               true,
			"version-history":               true,
			"2":                             true,
			"version-controlled-collection": true,
		},
		HasVersioning: true,
		PlainHome:     "/home/",
	}
}

func runStrictAutoVersionCase(t *testing.T, fake *strictAutoVersionFake, features *discovery.Features, profiles ...strictAutoVersionProfile) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: owner, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 45 * time.Second,
	})
	if len(profiles) == 0 {
		registerVersioning(runner)
	} else {
		runner.Register(harness.Group{Name: "versioning", Cases: []harness.Case{{
			ID: strictAutoVersionCaseID, Group: "versioning", Kind: harness.Positive,
			Run: func(ctx context.Context, t *harness.T) error {
				return strictAutoVersionRunProfiles(ctx, t, profiles)
			},
		}}})
	}
	results := runner.RunSelected(context.Background(), []string{strictAutoVersionCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictAutoVersionOptions(t *testing.T, options strictAutoVersionFakeOptions, profiles ...strictAutoVersionProfile) (harness.Result, *strictAutoVersionFake) {
	t.Helper()
	fake := newStrictAutoVersionFake(options)
	result := runStrictAutoVersionCase(t, fake, strictAutoVersionFeatures(), profiles...)
	strictAutoVersionCheckCounters(t, fake)
	return result, fake
}

func strictAutoVersionProfileNamed(t *testing.T, name string) strictAutoVersionProfile {
	t.Helper()
	for _, profile := range strictAutoVersionProfiles {
		if profile.name == name {
			return profile
		}
	}
	t.Fatalf("unknown profile %q", name)
	return strictAutoVersionProfile{}
}

func strictAutoVersionExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	actual := result.Detail
	if status == harness.StatusFail || status == harness.StatusError {
		actual = strings.Split(actual, "; notes:")[0]
	}
	if result.Status != status || detail != "" && !strings.Contains(actual, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func TestStrictAutoVersionCompliantDefault(t *testing.T) {
	t.Parallel()
	result, fake := runStrictAutoVersionOptions(t, strictAutoVersionFakeOptions{})
	strictAutoVersionExpectResult(t, result, harness.StatusPass, "completed 24 applicable")
	strictAutoVersionFakeClean(t, fake)
}

func TestStrictAutoVersionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerVersioning(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictAutoVersionCaseID {
				continue
			}
			matches++
			if registered.Group != "versioning" || registered.Kind != harness.Positive || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "version-control,version-history" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.14 cases, want one", matches)
	}
}
