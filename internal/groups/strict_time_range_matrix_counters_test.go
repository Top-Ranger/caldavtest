package groups

import (
	"reflect"
	"testing"

	"caldavtest/internal/harness"
)

func strictTimeRangeCounterMap(total, mkcalendar, put, get, propfind, report, delete int) map[string]int {
	return map[string]int{
		"total": total, "MKCALENDAR": mkcalendar, "PUT": put, "GET": get,
		"PROPFIND": propfind, "REPORT": report, "DELETE": delete,
	}
}

func TestStrictTimeRangeMatrixExactCounters(t *testing.T) {
	t.Parallel()
	fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{})
	result := runStrictTimeRangeMatrixCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	want := strictTimeRangeCounterMap(1595, 40, 106, 438, 294, 279, 438)
	if got := fake.snapshot().counters; !reflect.DeepEqual(got, want) {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
}

func TestStrictTimeRangeMatrixTargetedCounters(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		want   map[string]int
	}{
		{name: "targeted failure", fault: "missing-href", status: harness.StatusFail, want: strictTimeRangeCounterMap(38, 1, 3, 12, 9, 1, 12)},
		{name: "cleanup failure", fault: "cleanup-refused", status: harness.StatusError, want: strictTimeRangeCounterMap(40, 1, 3, 9, 9, 6, 12)},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake := newStrictTimeRangeFake(strictTimeRangeFakeOptions{fault: test.fault, onlySpec: "vevent-dtend", spec: "vevent-dtend"})
			result := runStrictTimeRangeMatrixCase(t, fake)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s: %s", result.Status, test.status, result.Detail)
			}
			if got := fake.snapshot().counters; !reflect.DeepEqual(got, test.want) {
				t.Errorf("counters = %+v, want %+v", got, test.want)
			}
		})
	}
}
