package groups

import (
	"reflect"
	"testing"
)

var strictValueExpectedProfileCounters = map[string]map[string]int{
	"independent":                   {"total": 529, "DELETE": 2, "GET": 152, "POST": 18, "PROPFIND": 357},
	"request-context":               {"total": 268, "DELETE": 10, "GET": 92, "POST": 7, "PROPFIND": 159},
	"rsvp-context":                  {"total": 225, "DELETE": 6, "GET": 72, "POST": 6, "PROPFIND": 141},
	"delegation-context":            {"total": 287, "DELETE": 6, "GET": 96, "POST": 8, "PROPFIND": 177},
	"optional-refusals":             {"total": 365, "DELETE": 11, "GET": 131, "POST": 10, "PROPFIND": 213},
	"add-context":                   {"total": 504, "DELETE": 6, "GET": 180, "POST": 15, "PROPFIND": 303},
	"cancel-context":                {"total": 721, "DELETE": 6, "GET": 264, "POST": 22, "PROPFIND": 429},
	"reply-context":                 {"total": 785, "DELETE": 7, "GET": 289, "POST": 24, "PROPFIND": 465},
	"refresh-context":               {"total": 599, "DELETE": 7, "GET": 217, "POST": 18, "PROPFIND": 357},
	"counter-context":               {"total": 661, "DELETE": 7, "GET": 241, "POST": 20, "PROPFIND": 393},
	"declinecounter-context":        {"total": 787, "DELETE": 8, "GET": 290, "POST": 24, "PROPFIND": 465},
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
	"cleanup-teardown":              {"total": 784, "DELETE": 7, "GET": 288, "POST": 24, "PROPFIND": 465},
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
