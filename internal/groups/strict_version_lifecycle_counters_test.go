package groups

import "testing"

type strictVersionLifecycleCounters struct {
	total          int
	options        int
	mkcol          int
	put            int
	get            int
	propfind       int
	proppatch      int
	versionControl int
	checkout       int
	checkin        int
	remove         int
}

func strictVersionLifecycleWant(total, options, mkcol, put, get, propfind, proppatch, versionControl, checkout, checkin, remove int) strictVersionLifecycleCounters {
	return strictVersionLifecycleCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, versionControl: versionControl, checkout: checkout, checkin: checkin, remove: remove}
}

func strictVersionLifecycleExpectedCounters(fault string) strictVersionLifecycleCounters {
	switch fault {
	case "":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "relative-hrefs":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "unsorted-hrefs":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "response-bodies":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "changed-vc-type":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "fork-markers":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "status-200":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "checkout-204":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "home-refused":
		return strictVersionLifecycleWant(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0)
	case "mkcol-refused":
		return strictVersionLifecycleWant(3, 0, 1, 0, 0, 2, 0, 0, 0, 0, 0)
	case "put-refused":
		return strictVersionLifecycleWant(8, 0, 1, 1, 2, 2, 0, 0, 0, 0, 2)
	case "options-refused":
		return strictVersionLifecycleWant(21, 1, 1, 2, 6, 3, 2, 0, 0, 0, 6)
	case "no-version-control-token":
		return strictVersionLifecycleWant(21, 1, 1, 2, 6, 3, 2, 0, 0, 0, 6)
	case "no-history-collection":
		return strictVersionLifecycleWant(21, 1, 1, 2, 6, 3, 2, 0, 0, 0, 6)
	case "options-cross-origin":
		return strictVersionLifecycleWant(21, 1, 1, 2, 6, 3, 2, 0, 0, 0, 6)
	case "baseline-versioned":
		return strictVersionLifecycleWant(22, 1, 1, 2, 6, 4, 2, 0, 0, 0, 6)
	case "history-outside-prefix":
		return strictVersionLifecycleWant(28, 1, 1, 2, 9, 5, 2, 1, 0, 0, 7)
	case "cross-origin-history":
		return strictVersionLifecycleWant(26, 1, 1, 2, 7, 6, 2, 1, 0, 0, 6)
	case "cross-origin-checked-in":
		return strictVersionLifecycleWant(28, 1, 1, 2, 8, 6, 2, 1, 0, 0, 7)
	case "cross-origin-version-link":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "cross-origin-location":
		return strictVersionLifecycleWant(50, 1, 1, 3, 16, 15, 3, 2, 1, 1, 7)
	case "malformed-options":
		return strictVersionLifecycleWant(21, 1, 1, 2, 6, 3, 2, 0, 0, 0, 6)
	case "version-control-500":
		return strictVersionLifecycleWant(25, 1, 1, 2, 7, 5, 2, 1, 0, 0, 6)
	case "wrong-version-control-response":
		return strictVersionLifecycleWant(27, 1, 1, 2, 8, 5, 2, 1, 0, 0, 7)
	case "missing-checked-in":
		return strictVersionLifecycleWant(28, 1, 1, 2, 8, 6, 2, 1, 0, 0, 7)
	case "wrong-checked-in":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "missing-history":
		return strictVersionLifecycleWant(26, 1, 1, 2, 7, 6, 2, 1, 0, 0, 6)
	case "wrong-history":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "wrong-version-history":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "missing-checked-out":
		return strictVersionLifecycleWant(41, 1, 1, 2, 13, 12, 2, 2, 1, 0, 7)
	case "wrong-checkout-predecessor":
		return strictVersionLifecycleWant(41, 1, 1, 2, 13, 12, 2, 2, 1, 0, 7)
	case "wrong-checkout-set":
		return strictVersionLifecycleWant(43, 1, 1, 2, 14, 13, 2, 2, 1, 0, 7)
	case "wrong-predecessor":
		return strictVersionLifecycleWant(54, 1, 1, 3, 18, 17, 3, 2, 1, 1, 7)
	case "wrong-successor":
		return strictVersionLifecycleWant(56, 1, 1, 3, 19, 18, 3, 2, 1, 1, 7)
	case "duplicate-href":
		return strictVersionLifecycleWant(28, 1, 1, 2, 8, 6, 2, 1, 0, 0, 7)
	case "duplicate-version-set":
		return strictVersionLifecycleWant(33, 1, 1, 2, 11, 8, 2, 1, 0, 0, 7)
	case "missing-version-name":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "empty-version-name":
		return strictVersionLifecycleWant(31, 1, 1, 2, 10, 7, 2, 1, 0, 0, 7)
	case "duplicate-version-name":
		return strictVersionLifecycleWant(55, 1, 1, 3, 19, 17, 3, 2, 1, 1, 7)
	case "wrong-history-type":
		return strictVersionLifecycleWant(33, 1, 1, 2, 11, 8, 2, 1, 0, 0, 7)
	case "wrong-root-version":
		return strictVersionLifecycleWant(58, 1, 1, 3, 20, 19, 3, 2, 1, 1, 7)
	case "wrong-version-set":
		return strictVersionLifecycleWant(58, 1, 1, 3, 20, 19, 3, 2, 1, 1, 7)
	case "missing-location":
		return strictVersionLifecycleWant(50, 1, 1, 3, 16, 15, 3, 2, 1, 1, 7)
	case "reused-location":
		return strictVersionLifecycleWant(51, 1, 1, 3, 17, 15, 3, 2, 1, 1, 7)
	case "missing-checkout-no-cache":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "missing-checkin-no-cache":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "wrong-response-root":
		return strictVersionLifecycleWant(40, 1, 1, 2, 13, 11, 2, 2, 1, 0, 7)
	case "malformed-response":
		return strictVersionLifecycleWant(50, 1, 1, 3, 16, 15, 3, 2, 1, 1, 7)
	case "content-mutation":
		return strictVersionLifecycleWant(55, 1, 1, 3, 19, 17, 3, 2, 1, 1, 7)
	case "old-content-mutation":
		return strictVersionLifecycleWant(32, 1, 1, 2, 11, 7, 2, 1, 0, 0, 7)
	case "color-mutation":
		return strictVersionLifecycleWant(54, 1, 1, 3, 18, 17, 3, 2, 1, 1, 7)
	case "type-mutation":
		return strictVersionLifecycleWant(54, 1, 1, 3, 18, 17, 3, 2, 1, 1, 7)
	case "fork-mismatch":
		return strictVersionLifecycleWant(54, 1, 1, 3, 18, 17, 3, 2, 1, 1, 7)
	case "fork-unstable":
		return strictVersionLifecycleWant(49, 1, 1, 3, 16, 15, 3, 2, 1, 0, 7)
	case "idempotence-mutation":
		return strictVersionLifecycleWant(35, 1, 1, 2, 11, 9, 2, 2, 0, 0, 7)
	case "checkin-left-checked-out":
		return strictVersionLifecycleWant(52, 1, 1, 3, 17, 16, 3, 2, 1, 1, 7)
	case "sentinel-mutation":
		return strictVersionLifecycleWant(59, 1, 1, 3, 21, 19, 3, 2, 1, 1, 7)
	case "cleanup-refused":
		return strictVersionLifecycleWant(51, 1, 1, 3, 12, 20, 3, 2, 1, 1, 7)
	case "residual-version":
		return strictVersionLifecycleWant(60, 1, 1, 3, 21, 20, 3, 2, 1, 1, 7)
	case "history-delete-refused":
		return strictVersionLifecycleWant(57, 1, 1, 3, 18, 20, 3, 2, 1, 1, 7)
	case "cleanup-residual-sentinel":
		return strictVersionLifecycleWant(59, 1, 1, 3, 19, 21, 3, 2, 1, 1, 7)
	}
	return strictVersionLifecycleCounters{}
}

func strictVersionLifecycleCheckCounters(t *testing.T, fake *strictVersionLifecycleFake, fault string) {
	t.Helper()
	values := fake.counters()
	got := strictVersionLifecycleCounters{
		total: values["total"], options: values["OPTIONS"], mkcol: values["MKCOL"], put: values["PUT"],
		get: values["GET"], propfind: values["PROPFIND"], proppatch: values["PROPPATCH"],
		versionControl: values["VERSION-CONTROL"], checkout: values["CHECKOUT"], checkin: values["CHECKIN"], remove: values["DELETE"],
	}
	want := strictVersionLifecycleExpectedCounters(fault)
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
}
