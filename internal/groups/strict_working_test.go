package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictWorkingFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{
			"version-control":  true,
			"working-resource": true,
			"version-history":  true,
		},
		HasVersioning: true,
		PlainHome:     "/home/",
	}
}

func runStrictWorkingCase(t *testing.T, fake *strictWorkingFake, features *discovery.Features) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictWorkingCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictWorkingOptions(t *testing.T, options strictWorkingFakeOptions) (harness.Result, *strictWorkingFake) {
	t.Helper()
	fake := newStrictWorkingFake(options)
	result := runStrictWorkingCase(t, fake, strictWorkingFeatures())
	strictWorkingCheckCounters(t, fake)
	return result, fake
}

func strictWorkingExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	actual := result.Detail
	if status == harness.StatusFail || status == harness.StatusError {
		actual = strings.Split(actual, "; notes:")[0]
	}
	if result.Status != status || detail != "" && !strings.Contains(actual, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func strictWorkingCleanOrReset(t *testing.T, fake *strictWorkingFake, reset bool) {
	t.Helper()
	if reset {
		fake.reset()
	}
	strictWorkingFakeClean(t, fake)
}

func TestStrictWorkingCompliantDefault(t *testing.T) {
	result, fake := runStrictWorkingOptions(t, strictWorkingFakeOptions{})
	strictWorkingExpectResult(t, result, harness.StatusPass, "completed 5 applicable")
	strictWorkingFakeClean(t, fake)
}

func TestStrictWorkingCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		name    string
		options strictWorkingFakeOptions
	}{
		{name: "relative-hrefs", options: strictWorkingFakeOptions{relative: true}},
		{name: "response-bodies", options: strictWorkingFakeOptions{responseBodies: true}},
		{name: "status-200", options: strictWorkingFakeOptions{status200: true}},
		{name: "discouraged-forks-with-fork-ok", options: strictWorkingFakeOptions{forkDiscouraged: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictWorkingOptions(t, test.options)
			strictWorkingExpectResult(t, result, harness.StatusPass, "completed 5 applicable")
			strictWorkingFakeClean(t, fake)
		})
	}
}

func TestStrictWorkingReduced(t *testing.T) {
	for _, test := range []struct {
		name      string
		options   strictWorkingFakeOptions
		completed string
		detail    string
	}{
		{name: "apply-checkout-forbidden", options: strictWorkingFakeOptions{applyForbidden: true}, completed: "completed 2 applicable", detail: "applicable checkout-fork=forbidden"},
		{name: "checkin-forbidden", options: strictWorkingFakeOptions{checkinForbidden: true}, completed: "completed 3 applicable", detail: "applicable checkin-fork=forbidden"},
		{name: "cross-origin-checkin-location", options: strictWorkingFakeOptions{checkinLocationFault: "cross-origin"}, completed: "completed 1 applicable", detail: "cross-origin Location"},
		{name: "outside-prefix-checkin-location", options: strictWorkingFakeOptions{checkinLocationFault: "outside-prefix"}, completed: "completed 1 applicable", detail: "outside the preflighted same-origin collections"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictWorkingOptions(t, test.options)
			strictWorkingExpectResult(t, result, harness.StatusPass, test.completed)
			strictWorkingExpectResult(t, result, harness.StatusPass, test.detail)
			strictWorkingFakeClean(t, fake)
		})
	}
}

func TestStrictWorkingSkip(t *testing.T) {
	for _, test := range []struct {
		name    string
		options strictWorkingFakeOptions
		detail  string
		reset   bool
	}{
		{name: "home-refused", options: strictWorkingFakeOptions{fault: "home-refused"}, detail: "original home membership returned HTTP 403"},
		{name: "mkcol-refused", options: strictWorkingFakeOptions{fault: "mkcol-refused"}, detail: "fixture"},
		{name: "put-refused", options: strictWorkingFakeOptions{fault: "put-refused"}, detail: "fixture"},
		{name: "options-refused", options: strictWorkingFakeOptions{fault: "options-refused"}, detail: "working-resource OPTIONS returned HTTP 403"},
		{name: "no-working-resource-token", options: strictWorkingFakeOptions{fault: "no-working-resource-token"}, detail: "target OPTIONS omits DAV:working-resource"},
		{name: "no-version-control-token", options: strictWorkingFakeOptions{fault: "no-version-control-token"}, detail: "target OPTIONS omits DAV:version-control"},
		{name: "no-history-collection", options: strictWorkingFakeOptions{fault: "no-history-collection"}, detail: "no same-origin version-history collection"},
		{name: "options-cross-origin", options: strictWorkingFakeOptions{fault: "options-cross-origin"}, detail: "no same-origin version-history collection"},
		{name: "baseline-versioned", options: strictWorkingFakeOptions{fault: "baseline-versioned"}, detail: "generated target already exposes DAV:checked-in"},
		{name: "history-outside-prefix", options: strictWorkingFakeOptions{fault: "history-outside-prefix"}, detail: "outside the preflighted same-origin collections", reset: true},
		{name: "cross-origin-history", options: strictWorkingFakeOptions{fault: "cross-origin-history"}, detail: "cross-origin version lifecycle href", reset: true},
		{name: "cross-origin-checkout-location", options: strictWorkingFakeOptions{checkoutLocationFault: "cross-origin"}, detail: "cross-origin Location", reset: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictWorkingOptions(t, test.options)
			strictWorkingExpectResult(t, result, harness.StatusSkip, test.detail)
			strictWorkingCleanOrReset(t, fake, test.reset)
		})
	}
}

func TestStrictWorkingTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		name    string
		options strictWorkingFakeOptions
		detail  string
		reset   bool
	}{
		{name: "malformed-options", options: strictWorkingFakeOptions{fault: "malformed-options"}, detail: "malformed response XML"},
		{name: "version-control-500", options: strictWorkingFakeOptions{fault: "version-control-500"}, detail: "returned HTTP 500"},
		{name: "missing-checked-in", options: strictWorkingFakeOptions{fault: "missing-checked-in"}, detail: "checked-in"},
		{name: "checkout-location-missing", options: strictWorkingFakeOptions{checkoutLocationFault: "missing"}, detail: "Location = \"\"", reset: true},
		{name: "checkout-location-reused", options: strictWorkingFakeOptions{checkoutLocationFault: "reused"}, detail: "reused a known lifecycle URL", reset: true},
		{name: "checkout-location-relative", options: strictWorkingFakeOptions{checkoutLocationFault: "relative"}, detail: "want an absolute HTTP(S) URL", reset: true},
		{name: "checkin-location-missing", options: strictWorkingFakeOptions{checkinLocationFault: "missing"}, detail: "Location = \"\""},
		{name: "checkin-location-reused", options: strictWorkingFakeOptions{checkinLocationFault: "reused"}, detail: "reused a known lifecycle URL"},
		{name: "checkin-location-relative", options: strictWorkingFakeOptions{checkinLocationFault: "relative"}, detail: "want an absolute HTTP(S) URL"},
		{name: "checkout-no-cache", options: strictWorkingFakeOptions{checkoutNoCache: true}, detail: "Cache-Control"},
		{name: "checkin-no-cache", options: strictWorkingFakeOptions{checkinNoCache: true}, detail: "Cache-Control"},
		{name: "checkout-response-wrong-root", options: strictWorkingFakeOptions{checkoutResponseFault: "wrong-root"}, detail: "response body root is not DAV:checkout-response", reset: true},
		{name: "checkout-response-malformed", options: strictWorkingFakeOptions{checkoutResponseFault: "malformed"}, detail: "malformed checkout-response", reset: true},
		{name: "checkin-response-wrong-root", options: strictWorkingFakeOptions{checkinResponseFault: "wrong-root"}, detail: "response body root is not DAV:checkin-response"},
		{name: "checkin-response-malformed", options: strictWorkingFakeOptions{checkinResponseFault: "malformed"}, detail: "malformed checkin-response"},
		{name: "working-missing-fork", options: strictWorkingFakeOptions{workingPropertyFault: "missing-fork"}, detail: "checkout-fork"},
		{name: "working-wrong-checked-out", options: strictWorkingFakeOptions{workingPropertyFault: "wrong-checked-out"}, detail: "baseline differs", reset: true},
		{name: "direct-auto-update-present", options: strictWorkingFakeOptions{workingPropertyFault: "direct-auto-update-present"}, detail: "auto-update", reset: true},
		{name: "apply-auto-update-missing", options: strictWorkingFakeOptions{workingPropertyFault: "apply-auto-update-missing"}, detail: "auto-update", reset: true},
		{name: "wrong-auto-update", options: strictWorkingFakeOptions{workingPropertyFault: "wrong-auto-update"}, detail: "auto-update", reset: true},
		{name: "content-copy-mutation", options: strictWorkingFakeOptions{contentCopyMutation: true}, detail: "working /working/w1 baseline differs"},
		{name: "new-version-mutation", options: strictWorkingFakeOptions{newVersionMutation: true}, detail: "version /history/h1/2 baseline differs"},
		{name: "keep-working", options: strictWorkingFakeOptions{keepWorking: true}, detail: "deleted working resource GET returned HTTP 200"},
		{name: "auto-update-missing", options: strictWorkingFakeOptions{autoUpdateMissing: true}, detail: "controlled baseline"},
		{name: "auto-update-wrong", options: strictWorkingFakeOptions{autoUpdateWrong: true}, detail: "controlled baseline"},
		{name: "stale-accept", options: strictWorkingFakeOptions{staleAccept: true}, detail: "stale auto-update CHECKIN returned HTTP 201, want 403/409"},
		{name: "stale-wrong-precondition", options: strictWorkingFakeOptions{staleErrorFault: "wrong-precondition"}, detail: "want empty DAV:no-overwrite-by-auto-update"},
		{name: "stale-missing-error", options: strictWorkingFakeOptions{staleErrorFault: "missing-error"}, detail: "stale auto-update error XML"},
		{name: "stale-malformed-error", options: strictWorkingFakeOptions{staleErrorFault: "malformed"}, detail: "stale auto-update error XML"},
		{name: "stale-wrong-root", options: strictWorkingFakeOptions{staleErrorFault: "wrong-root"}, detail: "must be one DAV:error"},
		{name: "stale-duplicate-error", options: strictWorkingFakeOptions{staleErrorFault: "duplicate-error"}, detail: "must be one DAV:error"},
		{name: "stale-nested-error", options: strictWorkingFakeOptions{staleErrorFault: "nested-error"}, detail: "want empty DAV:no-overwrite-by-auto-update"},
		{name: "stale-status-500", options: strictWorkingFakeOptions{staleErrorFault: "status-500"}, detail: "returned HTTP 500, want 403/409"},
		{name: "stale-mutate", options: strictWorkingFakeOptions{staleMutate: true}, detail: "controlled baseline ="},
		{name: "second-checkout-refused", options: strictWorkingFakeOptions{secondCheckoutRefused: true}, detail: "apply-to-version stale CHECKOUT returned HTTP 403"},
		{name: "sentinel-mutation", options: strictWorkingFakeOptions{sentinelMutation: true}, detail: "final sentinel GET"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, fake := runStrictWorkingOptions(t, test.options)
			strictWorkingExpectResult(t, result, harness.StatusFail, test.detail)
			strictWorkingCleanOrReset(t, fake, test.reset)
		})
	}
}

func TestStrictWorkingCleanupErrors(t *testing.T) {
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
			result, fake := runStrictWorkingOptions(t, strictWorkingFakeOptions{fault: test.fault})
			strictWorkingExpectResult(t, result, harness.StatusError, test.detail)
			fake.reset()
			strictWorkingFakeClean(t, fake)
		})
	}
}

func TestStrictWorkingWire(t *testing.T) {
	result, fake := runStrictWorkingOptions(t, strictWorkingFakeOptions{})
	strictWorkingExpectResult(t, result, harness.StatusPass, "completed 5 applicable")
	methods := map[string]bool{}
	names := map[string]bool{}
	checkouts := 0
	applies := 0
	checkins := 0
	rootPath := ""
	workingDelete := -1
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
		if exchange.method == "PROPFIND" {
			if exchange.path == "/home" || exchange.path == "/home/" {
				if exchange.header.Get("Depth") != "1" {
					t.Errorf("home PROPFIND Depth = %q", exchange.header.Get("Depth"))
				}
				finalHome = index
			} else if exchange.header.Get("Depth") != "0" {
				t.Errorf("PROPFIND %s Depth = %q", exchange.path, exchange.header.Get("Depth"))
			}
		}
		if exchange.method == "CHECKOUT" {
			checkouts++
			root, err := strictParseXML(exchange.body)
			if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "checkout" {
				t.Errorf("CHECKOUT %s body = %s", exchange.path, exchange.body)
				continue
			}
			if len(strictXMLChildren(root, davNamespace, "fork-ok")) != 1 {
				t.Errorf("CHECKOUT %s fork-ok count is not one", exchange.path)
			}
			apply := len(strictXMLChildren(root, davNamespace, "apply-to-version"))
			if checkouts == 1 {
				if exchange.path != "/history/h1/1" || apply != 0 {
					t.Errorf("direct CHECKOUT path %s apply count %d", exchange.path, apply)
				}
			} else {
				applies++
				if !strings.HasSuffix(exchange.path, "/v.txt") || apply != 1 {
					t.Errorf("apply CHECKOUT path %s apply count %d", exchange.path, apply)
				}
			}
		}
		if exchange.method == "CHECKIN" {
			checkins++
			root, err := strictParseXML(exchange.body)
			if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "checkin" || len(strictXMLChildren(root, davNamespace, "fork-ok")) != 1 || strictXMLDescendant(root, davNamespace, "keep-checked-out") != nil {
				t.Errorf("CHECKIN %s body = %s", exchange.path, exchange.body)
			}
		}
		if exchange.method == "DELETE" && exchange.path == "/working/w3" && workingDelete < 0 {
			workingDelete = index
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
	}
	if checkouts != 3 || applies != 2 || checkins != 3 || methods["UNCHECKOUT"] {
		t.Errorf("CHECKOUT %d apply %d CHECKIN %d methods %v", checkouts, applies, checkins, methods)
	}
	for _, local := range []string{"options", "version-history-collection-set", "checked-in", "checked-out", "predecessor-set", "successor-set", "checkout-set", "version-name", "version-set", "root-version", "checkout-fork", "checkin-fork", "auto-update", "checkout", "apply-to-version", "fork-ok", "checkin"} {
		if !names[davNamespace+" "+local] {
			t.Errorf("wire requests did not include DAV:%s", local)
		}
	}
	if !names[testNamespace+" color"] {
		t.Errorf("wire requests did not include the dead color property")
	}
	if workingDelete <= 0 || rootDelete <= workingDelete || historyDelete <= rootDelete || versionAbsence != 3 || finalHome <= historyDelete {
		t.Errorf("cleanup ordering working=%d root=%d history=%d absence=%d finalHome=%d", workingDelete, rootDelete, historyDelete, versionAbsence, finalHome)
	}
	responses := fake.responseSnapshot()
	expectedMethods := []string{"CHECKOUT", "CHECKIN", "CHECKOUT", "CHECKOUT", "CHECKIN"}
	expectedPaths := []string{"/working/w1", "/history/h1/2", "/working/w2", "/working/w3", "/history/h1/3"}
	if len(responses) != len(expectedPaths) {
		t.Fatalf("successful lifecycle responses = %d, want %d", len(responses), len(expectedPaths))
	}
	host := ""
	for index, response := range responses {
		if response.method != expectedMethods[index] || response.status != http.StatusCreated {
			t.Errorf("response %d method/status = %s/%d", index, response.method, response.status)
		}
		if !strictHeaderToken(response.header, "Cache-Control", "no-cache") {
			t.Errorf("response %d Cache-Control = %q", index, response.header.Get("Cache-Control"))
		}
		location, err := url.Parse(response.header.Get("Location"))
		if err != nil || !location.IsAbs() || location.Host == "" || location.Scheme != "http" || location.Path != expectedPaths[index] {
			t.Errorf("response %d Location = %q, want path %s", index, response.header.Get("Location"), expectedPaths[index])
			continue
		}
		if host == "" {
			host = location.Host
		} else if location.Host != host {
			t.Errorf("response %d Location host = %q, want %q", index, location.Host, host)
		}
	}
	strictWorkingFakeClean(t, fake)
}

func TestStrictWorkingRegistrationGating(t *testing.T) {
	for _, gate := range []string{"version-control", "working-resource", "version-history", "feature"} {
		t.Run(gate, func(t *testing.T) {
			fake := newStrictWorkingFake(strictWorkingFakeOptions{})
			features := strictWorkingFeatures()
			if gate == "feature" {
				features.HasVersioning = false
			} else {
				delete(features.DAVTokens, gate)
			}
			result := runStrictWorkingCase(t, fake, features)
			strictWorkingExpectResult(t, result, harness.StatusSkip, "not advertised")
			if counters := fake.counters(); counters["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", counters)
			}
			strictWorkingFakeClean(t, fake)
		})
	}
}

func TestStrictWorkingRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerVersioning(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictWorkingCaseID {
				continue
			}
			matches++
			if registered.Group != "versioning" || registered.Kind != harness.Positive || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "version-control,working-resource,version-history" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.13 cases, want one", matches)
	}
}
