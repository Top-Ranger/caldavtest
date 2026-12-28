package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictVersionWrongStateCase(t *testing.T, fake *strictVersionLifecycleFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: owner, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 30 * time.Second,
	})
	registerVersioning(runner)
	results := runner.RunSelected(context.Background(), []string{strictVersionWrongStateCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictVersionWrongStateExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	if result.Status != status || detail != "" && !strings.Contains(result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func runStrictVersionWrongStateOptions(t *testing.T, options strictVersionWrongStateFakeOptions) (harness.Result, *strictVersionLifecycleFake) {
	t.Helper()
	fake := newStrictVersionWrongStateFake(options)
	result := runStrictVersionWrongStateCase(t, fake, strictVersionLifecycleFeatures())
	return result, fake
}

func TestStrictVersionWrongStateCompliantDefault(t *testing.T) {
	t.Parallel()
	result, fake := runStrictVersionWrongStateOptions(t, strictVersionWrongStateFakeOptions{})
	strictVersionWrongStateExpectResult(t, result, harness.StatusPass, "completed 23 applicable wrong-state lifecycle profiles")
	strictVersionWrongStateCheckCounters(t, fake, "default")
	strictVersionLifecycleFakeClean(t, fake)
}

func TestStrictVersionWrongStateCompliantVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictVersionWrongStateFakeOptions
		detail  string
	}{
		{name: "relative-hrefs", options: strictVersionWrongStateFakeOptions{relative: true}, detail: "completed 23 applicable"},
		{name: "top-level-errors", options: strictVersionWrongStateFakeOptions{topLevelErrors: true}, detail: "completed 23 applicable"},
		{name: "error-403", options: strictVersionWrongStateFakeOptions{errorStatus: http.StatusForbidden}, detail: "completed 23 applicable"},
		{name: "delete-accepted", options: strictVersionWrongStateFakeOptions{deleteAccepted: true}, detail: "server accepted optional deletion"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictVersionWrongStateOptions(t, test.options)
			strictVersionWrongStateExpectResult(t, result, harness.StatusPass, test.detail)
			strictVersionWrongStateCheckCounters(t, fake, test.name)
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictVersionWrongStateSkipAndReduced(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		options    strictVersionWrongStateFakeOptions
		status     harness.Status
		detail     string
		applicable int
	}{
		{name: "no-collection-token", options: strictVersionWrongStateFakeOptions{noCollection: true}, status: harness.StatusPass, detail: "collection-checkout-checked-out", applicable: 15},
		{name: "no-class-2", options: strictVersionWrongStateFakeOptions{noClass2: true}, status: harness.StatusPass, detail: "unlock-non-tree", applicable: 22},
		{name: "auto-checkout", options: strictVersionWrongStateFakeOptions{autoCheckout: true}, status: harness.StatusPass, detail: "put-checked-in", applicable: 17},
		{name: "predecessor-readonly", options: strictVersionWrongStateFakeOptions{predecessorReadonly: true}, status: harness.StatusPass, detail: "checkin-non-tree", applicable: 21},
		{name: "auto-version-refused", options: strictVersionWrongStateFakeOptions{autoRefused: true}, status: harness.StatusPass, detail: "unlock-non-tree auto-version setup", applicable: 22},
		{name: "lock-refused", options: strictVersionWrongStateFakeOptions{lockRefused: true}, status: harness.StatusPass, detail: "LOCK setup", applicable: 22},
		{name: "locked-put-refused", options: strictVersionWrongStateFakeOptions{lockedPutRefused: true}, status: harness.StatusPass, detail: "locked PUT setup", applicable: 22},
		{name: "no-version-control-token", options: strictVersionWrongStateFakeOptions{fault: "no-version-control-token"}, status: harness.StatusSkip, detail: "no wrong-state lifecycle profile was applicable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictVersionWrongStateOptions(t, test.options)
			detail := test.detail
			if test.applicable > 0 {
				detail = fmt.Sprintf("completed %d applicable wrong-state lifecycle profiles", test.applicable)
			}
			strictVersionWrongStateExpectResult(t, result, test.status, detail)
			if test.applicable > 0 && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail does not contain reduced-coverage marker %q", test.detail)
			}
			if test.status == harness.StatusPass {
				strictVersionLifecycleFakeClean(t, fake)
			} else {
				fake.reset()
				strictVersionLifecycleFakeClean(t, fake)
			}
		})
	}
}

func TestStrictVersionWrongStateWire(t *testing.T) {
	t.Parallel()
	result, fake := runStrictVersionWrongStateOptions(t, strictVersionWrongStateFakeOptions{})
	strictVersionWrongStateExpectResult(t, result, harness.StatusPass, "completed 23 applicable")
	found := map[string]bool{}
	methods := map[string]bool{}
	rootPath := ""
	rootDelete := -1
	historyDelete := -1
	versionAbsence := -1
	finalHome := -1
	for index, exchange := range fake.exchangeSnapshot() {
		methods[exchange.method] = true
		for name := range strictVersionLifecycleWireNames(exchange.body) {
			found[name] = true
		}
		if exchange.method == "MKCOL" && rootPath == "" {
			rootPath = exchange.path
		}
		if exchange.method == "DELETE" && exchange.path == rootPath && rootDelete < 0 {
			rootDelete = index
		}
		if exchange.method == "DELETE" && exchange.path == "/history/h1" {
			historyDelete = index
		}
		if exchange.method == "GET" && strings.HasPrefix(exchange.path, "/history/") && historyDelete >= 0 && index > historyDelete {
			versionAbsence = index
		}
		if exchange.method == "PROPFIND" && (exchange.path == "/home" || exchange.path == "/home/") && exchange.header.Get("Depth") == "1" {
			finalHome = index
		}
		if exchange.method == "PROPFIND" && strings.HasPrefix(exchange.path, "/history/") && exchange.header.Get("Depth") != "0" {
			t.Errorf("history PROPFIND %s Depth = %q, want 0", exchange.path, exchange.header.Get("Depth"))
		}
		if (exchange.method == "VERSION-CONTROL" || exchange.method == "CHECKOUT" || exchange.method == "CHECKIN") && len(exchange.body) != 0 {
			t.Errorf("%s body = %q, want empty", exchange.method, exchange.body)
		}
	}
	for _, method := range []string{"OPTIONS", "MKCOL", "PUT", "GET", "PROPFIND", "PROPPATCH", "VERSION-CONTROL", "CHECKOUT", "CHECKIN", "UNCHECKOUT", "COPY", "MOVE", "LOCK", "UNLOCK", "DELETE"} {
		if !methods[method] {
			t.Errorf("wire requests did not include %s", method)
		}
	}
	for _, local := range strictWrongStatePropertyNames {
		if !found[davNamespace+" "+local] {
			t.Errorf("wire requests did not include DAV:%s", local)
		}
	}
	if !found[davNamespace+" resourcetype"] || !found[testNamespace+" color"] || !found[davNamespace+" version-history-collection-set"] {
		t.Errorf("wire requests omitted resource, dead-property, or OPTIONS expanded names")
	}
	if rootPath == "" || rootDelete < 0 || historyDelete <= rootDelete || versionAbsence <= historyDelete || finalHome <= versionAbsence {
		t.Errorf("cleanup order root = %q/%d, history = %d, version GET = %d, final home = %d", rootPath, rootDelete, historyDelete, versionAbsence, finalHome)
	}
	strictVersionLifecycleFakeClean(t, fake)
}

func TestStrictVersionWrongStateRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{})
	registerVersioning(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictVersionWrongStateCaseID {
				continue
			}
			matches++
			if registered.Group != "versioning" || registered.Kind != harness.Negative || registered.RequiresFunc == nil || strings.Join(registered.Requires, ",") != "version-control,checkout-in-place,version-history" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.9 cases, want one", matches)
	}
}

func TestStrictVersionWrongStateRegistrationGating(t *testing.T) {
	t.Parallel()
	for _, token := range []string{"version-control", "checkout-in-place", "version-history", "requires-func"} {
		t.Run(token, func(t *testing.T) {
			t.Parallel()
			fake := newStrictVersionWrongStateFake(strictVersionWrongStateFakeOptions{})
			features := strictVersionLifecycleFeatures()
			if token == "requires-func" {
				features.HasVersioning = false
			} else {
				delete(features.DAVTokens, token)
			}
			result := runStrictVersionWrongStateCase(t, fake, features)
			strictVersionWrongStateExpectResult(t, result, harness.StatusSkip, "not advertised")
			if fake.counters()["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", fake.counters())
			}
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictVersionWrongStateAcceptedOperationsFail(t *testing.T) {
	t.Parallel()
	for _, profile := range strictWrongStateProfiles {
		t.Run(profile.name, func(t *testing.T) {
			t.Parallel()
			result, _ := runStrictVersionWrongStateOptions(t, strictVersionWrongStateFakeOptions{profileFaultName: profile.name, profileFault: "accept"})
			strictVersionWrongStateExpectResult(t, result, harness.StatusFail, "19c.9 "+profile.name)
		})
	}
}

func strictVersionWrongStateResidual(fake *strictVersionLifecycleFake, kind string) bool {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path, resource := range fake.objects {
		switch kind {
		case "root":
			if strings.Contains(path, "-wrong-state-") {
				return true
			}
		case "history":
			if resource.history {
				return true
			}
		case "version":
			if resource.version {
				return true
			}
		case "lock":
			if len(resource.locks) != 0 {
				return true
			}
		}
	}
	return false
}

func TestStrictVersionWrongStateCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		options  strictVersionWrongStateFakeOptions
		detail   string
		residual string
	}{
		{name: "cleanup-refused", options: strictVersionWrongStateFakeOptions{fault: "cleanup-refused"}, detail: "DELETE returned HTTP 403", residual: "root"},
		{name: "residual-version", options: strictVersionWrongStateFakeOptions{fault: "residual-version"}, detail: "GET returned HTTP 200, want 404", residual: "version"},
		{name: "history-delete-refused", options: strictVersionWrongStateFakeOptions{fault: "history-delete-refused"}, detail: "DELETE returned HTTP 403", residual: "history"},
		{name: "lock-restore-refused", options: strictVersionWrongStateFakeOptions{fault: "cleanup-refused", profileFaultName: "unlock-non-tree", profileFault: "cleanup-refused"}, detail: "cleanup predecessor restore", residual: "lock"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictVersionWrongStateOptions(t, test.options)
			strictVersionWrongStateExpectResult(t, result, harness.StatusError, test.detail)
			if !strictVersionWrongStateResidual(fake, test.residual) {
				t.Fatalf("expected residual %s was not present; status = %s, detail = %.2000s", test.residual, result.Status, result.Detail)
			}
			fake.reset()
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictVersionWrongStateTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictVersionWrongStateFakeOptions
		detail  string
	}{
		{name: "wrong-precondition", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "wrong-precondition"}, detail: "appears 0 times"},
		{name: "missing-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "missing-error"}, detail: "malformed DAV:error XML"},
		{name: "malformed-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "malformed"}, detail: "malformed DAV:error XML"},
		{name: "wrong-root", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "wrong-root"}, detail: "response root is not DAV:error"},
		{name: "duplicate-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "duplicate-error"}, detail: "appears 2 times"},
		{name: "nested-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "nested-error"}, detail: "appears 0 times"},
		{name: "status-200", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "status-200"}, detail: "returned HTTP 200, want 403/409"},
		{name: "wrong-status", options: strictVersionWrongStateFakeOptions{errorStatus: http.StatusBadRequest}, detail: "returned HTTP 400, want 403/409"},
		{name: "propstat-200", options: strictVersionWrongStateFakeOptions{profileFaultName: "proppatch-checked-in", profileFault: "propstat-200"}, detail: "propstat status = 200, want 403/409"},
		{name: "propstat-duplicate-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "proppatch-checked-in", profileFault: "duplicate-error"}, detail: "appears 2 times"},
		{name: "propstat-nested-error", options: strictVersionWrongStateFakeOptions{profileFaultName: "proppatch-checked-in", profileFault: "nested-error"}, detail: "appears 0 times"},
		{name: "sentinel-mutation", options: strictVersionWrongStateFakeOptions{profileFaultName: "put-checked-in", profileFault: "sentinel-mutation"}, detail: "snapshot resource"},
		{name: "auto-version-refusal-mutation", options: strictVersionWrongStateFakeOptions{autoRefused: true, profileFaultName: "unlock-non-tree", profileFault: "sentinel-mutation"}, detail: "snapshot resource"},
		{name: "lock-refusal-mutation", options: strictVersionWrongStateFakeOptions{lockRefused: true, profileFaultName: "unlock-non-tree", profileFault: "sentinel-mutation"}, detail: "snapshot resource"},
		{name: "locked-put-refusal-mutation", options: strictVersionWrongStateFakeOptions{lockedPutRefused: true, profileFaultName: "unlock-non-tree", profileFault: "sentinel-mutation"}, detail: "snapshot resource"},
		{name: "bad-delete-repair", options: strictVersionWrongStateFakeOptions{deleteAccepted: true, profileFaultName: "delete-version", profileFault: "bad-repair"}, detail: "latest predecessors"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, _ := runStrictVersionWrongStateOptions(t, test.options)
			strictVersionWrongStateExpectResult(t, result, harness.StatusFail, test.detail)
		})
	}
}
