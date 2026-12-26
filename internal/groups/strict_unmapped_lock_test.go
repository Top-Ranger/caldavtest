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

func runStrictUnmappedLockCase(t *testing.T, fake *strictUnmappedFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 32,
		FixturePrefixes: []string{"/dav/"}, Timeout: 20 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictUnmappedLockCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictUnmappedCounters(total, options, mkcol, put, get, propfind, proppatch, lock, unlock, delete int) strictUnmappedFakeCounters {
	return strictUnmappedFakeCounters{total: total, options: options, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, lock: lock, unlock: unlock, delete: delete}
}

func strictUnmappedFullCounters() strictUnmappedFakeCounters {
	return strictUnmappedCounters(66, 1, 2, 3, 23, 19, 1, 3, 4, 10)
}

func strictUnmappedNullCounters() strictUnmappedFakeCounters {
	return strictUnmappedCounters(62, 1, 1, 3, 22, 17, 1, 3, 4, 10)
}

func strictUnmappedCheckSnapshot(t *testing.T, fake *strictUnmappedFake, want strictUnmappedFakeCounters, nodes int) {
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

func strictUnmappedCheckWire(t *testing.T, fake *strictUnmappedFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	creations, preventions, tokenPuts, tokenlessPuts, targetMKCOLs, unlocks := 0, 0, 0, 0, 0, 0
	for _, request := range fake.requests {
		switch request.method {
		case "LOCK":
			if request.header.Get("If-Match") == "*" {
				preventions++
				if !strictUnmappedFakeResource(request.path, "/prevent.txt") {
					t.Errorf("If-Match prevention targeted %s", request.path)
				}
				continue
			}
			creations++
			if request.header.Get("Depth") != "0" {
				t.Errorf("creation Depth = %q, want 0", request.header.Get("Depth"))
			}
			if !strings.Contains(string(request.body), "<D:exclusive") {
				t.Errorf("creation body does not request an exclusive lock: %s", request.body)
			}
		case "PUT":
			if request.header.Get("Lock-Token") != "" {
				t.Errorf("PUT %s used Lock-Token instead of If", request.path)
			}
			if !strictUnmappedFakeResource(request.path, "/put.txt") {
				continue
			}
			if string(request.body) == "must not be written" {
				tokenlessPuts++
				if request.header.Get("If") != "" {
					t.Errorf("tokenless PUT included If %q", request.header.Get("If"))
				}
			} else {
				tokenPuts++
				if strings.Count(request.header.Get("If"), "<") != 1 || !strings.HasPrefix(request.header.Get("If"), "(<") || !strings.HasSuffix(request.header.Get("If"), ">)") {
					t.Errorf("token PUT If = %q, want one untagged lock token", request.header.Get("If"))
				}
			}
		case "MKCOL":
			if strictUnmappedFakeResource(request.path, "/empty.txt") {
				targetMKCOLs++
				if strings.Count(request.header.Get("If"), "<") != 1 {
					t.Errorf("target MKCOL If = %q, want one lock token", request.header.Get("If"))
				}
			}
		case "UNLOCK":
			unlocks++
			if strictClass2HeaderToken(request.header.Get("Lock-Token")) == "" {
				t.Errorf("UNLOCK %s omitted Lock-Token", request.path)
			}
		}
	}
	if creations != 2 || preventions != 1 || tokenPuts != 1 || tokenlessPuts != 1 || targetMKCOLs != 1 || unlocks != 4 {
		t.Errorf("wire creations/preventions/tokenPUT/tokenlessPUT/MKCOL/UNLOCK = %d/%d/%d/%d/%d/%d, want 2/1/1/1/1/4", creations, preventions, tokenPuts, tokenlessPuts, targetMKCOLs, unlocks)
	}
}

func TestStrictUnmappedLockCompliantDefault(t *testing.T) {
	fake := newStrictUnmappedFake("default")
	result := runStrictUnmappedLockCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"completed unmapped URL matrix with 2 creations (2 locked empty, 0 lock-null) and 1 If-Match prevention", "classified as a locked empty resource"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictUnmappedCheckSnapshot(t, fake, strictUnmappedFullCounters(), 0)
	strictUnmappedCheckWire(t, fake)
}

func TestStrictUnmappedLockCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault     string
		summaries []string
		want      strictUnmappedFakeCounters
	}{
		{fault: "empty-200", summaries: []string{"classification GET returned HTTP 200"}, want: strictUnmappedFullCounters()},
		{fault: "lock-null", summaries: []string{"deprecated lock-null resource", "omits MKCOL", "2 creations (0 locked empty, 2 lock-null)"}, want: strictUnmappedNullCounters()},
		{fault: "null-405", summaries: []string{"classification GET returned HTTP 405", "deprecated lock-null resource"}, want: strictUnmappedNullCounters()},
		{fault: "empty-disappears", summaries: []string{"SHOULD: 19b.18 locked-empty persistence disappeared after UNLOCK"}, want: strictUnmappedFullCounters()},
		{fault: "null-persists", summaries: []string{"profile deviation recorded", "property comparisons are reduced", "omits MKCOL"}, want: strictUnmappedCounters(61, 1, 1, 3, 22, 16, 1, 3, 4, 10)},
		{fault: "mkcol-status-403", summaries: []string{"token-submitted MKCOL was rejected with HTTP 403"}, want: strictUnmappedFullCounters()},
		{fault: "prevent-status-403", summaries: []string{"If-Match star prevention LOCK was rejected with HTTP 403"}, want: strictUnmappedFullCounters()},
		{fault: "put-status-201", summaries: []string{"token-submitted PUT returned HTTP 201"}, want: strictUnmappedFullCounters()},
		{fault: "allow-missing", summaries: []string{"parent OPTIONS Allow omits LOCK"}, want: strictUnmappedFullCounters()},
		{fault: "mixed-profile", summaries: []string{"2 creations (1 locked empty, 1 lock-null)", "deprecated lock-null resource"}, want: strictUnmappedFullCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictUnmappedFake(test.fault)
			result := runStrictUnmappedLockCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictUnmappedCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictUnmappedLockReducedPass(t *testing.T) {
	fake := newStrictUnmappedFake("put-lock-refused")
	result := runStrictUnmappedLockCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want reduced PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"token-submitted PUT LOCK returned HTTP 403", "remaining unmapped URL profiles were not exercised after 1 successful creations"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictUnmappedCheckSnapshot(t, fake, strictUnmappedCounters(47, 1, 2, 1, 18, 10, 1, 2, 2, 10), 0)
}

func TestStrictUnmappedLockSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictUnmappedFakeCounters
	}{
		{fault: "root-mkcol-refused", detail: "fixture unsupported by server", want: strictUnmappedCounters(1, 0, 1, 0, 0, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", detail: "fixture unsupported by server", want: strictUnmappedCounters(6, 0, 1, 1, 2, 0, 0, 0, 0, 2)},
		{fault: "options-no-class2", detail: "want Class 1 and Class 2", want: strictUnmappedCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 4)},
		{fault: "options-refused", detail: "returned HTTP 405", want: strictUnmappedCounters(18, 1, 1, 1, 6, 4, 1, 0, 0, 4)},
		{fault: "lock-refused", detail: "no unmapped URL LOCK profile could be exercised", want: strictUnmappedCounters(34, 1, 1, 1, 15, 4, 1, 1, 0, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictUnmappedFake(test.fault)
			result := runStrictUnmappedLockCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictUnmappedCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictUnmappedLockTargetedFailures(t *testing.T) {
	lockFault := strictUnmappedCounters(36, 1, 1, 1, 15, 4, 1, 1, 2, 10)
	getFault := strictUnmappedCounters(37, 1, 1, 1, 16, 4, 1, 1, 2, 10)
	propertyFault := strictUnmappedCounters(38, 1, 1, 1, 16, 5, 1, 1, 2, 10)
	for _, test := range []struct {
		fault  string
		detail string
		want   strictUnmappedFakeCounters
	}{
		{fault: "lock-status-200", detail: "returned HTTP 200, want 201 for an unmapped URL", want: lockFault},
		{fault: "lock-token-missing", detail: "omitted the Lock-Token response header", want: lockFault},
		{fault: "lock-token-mismatch", detail: "does not match activelock token", want: lockFault},
		{fault: "lock-discovery-missing", detail: "LOCK response omitted DAV:lockdiscovery", want: lockFault},
		{fault: "wrong-scope", detail: "activelock scope = \"shared\", want exclusive", want: lockFault},
		{fault: "relative-token", detail: "is not an absolute non-DAV URI", want: lockFault},
		{fault: "get-nonempty", detail: "body \"nonempty\" and Content-Length \"8\"", want: getFault},
		{fault: "get-length-missing", detail: "Content-Length \"\", want an empty body and Content-Length 0", want: getFault},
		{fault: "get-status-500", detail: "returned HTTP 500", want: getFault},
		{fault: "parent-member-missing", detail: "parent membership members =", want: strictUnmappedCounters(39, 1, 1, 1, 16, 6, 1, 1, 2, 10)},
		{fault: "supportedlock-missing", detail: "omitted successful DAV:supportedlock", want: propertyFault},
		{fault: "lockdiscovery-property-missing", detail: "omitted successful DAV:lockdiscovery", want: propertyFault},
		{fault: "properties-refused", detail: "PROPFIND returned HTTP 403, want 207", want: propertyFault},
		{fault: "resourcetype-collection", detail: "DAV:resourcetype identifies a collection", want: propertyFault},
		{fault: "mkcol-converted", detail: "token-submitted MKCOL returned HTTP 201 and converted", want: strictUnmappedCounters(40, 1, 2, 1, 16, 6, 1, 1, 2, 10)},
		{fault: "mkcol-mutates", detail: "post-MKCOL properties DAV:resourcetype identifies a collection", want: strictUnmappedCounters(42, 1, 2, 1, 17, 7, 1, 1, 2, 10)},
		{fault: "put-without-token-accepted", detail: "PUT without the lock token returned HTTP 204", want: strictUnmappedCounters(53, 1, 2, 2, 19, 12, 1, 2, 4, 10)},
		{fault: "put-token-refused", detail: "token-submitted PUT returned HTTP 403", want: strictUnmappedCounters(56, 1, 2, 3, 20, 13, 1, 2, 4, 10)},
		{fault: "put-body-wrong", detail: "content readback body = \"wrong-body\"", want: strictUnmappedCounters(57, 1, 2, 3, 21, 13, 1, 2, 4, 10)},
		{fault: "put-content-type-wrong", detail: "Content-Type = \"application/json\"", want: strictUnmappedCounters(57, 1, 2, 3, 21, 13, 1, 2, 4, 10)},
		{fault: "put-converts-collection", detail: "converted properties DAV:resourcetype identifies a collection", want: strictUnmappedCounters(58, 1, 2, 3, 21, 14, 1, 2, 4, 10)},
		{fault: "unlock-status-200", detail: "UNLOCK returned HTTP 200, want 204", want: strictUnmappedCounters(44, 1, 2, 1, 17, 8, 1, 1, 3, 10)},
		{fault: "unlock-leaves-lock", detail: "lockdiscovery retains 1 activelock elements after UNLOCK, want 0", want: strictUnmappedCounters(45, 1, 2, 1, 18, 9, 1, 1, 2, 10)},
		{fault: "if-match-ignored", detail: "allowed to create a resource despite If-Match: *", want: strictUnmappedCounters(65, 1, 2, 3, 22, 17, 1, 3, 6, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictUnmappedFake(test.fault)
			result := runStrictUnmappedLockCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictUnmappedCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictUnmappedLockCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictUnmappedFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictUnmappedCounters(65, 1, 2, 3, 18, 23, 1, 3, 4, 10)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictUnmappedCounters(74, 1, 2, 3, 23, 27, 1, 3, 4, 10)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictUnmappedFake(test.fault)
			result := runStrictUnmappedLockCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictUnmappedCheckSnapshot(t, fake, test.want, 4)
		})
	}
}

func TestStrictUnmappedLockRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictUnmappedLockCaseID {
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
