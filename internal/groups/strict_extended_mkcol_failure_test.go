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

func runStrictExtendedMKCOLFailureCase(t *testing.T, fake *strictExtendedMKCOLFailureFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictExtendedMKCOLFailureCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictExtendedMKCOLFailureFullCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 47, options: 1, mkcol: 4, put: 1, get: 19, propfind: 11, proppatch: 1, delete: 10}
}

func strictExtendedMKCOLFailureDiscoveryCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 18, options: 1, mkcol: 1, put: 1, get: 6, propfind: 4, proppatch: 1, delete: 4}
}

func strictExtendedMKCOLFailureControlCounters() strictExtendedMKCOLInvalidCounters {
	return strictExtendedMKCOLInvalidCounters{total: 24, options: 1, mkcol: 2, put: 1, get: 9, propfind: 4, proppatch: 1, delete: 6}
}

func strictExtendedMKCOLFailureControlReadbackCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLFailureControlCounters()
	counters.total = 25
	counters.propfind = 5
	return counters
}

func strictExtendedMKCOLFailureCleanupRefusedCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLFailureFullCounters()
	counters.get = 16
	counters.propfind = 14
	return counters
}

func strictExtendedMKCOLFailureHiddenResidualCounters() strictExtendedMKCOLInvalidCounters {
	counters := strictExtendedMKCOLFailureFullCounters()
	counters.total = 53
	counters.propfind = 17
	return counters
}

func strictExtendedMKCOLFailureCheckSnapshot(t *testing.T, fake *strictExtendedMKCOLFailureFake, want strictExtendedMKCOLInvalidCounters, nodes int) {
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

func strictExtendedMKCOLFailureCheckWire(t *testing.T, fake *strictExtendedMKCOLFailureFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	optionsIndex, controlIndex := -1, -1
	optionsCount, controlCount := 0, 0
	failures := map[string]int{}
	for index, request := range fake.requests {
		if request.method == "OPTIONS" && strings.Contains(request.path, "col-19b-15a") {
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
		if strictExtendedMKCOLFailureControl(request.path) {
			controlCount++
			controlIndex = index
			continue
		}
		name := strictExtendedMKCOLFailureProfileName(request.path)
		if name != "" {
			failures[name]++
			if optionsIndex < 0 || controlIndex < 0 || optionsIndex > controlIndex || controlIndex > index {
				t.Errorf("discovery/control did not precede failure probe %s", name)
			}
		}
	}
	if optionsCount != 1 || controlCount != 1 || len(failures) != 2 {
		t.Fatalf("OPTIONS/control/failure counts = %d/%d/%d, want 1/1/2", optionsCount, controlCount, len(failures))
	}
	for _, profile := range strictExtendedMKCOLFailureProfiles() {
		if failures[profile.name] != 1 {
			t.Errorf("failure profile %s count = %d, want 1", profile.name, failures[profile.name])
		}
		for _, request := range fake.requests {
			if request.method == "MKCOL" && strings.HasSuffix(request.path, "/"+profile.name) && !bytes.Equal(request.body, profile.body) {
				t.Errorf("failure profile %s body changed on the wire", profile.name)
			}
		}
	}
}

func TestStrictExtendedMKCOLPropertyFailureCompliant(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
	}{
		{fault: "default", summaries: []string{"top-level HTTP 403", "DAV:resourcetype propstat returned HTTP 403", "DAV:displayname propstat returned HTTP 424", "validated protected-getetag"}},
		{fault: "top-207", summaries: []string{"top-level response returned HTTP 207", "top-level HTTP 207"}},
		{fault: "alternate-status", summaries: []string{"returned HTTP 422", "propstat returned HTTP 409", "instead of 424"}},
		{fault: "combined-propstats", summaries: []string{"validated unsupported-resourcetype", "validated protected-getetag"}},
		{fault: "protected-precondition-omitted", summaries: []string{"SHOULD:", "cannot-modify-protected-property", "validated protected-getetag"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFailureFake(test.fault)
			result := runStrictExtendedMKCOLFailureCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictExtendedMKCOLFailureCheckSnapshot(t, fake, strictExtendedMKCOLFailureFullCounters(), 0)
			if test.fault == "default" {
				strictExtendedMKCOLFailureCheckWire(t, fake)
			}
		})
	}
}

func TestStrictExtendedMKCOLPropertyFailureDocumentReferences(t *testing.T) {
	profiles := strictExtendedMKCOLFailureProfiles()
	if len(profiles) != 2 {
		t.Fatalf("profile count = %d, want 2", len(profiles))
	}
	for _, profile := range profiles {
		root, err := strictParseXML(profile.body)
		if err != nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol" {
			t.Errorf("failure profile %s is not a well-formed DAV:mkcol document: %v", profile.name, err)
			continue
		}
		seen := map[strictExtendedMKCOLProperty]bool{}
		for _, property := range profile.properties {
			if seen[property] {
				t.Errorf("failure profile %s repeats property %s", profile.name, strictExtendedMKCOLPropertyName(property))
			}
			seen[property] = true
		}
		if !seen[profile.failing] {
			t.Errorf("failure profile %s omitted its failing property", profile.name)
		}
		sets := strictXMLChildren(root, davNamespace, "set")
		if len(sets) != 2 {
			t.Errorf("failure profile %s has %d DAV:set elements, want 2", profile.name, len(sets))
			continue
		}
		first := strictXMLFirst(sets[0], davNamespace, "prop")
		if strictXMLFirst(first, profile.failing.space, profile.failing.local) == nil {
			t.Errorf("failure profile %s does not fail first in document order", profile.name)
		}
		if profile.name == "unsupported-resourcetype" {
			resourceType := strictXMLFirst(first, davNamespace, "resourcetype")
			if resourceType == nil || strictXMLFirst(resourceType, davNamespace, "collection") == nil || strings.TrimSpace(resourceType.Text) == "" {
				t.Errorf("unsupported resourcetype is not pinned as collection plus prohibited mixed content")
			}
			if !profile.preconditionRequired || profile.precondition != "valid-resourcetype" {
				t.Errorf("unsupported resourcetype precondition = %q required=%t", profile.precondition, profile.preconditionRequired)
			}
		}
		if profile.name == "protected-getetag" {
			if profile.failing.space != davNamespace || profile.failing.local != "getetag" || profile.preconditionRequired {
				t.Errorf("protected getetag profile does not preserve its SHOULD-level precondition")
			}
			second := strictXMLFirst(sets[1], davNamespace, "prop")
			resourceType := strictXMLFirst(second, davNamespace, "resourcetype")
			if resourceType == nil || strictXMLFirst(resourceType, davNamespace, "collection") == nil {
				t.Errorf("protected getetag profile omitted required collection resourcetype")
			}
		}
	}
}

func TestStrictExtendedMKCOLPropertyFailureRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictExtendedMKCOLFailureCaseID {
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

func TestStrictExtendedMKCOLPropertyFailureSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "token-missing", detail: "does not advertise extended-mkcol", want: strictExtendedMKCOLFailureDiscoveryCounters()},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictExtendedMKCOLFailureDiscoveryCounters()},
		{fault: "control-refused", detail: "valid extended MKCOL control returned HTTP 403", want: strictExtendedMKCOLFailureControlCounters()},
		{fault: "control-media", detail: "valid extended MKCOL control returned HTTP 415", want: strictExtendedMKCOLFailureControlCounters()},
		{fault: "control-property-refused", detail: "valid extended MKCOL control returned HTTP 422", want: strictExtendedMKCOLFailureControlCounters()},
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLInvalidCounters{total: 1, mkcol: 1}},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictExtendedMKCOLInvalidCounters{total: 6, mkcol: 1, put: 1, get: 2, delete: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFailureFake(test.fault)
			result := runStrictExtendedMKCOLFailureCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLFailureCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictExtendedMKCOLPropertyFailureTargeted(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "unsupported-accepted", detail: "unsupported-resourcetype returned top-level HTTP 201", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "protected-accepted", detail: "protected-getetag returned top-level HTTP 201", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "redirect-status", detail: "unsupported-resourcetype returned top-level HTTP 302", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "malformed-response", detail: "unsupported-resourcetype returned malformed DAV:mkcol-response XML", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "wrong-response-root", detail: "protected-getetag response root is not DAV:mkcol-response", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "missing-propstat", detail: "unsupported-resourcetype response missing propstat for X:order", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "successful-propstat", detail: "atomic property failure contains successful DAV:displayname propstat HTTP 200", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "missing-valid-resourcetype", detail: "failing DAV:resourcetype propstat omitted DAV:valid-resourcetype", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "dependent-redirect", detail: "X:order propstat returned HTTP 302, want a 4xx/5xx failure", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "unsupported-residual", detail: "left target GET 200 PROPFIND 207", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "protected-residual", detail: "left target GET 200 PROPFIND 207", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "sentinel-mutated", detail: "baseline differences", want: strictExtendedMKCOLFailureFullCounters()},
		{fault: "control-status-400", detail: "19b.15a valid extended MKCOL control returned HTTP 400, want 201", want: strictExtendedMKCOLFailureControlCounters()},
		{fault: "control-status-204", detail: "19b.15a valid extended MKCOL control returned HTTP 204, want 201", want: strictExtendedMKCOLFailureControlCounters()},
		{fault: "control-readback", detail: "19b.15a valid control readback PROPFIND returned HTTP 200", want: strictExtendedMKCOLFailureControlReadbackCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFailureFake(test.fault)
			result := runStrictExtendedMKCOLFailureCase(t, fake)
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
			strictExtendedMKCOLFailureCheckSnapshot(t, fake, test.want, 0)
			if test.fault == "sentinel-mutated" && !strings.Contains(result.Detail, "original baseline changed") {
				t.Errorf("final cleanup did not report the mutated sentinel baseline: %s", result.Detail)
			}
		})
	}
}

func TestStrictExtendedMKCOLPropertyFailureCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictExtendedMKCOLInvalidCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictExtendedMKCOLFailureCleanupRefusedCounters()},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictExtendedMKCOLFailureHiddenResidualCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictExtendedMKCOLFailureFake(test.fault)
			result := runStrictExtendedMKCOLFailureCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictExtendedMKCOLFailureCheckSnapshot(t, fake, test.want, 3)
		})
	}
}
