package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictTimeRangeMatrixReducedProfiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictTimeRangeFakeOptions
		status  harness.Status
		detail  string
	}{
		{name: "calendar-timezone fallback", options: strictTimeRangeFakeOptions{fault: "extended-refusal", onlySpec: "vevent-dtend", spec: "vevent-dtend"}, status: harness.StatusPass, detail: "profiles are reduced"},
		{name: "adaptive variant refusal", options: strictTimeRangeFakeOptions{fault: "adaptive-refusal", onlySpec: "vevent-zero-duration", spec: "vevent-zero-duration", variant: "floating"}, status: harness.StatusPass, detail: "variant skipped"},
		{name: "PUT cross-origin redirect", options: strictTimeRangeFakeOptions{fault: "put-redirect", onlySpec: "vevent-dtend", spec: "vevent-dtend", variant: "floating"}, status: harness.StatusPass, detail: "cross-origin Location was not followed"},
		{name: "simple calendar refusal", options: strictTimeRangeFakeOptions{fault: "simple-refusal", onlySpec: "vevent-dtend", spec: "vevent-dtend"}, status: harness.StatusSkip, detail: "no time-range profile could be executed"},
		{name: "setup cross-origin redirect", options: strictTimeRangeFakeOptions{fault: "setup-redirect", onlySpec: "vevent-dtend", spec: "vevent-dtend"}, status: harness.StatusSkip, detail: "cross-origin Location was not followed"},
		{name: "REPORT cross-origin redirect", options: strictTimeRangeFakeOptions{fault: "report-redirect", onlySpec: "vevent-dtend", spec: "vevent-dtend"}, status: harness.StatusSkip, detail: "cross-origin Location was not followed"},
		{name: "cross-origin response href", options: strictTimeRangeFakeOptions{fault: "cross-origin-href", onlySpec: "vevent-dtend", spec: "vevent-dtend"}, status: harness.StatusSkip, detail: "cross-origin href was not followed"},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake := newStrictTimeRangeFake(test.options)
			result := runStrictTimeRangeMatrixCase(t, fake)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s: %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			snapshot := fake.snapshot()
			if snapshot.residual != 0 || !snapshot.baseline {
				t.Errorf("residual/baseline = %d/%t, want 0/true", snapshot.residual, snapshot.baseline)
			}
		})
	}
}

func TestStrictTimeRangeMatrixTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		fault   string
		spec    string
		variant string
		status  harness.Status
		detail  string
	}{
		{name: "missing href", fault: "missing-href", spec: "vevent-dtend", status: harness.StatusFail, detail: "response hrefs"},
		{name: "extra href", fault: "extra-href", spec: "vevent-dtend", status: harness.StatusFail, detail: "response hrefs"},
		{name: "duplicate href", fault: "duplicate-href", spec: "vevent-dtend", status: harness.StatusFail, detail: "duplicate response href"},
		{name: "wrong boundary", fault: "wrong-boundary", spec: "vevent-dtend", status: harness.StatusFail, detail: "response hrefs"},
		{name: "ignored request timezone", fault: "ignored-timezone", spec: "vevent-dtend", status: harness.StatusFail, detail: "response hrefs"},
		{name: "ordinary fixture refusal", fault: "ordinary-refusal", spec: "vevent-dtend", variant: "utc", status: harness.StatusError, detail: "ordinary valid fixture"},
		{name: "wrong adaptive precondition", fault: "wrong-precondition", spec: "vevent-zero-duration", variant: "utc", status: harness.StatusError, detail: "wrong precondition"},
		{name: "adaptive refusal mutation", fault: "adaptive-mutation", spec: "vevent-zero-duration", variant: "floating", status: harness.StatusError, detail: "remains present after refusal"},
		{name: "calendar refusal mutation", fault: "extended-mutation", spec: "vevent-dtend", status: harness.StatusError, detail: "remains present after refusal"},
		{name: "missing calendar timezone", fault: "missing-timezone", spec: "vevent-dtend", status: harness.StatusError, detail: "omitted the requested calendar-timezone"},
		{name: "refusal baseline unavailable", fault: "refusal-home-refused", spec: "vevent-dtend", status: harness.StatusError, detail: "home baseline unavailable after refusal"},
		{name: "final baseline unavailable", fault: "final-home-refused", spec: "vevent-dtend", status: harness.StatusError, detail: "final home baseline unavailable"},
		{name: "PUT redirect mutation", fault: "put-redirect-mutation", spec: "vevent-dtend", variant: "utc", status: harness.StatusError, detail: "remains present after refusal"},
		{name: "expansion recurrence leak", fault: "expansion-leak-rrule", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "retains RRULE"},
		{name: "expansion timezone leak", fault: "expansion-timezone", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "retains a TZID reference"},
		{name: "expansion wrong override", fault: "expansion-wrong-override", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "DTSTART"},
		{name: "expansion missing instance", fault: "expansion-missing-instance", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "expanded component count"},
		{name: "expansion extra component", fault: "expansion-extra-component", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "expanded component count"},
		{name: "limit ignores original range", fault: "limit-ignore-original", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "response hrefs"},
		{name: "limit adds unrelated override", fault: "limit-extra-override", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "response hrefs"},
		{name: "limit expands master", fault: "limit-expand-master", spec: "vevent-recurrence", variant: "utc", status: harness.StatusFail, detail: "component count"},
		{name: "limit ignores thisandfuture", fault: "limit-ignore-range", spec: "vevent-recurrence-thisandfuture", variant: "utc", status: harness.StatusFail, detail: "response hrefs"},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{fault: test.fault, onlySpec: test.spec, spec: test.spec, variant: test.variant})
			result := runStrictTimeRangeMatrixCase(t, fake)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s: %s", result.Status, test.status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			snapshot := fake.snapshot()
			if snapshot.residual != 0 || !snapshot.baseline {
				t.Errorf("residual/baseline = %d/%t, want 0/true", snapshot.residual, snapshot.baseline)
			}
		})
	}
}

func TestStrictTimeRangeMatrixCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE"},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE"},
		{fault: "cleanup-mutate-baseline", detail: "original home"},
	} {
		test := test
		t.Run(test.fault, func(t *testing.T) {
			t.Parallel()
			fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{fault: test.fault, onlySpec: "vevent-dtend", spec: "vevent-dtend"})
			result := runStrictTimeRangeMatrixCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
		})
	}
}
