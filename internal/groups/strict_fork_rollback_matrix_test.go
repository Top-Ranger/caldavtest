package groups

import (
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictForkRollbackCompliantVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		options   strictForkRollbackFakeOptions
		profile   string
		completed string
	}{
		{name: "relative-hrefs", options: strictForkRollbackFakeOptions{relative: true}, profile: "checkout-descendant-discouraged", completed: "completed 1 applicable"},
		{name: "response-bodies", options: strictForkRollbackFakeOptions{responseBodies: true}, profile: "checkout-descendant-discouraged", completed: "completed 1 applicable"},
		{name: "status-200", options: strictForkRollbackFakeOptions{status200: true}, profile: "checkout-descendant-discouraged", completed: "completed 1 applicable"},
		{name: "error-403", options: strictForkRollbackFakeOptions{errorStatus: http.StatusForbidden}, profile: "checkout-descendant-forbidden", completed: "completed 1 applicable"},
		{name: "top-level-mixed", options: strictForkRollbackFakeOptions{topLevelMixed: true}, profile: "proppatch-update-atomic", completed: "completed 1 applicable"},
		{name: "explicit-unlock-removes", options: strictForkRollbackFakeOptions{explicitUnlockRemove: true}, profile: "unlock-checkin-forbidden-explicit", completed: "completed 1 applicable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profiles := []strictForkRollbackProfile{}
			if test.profile != "" {
				profiles = append(profiles, strictForkRollbackProfileNamed(t, test.profile))
			}
			result, fake := runStrictForkRollbackOptions(t, test.options, profiles...)
			strictForkRollbackExpectResult(t, result, harness.StatusPass, test.completed)
			strictForkRollbackFakeClean(t, fake)
		})
	}
}

func TestStrictForkRollbackReduced(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		options   strictForkRollbackFakeOptions
		profile   string
		completed string
	}{
		{name: "no-working-resource", options: strictForkRollbackFakeOptions{noWorking: true}, completed: "completed 5 applicable"},
		{name: "no-class-2", options: strictForkRollbackFakeOptions{noClass2: true}, profile: "unlock-non-tree-timeout"},
		{name: "policy-refused", options: strictForkRollbackFakeOptions{fault: "policy-refused"}, profile: "checkout-descendant-forbidden"},
		{name: "cross-origin-location", options: strictForkRollbackFakeOptions{fault: "cross-origin-location"}, profile: "checkout-descendant-forbidden"},
		{name: "lock-refused", options: strictForkRollbackFakeOptions{lockRefused: true}, profile: "unlock-checkin-forbidden-explicit"},
		{name: "lock-options-refused", options: strictForkRollbackFakeOptions{fault: "lock-options-refused"}, profile: "unlock-checkin-forbidden-explicit"},
		{name: "working-checkout-refused", options: strictForkRollbackFakeOptions{fault: "working-checkout-refused"}, profile: "checkout-descendant-forbidden"},
		{name: "predecessor-refused", options: strictForkRollbackFakeOptions{fault: "predecessor-refused"}, profile: "checkin-forbidden"},
		{name: "auto-refused", options: strictForkRollbackFakeOptions{fault: "auto-refused"}, profile: "auto-checkin-put-forbidden"},
		{name: "timeout-too-long", options: strictForkRollbackFakeOptions{fault: "timeout-too-long"}, profile: "unlock-non-tree-timeout"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profiles := []strictForkRollbackProfile{}
			if test.profile != "" {
				profiles = append(profiles, strictForkRollbackProfileNamed(t, test.profile))
			}
			result, fake := runStrictForkRollbackOptions(t, test.options, profiles...)
			if test.profile == "" {
				strictForkRollbackExpectResult(t, result, harness.StatusPass, test.completed)
			} else {
				strictForkRollbackExpectResult(t, result, harness.StatusSkip, "reduced coverage")
			}
			strictForkRollbackFakeClean(t, fake)
		})
	}
}

func TestStrictForkRollbackSkip(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictForkRollbackFakeOptions
		profile string
	}{
		{name: "home-refused", options: strictForkRollbackFakeOptions{fault: "home-refused"}},
		{name: "options-refused", options: strictForkRollbackFakeOptions{fault: "options-refused"}, profile: "proppatch-update-atomic"},
		{name: "no-checkout-in-place", options: strictForkRollbackFakeOptions{fault: "no-checkout-in-place"}, profile: "proppatch-update-atomic"},
		{name: "no-history-collection", options: strictForkRollbackFakeOptions{fault: "no-history-collection"}, profile: "proppatch-update-atomic"},
		{name: "options-cross-origin", options: strictForkRollbackFakeOptions{fault: "options-cross-origin"}, profile: "proppatch-update-atomic"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			profiles := []strictForkRollbackProfile{}
			if test.profile != "" {
				profiles = append(profiles, strictForkRollbackProfileNamed(t, test.profile))
			}
			result, fake := runStrictForkRollbackOptions(t, test.options, profiles...)
			strictForkRollbackExpectResult(t, result, harness.StatusSkip, "")
			strictForkRollbackFakeClean(t, fake)
		})
	}
}

func TestStrictForkRollbackTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		profile  string
		mutation string
		detail   string
		clean    bool
	}{
		{name: "checkout-accept", profile: "checkout-descendant-forbidden", mutation: "accept", detail: "did not restore prior state", clean: true},
		{name: "checkout-wrong-precondition", profile: "checkout-descendant-forbidden", mutation: "wrong-precondition", detail: "appears 0 times as a direct child", clean: true},
		{name: "checkout-missing-error", profile: "checkout-descendant-forbidden", mutation: "missing-error", detail: "malformed DAV:error XML", clean: true},
		{name: "checkin-accept", profile: "checkin-forbidden", mutation: "accept", detail: "did not restore prior state", clean: true},
		{name: "checkin-wrong-precondition", profile: "checkin-discouraged", mutation: "wrong-precondition", detail: "appears 0 times as a direct child", clean: true},
		{name: "auto-checkout-partial-rollback", profile: "auto-checkout-put-forbidden", mutation: "partial-rollback", detail: "did not restore prior state", clean: true},
		{name: "auto-checkin-partial-rollback", profile: "auto-checkin-put-forbidden", mutation: "partial-rollback", detail: "did not restore prior state", clean: true},
		{name: "auto-checkin-accept", profile: "auto-checkin-proppatch-discouraged", mutation: "accept", detail: "did not restore prior state", clean: true},
		{name: "copy-partial-rollback", profile: "auto-checkin-copy-forbidden", mutation: "partial-rollback", detail: "did not restore prior state", clean: true},
		{name: "mixed-dependent-200", profile: "proppatch-update-atomic", mutation: "dependent-200", detail: "contains successful", clean: true},
		{name: "mixed-dependent-409", profile: "proppatch-update-atomic", mutation: "dependent-409", detail: "dependent color propstat status = 409", clean: true},
		{name: "mixed-partial-rollback", profile: "proppatch-update-atomic", mutation: "partial-rollback", detail: "did not restore prior state", clean: true},
		{name: "unlock-accept", profile: "unlock-checkin-forbidden-explicit", mutation: "accept", detail: "did not restore prior state", clean: true},
		{name: "unlock-partial-rollback", profile: "unlock-checkin-forbidden-explicit", mutation: "partial-rollback", detail: "did not restore prior state", clean: true},
		{name: "timeout-occurs", profile: "unlock-non-tree-timeout", mutation: "timeout-occurs", detail: "lock timeout occurred", clean: true},
		{name: "setup-refusal-mutation", profile: "checkout-descendant-forbidden", mutation: "setup-refusal-mutation", detail: "snapshot resource", clean: false},
		{name: "working-refusal-mutation", profile: "checkout-descendant-forbidden", mutation: "working-refusal-mutation", detail: "refused setup CHECKOUT changed state", clean: false},
		{name: "sentinel-mutation", profile: "checkout-descendant-forbidden", mutation: "sentinel-mutation", detail: "snapshot resource", clean: false},
		{name: "checkout-wrong-root", profile: "checkout-descendant-forbidden", mutation: "wrong-root", detail: "response root is not DAV:error", clean: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			options := strictForkRollbackFakeOptions{profile: test.profile, mutation: test.mutation}
			result, fake := runStrictForkRollbackOptions(t, options, strictForkRollbackProfileNamed(t, test.profile))
			strictForkRollbackExpectResult(t, result, harness.StatusFail, test.detail)
			if test.clean {
				strictForkRollbackFakeClean(t, fake)
			}
		})
	}
}

func TestStrictForkRollbackCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictForkRollbackFakeOptions
		profile string
		detail  string
	}{
		{name: "cleanup-refused", options: strictForkRollbackFakeOptions{profile: "proppatch-update-atomic", mutation: "cleanup-refused"}, profile: "proppatch-update-atomic", detail: "DELETE returned HTTP 403"},
		{name: "history-delete-refused", options: strictForkRollbackFakeOptions{fault: "history-delete-refused"}, profile: "proppatch-update-atomic", detail: "DELETE returned HTTP 403"},
		{name: "residual-version", options: strictForkRollbackFakeOptions{fault: "residual-version"}, profile: "proppatch-update-atomic", detail: "deleted version"},
		{name: "cleanup-residual-sentinel", options: strictForkRollbackFakeOptions{fault: "cleanup-residual-sentinel"}, profile: "proppatch-update-atomic", detail: "sentinel.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, _ := runStrictForkRollbackOptions(t, test.options, strictForkRollbackProfileNamed(t, test.profile))
			strictForkRollbackExpectResult(t, result, harness.StatusError, test.detail)
		})
	}
}

func TestStrictForkRollbackZeroRequestGates(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"version-control", "checkout-in-place", "version-history", "feature"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			features := strictForkRollbackFeatures()
			if gate == "feature" {
				features.HasVersioning = false
				features.HasCheckout = false
				features.HasCheckin = false
			} else {
				delete(features.DAVTokens, gate)
			}
			fake := newStrictForkRollbackFake(strictForkRollbackFakeOptions{})
			result := runStrictForkRollbackCase(t, fake, features)
			strictForkRollbackExpectResult(t, result, harness.StatusSkip, "not advertised")
			if counters := fake.counters(); counters["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", counters)
			}
		})
	}
}

func strictForkRollbackWire(t *testing.T, fake *strictForkRollbackFake) {
	t.Helper()
	exchanges := fake.exchangeSnapshot()
	methods := map[string]int{}
	forkOK := 0
	mixed := 0
	copies := 0
	shortTimeouts := 0
	ifHeaders := 0
	autoUpdateReads := 0
	firstRootDelete := -1
	firstHistoryDelete := -1
	lastHistoryDelete := -1
	lastVersionGet := -1
	lastHomePropfind := -1
	for index, exchange := range exchanges {
		methods[exchange.method]++
		body := string(exchange.body)
		if strings.Contains(body, "<D:fork-ok/>") {
			forkOK++
			if exchange.method != "CHECKOUT" && exchange.method != "CHECKIN" {
				t.Errorf("fork-ok appeared on %s", exchange.method)
			}
		}
		if exchange.method == "PROPPATCH" && strings.Contains(body, "<X:color>red</X:color>") && strings.Contains(body, "<D:checked-in>") {
			mixed++
			if strings.Count(body, "<D:set>") != 2 || strings.Index(body, "<X:color>red</X:color>") > strings.Index(body, "<D:checked-in>") {
				t.Errorf("mixed PROPPATCH instructions are not color then checked-in: %s", body)
			}
		}
		if exchange.method == "COPY" {
			copies++
			if !strings.HasPrefix(exchange.header.Get("Destination"), "http://") || exchange.header.Get("Overwrite") != "T" || exchange.header.Get("Depth") != "0" || !strings.HasSuffix(exchange.path, "/source.txt") {
				t.Errorf("invalid COPY wire request: path=%s headers=%v", exchange.path, exchange.header)
			}
		}
		if exchange.method == "LOCK" && exchange.header.Get("Timeout") == "Second-2" {
			shortTimeouts++
		}
		if exchange.method == "UNLOCK" && strictClass2HeaderToken(exchange.header.Get("Lock-Token")) == "" {
			t.Errorf("UNLOCK omitted Lock-Token at %s", exchange.path)
		}
		if exchange.header.Get("If") != "" {
			ifHeaders++
		}
		if exchange.method == "PROPFIND" && strings.Contains(body, "<D:auto-update/>") {
			autoUpdateReads++
		}
		if exchange.method == "DELETE" && strings.Contains(exchange.path, "-fork-rollback-") && firstRootDelete == -1 {
			firstRootDelete = index
		}
		if exchange.method == "DELETE" && strings.HasPrefix(exchange.path, "/history/") {
			if firstHistoryDelete == -1 {
				firstHistoryDelete = index
			}
			lastHistoryDelete = index
		}
		if exchange.method == "GET" && strings.HasPrefix(exchange.path, "/history/") {
			lastVersionGet = index
		}
		if exchange.method == "PROPFIND" && exchange.path == "/home/" {
			lastHomePropfind = index
		}
	}
	for _, method := range []string{"OPTIONS", "MKCOL", "PUT", "GET", "PROPFIND", "PROPPATCH", "VERSION-CONTROL", "CHECKOUT", "CHECKIN", "COPY", "LOCK", "UNLOCK", "UNCHECKOUT", "DELETE"} {
		if methods[method] == 0 {
			t.Errorf("wire log omitted %s", method)
		}
	}
	if methods["MOVE"] != 0 || methods["COPY"] != 1 || methods["LOCK"] != 2 || methods["UNLOCK"] != 4 || methods["UNCHECKOUT"] != 3 {
		t.Errorf("unexpected method counts: %v", methods)
	}
	if forkOK != 6 || mixed != 1 || copies != 1 || shortTimeouts != 1 || ifHeaders != 6 || autoUpdateReads < 9 {
		t.Errorf("wire markers: fork-ok=%d mixed=%d copies=%d short-timeouts=%d If=%d auto-update=%d", forkOK, mixed, copies, shortTimeouts, ifHeaders, autoUpdateReads)
	}
	if firstRootDelete == -1 || firstHistoryDelete == -1 || firstRootDelete > firstHistoryDelete || lastVersionGet < lastHistoryDelete || lastHomePropfind < lastVersionGet {
		t.Errorf("cleanup order: root=%d first-history=%d last-history=%d version-get=%d home=%d", firstRootDelete, firstHistoryDelete, lastHistoryDelete, lastVersionGet, lastHomePropfind)
	}
}
