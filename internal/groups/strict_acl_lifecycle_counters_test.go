package groups

import (
	"reflect"
	"testing"
)

func strictACLLifecycleCheckCounters(t *testing.T, fake *strictACLLifecycleFake) {
	t.Helper()
	expected := strictACLLifecycleExpectedCounters(t.Name())
	if expected == nil {
		t.Fatalf("no counter expectation for %s", t.Name())
	}
	if got := strictACLLifecycleFakeCounters(fake); !reflect.DeepEqual(got, expected) {
		t.Errorf("counters = %v, want %v", got, expected)
	}
}

func strictACLLifecycleExpectedCounters(name string) map[string]int {
	switch name {
	case "TestStrictACLLifecycleCleanupErrors/cleanup-refused":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      63,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    340,
		}
	case "TestStrictACLLifecycleCleanupErrors/lock-cleanup-refused":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      63,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   8,
			"total":    342,
		}
	case "TestStrictACLLifecycleCompliantDefault":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	case "TestStrictACLLifecycleCompliantVariants/lock-403":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	case "TestStrictACLLifecycleCompliantVariants/move-refused":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 141,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    405,
		}
	case "TestStrictACLLifecycleCompliantVariants/move-undefined-markers":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	case "TestStrictACLLifecycleCompliantVariants/plain-creation":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	case "TestStrictACLLifecycleCompliantVariants/relative-hrefs":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	case "TestStrictACLLifecycleSkipAndReduced/copy-refused":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   66,
			"GET":      121,
			"LOCK":     2,
			"MKCOL":    11,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 137,
			"PUT":      18,
			"UNLOCK":   6,
			"total":    386,
		}
	case "TestStrictACLLifecycleSkipAndReduced/copy-unstable":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      119,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 126,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    382,
		}
	case "TestStrictACLLifecycleSkipAndReduced/custom-acl-refused":
		return map[string]int{
			"ACL":      7,
			"DELETE":   66,
			"GET":      66,
			"MKCOL":    11,
			"PROPFIND": 14,
			"PUT":      18,
			"total":    182,
		}
	case "TestStrictACLLifecycleSkipAndReduced/lock-refused":
		return map[string]int{
			"ACL":      12,
			"COPY":     2,
			"DELETE":   72,
			"GET":      119,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 120,
			"PUT":      20,
			"total":    364,
		}
	case "TestStrictACLLifecycleSkipAndReduced/no-class-2":
		return map[string]int{
			"ACL":      10,
			"COPY":     2,
			"DELETE":   72,
			"GET":      107,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 88,
			"PUT":      20,
			"total":    316,
		}
	case "TestStrictACLLifecycleSkipAndReduced/precontrol-refused":
		return map[string]int{
			"ACL":      12,
			"COPY":     2,
			"DELETE":   72,
			"GET":      115,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 108,
			"PUT":      20,
			"total":    346,
		}
	case "TestStrictACLLifecycleTargetedFailures/copy-change-markers":
		return map[string]int{
			"ACL":      5,
			"COPY":     1,
			"DELETE":   40,
			"GET":      63,
			"MKCOL":    5,
			"MOVE":     3,
			"PROPFIND": 51,
			"PUT":      12,
			"total":    180,
		}
	case "TestStrictACLLifecycleTargetedFailures/copy-clone-source":
		return map[string]int{
			"ACL":      5,
			"COPY":     1,
			"DELETE":   40,
			"GET":      63,
			"MKCOL":    5,
			"MOVE":     3,
			"PROPFIND": 51,
			"PUT":      12,
			"total":    180,
		}
	case "TestStrictACLLifecycleTargetedFailures/copy-drop-mutable":
		return map[string]int{
			"ACL":      7,
			"COPY":     2,
			"DELETE":   58,
			"GET":      88,
			"MKCOL":    9,
			"MOVE":     3,
			"PROPFIND": 73,
			"PUT":      16,
			"total":    256,
		}
	case "TestStrictACLLifecycleTargetedFailures/copy-mutate-source":
		return map[string]int{
			"ACL":      5,
			"COPY":     1,
			"DELETE":   40,
			"GET":      64,
			"MKCOL":    5,
			"MOVE":     3,
			"PROPFIND": 52,
			"PUT":      12,
			"total":    182,
		}
	case "TestStrictACLLifecycleTargetedFailures/copy-status-500":
		return map[string]int{
			"ACL":      7,
			"COPY":     2,
			"DELETE":   54,
			"GET":      88,
			"MKCOL":    8,
			"MOVE":     3,
			"PROPFIND": 78,
			"PUT":      15,
			"total":    255,
		}
	case "TestStrictACLLifecycleTargetedFailures/lock-refused-mutate":
		return map[string]int{
			"ACL":      15,
			"COPY":     2,
			"DELETE":   72,
			"GET":      122,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 127,
			"PUT":      20,
			"UNLOCK":   3,
			"total":    380,
		}
	case "TestStrictACLLifecycleTargetedFailures/move-drop-mutable":
		return map[string]int{
			"ACL":      1,
			"DELETE":   10,
			"GET":      15,
			"MKCOL":    1,
			"MOVE":     1,
			"PROPFIND": 11,
			"PUT":      3,
			"total":    42,
		}
	case "TestStrictACLLifecycleTargetedFailures/move-mutate-refused":
		return map[string]int{
			"ACL":      1,
			"DELETE":   10,
			"GET":      16,
			"MKCOL":    1,
			"MOVE":     1,
			"PROPFIND": 14,
			"PUT":      3,
			"total":    46,
		}
	case "TestStrictACLLifecycleTargetedFailures/move-mutate-success":
		return map[string]int{
			"ACL":      4,
			"DELETE":   28,
			"GET":      45,
			"MKCOL":    4,
			"MOVE":     3,
			"PROPFIND": 38,
			"PUT":      8,
			"total":    130,
		}
	case "TestStrictACLLifecycleTargetedFailures/move-reorder-mutable":
		return map[string]int{
			"ACL":      3,
			"DELETE":   20,
			"GET":      30,
			"MKCOL":    3,
			"MOVE":     2,
			"PROPFIND": 26,
			"PUT":      5,
			"total":    89,
		}
	case "TestStrictACLLifecycleTargetedFailures/move-status-500":
		return map[string]int{
			"ACL":      1,
			"DELETE":   10,
			"GET":      16,
			"MKCOL":    1,
			"MOVE":     1,
			"PROPFIND": 14,
			"PUT":      3,
			"total":    46,
		}
	case "TestStrictACLLifecycleTargetedFailures/nonowner-accept":
		return map[string]int{
			"ACL":      11,
			"COPY":     2,
			"DELETE":   64,
			"GET":      106,
			"LOCK":     1,
			"MKCOL":    10,
			"MOVE":     3,
			"OPTIONS":  1,
			"PROPFIND": 102,
			"PUT":      18,
			"UNLOCK":   2,
			"total":    320,
		}
	case "TestStrictACLLifecycleTargetedFailures/nonowner-mutate":
		return map[string]int{
			"ACL":      17,
			"COPY":     2,
			"DELETE":   72,
			"GET":      124,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 134,
			"PUT":      20,
			"UNLOCK":   5,
			"total":    393,
		}
	case "TestStrictACLLifecycleTargetedFailures/owner-marker-mutation":
		return map[string]int{
			"ACL":      16,
			"COPY":     2,
			"DELETE":   72,
			"GET":      120,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 122,
			"PUT":      20,
			"UNLOCK":   5,
			"total":    376,
		}
	case "TestStrictACLLifecycleTargetedFailures/owner-refused":
		return map[string]int{
			"ACL":      10,
			"COPY":     2,
			"DELETE":   64,
			"GET":      102,
			"LOCK":     1,
			"MKCOL":    10,
			"MOVE":     3,
			"OPTIONS":  1,
			"PROPFIND": 92,
			"PUT":      18,
			"UNLOCK":   2,
			"total":    305,
		}
	case "TestStrictACLLifecycleTargetedFailures/post-unlock-refused":
		return map[string]int{
			"ACL":      12,
			"COPY":     2,
			"DELETE":   64,
			"GET":      106,
			"LOCK":     1,
			"MKCOL":    10,
			"MOVE":     3,
			"OPTIONS":  1,
			"PROPFIND": 101,
			"PUT":      18,
			"UNLOCK":   3,
			"total":    321,
		}
	case "TestStrictACLLifecycleTargetedFailures/precontrol-mutate":
		return map[string]int{
			"ACL":      9,
			"COPY":     2,
			"DELETE":   64,
			"GET":      102,
			"MKCOL":    10,
			"MOVE":     3,
			"OPTIONS":  1,
			"PROPFIND": 91,
			"PUT":      18,
			"total":    300,
		}
	case "TestStrictACLLifecycleTargetedFailures/sentinel-mutation":
		return map[string]int{
			"ACL":      18,
			"COPY":     2,
			"DELETE":   72,
			"GET":      127,
			"LOCK":     2,
			"MKCOL":    12,
			"MOVE":     3,
			"OPTIONS":  2,
			"PROPFIND": 140,
			"PUT":      20,
			"UNLOCK":   6,
			"total":    404,
		}
	default:
		return nil
	}
}
