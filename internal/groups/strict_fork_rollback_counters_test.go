package groups

import (
	"reflect"
	"testing"
)

func strictForkRollbackCheckCounters(t *testing.T, fake *strictForkRollbackFake) {
	t.Helper()
	expected := strictForkRollbackExpectedCounters(t.Name())
	if expected == nil {
		t.Fatalf("no counter expectation for %s; got %v", t.Name(), fake.counters())
	}
	if got := fake.counters(); !reflect.DeepEqual(got, expected) {
		t.Errorf("counters = %v, want %v", got, expected)
	}
}

func strictForkRollbackExpectedCounters(name string) map[string]int {
	switch name {
	case "TestStrictForkRollbackCleanupErrors/cleanup-refused":
		return map[string]int{
			"total":           58,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             13,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackCleanupErrors/cleanup-residual-sentinel":
		return map[string]int{
			"total":           68,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        30,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackCleanupErrors/history-delete-refused":
		return map[string]int{
			"total":           65,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             20,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackCleanupErrors/residual-version":
		return map[string]int{
			"total":           66,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackCompliantDefault":
		return map[string]int{
			"total":           1849,
			"OPTIONS":         17,
			"MKCOL":           14,
			"PUT":             56,
			"GET":             617,
			"PROPFIND":        875,
			"PROPPATCH":       59,
			"VERSION-CONTROL": 15,
			"CHECKOUT":        34,
			"CHECKIN":         26,
			"COPY":            1,
			"LOCK":            2,
			"UNLOCK":          4,
			"UNCHECKOUT":      3,
			"DELETE":          126,
		}
	case "TestStrictForkRollbackCompliantVariants/error-403":
		return map[string]int{
			"total":           139,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             47,
			"PROPFIND":        67,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        4,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackCompliantVariants/explicit-unlock-removes":
		return map[string]int{
			"total":           153,
			"OPTIONS":         2,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             49,
			"PROPFIND":        75,
			"PROPPATCH":       5,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"LOCK":            1,
			"UNLOCK":          1,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackCompliantVariants/relative-hrefs":
		return map[string]int{
			"total":           143,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             47,
			"PROPFIND":        70,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        4,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackCompliantVariants/response-bodies":
		return map[string]int{
			"total":           143,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             47,
			"PROPFIND":        70,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        4,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackCompliantVariants/status-200":
		return map[string]int{
			"total":           143,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             47,
			"PROPFIND":        70,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        4,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackCompliantVariants/top-level-mixed":
		return map[string]int{
			"total":           66,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/auto-refused":
		return map[string]int{
			"total":           112,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        51,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackReduced/cross-origin-location":
		return map[string]int{
			"total":           52,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             3,
			"GET":             16,
			"PROPFIND":        17,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        1,
			"CHECKIN":         1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/lock-options-refused":
		return map[string]int{
			"total":           106,
			"OPTIONS":         2,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             34,
			"PROPFIND":        48,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/lock-refused":
		return map[string]int{
			"total":           120,
			"OPTIONS":         2,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             39,
			"PROPFIND":        56,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"LOCK":            1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/no-class-2":
		return map[string]int{
			"total":           83,
			"OPTIONS":         3,
			"MKCOL":           1,
			"PUT":             3,
			"GET":             27,
			"PROPFIND":        32,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 2,
			"DELETE":          11,
		}
	case "TestStrictForkRollbackReduced/no-working-resource":
		return map[string]int{
			"total":           926,
			"OPTIONS":         17,
			"MKCOL":           14,
			"PUT":             37,
			"GET":             310,
			"PROPFIND":        369,
			"PROPPATCH":       42,
			"VERSION-CONTROL": 6,
			"CHECKOUT":        8,
			"CHECKIN":         10,
			"LOCK":            2,
			"UNLOCK":          4,
			"UNCHECKOUT":      1,
			"DELETE":          106,
		}
	case "TestStrictForkRollbackReduced/policy-refused":
		return map[string]int{
			"total":           59,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             18,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        1,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/predecessor-refused":
		return map[string]int{
			"total":           95,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             29,
			"PROPFIND":        41,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackReduced/timeout-too-long":
		return map[string]int{
			"total":           101,
			"OPTIONS":         3,
			"MKCOL":           1,
			"PUT":             3,
			"GET":             32,
			"PROPFIND":        43,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 2,
			"LOCK":            1,
			"UNLOCK":          1,
			"DELETE":          11,
		}
	case "TestStrictForkRollbackReduced/working-checkout-refused":
		return map[string]int{
			"total":           81,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             3,
			"GET":             26,
			"PROPFIND":        35,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackSkip/home-refused":
		return map[string]int{
			"total":    1,
			"PROPFIND": 1,
		}
	case "TestStrictForkRollbackSkip/no-checkout-in-place":
		return map[string]int{
			"total":     30,
			"OPTIONS":   1,
			"MKCOL":     1,
			"PUT":       2,
			"GET":       10,
			"PROPFIND":  7,
			"PROPPATCH": 2,
			"DELETE":    7,
		}
	case "TestStrictForkRollbackSkip/no-history-collection":
		return map[string]int{
			"total":     30,
			"OPTIONS":   1,
			"MKCOL":     1,
			"PUT":       2,
			"GET":       10,
			"PROPFIND":  7,
			"PROPPATCH": 2,
			"DELETE":    7,
		}
	case "TestStrictForkRollbackSkip/options-cross-origin":
		return map[string]int{
			"total":     30,
			"OPTIONS":   1,
			"MKCOL":     1,
			"PUT":       2,
			"GET":       10,
			"PROPFIND":  7,
			"PROPPATCH": 2,
			"DELETE":    7,
		}
	case "TestStrictForkRollbackSkip/options-refused":
		return map[string]int{
			"total":     30,
			"OPTIONS":   1,
			"MKCOL":     1,
			"PUT":       2,
			"GET":       10,
			"PROPFIND":  7,
			"PROPPATCH": 2,
			"DELETE":    7,
		}
	case "TestStrictForkRollbackTargetedFailures/auto-checkin-accept":
		return map[string]int{
			"total":           128,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             43,
			"PROPFIND":        60,
			"PROPPATCH":       5,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/auto-checkin-partial-rollback":
		return map[string]int{
			"total":           129,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             42,
			"PROPFIND":        61,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/auto-checkout-partial-rollback":
		return map[string]int{
			"total":           127,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             42,
			"PROPFIND":        60,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/checkin-accept":
		return map[string]int{
			"total":           109,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             35,
			"PROPFIND":        49,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         3,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/checkin-wrong-precondition":
		return map[string]int{
			"total":           110,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             34,
			"PROPFIND":        50,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         3,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/checkout-accept":
		return map[string]int{
			"total":           114,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        52,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"UNCHECKOUT":      1,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/checkout-missing-error":
		return map[string]int{
			"total":           112,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        51,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/checkout-wrong-precondition":
		return map[string]int{
			"total":           112,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        51,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/checkout-wrong-root":
		return map[string]int{
			"total":           112,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        51,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/copy-partial-rollback":
		return map[string]int{
			"total":           141,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             47,
			"PROPFIND":        64,
			"PROPPATCH":       5,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"COPY":            1,
			"UNCHECKOUT":      1,
			"DELETE":          11,
		}
	case "TestStrictForkRollbackTargetedFailures/mixed-dependent-200":
		return map[string]int{
			"total":           66,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/mixed-dependent-409":
		return map[string]int{
			"total":           66,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        28,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/mixed-partial-rollback":
		return map[string]int{
			"total":           68,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             21,
			"PROPFIND":        29,
			"PROPPATCH":       4,
			"VERSION-CONTROL": 1,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/sentinel-mutation":
		return map[string]int{
			"total":           111,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             37,
			"PROPFIND":        50,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        3,
			"CHECKIN":         2,
			"DELETE":          9,
		}
	case "TestStrictForkRollbackTargetedFailures/setup-refusal-mutation":
		return map[string]int{
			"total":           59,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             2,
			"GET":             18,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        1,
			"UNCHECKOUT":      1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/timeout-occurs":
		return map[string]int{
			"total":           147,
			"OPTIONS":         3,
			"MKCOL":           1,
			"PUT":             4,
			"GET":             47,
			"PROPFIND":        72,
			"PROPPATCH":       5,
			"VERSION-CONTROL": 2,
			"LOCK":            1,
			"UNCHECKOUT":      1,
			"DELETE":          11,
		}
	case "TestStrictForkRollbackTargetedFailures/unlock-accept":
		return map[string]int{
			"total":           152,
			"OPTIONS":         2,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             50,
			"PROPFIND":        74,
			"PROPPATCH":       5,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"LOCK":            1,
			"UNLOCK":          1,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/unlock-partial-rollback":
		return map[string]int{
			"total":           155,
			"OPTIONS":         2,
			"MKCOL":           1,
			"PUT":             5,
			"GET":             50,
			"PROPFIND":        75,
			"PROPPATCH":       6,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         2,
			"LOCK":            1,
			"UNLOCK":          2,
			"DELETE":          8,
		}
	case "TestStrictForkRollbackTargetedFailures/working-refusal-mutation":
		return map[string]int{
			"total":           81,
			"OPTIONS":         1,
			"MKCOL":           1,
			"PUT":             3,
			"GET":             26,
			"PROPFIND":        35,
			"PROPPATCH":       3,
			"VERSION-CONTROL": 1,
			"CHECKOUT":        2,
			"CHECKIN":         1,
			"DELETE":          8,
		}
	}
	return nil
}
