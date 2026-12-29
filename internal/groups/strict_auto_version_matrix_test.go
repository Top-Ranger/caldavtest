package groups

import (
	"net/url"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

var strictAutoVersionFailureDetails = map[string]string{
	"malformed-options":            "malformed OPTIONS response",
	"version-control-500":          "VERSION-CONTROL returned HTTP 500",
	"missing-checked-in":           "checked-in",
	"wrong-history":                "initial snapshot history returned HTTP 404",
	"content":                      "resource baseline",
	"new-version-content":          "baseline differs",
	"old-version-content":          "initial version did not preserve pre-VC",
	"no-auto-checkout":             "reuses a lifecycle URL",
	"immediate-checkin-ignored":    "resource remains checked out",
	"unlock-no-auto-checkin":       "resource remains checked out",
	"timeout-no-auto-checkin":      "resource remains checked out",
	"locked-checkout-allowed":      "refusal changed",
	"auto-setup-mutation":          "resource baseline",
	"refusal-mutation":             "refusal changed",
	"wrong-precondition":           "appears 0 times as a direct child",
	"lock-not-enforced":            "refusal changed",
	"copy-versioning-properties":   "did not create an independent checked-in history",
	"copy-source-mutation":         "changed the source",
	"copy-no-auto-checkin":         "resource remains checked out",
	"move-drops-versioning":        "destination checked-in/checked-out statuses = 404/404",
	"delete-auto-checkin":          "changed history or created an automatic version",
	"collection-no-binding-update": "baseline differs",
	"collection-no-auto-checkout":  "reuses a lifecycle URL",
	"collection-refusal-allowed":   "child after resource returned HTTP 404",
}

var strictAutoVersionCleanupDetails = map[string]string{
	"cleanup-refused":           "DELETE returned HTTP 403",
	"history-delete-refused":    "DELETE returned HTTP 403",
	"residual-version":          "explicit cleanup deleted version",
	"cleanup-residual-sentinel": "sentinel.txt",
	"sentinel-mutation":         "sentinel body",
	"unlock-cleanup-refused":    "cleanup UNLOCK",
}

func strictAutoVersionCleanOrReset(t *testing.T, fake *strictAutoVersionFake, reset bool) {
	t.Helper()
	if reset {
		fake.reset()
	}
	strictAutoVersionFakeClean(t, fake)
}

func TestStrictAutoVersionCompliantVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictAutoVersionFakeOptions
	}{
		{name: "relative-hrefs", options: strictAutoVersionFakeOptions{relative: true}},
		{name: "response-bodies", options: strictAutoVersionFakeOptions{responseBodies: true}},
		{name: "status-200", options: strictAutoVersionFakeOptions{status200: true}},
		{name: "copy-auto-vc", options: strictAutoVersionFakeOptions{copyAutoVC: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictAutoVersionOptions(t, test.options)
			strictAutoVersionExpectResult(t, result, harness.StatusPass, "completed 24 applicable")
			strictAutoVersionFakeClean(t, fake)
		})
	}
}

func TestStrictAutoVersionReduced(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		options   strictAutoVersionFakeOptions
		completed string
	}{
		{name: "no-class-2", options: strictAutoVersionFakeOptions{noClass2: true}, completed: "completed 17 applicable"},
		{name: "no-collection", options: strictAutoVersionFakeOptions{noCollection: true}, completed: "completed 20 applicable"},
		{name: "no-class-2-or-collection", options: strictAutoVersionFakeOptions{noClass2: true, noCollection: true}, completed: "completed 13 applicable"},
		{name: "lock-refused", options: strictAutoVersionFakeOptions{lockRefused: true}, completed: "completed 17 applicable"},
		{name: "timeout-too-long", options: strictAutoVersionFakeOptions{timeoutOverride: 5}, completed: "completed 22 applicable"},
		{name: "checkout-checkin-refused", options: strictAutoVersionFakeOptions{autoRefused: "checkout-checkin"}, completed: "completed 17 applicable"},
		{name: "checkout-unlocked-checkin-refused", options: strictAutoVersionFakeOptions{autoRefused: "checkout-unlocked-checkin"}, completed: "completed 19 applicable"},
		{name: "checkout-refused", options: strictAutoVersionFakeOptions{autoRefused: "checkout"}, completed: "completed 19 applicable"},
		{name: "locked-checkout-refused", options: strictAutoVersionFakeOptions{autoRefused: "locked-checkout"}, completed: "completed 17 applicable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictAutoVersionOptions(t, test.options)
			strictAutoVersionExpectResult(t, result, harness.StatusPass, test.completed)
			strictAutoVersionExpectResult(t, result, harness.StatusPass, "reduced coverage")
			strictAutoVersionFakeClean(t, fake)
		})
	}
}

func TestStrictAutoVersionSkip(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictAutoVersionFakeOptions
		reset   bool
	}{
		{name: "home-refused", options: strictAutoVersionFakeOptions{fault: "home-refused"}},
		{name: "mkcol-refused", options: strictAutoVersionFakeOptions{fault: "mkcol-refused"}},
		{name: "put-refused", options: strictAutoVersionFakeOptions{fault: "put-refused"}},
		{name: "options-refused", options: strictAutoVersionFakeOptions{fault: "options-refused"}},
		{name: "no-version-control-token", options: strictAutoVersionFakeOptions{fault: "no-version-control-token"}},
		{name: "no-version-history-token", options: strictAutoVersionFakeOptions{noVersionHistory: true}},
		{name: "no-history-collection", options: strictAutoVersionFakeOptions{fault: "no-history-collection"}},
		{name: "options-cross-origin", options: strictAutoVersionFakeOptions{fault: "options-cross-origin"}},
		{name: "cross-origin-history", options: strictAutoVersionFakeOptions{fault: "cross-origin-history"}, reset: true},
		{name: "all-auto-values-refused", options: strictAutoVersionFakeOptions{autoRefused: "*"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictAutoVersionOptions(t, test.options)
			strictAutoVersionExpectResult(t, result, harness.StatusSkip, "")
			strictAutoVersionCleanOrReset(t, fake, test.reset)
		})
	}
}

func TestStrictAutoVersionTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictAutoVersionFakeOptions
		profile string
		reset   bool
	}{
		{name: "malformed-options", options: strictAutoVersionFakeOptions{fault: "malformed-options"}, profile: "checkout-checkin-put"},
		{name: "version-control-500", options: strictAutoVersionFakeOptions{fault: "version-control-500"}, profile: "checkout-checkin-put"},
		{name: "missing-checked-in", options: strictAutoVersionFakeOptions{fault: "missing-checked-in"}, profile: "checkout-checkin-put"},
		{name: "wrong-history", options: strictAutoVersionFakeOptions{fault: "wrong-history"}, profile: "checkout-checkin-put", reset: true},
		{name: "content", options: strictAutoVersionFakeOptions{mutation: "content"}, profile: "checkout-checkin-put"},
		{name: "new-version-content", options: strictAutoVersionFakeOptions{mutation: "new-version-content"}, profile: "checkout-checkin-put"},
		{name: "old-version-content", options: strictAutoVersionFakeOptions{mutation: "old-version-content"}, profile: "checkout-checkin-put"},
		{name: "no-auto-checkout", options: strictAutoVersionFakeOptions{mutation: "no-auto-checkout"}, profile: "checkout-checkin-put"},
		{name: "immediate-checkin-ignored", options: strictAutoVersionFakeOptions{mutation: "immediate-checkin-ignored"}, profile: "checkout-checkin-put"},
		{name: "unlock-no-auto-checkin", options: strictAutoVersionFakeOptions{mutation: "unlock-no-auto-checkin"}, profile: "checkout-unlocked-checkin-locked-put-unlock"},
		{name: "timeout-no-auto-checkin", options: strictAutoVersionFakeOptions{mutation: "timeout-no-auto-checkin"}, profile: "checkout-unlocked-checkin-locked-proppatch-timeout"},
		{name: "locked-checkout-allowed", options: strictAutoVersionFakeOptions{mutation: "locked-checkout-allowed"}, profile: "locked-checkout-unlocked-put"},
		{name: "auto-setup-mutation", options: strictAutoVersionFakeOptions{mutation: "auto-setup-mutation"}, profile: "checkout-checkin-put"},
		{name: "refusal-mutation", options: strictAutoVersionFakeOptions{mutation: "refusal-mutation"}, profile: "locked-checkout-unlocked-put"},
		{name: "wrong-precondition", options: strictAutoVersionFakeOptions{mutation: "wrong-precondition"}, profile: "locked-checkout-unlocked-put"},
		{name: "lock-not-enforced", options: strictAutoVersionFakeOptions{mutation: "lock-not-enforced"}, profile: "locked-checkout-bad-token"},
		{name: "copy-versioning-properties", options: strictAutoVersionFakeOptions{mutation: "copy-versioning-properties"}, profile: "copy-new-destination"},
		{name: "copy-source-mutation", options: strictAutoVersionFakeOptions{mutation: "copy-source-mutation"}, profile: "copy-new-destination"},
		{name: "copy-no-auto-checkin", options: strictAutoVersionFakeOptions{mutation: "copy-no-auto-checkin"}, profile: "copy-existing-checkout-checkin"},
		{name: "move-drops-versioning", options: strictAutoVersionFakeOptions{mutation: "move-drops-versioning"}, profile: "move-preserves-versioning"},
		{name: "delete-auto-checkin", options: strictAutoVersionFakeOptions{mutation: "delete-auto-checkin"}, profile: "delete-no-auto-version"},
		{name: "collection-no-binding-update", options: strictAutoVersionFakeOptions{mutation: "collection-no-binding-update"}, profile: "collection-delete-checkout-checkin"},
		{name: "collection-no-auto-checkout", options: strictAutoVersionFakeOptions{mutation: "collection-no-auto-checkout"}, profile: "collection-delete-checkout-checkin"},
		{name: "collection-refusal-allowed", options: strictAutoVersionFakeOptions{mutation: "collection-refusal-allowed"}, profile: "collection-delete-locked-checkout-refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictAutoVersionOptions(t, test.options, strictAutoVersionProfileNamed(t, test.profile))
			detail := strictAutoVersionFailureDetails[test.name]
			if detail == "" {
				t.Fatalf("no failure detail expectation for %s", test.name)
			}
			strictAutoVersionExpectResult(t, result, harness.StatusFail, detail)

			strictAutoVersionCleanOrReset(t, fake, test.reset)
		})
	}
}

func TestStrictAutoVersionCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictAutoVersionFakeOptions
		profile string
	}{
		{name: "cleanup-refused", options: strictAutoVersionFakeOptions{mutation: "cleanup-refused"}, profile: "checkout-checkin-put"},
		{name: "history-delete-refused", options: strictAutoVersionFakeOptions{fault: "history-delete-refused"}, profile: "checkout-checkin-put"},
		{name: "residual-version", options: strictAutoVersionFakeOptions{fault: "residual-version"}, profile: "checkout-checkin-put"},
		{name: "cleanup-residual-sentinel", options: strictAutoVersionFakeOptions{fault: "cleanup-residual-sentinel"}, profile: "checkout-checkin-put"},
		{name: "sentinel-mutation", options: strictAutoVersionFakeOptions{mutation: "sentinel"}, profile: "checkout-checkin-put"},
		{name: "unlock-cleanup-refused", options: strictAutoVersionFakeOptions{mutation: "unlock-cleanup-refused"}, profile: "locked-checkout-bad-token"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictAutoVersionOptions(t, test.options, strictAutoVersionProfileNamed(t, test.profile))
			detail := strictAutoVersionCleanupDetails[test.name]
			if detail == "" {
				t.Fatalf("no cleanup detail expectation for %s", test.name)
			}
			strictAutoVersionExpectResult(t, result, harness.StatusError, detail)
			fake.reset()
			strictAutoVersionFakeClean(t, fake)
		})
	}
}

func TestStrictAutoVersionWire(t *testing.T) {
	t.Parallel()
	result, fake := runStrictAutoVersionOptions(t, strictAutoVersionFakeOptions{})
	strictAutoVersionExpectResult(t, result, harness.StatusPass, "completed 24 applicable")
	methods := map[string]bool{}
	names := map[string]bool{}
	locks := 0
	shortTimeouts := 0
	ifRequests := 0
	copies := 0
	moves := 0
	firstRootDelete := -1
	lastHistoryDelete := -1
	finalHome := -1
	versionAbsence := 0
	for index, exchange := range fake.exchangeSnapshot() {
		methods[exchange.method] = true
		for name := range strictVersionLifecycleWireNames(exchange.body) {
			names[name] = true
		}
		if exchange.method == "LOCK" {
			locks++
			if exchange.header.Get("Timeout") == "Second-2" {
				shortTimeouts++
			}
		}
		if exchange.header.Get("If") != "" {
			ifRequests++
			if !strings.Contains(exchange.header.Get("If"), "<urn:uuid:") {
				t.Errorf("%s %s If = %q", exchange.method, exchange.path, exchange.header.Get("If"))
			}
		}
		if exchange.method == "UNLOCK" && strictClass2HeaderToken(exchange.header.Get("Lock-Token")) == "" {
			t.Errorf("UNLOCK %s omitted Lock-Token", exchange.path)
		}
		if exchange.method == "COPY" || exchange.method == "MOVE" {
			destination, err := url.Parse(exchange.header.Get("Destination"))
			if err != nil || !destination.IsAbs() || destination.Host == "" {
				t.Errorf("%s Destination = %q", exchange.method, exchange.header.Get("Destination"))
			}
			if exchange.method == "COPY" {
				copies++
			} else {
				moves++
			}
		}
		if exchange.method == "DELETE" && strings.Contains(exchange.path, "-auto-version-") {
			if firstRootDelete < 0 {
				firstRootDelete = index
			}
		}
		if exchange.method == "DELETE" && strings.HasPrefix(exchange.path, "/history/") {
			lastHistoryDelete = index
		}
		if exchange.method == "GET" && strings.HasPrefix(exchange.path, "/history/") && lastHistoryDelete >= 0 && index > lastHistoryDelete {
			versionAbsence++
		}
		if exchange.method == "PROPFIND" && (exchange.path == "/home" || exchange.path == "/home/") && exchange.header.Get("Depth") == "1" {
			finalHome = index
		}
	}
	for _, method := range []string{"OPTIONS", "PROPFIND", "PROPPATCH", "MKCOL", "PUT", "GET", "VERSION-CONTROL", "COPY", "MOVE", "DELETE", "LOCK", "UNLOCK"} {
		if !methods[method] {
			t.Errorf("method %s was not exercised", method)
		}
	}
	for _, method := range []string{"CHECKOUT", "CHECKIN", "UNCHECKOUT"} {
		if methods[method] {
			t.Errorf("automatic profile sent explicit %s", method)
		}
	}
	if locks != 7 || shortTimeouts != 2 || ifRequests != 7 || copies != 3 || moves != 2 {
		t.Errorf("locks=%d shortTimeouts=%d If=%d COPY=%d MOVE=%d", locks, shortTimeouts, ifRequests, copies, moves)
	}
	for _, local := range []string{"version-history-collection-set", "auto-version", "checkout-checkin", "checkout-unlocked-checkin", "checkout", "locked-checkout", "checked-in", "checked-out", "predecessor-set", "successor-set", "checkout-set", "version-controlled-binding-set", "lockdiscovery"} {
		if !names[davNamespace+" "+local] {
			t.Errorf("wire requests did not include DAV:%s", local)
		}
	}
	if !names[testNamespace+" color"] {
		t.Errorf("wire requests did not include dead color")
	}
	if firstRootDelete <= 0 || lastHistoryDelete <= firstRootDelete || versionAbsence == 0 || finalHome <= lastHistoryDelete {
		t.Errorf("cleanup ordering root=%d history=%d absence=%d finalHome=%d", firstRootDelete, lastHistoryDelete, versionAbsence, finalHome)
	}
	strictAutoVersionFakeClean(t, fake)
}

func TestStrictAutoVersionRegistrationGating(t *testing.T) {
	for _, gate := range []string{"version-control", "version-history", "feature"} {
		t.Run(gate, func(t *testing.T) {
			fake := newStrictAutoVersionFake(strictAutoVersionFakeOptions{})
			features := strictAutoVersionFeatures()
			if gate == "feature" {
				features.HasVersioning = false
			} else {
				delete(features.DAVTokens, gate)
			}
			result := runStrictAutoVersionCase(t, fake, features)
			strictAutoVersionExpectResult(t, result, harness.StatusSkip, "not advertised")
			if counters := fake.counters(); counters["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", counters)
			}
			strictAutoVersionFakeClean(t, fake)
		})
	}
}
