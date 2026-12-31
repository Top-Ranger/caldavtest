package groups

import "testing"

func strictVersionWrongStateWantCounters(total, get, propfind int) map[string]int {
	return map[string]int{
		"total": total, "OPTIONS": 29, "MKCOL": 31, "PUT": 49, "GET": get,
		"PROPFIND": propfind, "PROPPATCH": 51, "VERSION-CONTROL": 26, "CHECKOUT": 8,
		"CHECKIN": 6, "UNCHECKOUT": 3, "COPY": 1, "MOVE": 3, "LOCK": 1,
		"UNLOCK": 3, "DELETE": 208,
	}
}

func strictVersionWrongStateExpectedCounters(name string) map[string]int {
	if name == "delete-accepted" {
		return strictVersionWrongStateWantCounters(1374, 434, 521)
	}
	return strictVersionWrongStateWantCounters(1368, 432, 517)
}

func strictVersionWrongStateCheckCounters(t *testing.T, fake *strictVersionLifecycleFake, name string) {
	t.Helper()
	got := fake.counters()
	want := strictVersionWrongStateExpectedCounters(name)
	if len(got) != len(want) {
		t.Fatalf("counters = %+v, want %+v", got, want)
	}
	for method, value := range want {
		if got[method] != value {
			t.Errorf("counter %s = %d, want %d; all counters = %+v", method, got[method], value, got)
		}
	}
}
