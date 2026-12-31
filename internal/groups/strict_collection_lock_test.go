package groups

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictCollectionLockCase(t *testing.T, fake *strictCollectionFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 33,
		FixturePrefixes: []string{"/dav/"}, Timeout: 30 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictCollectionLockCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictCollectionCounters(total, options, mkcol, put, get, propfind, proppatch, lock, unlock, move, delete int) strictCollectionFakeCounters {
	return strictCollectionFakeCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, lock: lock, unlock: unlock, move: move, delete: delete}
}

func strictCollectionFullCounters() strictCollectionFakeCounters {
	return strictCollectionCounters(1204, 1, 56, 66, 459, 286, 12, 24, 48, 50, 202)
}

func strictCollectionCheckSnapshot(t *testing.T, fake *strictCollectionFake, want strictCollectionFakeCounters, nodes int) {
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

func strictCollectionCheckWire(t *testing.T, fake *strictCollectionFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	expectedMoves := map[string]int{"IU": 2, "UZ": 2, "UI": 2, "ZU": 2, "ZZ": 4, "ZI": 4, "IZ": 4, "II": 4, "UU": 1, "member0": 4, "three": 8, "rename0": 2, "renameI": 2, "hierarchy0": 3, "hierarchyI": 4, "dest-subtree": 2}
	actualMoves := map[string]int{}
	locks, shared, unlocks, moves, maxProductions, renameIWithIf := 0, 0, 0, 0, 0, 0
	for _, request := range fake.requests {
		switch request.method {
		case "LOCK":
			locks++
			if strictClass2FakeScope(request.body) == "shared" {
				shared++
			}
			if request.header.Get("Depth") != "0" && request.header.Get("Depth") != "infinity" {
				t.Errorf("LOCK %s Depth = %q", request.path, request.header.Get("Depth"))
			}
		case "UNLOCK":
			unlocks++
			if strictClass2HeaderToken(request.header.Get("Lock-Token")) == "" {
				t.Errorf("UNLOCK %s omitted Lock-Token", request.path)
			}
		case "MOVE":
			moves++
			matched := false
			for label := range expectedMoves {
				if strictCollectionFakeScenario(request.path, label) {
					actualMoves[label]++
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("unexpected MOVE scenario %s", request.path)
			}
			if request.header.Get("Overwrite") != "F" || !strings.HasPrefix(request.header.Get("Destination"), "/") {
				t.Errorf("MOVE %s Overwrite/Destination = %q/%q", request.path, request.header.Get("Overwrite"), request.header.Get("Destination"))
			}
			if header := request.header.Get("If"); header != "" {
				if strings.Contains(header, "Not") || strings.Contains(header, "[") {
					t.Errorf("MOVE %s If includes out-of-scope conditions: %q", request.path, header)
				}
				productions := strictCollectionFakeIfPattern.FindAllStringSubmatch(header, -1)
				if len(productions) == 0 {
					t.Errorf("MOVE %s has unparsable If %q", request.path, header)
				}
				if len(productions) > maxProductions {
					maxProductions = len(productions)
				}
				for _, production := range productions {
					if !strings.HasPrefix(production[1], "/") {
						t.Errorf("MOVE %s tagged root = %q, want absolute path", request.path, production[1])
					}
				}
				if strictCollectionFakeScenario(request.path, "renameI") {
					renameIWithIf++
				}
			}
		}
	}
	if locks != 24 || shared != 3 || unlocks != 48 || moves != 50 || maxProductions != 3 || renameIWithIf != 1 {
		t.Errorf("wire locks/shared/UNLOCK/MOVE/max-productions/renameI-If = %d/%d/%d/%d/%d/%d, want 24/3/48/50/3/1", locks, shared, unlocks, moves, maxProductions, renameIWithIf)
	}
	if !reflect.DeepEqual(actualMoves, expectedMoves) {
		t.Errorf("MOVE scenario counts = %v, want %v", actualMoves, expectedMoves)
	}
}

func TestStrictCollectionLockCompliantDefault(t *testing.T) {
	fake := newStrictCollectionFake("default")
	result := runStrictCollectionLockCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "completed collection lock depth and MOVE matrix with 18 successful moves and 24 lock creations") {
		t.Errorf("detail omitted completion summary: %s", result.Detail)
	}
	strictCollectionCheckSnapshot(t, fake, strictCollectionFullCounters(), 0)
	strictCollectionCheckWire(t, fake)
}

func TestStrictCollectionLockCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
	}{
		{fault: "put-200", summaries: []string{"dest-subtree nested content with target token returned HTTP 200", "18 successful moves and 24 lock creations"}},
		{fault: "precondition-omitted", summaries: []string{"SHOULD:", "lock-token-submitted", "18 successful moves and 24 lock creations"}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictCollectionFake(test.fault)
			result := runStrictCollectionLockCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictCollectionCheckSnapshot(t, fake, strictCollectionFullCounters(), 0)
		})
	}
}

func TestStrictCollectionLockReducedPass(t *testing.T) {
	fake := newStrictCollectionFake("reduced-lock-refused")
	result := runStrictCollectionLockCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want reduced PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"remaining collection lock scenarios were not exercised after 1 moves and 1 lock creations", "UZ/dst returned HTTP 403"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictCollectionCheckSnapshot(t, fake, strictCollectionCounters(95, 1, 7, 4, 40, 14, 1, 2, 2, 2, 22), 0)
}

func TestStrictCollectionLockSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictCollectionFakeCounters
	}{
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictCollectionCounters(1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictCollectionCounters(6, 0, 1, 1, 2, 0, 0, 0, 0, 0, 2)},
		{fault: "options-no-class2", detail: "want Class 1 and Class 2", want: strictCollectionCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 4)},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictCollectionCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 0, 4)},
		{fault: "first-lock-refused", detail: "no collection lock depth profile could be exercised at IU", want: strictCollectionCounters(44, 1, 4, 2, 19, 4, 1, 1, 0, 0, 12)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictCollectionFake(test.fault)
			result := runStrictCollectionLockCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictCollectionCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictCollectionLockTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictCollectionFakeCounters
	}{
		{fault: "lock-wrong-depth", detail: "write/scope/depth = true/\"exclusive\"/\"0\", want true/\"exclusive\"/\"infinity\"", want: strictCollectionCounters(46, 1, 4, 2, 19, 4, 1, 1, 2, 0, 12)},
		{fault: "lock-token-mismatch", detail: "header/activelock token mismatch", want: strictCollectionCounters(46, 1, 4, 2, 19, 4, 1, 1, 2, 0, 12)},
		{fault: "move-without-token-accepted", detail: "IU MOVE returned HTTP 201, want 423", want: strictCollectionCounters(52, 1, 4, 2, 22, 4, 1, 1, 2, 1, 14)},
		{fault: "insufficient-token-accepted", detail: "ZZ MOVE returned HTTP 201, want 423", want: strictCollectionCounters(261, 1, 16, 11, 107, 44, 1, 6, 12, 9, 54)},
		{fault: "three-token-missing-accepted", detail: "three MOVE returned HTTP 201, want 423", want: strictCollectionCounters(708, 1, 34, 34, 270, 169, 1, 17, 34, 34, 114)},
		{fault: "rename-requires-two-tokens", detail: "renameI MOVE returned HTTP 423, want 201", want: strictCollectionCounters(824, 1, 38, 41, 313, 204, 1, 19, 38, 41, 128)},
		{fault: "failed-move-mutates-source", detail: "rejected MOVE changed source to HTTP 200 body \"mutated\"", want: strictCollectionCounters(49, 1, 4, 2, 21, 4, 1, 1, 2, 1, 12)},
		{fault: "failed-move-creates-destination", detail: "rejected MOVE created destination with HTTP 200", want: strictCollectionCounters(54, 1, 4, 2, 24, 4, 1, 1, 2, 1, 14)},
		{fault: "failed-move-drops-lock", detail: "source collection locks lock tokens = []", want: strictCollectionCounters(53, 1, 4, 2, 22, 7, 1, 1, 2, 1, 12)},
		{fault: "move-source-remains", detail: "source GET returned HTTP 200 after MOVE, want 404", want: strictCollectionCounters(61, 1, 4, 2, 25, 9, 1, 1, 2, 2, 14)},
		{fault: "move-dest-missing", detail: "destination GET returned HTTP 404", want: strictCollectionCounters(62, 1, 4, 2, 26, 9, 1, 1, 2, 2, 14)},
		{fault: "move-dest-body-wrong", detail: "body \"wrong-body\"", want: strictCollectionCounters(62, 1, 4, 2, 26, 9, 1, 1, 2, 2, 14)},
		{fault: "move-wrong-success-status", detail: "IU MOVE returned HTTP 204, want 201", want: strictCollectionCounters(60, 1, 4, 2, 24, 9, 1, 1, 2, 2, 14)},
		{fault: "move-source-lock-dropped", detail: "source collection locks lock tokens = []", want: strictCollectionCounters(65, 1, 4, 2, 26, 12, 1, 1, 2, 2, 14)},
		{fault: "move-dest-lock-dropped", detail: "destination collection locks lock tokens = []", want: strictCollectionCounters(168, 1, 10, 6, 68, 33, 1, 3, 6, 6, 34)},
		{fault: "move-member-lock-transferred", detail: "destination member locks lock tokens = [urn:uuid:collection-0001], want []", want: strictCollectionCounters(67, 1, 4, 2, 26, 14, 1, 1, 2, 2, 14)},
		{fault: "move-member-unlocked-from-destI", detail: "II destination member locks lock tokens = []", want: strictCollectionCounters(506, 1, 25, 19, 192, 124, 1, 12, 24, 24, 84)},
		{fault: "rename-lock-not-continued", detail: "renameI destination member locks lock tokens = []", want: strictCollectionCounters(835, 1, 38, 41, 317, 209, 1, 19, 38, 41, 130)},
		{fault: "move-nested-source-lock-not-removed", detail: "destination nested locks lock tokens = [urn:uuid:collection-0021], want []", want: strictCollectionCounters(1057, 1, 48, 57, 407, 258, 1, 21, 42, 48, 174)},
		{fault: "tree-wrong-type", detail: "destination collection DAV:resourcetype is not a collection", want: strictCollectionCounters(1116, 1, 52, 59, 430, 269, 1, 22, 44, 50, 188)},
		{fault: "put-depth0-member-requires-parent", detail: "member0 content with member token only returned HTTP 423", want: strictCollectionCounters(588, 1, 31, 28, 229, 129, 1, 14, 28, 25, 102)},
		{fault: "put-depth0-member-without-direct-token-accepted", detail: "member0 content without tokens returned HTTP 204, want 423", want: strictCollectionCounters(584, 1, 31, 26, 227, 129, 1, 14, 28, 25, 102)},
		{fault: "put-depthI-member-needs-both", detail: "three content with member token only returned HTTP 204, want 423", want: strictCollectionCounters(667, 1, 34, 33, 257, 149, 1, 17, 34, 29, 112)},
		{fault: "put-new-descendant-not-locked", detail: "hierarchyI new descendant remains locked returned HTTP 204, want 423", want: strictCollectionCounters(1002, 1, 48, 56, 390, 231, 1, 21, 42, 44, 168)},
		{fault: "old-source-token-accepted", detail: "II destination content with old source token returned HTTP 204, want 423", want: strictCollectionCounters(509, 1, 25, 21, 193, 124, 1, 12, 24, 24, 84)},
		{fault: "property-depth0-requires-parent", detail: "properties0 member property without token returned HTTP 423, want 207", want: strictCollectionCounters(1169, 1, 54, 65, 449, 279, 6, 23, 46, 50, 196)},
		{fault: "property-depthI-not-protected", detail: "propertiesI member property without token returned HTTP 207, want 423", want: strictCollectionCounters(1201, 1, 56, 66, 459, 284, 11, 24, 48, 50, 202)},
		{fault: "property-collection-unprotected", detail: "properties0 collection property without token returned HTTP 207, want 423", want: strictCollectionCounters(1165, 1, 54, 65, 449, 277, 4, 23, 46, 50, 196)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictCollectionFake(test.fault)
			result := runStrictCollectionLockCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictCollectionCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictCollectionLockCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictCollectionFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictCollectionCounters(1183, 1, 56, 66, 358, 366, 12, 24, 48, 50, 202)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictCollectionCounters(1364, 1, 56, 66, 459, 446, 12, 24, 48, 50, 202)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictCollectionFake(test.fault)
			result := runStrictCollectionLockCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictCollectionCheckSnapshot(t, fake, test.want, 80)
		})
	}
}

func TestStrictCollectionLockRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictCollectionLockCaseID {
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
