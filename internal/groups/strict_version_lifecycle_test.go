package groups

import (
	"context"
	"encoding/xml"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictVersionLifecycleFeatures() *discovery.Features {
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

func runStrictVersionLifecycleCase(t *testing.T, fake *strictVersionLifecycleFake, features *discovery.Features) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictVersionLifecycleCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func TestStrictVersionLifecycleCompliantDefault(t *testing.T) {
	fake := newStrictVersionLifecycleFake("")
	result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
	t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictVersionLifecycleCheckCounters(t, fake, "")
	strictVersionLifecycleFakeClean(t, fake)
}

func TestStrictVersionLifecycleCompliantVariants(t *testing.T) {
	for _, fault := range []string{"relative-hrefs", "unsorted-hrefs", "response-bodies", "changed-vc-type", "fork-markers", "status-200", "checkout-204"} {
		t.Run(fault, func(t *testing.T) {
			fake := newStrictVersionLifecycleFake(fault)
			result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictVersionLifecycleCheckCounters(t, fake, fault)
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictVersionLifecycleSkipAndReduced(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		reset  bool
	}{
		{fault: "home-refused", detail: "original home membership returned HTTP 403"},
		{fault: "mkcol-refused", detail: "server refuses fixture"},
		{fault: "put-refused", detail: "server refuses fixture"},
		{fault: "options-refused", detail: "version-history OPTIONS returned HTTP 403"},
		{fault: "no-version-control-token", detail: "target OPTIONS omits DAV:version-control"},
		{fault: "no-history-collection", detail: "no same-origin version-history collection was advertised"},
		{fault: "options-cross-origin", detail: "no same-origin version-history collection was advertised"},
		{fault: "baseline-versioned", detail: "generated target already exposes DAV:checked-in"},
		{fault: "history-outside-prefix", detail: "outside the preflighted same-origin collections"},
		{fault: "cross-origin-history", detail: "cross-origin version lifecycle href", reset: true},
		{fault: "cross-origin-checked-in", detail: "cross-origin version lifecycle href"},
		{fault: "cross-origin-version-link", detail: "cross-origin version lifecycle href"},
		{fault: "cross-origin-location", detail: "cross-origin CHECKIN Location"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictVersionLifecycleFake(test.fault)
			result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictVersionLifecycleCheckCounters(t, fake, test.fault)
			if test.reset {
				fake.reset()
			}
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

var strictVersionLifecycleFailureDetails = map[string]string{
	"malformed-options":              "malformed response XML",
	"version-control-500":            "returned HTTP 500",
	"wrong-version-control-response": "response body root is not DAV:version-control-response",
	"missing-checked-in":             "property {DAV:}checked-in returned propstat 404",
	"wrong-checked-in":               "initial root version returned HTTP 404",
	"missing-history":                "property {DAV:}version-history returned propstat 404",
	"wrong-history":                  "version-history = /history/h1, want /history/missing",
	"wrong-version-history":          "version-history = /history/missing, want /history/h1",
	"missing-checked-out":            "property {DAV:}checked-out returned propstat 404",
	"wrong-checkout-predecessor":     "DAV:predecessor-set hrefs = []",
	"wrong-checkout-set":             "DAV:checkout-set hrefs = []",
	"wrong-predecessor":              "new version: DAV:predecessor-set hrefs = []",
	"wrong-successor":                "DAV:successor-set hrefs = []",
	"duplicate-href":                 "DAV:checked-in contains duplicate href",
	"duplicate-version-set":          "DAV:version-set contains duplicate href",
	"missing-version-name":           "property {DAV:}version-name returned propstat 404",
	"empty-version-name":             "DAV:version-name requires nonempty character data",
	"duplicate-version-name":         "version-name \"1\" was reused",
	"wrong-history-type":             "version history resourcetype is not exactly DAV:version-history",
	"wrong-root-version":             "root-version = /history/h1/2, want /history/h1/1",
	"wrong-version-set":              "final history: DAV:version-set hrefs",
	"missing-location":               "Location = \"\", want an absolute HTTP(S) URL",
	"reused-location":                "reused an existing lifecycle URL",
	"missing-checkout-no-cache":      "CHECKOUT: Cache-Control = \"\", want no-cache",
	"missing-checkin-no-cache":       "CHECKIN: Cache-Control = \"\", want no-cache",
	"wrong-response-root":            "response body root is not DAV:checkout-response",
	"malformed-response":             "malformed checkin-response response body",
	"content-mutation":               "new version GET: GET returned HTTP 200 body \"mutated\", want 200 body \"v2\"",
	"old-content-mutation":           "initial root version GET: GET returned HTTP 200 body \"mutated\", want 200 body \"v1\"",
	"color-mutation":                 "new version: color = \"green\", want \"red\"",
	"type-mutation":                  "new version: resourcetype differs",
	"fork-mismatch":                  "new version: fork properties differ",
	"fork-unstable":                  "fork properties changed without a client update",
	"idempotence-mutation":           "idempotent checked-in: checked-in = /history/h1/rogue",
	"checkin-left-checked-out":       "property {DAV:}checked-in returned propstat 404",
	"sentinel-mutation":              "final sentinel GET: GET returned HTTP 200 body \"mutated\"",
}

func TestStrictVersionLifecycleTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault string
		reset bool
	}{
		{fault: "malformed-options"},
		{fault: "version-control-500"},
		{fault: "wrong-version-control-response"},
		{fault: "missing-checked-in"},
		{fault: "wrong-checked-in"},
		{fault: "missing-history", reset: true},
		{fault: "wrong-history", reset: true},
		{fault: "wrong-version-history"},
		{fault: "missing-checked-out"},
		{fault: "wrong-checkout-predecessor"},
		{fault: "wrong-checkout-set"},
		{fault: "wrong-predecessor"},
		{fault: "wrong-successor"},
		{fault: "duplicate-href"},
		{fault: "duplicate-version-set"},
		{fault: "missing-version-name"},
		{fault: "empty-version-name"},
		{fault: "duplicate-version-name"},
		{fault: "wrong-history-type"},
		{fault: "wrong-root-version"},
		{fault: "wrong-version-set"},
		{fault: "missing-location"},
		{fault: "reused-location"},
		{fault: "missing-checkout-no-cache"},
		{fault: "missing-checkin-no-cache"},
		{fault: "wrong-response-root"},
		{fault: "malformed-response"},
		{fault: "content-mutation"},
		{fault: "old-content-mutation"},
		{fault: "color-mutation"},
		{fault: "type-mutation"},
		{fault: "fork-mismatch"},
		{fault: "fork-unstable"},
		{fault: "idempotence-mutation"},
		{fault: "checkin-left-checked-out"},
		{fault: "sentinel-mutation"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictVersionLifecycleFake(test.fault)
			result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if detail := strictVersionLifecycleFailureDetails[test.fault]; detail == "" || !strings.Contains(result.Detail, detail) {
				t.Fatalf("detail = %s, want substring %q", result.Detail, detail)
			}
			strictVersionLifecycleCheckCounters(t, fake, test.fault)
			if test.reset {
				fake.reset()
			}
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictVersionLifecycleCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "cleanup-refused", detail: "DELETE returned HTTP 403"},
		{fault: "residual-version", detail: "deleted version GET returned HTTP 200, want 404"},
		{fault: "history-delete-refused", detail: "history DELETE returned HTTP 403"},
		{fault: "cleanup-residual-sentinel", detail: "sentinel.txt remains after DELETE"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictVersionLifecycleFake(test.fault)
			result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
			t.Logf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			if result.Status != harness.StatusError || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictVersionLifecycleCheckCounters(t, fake, test.fault)
			fake.reset()
			strictVersionLifecycleFakeClean(t, fake)
		})
	}
}

func strictVersionLifecycleWireNames(body []byte) map[string]bool {
	names := map[string]bool{}
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return names
		}
		if start, ok := token.(xml.StartElement); ok {
			names[start.Name.Space+" "+start.Name.Local] = true
		}
	}
}

func TestStrictVersionLifecycleWire(t *testing.T) {
	fake := newStrictVersionLifecycleFake("")
	result := runStrictVersionLifecycleCase(t, fake, strictVersionLifecycleFeatures())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	found := map[string]bool{}
	optionsSeen := false
	historyDelete := -1
	oldVersionGet := -1
	newVersionGet := -1
	finalHome := -1
	for index, exchange := range fake.exchangeSnapshot() {
		names := strictVersionLifecycleWireNames(exchange.body)
		for name := range names {
			found[name] = true
		}
		if exchange.method == "OPTIONS" && strings.HasSuffix(exchange.path, "/v.txt") {
			optionsSeen = names[davNamespace+" options"] && names[davNamespace+" version-history-collection-set"]
		}
		if exchange.method == "PROPFIND" {
			if exchange.path == "/home" || exchange.path == "/home/" {
				if exchange.header.Get("Depth") != "1" {
					t.Errorf("home PROPFIND Depth = %q, want 1", exchange.header.Get("Depth"))
				}
				finalHome = index
			} else if exchange.header.Get("Depth") != "0" {
				t.Errorf("%s PROPFIND Depth = %q, want 0", exchange.path, exchange.header.Get("Depth"))
			}
		}
		if exchange.method == "VERSION-CONTROL" || exchange.method == "CHECKOUT" || exchange.method == "CHECKIN" {
			if len(exchange.body) != 0 {
				t.Errorf("%s body = %q, want empty", exchange.method, exchange.body)
			}
		}
		if exchange.method == "DELETE" && exchange.path == "/history/h1" {
			historyDelete = index
		}
		if exchange.method == "GET" && exchange.path == "/history/h1/1" {
			oldVersionGet = index
		}
		if exchange.method == "GET" && exchange.path == "/history/h1/2" {
			newVersionGet = index
		}
	}
	if !optionsSeen {
		t.Errorf("OPTIONS did not request DAV:version-history-collection-set")
	}
	for _, local := range []string{"resourcetype", "checked-in", "checked-out", "version-history", "predecessor-set", "successor-set", "checkout-set", "version-name", "version-set", "root-version", "checkout-fork", "checkin-fork"} {
		if !found[davNamespace+" "+local] {
			t.Errorf("wire requests did not include DAV:%s", local)
		}
	}
	if !found[testNamespace+" color"] {
		t.Errorf("wire requests did not include the dead color property")
	}
	if historyDelete < 0 || oldVersionGet <= historyDelete || newVersionGet <= historyDelete || finalHome <= historyDelete {
		t.Errorf("cleanup order history DELETE = %d, old GET = %d, new GET = %d, final home = %d", historyDelete, oldVersionGet, newVersionGet, finalHome)
	}
	strictVersionLifecycleCheckCounters(t, fake, "")
	strictVersionLifecycleFakeClean(t, fake)
}

func TestStrictVersionLifecycleRegistrationGating(t *testing.T) {
	for _, token := range []string{"version-control", "checkout-in-place", "version-history"} {
		t.Run(token, func(t *testing.T) {
			fake := newStrictVersionLifecycleFake("")
			features := strictVersionLifecycleFeatures()
			delete(features.DAVTokens, token)
			result := runStrictVersionLifecycleCase(t, fake, features)
			if result.Status != harness.StatusSkip || result.Detail != "not advertised" || fake.counters()["total"] != 0 {
				t.Fatalf("status = %s, detail = %s, counters = %+v", result.Status, result.Detail, fake.counters())
			}
			strictVersionLifecycleCheckCounters(t, fake, "registration")
		})
	}
}
