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

func runStrictPatchFormatsCase(t *testing.T, fake *strictPatchFormatsFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true, "2": true}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 31,
		FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictPatchFormatsCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPatchFullCounters() strictPatchFakeCounters {
	return strictPatchFakeCounters{total: 47, options: 2, mkcol: 1, put: 7, get: 20, propfind: 4, patch: 4, proppatch: 1, delete: 8}
}

func strictPatchReducedCounters() strictPatchFakeCounters {
	return strictPatchFakeCounters{total: 39, options: 2, mkcol: 1, put: 5, get: 16, propfind: 4, patch: 2, proppatch: 1, delete: 8}
}

func strictPatchDiscoveredCounters() strictPatchFakeCounters {
	return strictPatchFakeCounters{total: 43, options: 2, mkcol: 1, put: 6, get: 18, propfind: 4, patch: 3, proppatch: 1, delete: 8}
}

func strictPatchNoFormatsCounters() strictPatchFakeCounters {
	return strictPatchFakeCounters{total: 31, options: 2, mkcol: 1, put: 3, get: 12, propfind: 4, proppatch: 1, delete: 8}
}

func strictPatchCleanupRefusedCounters() strictPatchFakeCounters {
	counters := strictPatchFullCounters()
	counters.get = 16
	counters.propfind = 8
	return counters
}

func strictPatchHiddenResidualCounters() strictPatchFakeCounters {
	counters := strictPatchFullCounters()
	counters.total = 55
	counters.propfind = 12
	return counters
}

func strictPatchCheckSnapshot(t *testing.T, fake *strictPatchFormatsFake, want strictPatchFakeCounters, nodes int) {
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

func strictPatchCheckWire(t *testing.T, fake *strictPatchFormatsFake, fault string) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{}
	patches, primaryJSON := 0, 0
	for _, request := range fake.requests {
		if request.method != "PATCH" {
			continue
		}
		patches++
		counts[request.contentType]++
		if strings.HasSuffix(request.path, "/primary.json") && request.contentType == "application/json-patch+json" {
			primaryJSON++
		}
		if fault == "no-etag" && request.ifMatch != "" {
			t.Errorf("no-etag PATCH sent If-Match %q", request.ifMatch)
		}
		if fault != "no-etag" && request.ifMatch == "" {
			t.Errorf("%s PATCH omitted strong If-Match", fault)
		}
	}
	switch fault {
	case "default":
		if patches != 4 || counts["application/merge-patch+json"] != 1 || counts["application/json-patch+json"] != 2 || counts["application/merge-patch+json; charset=utf-8"] != 1 {
			t.Errorf("PATCH wire counts = %d %v", patches, counts)
		}
	case "no-etag":
		if patches != 4 {
			t.Errorf("no-etag PATCH count = %d, want 4", patches)
		}
	case "patch-discovered":
		if patches != 3 || counts["application/merge-patch+json"] != 2 || counts["application/json-patch+json"] != 1 || primaryJSON != 1 {
			t.Errorf("patch-discovered wire counts = %d %v primary JSON %d", patches, counts, primaryJSON)
		}
	}
}

func TestStrictPatchFormatsCompliant(t *testing.T) {
	for _, test := range []struct {
		fault     string
		want      strictPatchFakeCounters
		summaries []string
	}{
		{fault: "default", want: strictPatchFullCounters(), summaries: []string{"validated 4/4 advertised pinned resource/format PATCH profiles", "implementation-specific XML patch format", "no pinned patch document specification"}},
		{fault: "allow-omitted", want: strictPatchFullCounters(), summaries: []string{"validated 4/4 advertised pinned resource/format PATCH profiles"}},
		{fault: "options-refused", want: strictPatchFullCounters(), summaries: []string{"returned HTTP 405", "discovery continues with other responses", "validated 4/4"}},
		{fault: "no-etag", want: strictPatchFullCounters(), summaries: []string{"no strong current ETag", "PATCH is unconditional", "validated 4/4"}},
		{fault: "missing-accept-primary", want: strictPatchReducedCounters(), summaries: []string{"SHOULD: PATCH-capable resource", "omitted Accept-Patch", "validated 2/2"}},
		{fault: "patch-discovered", want: strictPatchDiscoveredCounters(), summaries: []string{"validated 3/3 advertised pinned resource/format PATCH profiles"}},
		{fault: "secondary-baseline-invalid", want: strictPatchReducedCounters(), summaries: []string{"secondary.json baseline GET returned HTTP 200 with body \"not-json\"", "validated 2/2"}},
		{fault: "success-200", want: strictPatchFullCounters(), summaries: []string{"returned HTTP 200", "validated 4/4"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchFormatsFake(test.fault)
			result := runStrictPatchFormatsCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictPatchCheckSnapshot(t, fake, test.want, 0)
			if test.fault == "default" || test.fault == "no-etag" || test.fault == "patch-discovered" {
				strictPatchCheckWire(t, fake, test.fault)
			}
		})
	}
}

func TestStrictPatchFormatsSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPatchFakeCounters
	}{
		{fault: "unknown-only", detail: "no pinned patch document specification", want: strictPatchNoFormatsCounters()},
		{fault: "patch-unadvertised", detail: "did not advertise PATCH or a patch document format", want: strictPatchNoFormatsCounters()},
		{fault: "baseline-invalid", detail: "baseline GET returned HTTP 200 with body \"not-json\"", want: strictPatchNoFormatsCounters()},
		{fault: "mkcol-refused", detail: "fixture unsupported by server", want: strictPatchFakeCounters{total: 1, mkcol: 1}},
		{fault: "put-refused", detail: "fixture unsupported by server", want: strictPatchFakeCounters{total: 6, mkcol: 1, put: 1, get: 2, delete: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchFormatsFake(test.fault)
			result := runStrictPatchFormatsCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPatchCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictPatchFormatsFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "merge-refused", detail: "application/merge-patch+json returned HTTP 415"},
		{fault: "json-refused", detail: "application/json-patch+json returned HTTP 415"},
		{fault: "merge-unchanged", detail: "application/merge-patch+json did not produce the expected JSON representation"},
		{fault: "json-unchanged", detail: "application/json-patch+json did not produce the expected JSON representation"},
		{fault: "merge-drops-member", detail: "application/merge-patch+json did not produce the expected JSON representation"},
		{fault: "json-drops-member", detail: "application/json-patch+json did not produce the expected JSON representation"},
		{fault: "wrong-response-etag", detail: "returned ETag"},
		{fault: "wrong-content-location", detail: "returned Content-Location"},
		{fault: "malformed-accept-patch", detail: "unterminated quoted Accept-Patch parameter"},
		{fault: "readback-invalid-json", detail: "did not produce the expected JSON representation"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchFormatsFake(test.fault)
			result := runStrictPatchFormatsCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPatchCheckSnapshot(t, fake, strictPatchFullCounters(), 0)
		})
	}
}

func TestStrictPatchFormatsCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPatchFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictPatchCleanupRefusedCounters()},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPatchHiddenResidualCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPatchFormatsFake(test.fault)
			result := runStrictPatchFormatsCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPatchCheckSnapshot(t, fake, test.want, 4)
		})
	}
}

func TestStrictPatchFormatsSemanticReferences(t *testing.T) {
	if !strictPatchJSONEqual([]byte(`{"name":"after","count":1,"nested":{"keep":true}}`), []byte("{ \"nested\": {\"keep\": true}, \"count\": 1.0, \"name\": \"after\" }")) {
		t.Errorf("equivalent JSON was not equal")
	}
	if strictPatchJSONEqual([]byte(`{"name":"before"}`), []byte(`{"name":"after"}`)) || strictPatchJSONEqual([]byte(`not-json`), []byte(`{}`)) {
		t.Errorf("different or invalid JSON was equal")
	}
	for _, test := range []struct {
		value string
		want  bool
	}{
		{value: `"current"`, want: true},
		{value: `  "current"  `, want: true},
		{value: `W/"current"`},
		{value: ""},
	} {
		got, ok := strictPatchStrongETag(test.value)
		if ok != test.want || test.want && got != `"current"` {
			t.Errorf("strong ETag %q = %q/%t, want %t", test.value, got, ok, test.want)
		}
	}
}

func TestStrictPatchFormatsLocationReferences(t *testing.T) {
	const root = "http://127.0.0.1:8080"
	const path = "dav/root/primary.json"
	for _, test := range []struct {
		location string
		want     bool
	}{
		{location: "http://127.0.0.1:8080/dav/root/primary.json", want: true},
		{location: "/dav/root/primary.json", want: true},
		{location: "primary.json", want: true},
		{location: "/dav/root/secondary.json"},
		{location: "http://127.0.0.1:8081/dav/root/primary.json"},
		{location: "https://127.0.0.1:8080/dav/root/primary.json"},
		{location: "//127.0.0.1:8081/dav/root/primary.json"},
		{location: "/dav/root/primary.json?version=1"},
		{location: "/dav/root/primary.json#fragment"},
		{location: ""},
		{location: "://"},
	} {
		if got := strictPatchContentLocation(root, path, test.location); got != test.want {
			t.Errorf("Content-Location %q = %t, want %t", test.location, got, test.want)
		}
	}
}

func TestStrictPatchFormatsDiscoveryReferences(t *testing.T) {
	discovery := newStrictPatchDiscovery()
	headers := http.Header{"Accept-Patch": []string{"application/merge-patch+json", "application/json-patch+json"}}
	if err := discovery.add(headers); err != nil {
		t.Fatal(err)
	}
	if err := discovery.add(headers); err != nil {
		t.Fatal(err)
	}
	if err := discovery.add(http.Header{"Accept-Patch": []string{"application/merge-patch+json; charset=utf-8"}}); err != nil {
		t.Fatal(err)
	}
	if len(discovery.formats) != 3 {
		t.Fatalf("discovered formats = %+v, want three distinct values", discovery.formats)
	}
	for _, format := range discovery.formats {
		if _, pinned := strictPatchPinnedBody(format); !pinned {
			t.Errorf("pinned format %+v was not recognized", format)
		}
	}
	if _, pinned := strictPatchPinnedBody(patchMediaType{value: "application/x-unknown", kind: "application/x-unknown"}); pinned {
		t.Errorf("unknown format was treated as pinned")
	}
}

func TestStrictPatchFormatsRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictPatchFormatsCaseID {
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
