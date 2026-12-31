package groups

import (
	"reflect"
	"testing"
)

func strictITIPExpectedProfileCounters(name string) map[string]int {
	switch name {
	case "unsupported":
		return map[string]int{"total": 438, "DELETE": 2, "MKCALENDAR": 1, "POST": 23, "PROPFIND": 412}
	case "registration-gate":
		return map[string]int{"total": 0}
	case "setup-mutation":
		return map[string]int{"total": 439, "DELETE": 2, "MKCALENDAR": 1, "POST": 23, "PROPFIND": 413}
	case "setup-put-refused":
		return map[string]int{"total": 698, "DELETE": 8, "GET": 24, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 630, "PUT": 11}
	case "general-control-mutation":
		return map[string]int{"total": 62, "POST": 2, "PROPFIND": 60}
	case "general-refusal-mutation":
		return map[string]int{"total": 47, "DELETE": 1, "GET": 1, "POST": 1, "PROPFIND": 44}
	case "general-accept-invalid":
		return map[string]int{"total": 79, "POST": 3, "PROPFIND": 76}
	case "general-state-leak":
		return map[string]int{"total": 81, "DELETE": 1, "GET": 1, "POST": 3, "PROPFIND": 76}
	case "freebusy-control-mutation":
		return map[string]int{"total": 419, "POST": 23, "PROPFIND": 396}
	case "freebusy-accept-invalid", "freebusy-wrong-status", "freebusy-wrong-precondition":
		return map[string]int{"total": 453, "POST": 25, "PROPFIND": 428}
	case "freebusy-state-leak":
		return map[string]int{"total": 455, "DELETE": 1, "GET": 1, "POST": 25, "PROPFIND": 428}
	case "implicit-accept":
		return map[string]int{"total": 484, "DELETE": 5, "GET": 3, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 450, "PUT": 1}
	case "implicit-wrong-status", "implicit-wrong-precondition":
		return map[string]int{"total": 482, "DELETE": 4, "GET": 2, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 450, "PUT": 1}
	case "implicit-state-leak":
		return map[string]int{"total": 484, "DELETE": 5, "GET": 3, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 450, "PUT": 1}
	case "implicit-accept-copy":
		return map[string]int{"total": 571, "COPY": 1, "DELETE": 7, "GET": 12, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 522, "PUT": 4}
	case "implicit-source-mutation":
		return map[string]int{"total": 680, "COPY": 2, "DELETE": 9, "GET": 24, "MKCALENDAR": 1, "MKCOL": 1, "MOVE": 1, "POST": 23, "PROPFIND": 612, "PUT": 7}
	case "cleanup-refused":
		return map[string]int{"total": 1101, "DELETE": 2, "MKCALENDAR": 1, "POST": 62, "PROPFIND": 1036}
	case "cleanup-intermediate-refused":
		return map[string]int{"total": 1807, "DELETE": 6, "GET": 5, "MKCALENDAR": 1, "POST": 103, "PROPFIND": 1692}
	case "cross-origin":
		return map[string]int{"total": 6, "PROPFIND": 6}
	default:
		return nil
	}
}

func strictITIPCheckProfileCounters(t *testing.T, fake *strictSchedulingFake, name string) {
	t.Helper()
	fake.mu.Lock()
	counters := strictITIPCounters(fake.itipMatrix)
	fake.mu.Unlock()
	t.Logf("counters: %v", counters)
	want := strictITIPExpectedProfileCounters(name)
	if want == nil {
		t.Fatalf("no counter expectation for %s", name)
	}
	if !reflect.DeepEqual(counters, want) {
		t.Errorf("counters = %v, want %v", counters, want)
	}
}
