package report

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestJSONReporterWritesResults(t *testing.T) {
	results := &harness.Results{Items: []harness.Result{{
		Case: harness.Case{
			ID: "1.1-x", Group: "g", Kind: harness.Negative,
			// Func fields must not break encoding.
			RequiresFunc: func(*discovery.Features) bool { return true },
			Run:          func(context.Context, *harness.T) error { return nil },
		},
		Status:   harness.StatusFail,
		Detail:   "boom",
		Duration: 1500 * time.Millisecond,
	}}}
	results.AddCleanupError(errors.New("cleanup boom"))
	out := filepath.Join(t.TempDir(), "r.json")
	if err := Reporters("json", out)[0].Write(results, &discovery.Features{HasCalendar: true}, &config.Config{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Results []struct {
			ID, Group, Kind, Status, Detail, Duration string
		} `json:"results"`
		Features      struct{ HasCalendar bool } `json:"features"`
		CleanupErrors []string                   `json:"cleanupErrors"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	if len(doc.Results) != 1 || doc.Results[0].ID != "1.1-x" || doc.Results[0].Kind != "N" ||
		doc.Results[0].Status != "FAIL" || doc.Results[0].Detail != "boom" || !doc.Features.HasCalendar ||
		len(doc.CleanupErrors) != 1 || doc.CleanupErrors[0] != "cleanup boom" {
		t.Errorf("unexpected document: %s", data)
	}
}

func TestLogFileIncludesCleanupErrors(t *testing.T) {
	results := &harness.Results{}
	results.AddCleanupError(errors.New("cleanup boom"))
	out := filepath.Join(t.TempDir(), "run.log")
	if err := WriteLogFile(out, results, &discovery.Features{}, &config.Config{}, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "## cleanup errors\ncleanup boom") {
		t.Errorf("log file missing cleanup error: %s", data)
	}
}

func TestCleanupErrorsAppearInConsoleAndJUnit(t *testing.T) {
	results := &harness.Results{}
	results.AddCleanupError(errors.New("cleanup <boom>"))
	for _, format := range []string{"console", "junit"} {
		out := filepath.Join(t.TempDir(), "report."+format)
		if err := Reporters(format, out)[0].Write(results, &discovery.Features{}, &config.Config{}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if format == "console" && !strings.Contains(string(data), "cleanup error: cleanup <boom>") {
			t.Errorf("console report missing cleanup error: %s", data)
		}
		if format == "junit" && (!strings.Contains(string(data), `tests="1"`) || !strings.Contains(string(data), "cleanup &lt;boom&gt;")) {
			t.Errorf("JUnit report missing cleanup error: %s", data)
		}
	}
}
