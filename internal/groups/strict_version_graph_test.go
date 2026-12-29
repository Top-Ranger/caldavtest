package groups

import (
	"context"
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

func strictVersionGraphFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{
			"version-control":   true,
			"checkout-in-place": true,
			"version-history":   true,
		},
		HasVersioning: true,
		PlainHome:     "/home/",
	}
}

func runStrictVersionGraphCase(t *testing.T, fake *strictVersionGraphFake, features *discovery.Features) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictVersionGraphCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictVersionGraphOptions(t *testing.T, options strictVersionGraphFakeOptions) (harness.Result, *strictVersionGraphFake) {
	t.Helper()
	fake := newStrictVersionGraphFake(options)
	result := runStrictVersionGraphCase(t, fake, strictVersionGraphFeatures())
	strictVersionGraphCheckCounters(t, fake)
	return result, fake
}

func strictVersionGraphExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	actual := result.Detail
	if status == harness.StatusFail || status == harness.StatusError {
		actual = strings.Split(actual, "; notes:")[0]
	}
	if result.Status != status || detail != "" && !strings.Contains(actual, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func TestStrictVersionGraphCompliantDefault(t *testing.T) {
	result, fake := runStrictVersionGraphOptions(t, strictVersionGraphFakeOptions{})
	t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
	strictVersionGraphExpectResult(t, result, harness.StatusPass, "completed 9 applicable")
	strictVersionGraphCheckWire(t, fake)
	strictVersionGraphFakeClean(t, fake)
}

func strictVersionGraphCheckWire(t *testing.T, fake *strictVersionGraphFake) {
	t.Helper()
	methods := map[string]bool{}
	names := map[string]bool{}
	reports := map[string]int{}
	controlledTree := 0
	versionTree := 0
	controlledExpand := 0
	historyExpand := 0
	checkins := 0
	rootPath := ""
	rootDelete := -1
	historyDelete := -1
	finalHome := -1
	versionAbsence := 0
	for index, exchange := range fake.exchangeSnapshot() {
		methods[exchange.method] = true
		for name := range strictVersionLifecycleWireNames(exchange.body) {
			names[name] = true
		}
		if exchange.method == "MKCOL" && rootPath == "" {
			rootPath = exchange.path
		}
		if exchange.method == "REPORT" {
			if exchange.header.Get("Depth") != "0" {
				t.Errorf("REPORT %s Depth = %q", exchange.path, exchange.header.Get("Depth"))
			}
			if contentType := exchange.header.Get("Content-Type"); !strings.Contains(contentType, "application/xml") {
				t.Errorf("REPORT %s Content-Type = %q", exchange.path, contentType)
			}
			root, err := strictParseXML(exchange.body)
			if err != nil {
				t.Errorf("REPORT %s body: %v", exchange.path, err)
				continue
			}
			reports[root.Name.Local]++
			controlled := strings.Contains(exchange.path, "-version-graph") && strings.HasSuffix(exchange.path, "/v.txt")
			switch root.Name.Local {
			case "version-tree":
				if controlled {
					controlledTree++
				}
				if exchange.path == "/history/h1/1" {
					versionTree++
				}
			case "expand-property":
				if controlled {
					controlledExpand++
				}
				if exchange.path == "/history/h1" {
					historyExpand++
				}
			}
		}
		if exchange.method == "CHECKIN" {
			checkins++
			if checkins == 2 && !strings.Contains(string(exchange.body), "fork-ok") {
				t.Errorf("branch CHECKIN body = %s, want fork-ok", exchange.body)
			}
		}
		if exchange.method == "DELETE" && exchange.path == rootPath && rootDelete < 0 {
			rootDelete = index
		}
		if exchange.method == "DELETE" && exchange.path == "/history/h1" && historyDelete < 0 {
			historyDelete = index
		}
		if exchange.method == "GET" && strings.HasPrefix(exchange.path, "/history/h1/") && historyDelete >= 0 && index > historyDelete {
			versionAbsence++
		}
		if exchange.method == "PROPFIND" && (exchange.path == "/home" || exchange.path == "/home/") && exchange.header.Get("Depth") == "1" {
			finalHome = index
		}
	}
	for _, method := range []string{"OPTIONS", "PROPFIND", "PROPPATCH", "MKCOL", "PUT", "GET", "VERSION-CONTROL", "CHECKOUT", "CHECKIN", "REPORT", "DELETE"} {
		if !methods[method] {
			t.Errorf("method %s was not exercised", method)
		}
	}
	if len(methods) != 11 {
		t.Errorf("methods = %v", methods)
	}
	if reports["version-tree"] != 5 || reports["expand-property"] != 4 || controlledTree != 3 || versionTree != 2 || controlledExpand != 2 || historyExpand != 2 {
		t.Errorf("REPORT counts = %v controlled-tree %d version-tree %d controlled-expand %d history-expand %d", reports, controlledTree, versionTree, controlledExpand, historyExpand)
	}
	if checkins != 2 {
		t.Errorf("CHECKIN count = %d", checkins)
	}
	for _, local := range []string{"version-tree", "prop", "version-name", "predecessor-set", "successor-set", "version-history", "expand-property", "property", "checked-in", "version-set", "checkin", "fork-ok"} {
		if !names[davNamespace+" "+local] {
			t.Errorf("wire requests did not include DAV:%s", local)
		}
	}
	if rootDelete <= 0 || historyDelete <= rootDelete || versionAbsence != 3 || finalHome <= historyDelete {
		t.Errorf("cleanup ordering root=%d history=%d versionAbsence=%d finalHome=%d", rootDelete, historyDelete, versionAbsence, finalHome)
	}
}

func TestStrictVersionGraphCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		name    string
		options strictVersionGraphFakeOptions
	}{
		{name: "relative-hrefs", options: strictVersionGraphFakeOptions{relative: true}},
		{name: "unsorted-responses", options: strictVersionGraphFakeOptions{unsorted: true}},
		{name: "split-propstates", options: strictVersionGraphFakeOptions{splitPropstats: true}},
		{name: "response-bodies", options: strictVersionGraphFakeOptions{fault: "response-bodies"}},
		{name: "status-200", options: strictVersionGraphFakeOptions{fault: "status-200"}},
		{name: "checkout-204", options: strictVersionGraphFakeOptions{fault: "checkout-204"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, test.options)
			strictVersionGraphExpectResult(t, result, harness.StatusPass, "completed 9 applicable")
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphReduced(t *testing.T) {
	for _, test := range []struct {
		name      string
		options   strictVersionGraphFakeOptions
		completed string
		detail    string
	}{
		{name: "predecessor-readonly", options: strictVersionGraphFakeOptions{predecessorReadonly: true}, completed: "completed 5 applicable", detail: "branching history unavailable"},
		{name: "fork-refused", options: strictVersionGraphFakeOptions{forkRefused: true}, completed: "completed 5 applicable", detail: "branching history unavailable"},
		{name: "expand-refused", options: strictVersionGraphFakeOptions{expandStatus: http.StatusForbidden}, completed: "completed 5 applicable", detail: "optional DAV:expand-property"},
		{name: "linear-no-expand", options: strictVersionGraphFakeOptions{predecessorReadonly: true, expandStatus: http.StatusMethodNotAllowed}, completed: "completed 3 applicable", detail: "optional DAV:expand-property"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, test.options)
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			strictVersionGraphExpectResult(t, result, harness.StatusPass, test.completed)
			strictVersionGraphExpectResult(t, result, harness.StatusPass, test.detail)
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphRefusedMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		options strictVersionGraphFakeOptions
	}{
		{name: "predecessor-refused-mutation", options: strictVersionGraphFakeOptions{predecessorReadonly: true, predecessorRefusedMutation: true}},
		{name: "fork-refused-mutation", options: strictVersionGraphFakeOptions{forkRefused: true, forkRefusedMutation: true}},
		{name: "expand-refused-mutation", options: strictVersionGraphFakeOptions{expandStatus: http.StatusForbidden, expandRefusedMutation: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, test.options)
			strictVersionGraphExpectResult(t, result, harness.StatusFail, "controlled baseline differs")
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		reset  bool
	}{
		{fault: "home-refused", detail: "original home membership returned HTTP 403"},
		{fault: "mkcol-refused", detail: "fixture unsupported"},
		{fault: "put-refused", detail: "fixture unsupported"},
		{fault: "options-refused", detail: "version-history OPTIONS returned HTTP 403"},
		{fault: "no-version-control-token", detail: "target OPTIONS omits DAV:version-control"},
		{fault: "no-history-collection", detail: "no same-origin version-history collection"},
		{fault: "baseline-versioned", detail: "generated target already exposes DAV:checked-in"},
		{fault: "cross-origin-history", detail: "cross-origin version lifecycle href", reset: true},
		{fault: "cross-origin-checked-in", detail: "cross-origin version lifecycle href", reset: true},
		{fault: "cross-origin-location", detail: "cross-origin CHECKIN Location"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, strictVersionGraphFakeOptions{fault: test.fault})
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			strictVersionGraphExpectResult(t, result, harness.StatusSkip, test.detail)
			if test.reset {
				fake.reset()
			}
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphTargetedFailures(t *testing.T) {
	for _, fault := range []string{
		"tree-missing-version",
		"tree-extra-version",
		"tree-duplicate-version",
		"tree-wrong-name",
		"version-tree-wrong-name",
		"tree-wrong-predecessor",
		"tree-wrong-successor",
		"tree-branch-successor",
		"tree-wrong-history",
		"tree-missing-propstat",
		"tree-duplicate-prop",
		"expand-missing-version",
		"history-expand-missing-version",
		"expand-extra-version",
		"expand-duplicate-version",
		"expand-wrong-name",
		"history-expand-wrong-name",
		"expand-wrong-linked-name",
		"expand-wrong-predecessor",
		"expand-wrong-successor",
		"expand-branch-successor",
		"expand-wrong-history",
		"expand-wrong-current",
		"expand-unexpanded",
		"tree-status-500",
		"expand-status-500",
		"malformed-report",
		"wrong-report-root",
		"report-mutation",
		"report-history-color-mutation",
		"sentinel-mutation",
	} {
		t.Run(fault, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, strictVersionGraphFakeOptions{reportFault: fault})
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			strictVersionGraphExpectResult(t, result, harness.StatusFail, strictVersionGraphFaultDetail(fault))
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "cleanup-refused", detail: "DELETE returned HTTP 403"},
		{fault: "history-delete-refused", detail: "DELETE returned HTTP 403"},
		{fault: "residual-version", detail: "deleted version GET returned HTTP 200"},
		{fault: "cleanup-residual-sentinel", detail: "sentinel.txt"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			result, fake := runStrictVersionGraphOptions(t, strictVersionGraphFakeOptions{fault: test.fault})
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			strictVersionGraphExpectResult(t, result, harness.StatusError, test.detail)
			fake.reset()
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphRegistrationGating(t *testing.T) {
	for _, gate := range []string{"version-control", "checkout-in-place", "version-history", "feature"} {
		t.Run(gate, func(t *testing.T) {
			fake := newStrictVersionGraphFake(strictVersionGraphFakeOptions{})
			features := strictVersionGraphFeatures()
			if gate == "feature" {
				features.HasVersioning = false
			} else {
				delete(features.DAVTokens, gate)
			}
			result := runStrictVersionGraphCase(t, fake, features)
			strictVersionGraphExpectResult(t, result, harness.StatusSkip, "not advertised")
			if counters := fake.counters(); counters["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", counters)
			}
			strictVersionGraphFakeClean(t, fake)
		})
	}
}

func TestStrictVersionGraphRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerVersioning(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictVersionGraphCaseID {
				continue
			}
			matches++
			if registered.Group != "versioning" || registered.Kind != harness.Positive || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "version-control,checkout-in-place,version-history" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.12 cases, want one", matches)
	}
}
