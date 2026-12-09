package report

import (
	"bytes"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestBarCountsAndProgress(t *testing.T) {
	var buf bytes.Buffer
	total := 4
	bar := NewBar(&buf, false, func() int { return total })
	bar.Add(harness.Result{Status: harness.StatusSkip})
	bar.Add(harness.Result{Status: harness.StatusPass})
	bar.Add(harness.Result{Status: harness.StatusPass})
	bar.Add(harness.Result{Status: harness.StatusFail})
	bar.Finish()
	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	last := lines[len(lines)-1]
	for _, want := range []string{"4/4", "100%", "pass=2", "fail=1", "skip=1", "error=0"} {
		if !strings.Contains(last, want) {
			t.Errorf("final bar line %q missing %q", last, want)
		}
	}
	if !strings.Contains(out, "[##############################]") {
		t.Errorf("expected full 30-cell bar, got %q", out)
	}
}

func TestBarPartialProgress(t *testing.T) {
	var buf bytes.Buffer
	total := 4
	bar := NewBar(&buf, false, func() int { return total })
	bar.Add(harness.Result{Status: harness.StatusPass})
	bar.Finish()
	out := buf.String()
	if !strings.Contains(out, "1/4") || !strings.Contains(out, "25%") {
		t.Errorf("expected 1/4 25%% in %q", out)
	}
}
