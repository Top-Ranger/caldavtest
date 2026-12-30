package groups

import (
	"reflect"
	"testing"
)

func strictXCardTemporalCounterMap(total, deletes, gets, mkcols, propfinds, puts, reports int) map[string]int {
	counters := map[string]int{"total": total}
	for method, value := range map[string]int{
		"DELETE": deletes, "GET": gets, "MKCOL": mkcols, "PROPFIND": propfinds, "PUT": puts, "REPORT": reports,
	} {
		if value != 0 {
			counters[method] = value
		}
	}
	return counters
}

var strictXCardTemporalProfileCounters = map[string]map[string]int{
	"compliant":                 strictXCardTemporalCounterMap(33, 5, 14, 1, 1, 4, 8),
	"normalized":                strictXCardTemporalCounterMap(33, 5, 14, 1, 1, 4, 8),
	"absolute hrefs":            strictXCardTemporalCounterMap(33, 5, 14, 1, 1, 4, 8),
	"top-level report refusals": strictXCardTemporalCounterMap(33, 5, 14, 1, 1, 4, 8),
	"text vCard not advertised": strictXCardTemporalCounterMap(4, 1, 1, 1, 1, 0, 0),
	"xCard not advertised":      strictXCardTemporalCounterMap(4, 1, 1, 1, 1, 0, 0),
	"registration gate":         strictXCardTemporalCounterMap(0, 0, 0, 0, 0, 0, 0),
	"source rejected":           strictXCardTemporalCounterMap(7, 2, 2, 1, 1, 1, 0),
	"control refused":           strictXCardTemporalCounterMap(9, 2, 4, 1, 1, 1, 0),
	"wrong refusal":             strictXCardTemporalCounterMap(23, 4, 10, 1, 1, 3, 4),
	"schema-invalid success":    strictXCardTemporalCounterMap(23, 4, 10, 1, 1, 3, 4),
	"semantic mutation":         strictXCardTemporalCounterMap(23, 4, 10, 1, 1, 3, 4),
	"temporal mutation":         strictXCardTemporalCounterMap(9, 2, 4, 1, 1, 1, 0),
	"refusal mutation":          strictXCardTemporalCounterMap(26, 4, 11, 1, 1, 3, 6),
	"report wrong precondition": strictXCardTemporalCounterMap(24, 4, 10, 1, 1, 3, 5),
	"report duplicate":          strictXCardTemporalCounterMap(24, 4, 10, 1, 1, 3, 5),
	"cleanup refused":           strictXCardTemporalCounterMap(32, 5, 13, 1, 1, 4, 8),
	"cross-origin":              strictXCardTemporalCounterMap(24, 4, 10, 1, 1, 3, 5),
}

func strictXCardTemporalCheckCounters(t *testing.T, fake *strictXCardTemporalFake, profile string) {
	t.Helper()
	want, ok := strictXCardTemporalProfileCounters[profile]
	if !ok {
		t.Fatalf("no counters pinned for %q", profile)
	}
	if got := fake.counters(); !reflect.DeepEqual(got, want) {
		t.Errorf("counters = %v, want %v", got, want)
	}
}
