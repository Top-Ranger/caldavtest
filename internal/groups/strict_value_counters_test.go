package groups

import (
	"reflect"
	"testing"
)

var strictValueExpectedProfileCounters = map[string]map[string]int{
	"independent":                   {"total": 529, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 357},
	"request-context":               {"total": 233, "DELETE": 10, "GET": 76, "POST": 6, "PROPFIND": 141},
	"rsvp-context":                  {"total": 163, "DELETE": 6, "GET": 48, "POST": 4, "PROPFIND": 105},
	"delegation-context":            {"total": 256, "DELETE": 6, "GET": 84, "POST": 7, "PROPFIND": 159},
	"optional-refusals":             {"total": 324, "DELETE": 9, "GET": 90, "POST": 8, "PROPFIND": 216, "PUT": 1},
	"add-context":                   {"total": 585, "DELETE": 10, "GET": 224, "POST": 13, "PROPFIND": 336, "PUT": 2},
	"cancel-context":                {"total": 659, "DELETE": 6, "GET": 240, "POST": 20, "PROPFIND": 393},
	"reply-context":                 {"total": 908, "DELETE": 13, "GET": 387, "POST": 23, "PROPFIND": 483, "PUT": 2},
	"refresh-context":               {"total": 698, "DELETE": 13, "GET": 291, "POST": 17, "PROPFIND": 375, "PUT": 2},
	"counter-context":               {"total": 768, "DELETE": 13, "GET": 323, "POST": 19, "PROPFIND": 411, "PUT": 2},
	"declinecounter-context":        {"total": 959, "DELETE": 12, "GET": 386, "POST": 23, "PROPFIND": 536, "PUT": 2},
	"vtodo-request-independent":     {"total": 529, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 357},
	"vjournal-publish-independent":  {"total": 475, "DELETE": 2, "GET": 136, "POST": 16, "PROPFIND": 321},
	"vfreebusy-publish-independent": {"total": 232, "DELETE": 2, "GET": 64, "POST": 7, "PROPFIND": 159},
	"freebusy-rejected":             {"total": 417, "GET": 99, "POST": 15, "PROPFIND": 303},
	"freebusy-adaptive":             {"total": 417, "GET": 99, "POST": 15, "PROPFIND": 303},
	"nondefault-general-error":      {"total": 529, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 357},
	"recipient-failure":             {"total": 529, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 357},
	"cross-origin":                  {"total": 490, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 318},
	"unsupported":                   {"total": 67, "GET": 15, "POST": 1, "PROPFIND": 51},
	"registration-gate":             {"total": 0},
	"accept-invalid":                {"total": 102, "DELETE": 5, "GET": 26, "POST": 2, "PROPFIND": 69},
	"control-mutation":              {"total": 70, "DELETE": 2, "GET": 16, "POST": 1, "PROPFIND": 51},
	"unrelated-addition":            {"total": 75, "DELETE": 5, "GET": 18, "POST": 1, "PROPFIND": 51},
	"refusal-mutation":              {"total": 72, "DELETE": 3, "GET": 17, "POST": 1, "PROPFIND": 51},
	"organizer-wrong-status":        {"total": 475, "DELETE": 2, "GET": 136, "POST": 16, "PROPFIND": 321},
	"organizer-wrong-precondition":  {"total": 475, "DELETE": 2, "GET": 136, "POST": 16, "PROPFIND": 321},
	"freebusy-wrong-status":         {"total": 92, "GET": 21, "POST": 2, "PROPFIND": 69},
	"freebusy-wrong-precondition":   {"total": 92, "GET": 21, "POST": 2, "PROPFIND": 69},
	"stale-mutation":                {"total": 197, "DELETE": 8, "GET": 61, "POST": 5, "PROPFIND": 123},
	"cleanup-refused":               {"total": 531, "DELETE": 2, "GET": 154, "POST": 18, "PROPFIND": 357},
	"cleanup-teardown":              {"total": 905, "DELETE": 13, "GET": 384, "POST": 23, "PROPFIND": 483, "PUT": 2},
}

func strictValueCheckCounters(t *testing.T, model *strictValueFake, name string) {
	t.Helper()
	want, exists := strictValueExpectedProfileCounters[name]
	if !exists {
		t.Fatalf("no counter expectation for %s", name)
	}
	if got := strictValueCounters(model); !reflect.DeepEqual(got, want) {
		t.Errorf("counters = %v, want %v", got, want)
	}
}
