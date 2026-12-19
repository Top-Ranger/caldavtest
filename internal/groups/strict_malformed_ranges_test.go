package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictMalformedRangesEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictFiltersFake)
		want        harness.Status
		wantReports int
		wantNote    string
	}{
		{name: "compliant 403 valid-filter", want: harness.StatusPass, wantReports: 40},
		{name: "compliant 409 valid-filter", setup: func(fake *strictFiltersFake) {
			fake.rangeErrorStatus = 409
		}, want: harness.StatusPass, wantReports: 40},
		{name: "response variations", setup: func(fake *strictFiltersFake) {
			fake.absoluteHrefs = true
			fake.cdata = true
		}, want: harness.StatusPass, wantReports: 40},
		{name: "wrong precondition fails", setup: func(fake *strictFiltersFake) {
			fake.rangeErrorPrecondition = "supported-filter"
		}, want: harness.StatusFail, wantReports: 40},
		{name: "bypassed validation fails", setup: func(fake *strictFiltersFake) {
			fake.ignoreRangeValidation = true
		}, want: harness.StatusFail, wantReports: 40},
		{name: "valid control rejection prevents vacuous pass", setup: func(fake *strictFiltersFake) {
			fake.openEndedMode = "require-both"
		}, want: harness.StatusError, wantReports: 1},
		{name: "VFREEBUSY unavailable skips only variant", setup: func(fake *strictFiltersFake) {
			fake.rejectFreeBusy = true
		}, want: harness.StatusPass, wantReports: 30, wantNote: "VFREEBUSY variant skipped"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictFiltersFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictFiltersFakeCase(t, "19d.27-malformed-range-xml", setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Fatalf("malformed range result = %+v, want %s containing %q", items, probe.want, probe.wantNote)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("malformed-range fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictMalformedRangeVariantCounts(t *testing.T) {
	if got := len(strictMalformedRangeVariants(false)); got != 7 {
		t.Fatalf("time-range variants = %d, want 7", got)
	}
	if got := len(strictMalformedRangeVariants(true)); got != 9 {
		t.Fatalf("required-attribute variants = %d, want 9", got)
	}
}
