package groups

import "testing"

func strictPrivilegeDenialExpectedCounters(name string) map[string]int {
	switch name {
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/acl-write-acl":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 5, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/baseline-control-write-content":
		return map[string]int{"total": 52, "OPTIONS": 1, "MKCOL": 2, "PUT": 1, "GET": 8, "PROPFIND": 27, "PROPPATCH": 1, "ACL": 4, "DELETE": 7, "BASELINE-CONTROL": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/baseline-control-write-properties":
		return map[string]int{"total": 52, "OPTIONS": 1, "MKCOL": 2, "PUT": 1, "GET": 8, "PROPFIND": 27, "PROPPATCH": 1, "ACL": 4, "DELETE": 7, "BASELINE-CONTROL": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/checkin-write-properties":
		return map[string]int{"total": 58, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 11, "PROPFIND": 27, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1, "CHECKOUT": 1, "CHECKIN": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/checkout-write-properties":
		return map[string]int{"total": 55, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 10, "PROPFIND": 26, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1, "CHECKOUT": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/copy-existing-read":
		return map[string]int{"total": 67, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 32, "PROPPATCH": 3, "ACL": 6, "COPY": 1, "DELETE": 8}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/copy-existing-write-content":
		return map[string]int{"total": 67, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 32, "PROPPATCH": 3, "ACL": 6, "COPY": 1, "DELETE": 8}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/copy-existing-write-properties":
		return map[string]int{"total": 67, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 32, "PROPPATCH": 3, "ACL": 6, "COPY": 1, "DELETE": 8}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/copy-new-bind":
		return map[string]int{"total": 73, "OPTIONS": 1, "MKCOL": 2, "PUT": 2, "GET": 14, "PROPFIND": 35, "PROPPATCH": 2, "ACL": 6, "COPY": 1, "DELETE": 10}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/copy-new-read":
		return map[string]int{"total": 73, "OPTIONS": 1, "MKCOL": 2, "PUT": 2, "GET": 14, "PROPFIND": 35, "PROPPATCH": 2, "ACL": 6, "COPY": 1, "DELETE": 10}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/delete-unbind":
		return map[string]int{"total": 61, "OPTIONS": 1, "MKCOL": 2, "PUT": 2, "GET": 9, "PROPFIND": 30, "PROPPATCH": 2, "ACL": 6, "DELETE": 9}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/get-read":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/head-read":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "HEAD": 1, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/lock-existing-write-content":
		return map[string]int{"total": 50, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6, "LOCK": 1, "UNLOCK": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/lock-new-bind":
		return map[string]int{"total": 39, "OPTIONS": 1, "MKCOL": 1, "PUT": 1, "GET": 8, "PROPFIND": 17, "PROPPATCH": 1, "ACL": 2, "DELETE": 6, "LOCK": 1, "UNLOCK": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/merge-write-content":
		return map[string]int{"total": 55, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 10, "PROPFIND": 26, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1, "MERGE": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/mkactivity-write-content":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 1, "PUT": 1, "GET": 8, "PROPFIND": 17, "PROPPATCH": 1, "ACL": 2, "DELETE": 6, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/mkcol-bind":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 2, "PUT": 1, "GET": 8, "PROPFIND": 17, "PROPPATCH": 1, "ACL": 2, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/mkworkspace-write-content":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 1, "PUT": 1, "GET": 8, "PROPFIND": 17, "PROPPATCH": 1, "ACL": 2, "DELETE": 6, "MKWORKSPACE": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/move-existing-bind":
		return map[string]int{"total": 93, "OPTIONS": 1, "MKCOL": 3, "PUT": 3, "GET": 15, "PROPFIND": 45, "PROPPATCH": 3, "ACL": 10, "MOVE": 1, "DELETE": 12}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/move-existing-unbind-source":
		return map[string]int{"total": 93, "OPTIONS": 1, "MKCOL": 3, "PUT": 3, "GET": 15, "PROPFIND": 45, "PROPPATCH": 3, "ACL": 10, "MOVE": 1, "DELETE": 12}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/move-existing-unbind-target":
		return map[string]int{"total": 93, "OPTIONS": 1, "MKCOL": 3, "PUT": 3, "GET": 15, "PROPFIND": 45, "PROPPATCH": 3, "ACL": 10, "MOVE": 1, "DELETE": 12}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/move-new-bind":
		return map[string]int{"total": 81, "OPTIONS": 1, "MKCOL": 3, "PUT": 2, "GET": 14, "PROPFIND": 38, "PROPPATCH": 2, "ACL": 8, "MOVE": 1, "DELETE": 12}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/move-new-unbind":
		return map[string]int{"total": 81, "OPTIONS": 1, "MKCOL": 3, "PUT": 2, "GET": 14, "PROPFIND": 38, "PROPPATCH": 2, "ACL": 8, "MOVE": 1, "DELETE": 12}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/options-read":
		return map[string]int{"total": 49, "OPTIONS": 2, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/propfind-read":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 25, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/propfind-read-acl":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 25, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/propfind-read-current-user-privilege-set":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 25, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/proppatch-write-properties":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 24, "PROPPATCH": 3, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/put-existing-write-content":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 8, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/put-new-bind":
		return map[string]int{"total": 38, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 17, "PROPPATCH": 1, "ACL": 2, "DELETE": 6}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/report-multiple-read":
		return map[string]int{"total": 69, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 33, "PROPPATCH": 4, "ACL": 6, "DELETE": 8, "REPORT": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/report-referenced-read":
		return map[string]int{"total": 69, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 33, "PROPPATCH": 4, "ACL": 6, "DELETE": 8, "REPORT": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/report-target-read":
		return map[string]int{"total": 69, "OPTIONS": 1, "MKCOL": 1, "PUT": 3, "GET": 12, "PROPFIND": 33, "PROPPATCH": 4, "ACL": 6, "DELETE": 8, "REPORT": 1}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/unlock-nonowner-unlock":
		return map[string]int{"total": 53, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 8, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6, "LOCK": 1, "UNLOCK": 4}
	case "TestStrictPrivilegeDenialAcceptedOperationsFail/version-control-write-properties":
		return map[string]int{"total": 53, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 10, "PROPFIND": 25, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1}
	case "TestStrictPrivilegeDenialCleanupErrors/cleanup-refused":
		return map[string]int{"total": 46, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 4, "PROPFIND": 26, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialCleanupErrors/history-delete-refused":
		return map[string]int{"total": 57, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 10, "PROPFIND": 28, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1, "CHECKOUT": 1}
	case "TestStrictPrivilegeDenialCleanupErrors/lock-cleanup-refused":
		return map[string]int{"total": 50, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 3, "PROPFIND": 26, "PROPPATCH": 2, "ACL": 4, "DELETE": 6, "LOCK": 1, "UNLOCK": 4}
	case "TestStrictPrivilegeDenialCleanupErrors/residual-version":
		return map[string]int{"total": 58, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 11, "PROPFIND": 28, "PROPPATCH": 2, "ACL": 4, "DELETE": 7, "VERSION-CONTROL": 1, "CHECKOUT": 1}
	case "TestStrictPrivilegeDenialCompliantDefault":
		return map[string]int{"total": 1730, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 844, "PROPPATCH": 43, "ACL": 179, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialCompliantVariants/absolute-path-hrefs":
		return map[string]int{"total": 1730, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 844, "PROPPATCH": 43, "ACL": 179, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialCompliantVariants/all-violations":
		return map[string]int{"total": 1730, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 844, "PROPPATCH": 43, "ACL": 179, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialCompliantVariants/existence-hiding-404":
		return map[string]int{"total": 1730, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 844, "PROPPATCH": 43, "ACL": 179, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/abstract-privileges":
		return map[string]int{"total": 1696, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 296, "HEAD": 1, "PROPFIND": 818, "PROPPATCH": 43, "ACL": 175, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/grant-only":
		return map[string]int{"total": 1060, "OPTIONS": 36, "MKCOL": 51, "PUT": 39, "GET": 204, "PROPFIND": 325, "PROPPATCH": 42, "ACL": 158, "DELETE": 201, "VERSION-CONTROL": 3, "CHECKOUT": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-activity":
		return map[string]int{"total": 1716, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 298, "HEAD": 1, "PROPFIND": 835, "PROPPATCH": 43, "ACL": 177, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-baseline":
		return map[string]int{"total": 1684, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 808, "PROPPATCH": 43, "ACL": 171, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-class-2":
		return map[string]int{"total": 1667, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 294, "HEAD": 1, "PROPFIND": 803, "PROPPATCH": 43, "ACL": 169, "COPY": 5, "MOVE": 5, "DELETE": 202, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-deltav":
		return map[string]int{"total": 1564, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 288, "HEAD": 1, "PROPFIND": 726, "PROPPATCH": 43, "ACL": 151, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 3, "CHECKOUT": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-merge":
		return map[string]int{"total": 1707, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 298, "HEAD": 1, "PROPFIND": 828, "PROPPATCH": 43, "ACL": 175, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-reports":
		return map[string]int{"total": 1628, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 288, "HEAD": 1, "PROPFIND": 775, "PROPPATCH": 43, "ACL": 161, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialSkipAndReduced/no-workspace":
		return map[string]int{"total": 1716, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 298, "HEAD": 1, "PROPFIND": 835, "PROPPATCH": 43, "ACL": 177, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialTargetedFailures/accepted-mutation":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/duplicate-error":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/duplicate-resource":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/empty-resources":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/malformed-error":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/missing-error":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/missing-href":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/missing-privilege":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/nested-error":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/protected-leak":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/sentinel-mutation":
		return map[string]int{"total": 1729, "OPTIONS": 37, "MKCOL": 52, "PUT": 41, "GET": 300, "HEAD": 1, "PROPFIND": 843, "PROPPATCH": 43, "ACL": 179, "COPY": 5, "MOVE": 5, "DELETE": 202, "LOCK": 3, "UNLOCK": 3, "REPORT": 3, "VERSION-CONTROL": 4, "CHECKOUT": 2, "CHECKIN": 1, "MERGE": 1, "MKWORKSPACE": 1, "BASELINE-CONTROL": 2, "MKACTIVITY": 1}
	case "TestStrictPrivilegeDenialTargetedFailures/state-mutation":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/status-200":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/wrong-privilege":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/wrong-resource":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/wrong-root":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	case "TestStrictPrivilegeDenialTargetedFailures/wrong-status":
		return map[string]int{"total": 49, "OPTIONS": 1, "MKCOL": 1, "PUT": 2, "GET": 9, "PROPFIND": 24, "PROPPATCH": 2, "ACL": 4, "DELETE": 6}
	}
	return nil
}

func strictPrivilegeDenialCheckCounters(t *testing.T, fake *strictPrivilegeFake) {
	t.Helper()
	want := strictPrivilegeDenialExpectedCounters(t.Name())
	if want == nil {
		t.Fatalf("no counter expectation for %s", t.Name())
	}
	got := strictPrivilegeFakeCounters(fake)
	if len(got) != len(want) {
		t.Fatalf("counters = %+v, want %+v", got, want)
	}
	for method, value := range want {
		if got[method] != value {
			t.Errorf("counter %s = %d, want %d; all counters = %+v", method, got[method], value, got)
		}
	}
}
