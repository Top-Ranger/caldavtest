package groups

import (
	"context"
	"mime"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictExtendedMKCOLCase(t *testing.T, fake *strictExtendedMKCOLFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 31,
		FixturePrefixes: []string{"/dav/"}, Timeout: 20 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictExtendedMKCOLCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictExtendedMKCOLFullCounters() strictExtendedMKCOLCounters {
	return strictExtendedMKCOLCounters{total: 26, options: 1, mkcol: 2, put: 1, get: 9, propfind: 6, proppatch: 1, delete: 6}
}

func strictExtendedMKCOLDiscoveryCounters() strictExtendedMKCOLCounters {
	return strictExtendedMKCOLCounters{total: 18, options: 1, mkcol: 1, put: 1, get: 6, propfind: 4, proppatch: 1, delete: 4}
}

func strictExtendedMKCOLCreationCounters() strictExtendedMKCOLCounters {
	return strictExtendedMKCOLCounters{total: 24, options: 1, mkcol: 2, put: 1, get: 9, propfind: 4, proppatch: 1, delete: 6}
}

func strictExtendedMKCOLCleanupRefusedCounters() strictExtendedMKCOLCounters {
	counters := strictExtendedMKCOLFullCounters()
	counters.get = 6
	counters.propfind = 9
	return counters
}

func strictExtendedMKCOLHiddenResidualCounters() strictExtendedMKCOLCounters {
	counters := strictExtendedMKCOLFullCounters()
	counters.total = 32
	counters.propfind = 12
	return counters
}

func strictExtendedMKCOLCheckSnapshot(t *testing.T, fake *strictExtendedMKCOLFake, want strictExtendedMKCOLCounters, nodes int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes {
		t.Errorf("residual nodes = %d, want %d", snapshot.nodes, nodes)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func strictExtendedMKCOLCheckWire(t *testing.T, fake *strictExtendedMKCOLFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	optionsIndex, createIndex := -1, -1
	optionsCount, createCount := 0, 0
	var create *strictExtendedMKCOLRequest
	for index := range fake.requests {
		request := &fake.requests[index]
		if request.method == "OPTIONS" && strings.Contains(request.path, "col-19b-14") {
			optionsCount++
			optionsIndex = index
		}
		if request.method == "MKCOL" && strictExtendedMKCOLTarget(request.path) {
			createCount++
			createIndex = index
			create = request
		}
	}
	if optionsCount != 1 || createCount != 1 || optionsIndex < 0 || createIndex < 0 || optionsIndex > createIndex {
		t.Fatalf("direct OPTIONS/extended MKCOL counts or order = %d/%d at %d/%d", optionsCount, createCount, optionsIndex, createIndex)
	}
	if create.path != fake.requests[optionsIndex].path+"/extended" {
		t.Errorf("OPTIONS path %q does not identify the extended MKCOL parent of %q", fake.requests[optionsIndex].path, create.path)
	}
	mediaType, _, err := mime.ParseMediaType(create.contentType)
	if err != nil || mediaType != "application/xml" {
		t.Errorf("extended MKCOL Content-Type = %q, want application/xml", create.contentType)
	}
	root, err := strictParseXML(create.body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" {
		t.Fatalf("extended MKCOL request root is invalid: %v", err)
	}
	sets := strictXMLChildren(root, davNamespace, "set")
	if len(sets) != 2 {
		t.Fatalf("DAV:set count = %d, want 2", len(sets))
	}
	first := strictXMLFirst(sets[0], davNamespace, "prop")
	second := strictXMLFirst(sets[1], davNamespace, "prop")
	if strictXMLText(strictXMLFirst(first, davNamespace, "displayname")) != "first-name" || strictXMLText(strictXMLFirst(second, davNamespace, "displayname")) != "second-name" {
		t.Errorf("displayname document order was not pinned in the request")
	}
	if strictXMLText(strictXMLFirst(first, testNamespace, "order")) != "first" || strictXMLText(strictXMLFirst(second, testNamespace, "order")) != "second" {
		t.Errorf("dead order document order was not pinned in the request")
	}
	resourceType := strictXMLFirst(first, davNamespace, "resourcetype")
	if resourceType == nil || strictXMLFirst(resourceType, davNamespace, "collection") == nil {
		t.Errorf("request resourcetype omitted DAV:collection")
	}
	dead := strictXMLFirst(first, testNamespace, "dead")
	expected, err := strictExtendedMKCOLExpectedDead()
	if err != nil || dead == nil || strictLiveCanonical(dead) != strictLiveCanonical(expected) {
		t.Errorf("request dead property XML was not pinned")
	}
}

func TestStrictExtendedMKCOLCompliant(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
	}{
		{fault: "default", summaries: []string{"empty success body", "validated extended MKCOL document order"}},
		{fault: "success-body", summaries: []string{"validated DAV:mkcol-response success propstats", "validated extended MKCOL document order"}},
		{fault: "success-body-split", summaries: []string{"validated DAV:mkcol-response success propstats", "validated extended MKCOL document order"}},
		{fault: "allow-omitted", summaries: []string{"Allow header", "omits MKCOL", "validated extended MKCOL document order"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFake(test.fault)
			result := runStrictExtendedMKCOLCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictExtendedMKCOLCheckSnapshot(t, fake, strictExtendedMKCOLFullCounters(), 0)
			if test.fault == "default" {
				strictExtendedMKCOLCheckWire(t, fake)
			}
		})
	}
}

func TestStrictExtendedMKCOLRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictExtendedMKCOLCaseID {
				continue
			}
			found++
			if testCase.Group != "webdav-core" || testCase.Kind != harness.Positive || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}

func TestStrictExtendedMKCOLSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLCounters
	}{
		{fault: "token-missing", detail: "does not advertise extended-mkcol", want: strictExtendedMKCOLDiscoveryCounters()},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictExtendedMKCOLDiscoveryCounters()},
		{fault: "creation-refused", detail: "property-failure response analysis is reserved for 19b.15a", want: strictExtendedMKCOLCreationCounters()},
		{fault: "status-415", detail: "HTTP 415 for the application/xml", want: strictExtendedMKCOLCreationCounters()},
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLCounters{total: 1, mkcol: 1}},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLCounters{total: 6, mkcol: 1, put: 1, get: 2, delete: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFake(test.fault)
			result := runStrictExtendedMKCOLCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictExtendedMKCOLFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "status-400", detail: "extended MKCOL returned HTTP 400, want 201"},
		{fault: "success-body-malformed", detail: "malformed extended MKCOL success body"},
		{fault: "success-body-wrong-root", detail: "success body root is not DAV:mkcol-response"},
		{fault: "success-body-missing-propstat", detail: "missing successful propstat for X:order"},
		{fault: "success-body-failed-propstat", detail: "success propstat returned HTTP 403"},
		{fault: "readback-missing-displayname", detail: "missing successful DAV:displayname"},
		{fault: "readback-wrong-displayname", detail: "DAV:displayname = \"first-name\", want \"second-name\""},
		{fault: "readback-wrong-order", detail: "X:order = \"first\", want \"second\""},
		{fault: "readback-missing-dead", detail: "missing successful X:dead"},
		{fault: "readback-wrong-dead-xml", detail: "X:dead XML changed during creation"},
		{fault: "readback-wrong-resourcetype", detail: "resourcetype must contain only DAV:collection"},
		{fault: "readback-status", detail: "readback PROPFIND returned HTTP 200, want 207"},
		{fault: "members-extra", detail: "collection members"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFake(test.fault)
			result := runStrictExtendedMKCOLCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			prefix := "1 assertion(s) failed:"
			if !strings.HasPrefix(result.Detail, prefix) {
				t.Errorf("detail does not start with %q: %s", prefix, result.Detail)
			}
			want := strictExtendedMKCOLFullCounters()
			if test.fault == "status-400" {
				want = strictExtendedMKCOLCreationCounters()
			}
			strictExtendedMKCOLCheckSnapshot(t, fake, want, 0)
		})
	}
}

func TestStrictExtendedMKCOLCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictExtendedMKCOLCleanupRefusedCounters()},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictExtendedMKCOLHiddenResidualCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFake(test.fault)
			result := runStrictExtendedMKCOLCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLCheckSnapshot(t, fake, test.want, 3)
		})
	}
}
