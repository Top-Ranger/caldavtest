package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictHeaderCopyMoveCase(t *testing.T, fake *strictHeaderCopyMoveFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true, "2": true}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 20,
		FixturePrefixes: []string{"/dav/"}, Timeout: 60 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictHeaderCopyMoveCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictHeaderCopyMoveWant(total, mkcol, put, get, propfind, proppatch, copy, move, delete int) strictHeaderFakeCounters {
	return strictHeaderFakeCounters{
		total: total, mkcol: mkcol, put: put, get: get, propfind: propfind,
		proppatch: proppatch, copy: copy, move: move, delete: delete,
	}
}

func strictHeaderCopyMoveFullCounters() strictHeaderFakeCounters {
	return strictHeaderCopyMoveWant(1307, 68, 54, 362, 582, 61, 14, 14, 152)
}

func strictHeaderCopyMoveCheckSnapshot(t *testing.T, fake *strictHeaderCopyMoveFake, want strictHeaderFakeCounters, nodes int) {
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

func TestStrictHeaderCopyMoveCompliant(t *testing.T) {
	fake := newStrictHeaderCopyMoveFake("default")
	result := runStrictHeaderCopyMoveCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	strictHeaderCopyMoveCheckSnapshot(t, fake, strictHeaderCopyMoveFullCounters(), 0)
	if strings.Count(result.Detail, "invalid Overwrite returned HTTP 400") != 8 || strings.Count(result.Detail, "invalid Depth returned HTTP 400") != 9 {
		t.Errorf("actual-status notes are incomplete: %s", result.Detail)
	}
	if !strings.Contains(result.Detail, "verified 28 invalid Overwrite/Depth and valid control probes") {
		t.Errorf("detail omitted probe summary: %s", result.Detail)
	}
	emptyOverwrite := 0
	emptyDepth := 0
	ignoredInvalidDepth := 0
	fake.mu.Lock()
	for _, request := range fake.requests {
		if request.overwritePresent && request.overwrite == "" && strings.Contains(request.path, "overwrite-empty") {
			emptyOverwrite++
		}
		if request.depthPresent && request.depth == "" && strings.Contains(request.path, "depth-empty") {
			emptyDepth++
		}
		if request.depthPresent && request.depth == "bogus" && strings.Contains(request.path, "resource-depth-ignored-invalid") {
			ignoredInvalidDepth++
		}
	}
	fake.mu.Unlock()
	if emptyOverwrite != 2 || emptyDepth != 2 || ignoredInvalidDepth != 2 {
		t.Errorf("empty Overwrite/Depth and ignored invalid Depth requests = %d/%d/%d, want 2/2/2", emptyOverwrite, emptyDepth, ignoredInvalidDepth)
	}
}

func TestStrictHeaderCopyMoveAlternateStatus(t *testing.T) {
	fake := newStrictHeaderCopyMoveFake("alternate-status")
	result := runStrictHeaderCopyMoveCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	if strings.Count(result.Detail, "invalid Overwrite returned HTTP 403") != 8 || strings.Count(result.Detail, "invalid Depth returned HTTP 403") != 9 {
		t.Errorf("alternate actual-status notes are incomplete: %s", result.Detail)
	}
	strictHeaderCopyMoveCheckSnapshot(t, fake, strictHeaderCopyMoveFullCounters(), 0)
}

func TestStrictHeaderCopyMoveSkip(t *testing.T) {
	for _, test := range []struct {
		fault string
		want  strictHeaderFakeCounters
	}{
		{fault: "mkcol-refused", want: strictHeaderCopyMoveWant(1, 1, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "put-refused", want: strictHeaderCopyMoveWant(6, 1, 1, 2, 0, 0, 0, 0, 2)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictHeaderCopyMoveFake(test.fault)
			result := runStrictHeaderCopyMoveCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			strictHeaderCopyMoveCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictHeaderCopyMoveFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "accept-invalid-overwrite", detail: "accepted invalid Overwrite"},
		{fault: "accept-invalid-copy-depth", detail: "accepted invalid Depth"},
		{fault: "accept-invalid-move-depth", detail: "accepted invalid Depth"},
		{fault: "reject-noncollection-depth", detail: "valid control"},
		{fault: "source-body-mutated", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "source-removed", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "destination-created", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "destination-mutated", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "property-mutated", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "namespace-mutated", detail: "changed source/destination bytes, properties, or namespace after rejection"},
		{fault: "reject-valid-copy-zero", detail: "valid control"},
		{fault: "reject-valid-copy-infinity", detail: "valid control"},
		{fault: "reject-valid-move-infinity", detail: "valid control"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictHeaderCopyMoveFake(test.fault)
			result := runStrictHeaderCopyMoveCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictHeaderCopyMoveCheckSnapshot(t, fake, strictHeaderCopyMoveFullCounters(), 0)
		})
	}
}

func TestStrictHeaderCopyMoveCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictHeaderFakeCounters
		nodes  int
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictHeaderCopyMoveWant(1215, 68, 54, 240, 612, 61, 14, 14, 152), nodes: 131},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictHeaderCopyMoveWant(1451, 68, 54, 362, 726, 61, 14, 14, 152), nodes: 131},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictHeaderCopyMoveFake(test.fault)
			result := runStrictHeaderCopyMoveCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictHeaderCopyMoveCheckSnapshot(t, fake, test.want, test.nodes)
		})
	}
}

func TestStrictHeaderCopyMoveProbeProfile(t *testing.T) {
	probes := strictHeaderProbeList()
	if len(probes) != 28 {
		t.Fatalf("got %d probes, want 28", len(probes))
	}
	positive := 0
	invalidOverwrite := 0
	invalidCollectionDepth := 0
	ignoredResourceDepth := 0
	seen := map[string]bool{}
	for _, probe := range probes {
		if seen[probe.name] {
			t.Errorf("duplicate probe %q", probe.name)
		}
		seen[probe.name] = true
		if probe.positive {
			positive++
		}
		if !probe.positive && probe.header == "Overwrite" {
			invalidOverwrite++
		}
		if !probe.positive && probe.header == "Depth" && probe.collection {
			invalidCollectionDepth++
		}
		if probe.positive && !probe.collectionControl {
			ignoredResourceDepth++
		}
	}
	if positive != 11 || invalidOverwrite != 8 || invalidCollectionDepth != 9 || ignoredResourceDepth != 8 {
		t.Errorf("positive/Overwrite/collection-Depth/ignored-Depth = %d/%d/%d/%d, want 11/8/9/8", positive, invalidOverwrite, invalidCollectionDepth, ignoredResourceDepth)
	}
}

func TestStrictHeaderCopyMoveRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictHeaderCopyMoveCaseID {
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
