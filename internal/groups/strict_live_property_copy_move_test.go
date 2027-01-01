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

func runStrictLivePropertyCopyMoveCase(t *testing.T, fake *strictLivePropertyCopyMoveFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "u", Password: "p", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	allow := map[string]bool{"LOCK": true, "UNLOCK": true}
	if fake.fault == "locking-unavailable" {
		allow = map[string]bool{}
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"1": true, "2": true},
		PlainHome: "/dav/",
		Allow:     allow,
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 19,
		FixturePrefixes: []string{"/dav/"}, Timeout: 30 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictLivePropertyCopyMoveCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictLivePropertyCopyMoveWant(total, mkcol, put, get, propfind, proppatch, copy, move, lock, unlock, delete int) strictLiveFakeCounters {
	return strictLiveFakeCounters{
		total: total, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch,
		copy: copy, move: move, lock: lock, unlock: unlock, delete: delete,
	}
}

func strictLivePropertyCopyMoveCheckSnapshot(t *testing.T, fake *strictLivePropertyCopyMoveFake, want strictLiveFakeCounters, nodes, locks int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes || snapshot.locks != locks {
		t.Errorf("residual nodes/locks = %d/%d, want %d/%d", snapshot.nodes, snapshot.locks, nodes, locks)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func TestStrictLivePropertyCopyMoveCompliant(t *testing.T) {
	fake := newStrictLivePropertyCopyMoveFake("default")
	result := runStrictLivePropertyCopyMoveCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	if !strings.Contains(result.Detail, "verified RFC 4918 section 15 live-property COPY/MOVE behavior across 5 scenarios") {
		t.Errorf("detail omitted scenario summary: %s", result.Detail)
	}
	strictLivePropertyCopyMoveCheckSnapshot(t, fake, strictLivePropertyCopyMoveWant(296, 7, 15, 112, 55, 15, 3, 2, 10, 20, 57), 0, 0)
}

func TestStrictLivePropertyCopyMoveCompliantVariants(t *testing.T) {
	full := strictLivePropertyCopyMoveWant(296, 7, 15, 112, 55, 15, 3, 2, 10, 20, 57)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictLiveFakeCounters
	}{
		{name: "copy dead property SHOULD note", fault: "copy-dead-lost", detail: "COPY did not duplicate the dead property", want: full},
		{name: "displayname SHOULD note", fault: "should-displayname-change", detail: "DAV:displayname value changed", want: full},
		{name: "copy creationdate SHOULD note", fault: "should-creationdate-copy-same", detail: "COPY retained the source DAV:creationdate", want: full},
		{name: "move creationdate SHOULD note", fault: "move-creationdate-changed", detail: "DAV:creationdate value changed", want: full},
		{name: "collection GET refused", fault: "get-collection-refused", detail: "collection GET metadata comparison is reduced", want: full},
		{name: "locking unadvertised", fault: "locking-unavailable", detail: "LOCK is not advertised", want: strictLivePropertyCopyMoveWant(256, 7, 15, 112, 45, 15, 3, 2, 0, 0, 57)},
		{name: "lock fixture refused", fault: "lock-refused", detail: "lock-specific COPY/MOVE coverage is reduced", want: strictLivePropertyCopyMoveWant(266, 7, 15, 112, 45, 15, 3, 2, 10, 0, 57)},
		{name: "destination lock refused", fault: "destination-lock-refused", detail: "lock-specific COPY/MOVE coverage is reduced", want: strictLivePropertyCopyMoveWant(276, 7, 15, 112, 45, 15, 3, 2, 10, 10, 57)},
		{name: "optional properties absent", fault: "optional-properties-absent", detail: "destination capability comparison is reduced", want: full},
		{name: "dead property fixture refused", fault: "proppatch-dead-refused", detail: "dead status 403", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictLivePropertyCopyMoveFake(test.fault)
			result := runStrictLivePropertyCopyMoveCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q", test.detail)
			}
			strictLivePropertyCopyMoveCheckSnapshot(t, fake, test.want, 0, 0)
		})
	}
}

func TestStrictLivePropertyCopyMoveSkip(t *testing.T) {
	for _, test := range []struct {
		name  string
		fault string
		want  strictLiveFakeCounters
	}{
		{name: "collection refused", fault: "mkcol-refused", want: strictLivePropertyCopyMoveWant(1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0)},
		{name: "baseline refused", fault: "baseline-refused", want: strictLivePropertyCopyMoveWant(6, 1, 1, 2, 0, 0, 0, 0, 0, 0, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictLivePropertyCopyMoveFake(test.fault)
			result := runStrictLivePropertyCopyMoveCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			strictLivePropertyCopyMoveCheckSnapshot(t, fake, test.want, 0, 0)
		})
	}
}

func TestStrictLivePropertyCopyMoveFailures(t *testing.T) {
	full := strictLivePropertyCopyMoveWant(296, 7, 15, 112, 55, 15, 3, 2, 10, 20, 57)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictLiveFakeCounters
	}{
		{name: "MOVE loses dead property", fault: "move-dead-lost", detail: "MOVE dead property", want: full},
		{name: "frozen content length", fault: "freeze-getcontentlength", detail: "DAV:getcontentlength", want: full},
		{name: "frozen ETag", fault: "freeze-getetag", detail: "DAV:getetag", want: full},
		{name: "frozen modification date", fault: "freeze-getlastmodified", detail: "DAV:getlastmodified", want: full},
		{name: "conditional property missing", fault: "missing-conditional-property", detail: "GET returned getcontenttype but DAV:getcontenttype", want: full},
		{name: "wrong resource type", fault: "wrong-resourcetype", detail: "DAV:resourcetype collection", want: strictLivePropertyCopyMoveWant(284, 7, 15, 106, 49, 15, 3, 2, 10, 20, 57)},
		{name: "mixed resource type", fault: "resourcetype-text", detail: "text or mixed content", want: full},
		{name: "COPY transfers lock", fault: "copy-lock-transferred", detail: "locks must not be copied or moved", want: strictLivePropertyCopyMoveWant(300, 7, 15, 112, 59, 15, 3, 2, 10, 20, 57)},
		{name: "MOVE transfers lock", fault: "move-lock-transferred", detail: "locks must not be copied or moved", want: strictLivePropertyCopyMoveWant(299, 7, 15, 112, 57, 15, 3, 2, 10, 21, 57)},
		{name: "lockdiscovery missing", fault: "lockdiscovery-absent", detail: "DAV:lockdiscovery status 404 after LOCK", want: full},
		{name: "depth zero copies descendants", fault: "depth-zero-copied-descendants", detail: "Depth-0 COPY descendant", want: full},
		{name: "infinity skips descendants", fault: "infinity-skips-descendant", detail: "PROPFIND returned HTTP 404", want: strictLivePropertyCopyMoveWant(284, 7, 11, 108, 51, 15, 3, 2, 10, 20, 57)},
		{name: "MOVE source remains", fault: "move-source-remains", detail: "remains after resource-move MOVE", want: full},
		{name: "COPY destination mutates source", fault: "copy-source-mutated", detail: "source changed after destination mutation", want: full},
		{name: "released lock remains", fault: "destination-lock-stale", detail: "retained released token", want: strictLivePropertyCopyMoveWant(305, 7, 15, 112, 59, 15, 3, 2, 10, 25, 57)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictLivePropertyCopyMoveFake(test.fault)
			result := runStrictLivePropertyCopyMoveCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictLivePropertyCopyMoveCheckSnapshot(t, fake, test.want, 0, 0)
		})
	}
}

func TestStrictLiveCheckSupportedLockRequiresEntryOnlyAfterLock(t *testing.T) {
	for _, test := range []struct {
		name   string
		locked bool
		want   harness.Status
	}{
		{name: "unlocked empty capability", locked: false, want: harness.StatusPass},
		{name: "successful lock missing capability", locked: true, want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
			runner.Register(harness.Group{Name: "supportedlock", Cases: []harness.Case{{ID: "supportedlock", Group: "supportedlock", Run: func(ctx context.Context, t *harness.T) error {
				properties := strictLiveProperties{Values: map[string]strictLivePropertyValue{
					strictLivePropertyKey(davNamespace, "supportedlock"): {Status: 200, Canonical: "<supportedlock/>"},
				}}
				strictLiveCheckSupportedLock(t, "probe", properties, test.locked)
				return nil
			}}}})
			results := runner.Run(context.Background()).Snapshot()
			if len(results) != 1 || results[0].Status != test.want {
				t.Fatalf("results = %+v, want status %s", results, test.want)
			}
		})
	}
}

func TestStrictLivePropertyCopyMoveCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictLiveFakeCounters
		nodes  int
		locks  int
	}{
		{name: "DELETE refused", fault: "cleanup-refused", detail: "cleanup DELETE", want: strictLivePropertyCopyMoveWant(296, 7, 15, 110, 57, 15, 3, 2, 10, 20, 57), nodes: 2},
		{name: "hidden residual", fault: "cleanup-hidden-residual", detail: "remains after DELETE", want: strictLivePropertyCopyMoveWant(300, 7, 15, 112, 59, 15, 3, 2, 10, 20, 57), nodes: 2},
		{name: "UNLOCK refused", fault: "cleanup-unlock-refused", detail: "UNLOCK", want: strictLivePropertyCopyMoveWant(44, 1, 3, 11, 12, 2, 1, 0, 2, 4, 8), nodes: 3, locks: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictLivePropertyCopyMoveFake(test.fault)
			result := runStrictLivePropertyCopyMoveCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictLivePropertyCopyMoveCheckSnapshot(t, fake, test.want, test.nodes, test.locks)
		})
	}
}

func TestStrictLivePropertyCopyMoveRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictLivePropertyCopyMoveCaseID {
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
