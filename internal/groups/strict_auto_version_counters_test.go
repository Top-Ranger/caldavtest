package groups

import (
	"reflect"
	"testing"
)

func strictAutoVersionCheckCounters(t *testing.T, fake *strictAutoVersionFake) {
	t.Helper()
	expected := strictAutoVersionExpectedCounters(t.Name())
	if expected == nil {
		t.Fatalf("no counter expectation for %s", t.Name())
	}
	if got := fake.counters(); !reflect.DeepEqual(got, expected) {
		t.Errorf("counters = %v, want %v", got, expected)
	}
}

func strictAutoVersionExpectedCounters(name string) map[string]int {
	switch name {
	case "TestStrictAutoVersionCleanupErrors/cleanup-refused":
		return map[string]int{
			"DELETE":          8,
			"GET":             19,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           59,
		}
	case "TestStrictAutoVersionCleanupErrors/cleanup-residual-sentinel":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        25,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           65,
		}
	case "TestStrictAutoVersionCleanupErrors/history-delete-refused":
		return map[string]int{
			"DELETE":          8,
			"GET":             22,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           62,
		}
	case "TestStrictAutoVersionCleanupErrors/residual-version":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           63,
		}
	case "TestStrictAutoVersionCleanupErrors/sentinel-mutation":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        22,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           62,
		}
	case "TestStrictAutoVersionCleanupErrors/unlock-cleanup-refused":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"LOCK":            1,
			"MKCOL":           1,
			"OPTIONS":         2,
			"PROPFIND":        25,
			"PROPPATCH":       3,
			"PUT":             3,
			"UNLOCK":          1,
			"VERSION-CONTROL": 1,
			"total":           68,
		}
	case "TestStrictAutoVersionCompliantDefault":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             585,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        618,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1674,
		}
	case "TestStrictAutoVersionCompliantVariants/copy-auto-vc":
		return map[string]int{
			"COPY":            3,
			"DELETE":          220,
			"GET":             589,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        622,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1683,
		}
	case "TestStrictAutoVersionCompliantVariants/relative-hrefs":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             585,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        618,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1674,
		}
	case "TestStrictAutoVersionCompliantVariants/response-bodies":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             585,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        618,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1674,
		}
	case "TestStrictAutoVersionCompliantVariants/status-200":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             585,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        618,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1674,
		}
	case "TestStrictAutoVersionReduced/checkout-checkin-refused":
		return map[string]int{
			"COPY":            1,
			"DELETE":          215,
			"GET":             546,
			"LOCK":            6,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         35,
			"PROPFIND":        563,
			"PROPPATCH":       82,
			"PUT":             57,
			"UNLOCK":          4,
			"VERSION-CONTROL": 29,
			"total":           1568,
		}
	case "TestStrictAutoVersionReduced/checkout-refused":
		return map[string]int{
			"COPY":            2,
			"DELETE":          217,
			"GET":             562,
			"LOCK":            6,
			"MKCOL":           28,
			"MOVE":            1,
			"OPTIONS":         35,
			"PROPFIND":        584,
			"PROPPATCH":       82,
			"PUT":             57,
			"UNLOCK":          4,
			"VERSION-CONTROL": 29,
			"total":           1607,
		}
	case "TestStrictAutoVersionReduced/checkout-unlocked-checkin-refused":
		return map[string]int{
			"COPY":            3,
			"DELETE":          217,
			"GET":             558,
			"LOCK":            5,
			"MKCOL":           28,
			"MOVE":            1,
			"OPTIONS":         34,
			"PROPFIND":        585,
			"PROPPATCH":       81,
			"PUT":             57,
			"UNLOCK":          4,
			"VERSION-CONTROL": 29,
			"total":           1602,
		}
	case "TestStrictAutoVersionReduced/lock-refused":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             544,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        561,
			"PROPPATCH":       81,
			"PUT":             54,
			"VERSION-CONTROL": 29,
			"total":           1564,
		}
	case "TestStrictAutoVersionReduced/locked-checkout-refused":
		return map[string]int{
			"COPY":            3,
			"DELETE":          215,
			"GET":             553,
			"LOCK":            4,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         33,
			"PROPFIND":        555,
			"PROPPATCH":       81,
			"PUT":             55,
			"UNLOCK":          3,
			"VERSION-CONTROL": 29,
			"total":           1561,
		}
	case "TestStrictAutoVersionReduced/no-class-2":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             544,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        561,
			"PROPPATCH":       81,
			"PUT":             54,
			"VERSION-CONTROL": 29,
			"total":           1557,
		}
	case "TestStrictAutoVersionReduced/no-class-2-or-collection":
		return map[string]int{
			"COPY":            3,
			"DELETE":          208,
			"GET":             516,
			"MKCOL":           28,
			"MOVE":            1,
			"OPTIONS":         36,
			"PROPFIND":        451,
			"PROPPATCH":       77,
			"PUT":             53,
			"VERSION-CONTROL": 25,
			"total":           1398,
		}
	case "TestStrictAutoVersionReduced/no-collection":
		return map[string]int{
			"COPY":            3,
			"DELETE":          208,
			"GET":             557,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            1,
			"OPTIONS":         36,
			"PROPFIND":        508,
			"PROPPATCH":       79,
			"PUT":             58,
			"UNLOCK":          5,
			"VERSION-CONTROL": 25,
			"total":           1515,
		}
	case "TestStrictAutoVersionReduced/timeout-too-long":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             573,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        604,
			"PROPPATCH":       81,
			"PUT":             59,
			"UNLOCK":          7,
			"VERSION-CONTROL": 29,
			"total":           1648,
		}
	case "TestStrictAutoVersionSkip/all-auto-values-refused":
		return map[string]int{
			"DELETE":          207,
			"GET":             464,
			"MKCOL":           28,
			"OPTIONS":         29,
			"PROPFIND":        433,
			"PROPPATCH":       77,
			"PUT":             49,
			"VERSION-CONTROL": 29,
			"total":           1316,
		}
	case "TestStrictAutoVersionSkip/cross-origin-history":
		return map[string]int{
			"DELETE":          174,
			"GET":             268,
			"MKCOL":           28,
			"OPTIONS":         24,
			"PROPFIND":        149,
			"PROPPATCH":       51,
			"PUT":             47,
			"VERSION-CONTROL": 24,
			"total":           765,
		}
	case "TestStrictAutoVersionSkip/home-refused":
		return map[string]int{
			"PROPFIND": 1,
			"total":    1,
		}
	case "TestStrictAutoVersionSkip/mkcol-refused":
		return map[string]int{
			"MKCOL":    24,
			"PROPFIND": 2,
			"total":    26,
		}
	case "TestStrictAutoVersionSkip/no-history-collection":
		return map[string]int{
			"DELETE":    174,
			"GET":       245,
			"MKCOL":     28,
			"OPTIONS":   24,
			"PROPFIND":  101,
			"PROPPATCH": 51,
			"PUT":       47,
			"total":     670,
		}
	case "TestStrictAutoVersionSkip/no-version-control-token":
		return map[string]int{
			"DELETE":    174,
			"GET":       245,
			"MKCOL":     28,
			"OPTIONS":   24,
			"PROPFIND":  101,
			"PROPPATCH": 51,
			"PUT":       47,
			"total":     670,
		}
	case "TestStrictAutoVersionSkip/no-version-history-token":
		return map[string]int{
			"DELETE":    174,
			"GET":       245,
			"MKCOL":     28,
			"OPTIONS":   24,
			"PROPFIND":  101,
			"PROPPATCH": 51,
			"PUT":       47,
			"total":     670,
		}
	case "TestStrictAutoVersionSkip/options-cross-origin":
		return map[string]int{
			"DELETE":    174,
			"GET":       245,
			"MKCOL":     28,
			"OPTIONS":   24,
			"PROPFIND":  101,
			"PROPPATCH": 51,
			"PUT":       47,
			"total":     670,
		}
	case "TestStrictAutoVersionSkip/options-refused":
		return map[string]int{
			"DELETE":    174,
			"GET":       245,
			"MKCOL":     28,
			"OPTIONS":   24,
			"PROPFIND":  101,
			"PROPPATCH": 51,
			"PUT":       47,
			"total":     670,
		}
	case "TestStrictAutoVersionSkip/put-refused":
		return map[string]int{
			"DELETE":   72,
			"GET":      72,
			"MKCOL":    24,
			"PROPFIND": 26,
			"PUT":      24,
			"total":    218,
		}
	case "TestStrictAutoVersionTargetedFailures/auto-setup-mutation":
		return map[string]int{
			"DELETE":          8,
			"GET":             19,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        18,
			"PROPPATCH":       3,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           53,
		}
	case "TestStrictAutoVersionTargetedFailures/collection-no-auto-checkout":
		return map[string]int{
			"DELETE":          12,
			"GET":             22,
			"MKCOL":           2,
			"OPTIONS":         2,
			"PROPFIND":        32,
			"PROPPATCH":       4,
			"PUT":             2,
			"VERSION-CONTROL": 2,
			"total":           78,
		}
	case "TestStrictAutoVersionTargetedFailures/collection-no-binding-update":
		return map[string]int{
			"DELETE":          12,
			"GET":             23,
			"MKCOL":           2,
			"OPTIONS":         2,
			"PROPFIND":        37,
			"PROPPATCH":       4,
			"PUT":             2,
			"VERSION-CONTROL": 2,
			"total":           84,
		}
	case "TestStrictAutoVersionTargetedFailures/collection-refusal-allowed":
		return map[string]int{
			"DELETE":          12,
			"GET":             21,
			"MKCOL":           2,
			"OPTIONS":         2,
			"PROPFIND":        40,
			"PROPPATCH":       4,
			"PUT":             2,
			"VERSION-CONTROL": 2,
			"total":           85,
		}
	case "TestStrictAutoVersionTargetedFailures/content":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           63,
		}
	case "TestStrictAutoVersionTargetedFailures/copy-no-auto-checkin":
		return map[string]int{
			"COPY":            1,
			"DELETE":          11,
			"GET":             31,
			"MKCOL":           1,
			"OPTIONS":         2,
			"PROPFIND":        32,
			"PROPPATCH":       4,
			"PUT":             3,
			"VERSION-CONTROL": 2,
			"total":           87,
		}
	case "TestStrictAutoVersionTargetedFailures/copy-source-mutation":
		return map[string]int{
			"COPY":            1,
			"DELETE":          10,
			"GET":             25,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        25,
			"PROPPATCH":       3,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           69,
		}
	case "TestStrictAutoVersionTargetedFailures/copy-versioning-properties":
		return map[string]int{
			"COPY":            1,
			"DELETE":          10,
			"GET":             26,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        26,
			"PROPPATCH":       3,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           71,
		}
	case "TestStrictAutoVersionTargetedFailures/delete-auto-checkin":
		return map[string]int{
			"DELETE":          9,
			"GET":             25,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        24,
			"PROPPATCH":       3,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           66,
		}
	case "TestStrictAutoVersionTargetedFailures/immediate-checkin-ignored":
		return map[string]int{
			"DELETE":          8,
			"GET":             19,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        19,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           55,
		}
	case "TestStrictAutoVersionTargetedFailures/lock-not-enforced":
		return map[string]int{
			"DELETE":          8,
			"GET":             24,
			"LOCK":            1,
			"MKCOL":           1,
			"OPTIONS":         2,
			"PROPFIND":        25,
			"PROPPATCH":       3,
			"PUT":             3,
			"UNLOCK":          1,
			"VERSION-CONTROL": 1,
			"total":           69,
		}
	case "TestStrictAutoVersionTargetedFailures/locked-checkout-allowed":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        24,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           64,
		}
	case "TestStrictAutoVersionTargetedFailures/malformed-options":
		return map[string]int{
			"DELETE":    7,
			"GET":       10,
			"MKCOL":     1,
			"OPTIONS":   1,
			"PROPFIND":  6,
			"PROPPATCH": 2,
			"PUT":       2,
			"total":     29,
		}
	case "TestStrictAutoVersionTargetedFailures/missing-checked-in":
		return map[string]int{
			"DELETE":          8,
			"GET":             13,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        9,
			"PROPPATCH":       2,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           37,
		}
	case "TestStrictAutoVersionTargetedFailures/move-drops-versioning":
		return map[string]int{
			"DELETE":          10,
			"GET":             24,
			"MKCOL":           1,
			"MOVE":            1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           66,
		}
	case "TestStrictAutoVersionTargetedFailures/new-version-content":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           63,
		}
	case "TestStrictAutoVersionTargetedFailures/no-auto-checkout":
		return map[string]int{
			"DELETE":          8,
			"GET":             19,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        19,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           55,
		}
	case "TestStrictAutoVersionTargetedFailures/old-version-content":
		return map[string]int{
			"DELETE":          8,
			"GET":             15,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        12,
			"PROPPATCH":       2,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           42,
		}
	case "TestStrictAutoVersionTargetedFailures/refusal-mutation":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        24,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           64,
		}
	case "TestStrictAutoVersionTargetedFailures/timeout-no-auto-checkin":
		return map[string]int{
			"DELETE":          8,
			"GET":             21,
			"LOCK":            1,
			"MKCOL":           1,
			"OPTIONS":         2,
			"PROPFIND":        23,
			"PROPPATCH":       4,
			"PUT":             2,
			"UNLOCK":          1,
			"VERSION-CONTROL": 1,
			"total":           64,
		}
	case "TestStrictAutoVersionTargetedFailures/unlock-no-auto-checkin":
		return map[string]int{
			"DELETE":          8,
			"GET":             21,
			"LOCK":            1,
			"MKCOL":           1,
			"OPTIONS":         2,
			"PROPFIND":        23,
			"PROPPATCH":       3,
			"PUT":             3,
			"UNLOCK":          2,
			"VERSION-CONTROL": 1,
			"total":           65,
		}
	case "TestStrictAutoVersionTargetedFailures/version-control-500":
		return map[string]int{
			"DELETE":          7,
			"GET":             11,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        7,
			"PROPPATCH":       2,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           32,
		}
	case "TestStrictAutoVersionTargetedFailures/wrong-history":
		return map[string]int{
			"DELETE":          8,
			"GET":             14,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        11,
			"PROPPATCH":       2,
			"PUT":             2,
			"VERSION-CONTROL": 1,
			"total":           40,
		}
	case "TestStrictAutoVersionTargetedFailures/wrong-precondition":
		return map[string]int{
			"DELETE":          8,
			"GET":             23,
			"MKCOL":           1,
			"OPTIONS":         1,
			"PROPFIND":        24,
			"PROPPATCH":       3,
			"PUT":             3,
			"VERSION-CONTROL": 1,
			"total":           64,
		}
	case "TestStrictAutoVersionWire":
		return map[string]int{
			"COPY":            3,
			"DELETE":          219,
			"GET":             585,
			"LOCK":            7,
			"MKCOL":           28,
			"MOVE":            2,
			"OPTIONS":         36,
			"PROPFIND":        618,
			"PROPPATCH":       83,
			"PUT":             59,
			"UNLOCK":          5,
			"VERSION-CONTROL": 29,
			"total":           1674,
		}
	}
	return nil
}
