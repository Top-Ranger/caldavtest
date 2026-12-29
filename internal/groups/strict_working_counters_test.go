package groups

import (
	"reflect"
	"testing"
)

func strictWorkingExpectedCounters(name string) map[string]int {
	switch name {
	case "TestStrictWorkingCompliantDefault":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCompliantVariants/relative-hrefs":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCompliantVariants/response-bodies":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCompliantVariants/status-200":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCompliantVariants/discouraged-forks-with-fork-ok":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingReduced/apply-checkout-forbidden":
		return map[string]int{"total": 75, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 27, "PROPFIND": 29, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 2, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingReduced/checkin-forbidden":
		return map[string]int{"total": 153, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 59, "PROPFIND": 67, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 2, "DELETE": 9}
	case "TestStrictWorkingReduced/cross-origin-checkin-location":
		return map[string]int{"total": 51, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 17, "PROPFIND": 16, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingReduced/outside-prefix-checkin-location":
		return map[string]int{"total": 51, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 17, "PROPFIND": 16, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingSkip/home-refused":
		return map[string]int{"total": 1, "PROPFIND": 1}
	case "TestStrictWorkingSkip/mkcol-refused":
		return map[string]int{"total": 3, "MKCOL": 1, "PROPFIND": 2}
	case "TestStrictWorkingSkip/put-refused":
		return map[string]int{"total": 8, "MKCOL": 1, "PUT": 1, "GET": 2, "PROPFIND": 2, "DELETE": 2}
	case "TestStrictWorkingSkip/options-refused":
		return map[string]int{"total": 23, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/no-working-resource-token":
		return map[string]int{"total": 23, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/no-version-control-token":
		return map[string]int{"total": 23, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/no-history-collection":
		return map[string]int{"total": 23, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/options-cross-origin":
		return map[string]int{"total": 23, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/baseline-versioned":
		return map[string]int{"total": 24, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 5, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingSkip/history-outside-prefix":
		return map[string]int{"total": 28, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 7, "PROPPATCH": 2, "VERSION-CONTROL": 1, "DELETE": 6}
	case "TestStrictWorkingSkip/cross-origin-history":
		return map[string]int{"total": 28, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 7, "PROPPATCH": 2, "VERSION-CONTROL": 1, "DELETE": 6}
	case "TestStrictWorkingSkip/cross-origin-checkout-location":
		return map[string]int{"total": 32, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 10, "PROPFIND": 7, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/malformed-options":
		return map[string]int{"total": 21, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 6, "PROPFIND": 3, "PROPPATCH": 2, "DELETE": 6}
	case "TestStrictWorkingTargetedFailures/version-control-500":
		return map[string]int{"total": 24, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 7, "PROPFIND": 4, "PROPPATCH": 2, "VERSION-CONTROL": 1, "DELETE": 6}
	case "TestStrictWorkingTargetedFailures/missing-checked-in":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 7, "PROPPATCH": 2, "VERSION-CONTROL": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkout-location-missing":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 6, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkout-location-reused":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 6, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkout-location-relative":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 6, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkin-location-missing":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 16, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkin-location-reused":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 16, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkin-location-relative":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 16, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkout-no-cache":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/checkin-no-cache":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/checkout-response-wrong-root":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 6, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkout-response-malformed":
		return map[string]int{"total": 30, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 6, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkin-response-wrong-root":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 16, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/checkin-response-malformed":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 16, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/working-missing-fork":
		return map[string]int{"total": 39, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 12, "PROPFIND": 11, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/working-wrong-checked-out":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 12, "PROPFIND": 11, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/direct-auto-update-present":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 12, "PROPFIND": 11, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/apply-auto-update-missing":
		return map[string]int{"total": 75, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 27, "PROPFIND": 29, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 2, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/wrong-auto-update":
		return map[string]int{"total": 75, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 27, "PROPFIND": 29, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 2, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/content-copy-mutation":
		return map[string]int{"total": 40, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 13, "PROPFIND": 11, "PROPPATCH": 2, "VERSION-CONTROL": 1, "CHECKOUT": 1, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/new-version-mutation":
		return map[string]int{"total": 57, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 20, "PROPFIND": 19, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/keep-working":
		return map[string]int{"total": 52, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 18, "PROPFIND": 15, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/auto-update-missing":
		return map[string]int{"total": 150, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 59, "PROPFIND": 65, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 2, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/auto-update-wrong":
		return map[string]int{"total": 150, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 59, "PROPFIND": 65, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 2, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-accept":
		return map[string]int{"total": 161, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 7}
	case "TestStrictWorkingTargetedFailures/stale-wrong-precondition":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-missing-error":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-malformed-error":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-wrong-root":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-duplicate-error":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-nested-error":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-status-500":
		return map[string]int{"total": 162, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 64, "PROPFIND": 71, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/stale-mutate":
		return map[string]int{"total": 173, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 69, "PROPFIND": 77, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/second-checkout-refused":
		return map[string]int{"total": 97, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 36, "PROPFIND": 40, "PROPPATCH": 3, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 1, "DELETE": 8}
	case "TestStrictWorkingTargetedFailures/sentinel-mutation":
		return map[string]int{"total": 174, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 77, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCleanupErrors/cleanup-refused":
		return map[string]int{"total": 164, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 59, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCleanupErrors/history-delete-refused":
		return map[string]int{"total": 171, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 66, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCleanupErrors/residual-version":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingCleanupErrors/cleanup-residual-sentinel":
		return map[string]int{"total": 176, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 79, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	case "TestStrictWorkingWire":
		return map[string]int{"total": 175, "OPTIONS": 1, "MKCOL": 1, "PUT": 5, "GET": 70, "PROPFIND": 78, "PROPPATCH": 5, "VERSION-CONTROL": 1, "CHECKOUT": 3, "CHECKIN": 3, "DELETE": 8}
	}
	return nil
}

func strictWorkingCheckCounters(t *testing.T, fake *strictWorkingFake) {
	t.Helper()
	expected := strictWorkingExpectedCounters(t.Name())
	if expected == nil {
		t.Fatalf("no counter expectation for %s", t.Name())
	}
	if got := fake.counters(); !reflect.DeepEqual(got, expected) {
		t.Errorf("counters = %v, want %v", got, expected)
	}
}
