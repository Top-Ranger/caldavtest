package groups

import (
	"bytes"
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

func runStrictExtendedMKCOLInvalidCase(t *testing.T, fake *strictExtendedMKCOLInvalidFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictExtendedMKCOLInvalidCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictExtendedMKCOLInvalidFullCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 69, options: 1, mkcol: 6, put: 1, get: 29, propfind: 17, proppatch: 1, delete: 14}
}

func strictExtendedMKCOLInvalidDiscoveryCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 18, options: 1, mkcol: 1, put: 1, get: 6, propfind: 4, proppatch: 1, delete: 4}
}

func strictExtendedMKCOLInvalidControlCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 24, options: 1, mkcol: 2, put: 1, get: 9, propfind: 4, proppatch: 1, delete: 6}
}

func strictExtendedMKCOLInvalidControlReadbackCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLInvalidControlCounters()
	counters.total = 25
	counters.propfind = 5
	return counters
}

func strictExtendedMKCOLInvalidCleanupRefusedCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLInvalidFullCounters()
	counters.get = 26
	counters.propfind = 20
	return counters
}

func strictExtendedMKCOLInvalidHiddenResidualCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLInvalidFullCounters()
	counters.total = 75
	counters.propfind = 23
	return counters
}

func strictExtendedMKCOLInvalidCheckSnapshot(t *testing.T, fake *strictExtendedMKCOLInvalidFake, want strictExtendedMKCOLInvalidCounters, nodes int) {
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

func strictExtendedMKCOLInvalidCheckWire(t *testing.T, fake *strictExtendedMKCOLInvalidFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	optionsIndex, controlIndex := -1, -1
	optionsCount, controlCount := 0, 0
	invalid := map[string]int{}
	for index, request := range fake.requests {
		if request.method == "OPTIONS" && strings.Contains(request.path, "col-19b-15") {
			optionsCount++
			optionsIndex = index
		}
		if request.method != "MKCOL" || len(request.body) == 0 {
			continue
		}
		mediaType, _, err := mime.ParseMediaType(request.contentType)
		if err != nil || mediaType != "application/xml" {
			t.Errorf("extended MKCOL %s Content-Type = %q, want application/xml", request.path, request.contentType)
		}
		if strictExtendedMKCOLInvalidControl(request.path) {
			controlCount++
			controlIndex = index
			root, err := strictParseXML(request.body)
			if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" || strictXMLDescendant(root, davNamespace, "collection") == nil {
				t.Errorf("valid control document is not pinned: %v", err)
			}
			continue
		}
		name := strictExtendedMKCOLInvalidProfileName(request.path)
		if name != "" {
			invalid[name]++
			if optionsIndex < 0 || controlIndex < 0 || optionsIndex > controlIndex || controlIndex > index {
				t.Errorf("discovery/control did not precede invalid probe %s", name)
			}
		}
	}
	if optionsCount != 1 || controlCount != 1 || len(invalid) != 4 {
		t.Fatalf("OPTIONS/control/invalid counts = %d/%d/%d, want 1/1/4", optionsCount, controlCount, len(invalid))
	}
	for _, profile := range strictExtendedMKCOLInvalidProfiles() {
		if invalid[profile.name] != 1 {
			t.Errorf("invalid profile %s count = %d, want 1", profile.name, invalid[profile.name])
		}
		for _, request := range fake.requests {
			if request.method == "MKCOL" && strings.HasSuffix(request.path, "/"+profile.name) && !bytes.Equal(request.body, profile.body) {
				t.Errorf("invalid profile %s body changed on the wire", profile.name)
			}
		}
	}
}

func TestStrictExtendedMKCOLInvalidCompliant(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
	}{
		{fault: "default", summaries: []string{"completed 4 malformed/wrong-root", "returned HTTP 400", "returned HTTP 415"}},
		{fault: "alternate-status", summaries: []string{"returned HTTP 403", "returned HTTP 422", "returned HTTP 409"}},
		{fault: "status-507", summaries: []string{"returned HTTP 507", "completed 4 malformed/wrong-root"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLInvalidFake(test.fault)
			result := runStrictExtendedMKCOLInvalidCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictExtendedMKCOLInvalidCheckSnapshot(t, fake, strictExtendedMKCOLInvalidFullCounters(), 0)
			if test.fault == "default" {
				strictExtendedMKCOLInvalidCheckWire(t, fake)
			}
		})
	}
}

func TestStrictExtendedMKCOLInvalidDocumentReferences(t *testing.T) {
	profiles := strictExtendedMKCOLInvalidProfiles()
	if len(profiles) != 4 {
		t.Fatalf("profile count = %d, want 4", len(profiles))
	}
	seen := map[string]bool{}
	for index, profile := range profiles {
		if seen[profile.name] {
			t.Errorf("duplicate profile %s", profile.name)
		}
		seen[profile.name] = true
		root, err := strictParseXML(profile.body)
		if index < 2 {
			if err == nil {
				t.Errorf("malformed profile %s parsed successfully", profile.name)
			}
			continue
		}
		if err != nil {
			t.Errorf("wrong-root profile %s is not well-formed XML: %v", profile.name, err)
			continue
		}
		if root.Name.Space == davNamespace && root.Name.Local == "mkcol" {
			t.Errorf("wrong-root profile %s has the extended MKCOL root", profile.name)
		}
		if strictXMLDescendant(root, davNamespace, "collection") == nil || strictXMLDescendant(root, testNamespace, "dead") == nil {
			t.Errorf("wrong-root profile %s omitted partial-property instructions", profile.name)
		}
	}
	root, err := strictParseXML(strictExtendedMKCOLInvalidControlBody())
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" || strictXMLDescendant(root, davNamespace, "collection") == nil {
		t.Errorf("valid control reference is invalid: %v", err)
	}
}

func TestStrictExtendedMKCOLInvalidRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictExtendedMKCOLInvalidCaseID {
				continue
			}
			found++
			if testCase.Group != "webdav-core" || testCase.Kind != harness.Negative || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}

func TestStrictExtendedMKCOLInvalidSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "token-missing", detail: "does not advertise extended-mkcol", want: strictExtendedMKCOLInvalidDiscoveryCounters()},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictExtendedMKCOLInvalidDiscoveryCounters()},
		{fault: "control-refused", detail: "valid extended MKCOL control returned HTTP 403", want: strictExtendedMKCOLInvalidControlCounters()},
		{fault: "control-media", detail: "valid extended MKCOL control returned HTTP 415", want: strictExtendedMKCOLInvalidControlCounters()},
		{fault: "control-property-refused", detail: "property-failure analysis remains in 19b.15a", want: strictExtendedMKCOLInvalidControlCounters()},
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLInvalidCounters{total: 1, mkcol: 1}},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLInvalidCounters{total: 6, mkcol: 1, put: 1, get: 2, delete: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLInvalidFake(test.fault)
			result := runStrictExtendedMKCOLInvalidCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLInvalidCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictExtendedMKCOLInvalidFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "status-accepted", detail: "19b.15 malformed-truncated returned HTTP 201", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "wrong-root-accepted", detail: "19b.15 wrong-root-dav returned HTTP 201", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "namespace-root-accepted", detail: "19b.15 wrong-root-namespace returned HTTP 201", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "redirect-status", detail: "19b.15 malformed-multiple-roots returned HTTP 302", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "malformed-residual", detail: "left target GET 200 PROPFIND 207", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "wrong-root-residual", detail: "left target GET 200 PROPFIND 207", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "sentinel-mutated", detail: "baseline differences", want: strictExtendedMKCOLInvalidFullCounters()},
		{fault: "control-status-400", detail: "valid extended MKCOL control returned HTTP 400, want 201", want: strictExtendedMKCOLInvalidControlCounters()},
		{fault: "control-status-204", detail: "valid extended MKCOL control returned HTTP 204, want 201", want: strictExtendedMKCOLInvalidControlCounters()},
		{fault: "control-readback", detail: "valid control readback PROPFIND returned HTTP 200", want: strictExtendedMKCOLInvalidControlReadbackCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLInvalidFake(test.fault)
			result := runStrictExtendedMKCOLInvalidCase(t, fake)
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
			strictExtendedMKCOLInvalidCheckSnapshot(t, fake, test.want, 0)
			if test.fault == "sentinel-mutated" && !strings.Contains(result.Detail, "original baseline changed") {
				t.Errorf("final cleanup did not report the mutated sentinel baseline: %s", result.Detail)
			}
		})
	}
}

func TestStrictExtendedMKCOLInvalidCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictExtendedMKCOLInvalidCleanupRefusedCounters()},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictExtendedMKCOLInvalidHiddenResidualCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLInvalidFake(test.fault)
			result := runStrictExtendedMKCOLInvalidCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLInvalidCheckSnapshot(t, fake, test.want, 3)
		})
	}
}
