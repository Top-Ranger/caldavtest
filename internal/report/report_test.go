package report

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
		Features struct{ HasCalendar bool } `json:"features"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	if len(doc.Results) != 1 || doc.Results[0].ID != "1.1-x" || doc.Results[0].Kind != "N" ||
		doc.Results[0].Status != "FAIL" || doc.Results[0].Detail != "boom" || !doc.Features.HasCalendar {
		t.Errorf("unexpected document: %s", data)
	}
}
