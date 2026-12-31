package groups

import (
	"reflect"
	"testing"
)

func strictCurrentPrincipalCounterMap(total int, methods map[string]int) map[string]int {
	counters := map[string]int{"total": total}
	for method, count := range methods {
		if count != 0 {
			counters[method] = count
		}
	}
	return counters
}

var strictCurrentPrincipalProfileCounters = map[string]map[string]int{
	"compliant":                  strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"absolute hrefs":             strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"alternate alias":            strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"patch wrong status":         strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"patch missing precondition": strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"patch high level":           strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
	"patch accept":               strictCurrentPrincipalCounterMap(16, map[string]int{"DELETE": 3, "GET": 3, "MKCOL": 1, "PROPFIND": 6, "PROPPATCH": 1, "PUT": 2}),
	"patch mutate":               strictCurrentPrincipalCounterMap(18, map[string]int{"DELETE": 3, "GET": 4, "MKCOL": 1, "PROPFIND": 7, "PROPPATCH": 1, "PUT": 2}),
	"patch malformed":            strictCurrentPrincipalCounterMap(16, map[string]int{"DELETE": 3, "GET": 3, "MKCOL": 1, "PROPFIND": 6, "PROPPATCH": 1, "PUT": 2}),
	"copy alice value":           strictCurrentPrincipalCounterMap(57, map[string]int{"COPY": 1, "DELETE": 10, "GET": 17, "MKCOL": 3, "PROPFIND": 16, "PROPPATCH": 4, "PUT": 6}),
	"content mutation":           strictCurrentPrincipalCounterMap(54, map[string]int{"COPY": 1, "DELETE": 10, "GET": 16, "MKCOL": 3, "PROPFIND": 14, "PROPPATCH": 4, "PUT": 6}),
	"move source remains":        strictCurrentPrincipalCounterMap(88, map[string]int{"COPY": 2, "DELETE": 16, "GET": 29, "MKCOL": 4, "MOVE": 1, "PROPFIND": 24, "PROPPATCH": 4, "PUT": 8}),
	"transfer refused":           strictCurrentPrincipalCounterMap(102, map[string]int{"COPY": 2, "DELETE": 20, "GET": 37, "MKCOL": 5, "MOVE": 2, "PROPFIND": 23, "PROPPATCH": 4, "PUT": 9}),
	"transfer status":            strictCurrentPrincipalCounterMap(53, map[string]int{"COPY": 1, "DELETE": 10, "GET": 15, "MKCOL": 3, "PROPFIND": 14, "PROPPATCH": 4, "PUT": 6}),
	"bob denied":                 strictCurrentPrincipalCounterMap(15, map[string]int{"DELETE": 3, "GET": 3, "MKCOL": 1, "PROPFIND": 6, "PUT": 2}),
	"unauth denied":              strictCurrentPrincipalCounterMap(112, map[string]int{"COPY": 2, "DELETE": 20, "GET": 37, "MKCOL": 5, "MOVE": 2, "PROPFIND": 33, "PROPPATCH": 4, "PUT": 9}),
	"unauth href":                strictCurrentPrincipalCounterMap(58, map[string]int{"COPY": 1, "DELETE": 10, "GET": 17, "MKCOL": 3, "PROPFIND": 17, "PROPPATCH": 4, "PUT": 6}),
	"same principal":             strictCurrentPrincipalCounterMap(4, map[string]int{"PROPFIND": 4}),
	"cross-origin principal":     strictCurrentPrincipalCounterMap(1, map[string]int{"PROPFIND": 1}),
	"cleanup refused":            strictCurrentPrincipalCounterMap(112, map[string]int{"COPY": 2, "DELETE": 40, "GET": 17, "MKCOL": 5, "MOVE": 2, "PROPFIND": 33, "PROPPATCH": 4, "PUT": 9}),
	"registration gate":          strictCurrentPrincipalCounterMap(0, map[string]int{}),
	"cross-origin location":      strictCurrentPrincipalCounterMap(153, map[string]int{"COPY": 2, "DELETE": 40, "GET": 57, "MKCOL": 5, "MOVE": 2, "PROPFIND": 34, "PROPPATCH": 4, "PUT": 9}),
}

func strictCurrentPrincipalCheckCounters(t *testing.T, fake *strictCurrentPrincipalFake, profile string) {
	t.Helper()
	want, ok := strictCurrentPrincipalProfileCounters[profile]
	if !ok {
		t.Fatalf("no counters pinned for %q", profile)
	}
	if got := fake.counters(); !reflect.DeepEqual(got, want) {
		t.Errorf("counters = %v, want %v", got, want)
	}
}
