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

func runStrictReturnPreferencesCase(t *testing.T, fake *strictReturnPreferencesFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictReturnPreferencesCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictReturnFullCounters() strictReturnFakeCounters {
	return strictReturnFakeCounters{
		total: 375, options: 11, put: 37, post: 4, proppatch: 9, copy: 4, move: 4,
		patch: 4, lock: 8, unlock: 19, delete: 104, mkcol: 5, acl: 4, get: 126, propfind: 36,
	}
}

func strictReturnExtraUnlockCounters() strictReturnFakeCounters {
	counters := strictReturnFullCounters()
	counters.total = 376
	counters.unlock = 20
	return counters
}

func strictReturnPostRefusedCounters() strictReturnFakeCounters {
	return strictReturnFakeCounters{
		total: 353, options: 11, put: 34, post: 1, proppatch: 9, copy: 4, move: 4,
		patch: 4, lock: 8, unlock: 19, delete: 98, mkcol: 5, acl: 4, get: 116, propfind: 36,
	}
}

func strictReturnCleanupRefusedCounters() strictReturnFakeCounters {
	counters := strictReturnFullCounters()
	counters.total = 371
	counters.get = 80
	counters.propfind = 78
	return counters
}

func strictReturnHiddenResidualCounters() strictReturnFakeCounters {
	counters := strictReturnFullCounters()
	counters.total = 459
	counters.propfind = 120
	return counters
}

func strictReturnCheckSnapshot(t *testing.T, fake *strictReturnPreferencesFake, want strictReturnFakeCounters, nodes, locks, lockErrors int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes || snapshot.locks != locks || snapshot.lockErrors != lockErrors {
		t.Errorf("residual nodes/locks/lock errors = %d/%d/%d, want %d/%d/%d", snapshot.nodes, snapshot.locks, snapshot.lockErrors, nodes, locks, lockErrors)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func TestStrictReturnPreferencesCompliant(t *testing.T) {
	defaultSummaries := []string{
		"return preference support POST minimal=true representation=true",
		"return preference support PROPPATCH minimal=true representation=true",
		"return preference support COPY minimal=true representation=true",
		"return preference support MOVE minimal=true representation=true",
		"return preference support PATCH minimal=true representation=true",
		"return preference support LOCK minimal=true representation=true",
		"return preference support UNLOCK minimal=true representation=true",
		"return preference support DELETE minimal=true representation=false",
		"return preference support MKCOL minimal=true representation=true",
		"return preference support ACL minimal=true representation=true",
	}
	for _, test := range []struct {
		fault     string
		want      strictReturnFakeCounters
		summaries []string
	}{
		{fault: "default", want: strictReturnFullCounters(), summaries: defaultSummaries},
		{fault: "ignore-return", want: strictReturnExtraUnlockCounters(), summaries: []string{
			"return preference support POST minimal=false representation=false",
			"return preference support PROPPATCH minimal=false representation=false",
			"return preference support LOCK minimal=false representation=false",
			"return preference support DELETE minimal=false representation=false",
			"servers MAY ignore preferences",
		}},
		{fault: "default-representation", want: strictReturnFullCounters(), summaries: []string{
			"POST baseline returned HTTP 200", "return preference support POST minimal=true representation=true",
			"return preference support DELETE minimal=true representation=false",
		}},
		{fault: "no-applied-header", want: strictReturnFullCounters(), summaries: []string{
			"return preference support POST minimal=false representation=true",
			"return preference support PROPPATCH minimal=true representation=false",
			"return preference support COPY minimal=false representation=true",
			"return preference support MOVE minimal=false representation=true",
			"return preference support PATCH minimal=false representation=true",
			"return preference support LOCK minimal=true representation=false",
			"return preference support UNLOCK minimal=false representation=true",
			"return preference support DELETE minimal=false representation=false",
			"return preference support MKCOL minimal=false representation=true",
			"return preference support ACL minimal=false representation=true",
		}},
		{fault: "minimal-200", want: strictReturnFullCounters(), summaries: []string{
			"POST minimal returned HTTP 200", "PROPPATCH minimal returned HTTP 200", "DELETE minimal returned HTTP 200",
			"return preference support POST minimal=true representation=true",
		}},
		{fault: "post-refused", want: strictReturnPostRefusedCounters(), summaries: []string{
			"POST normal control returned HTTP 405", "method profile is reduced",
			"return preference support PROPPATCH minimal=true representation=true",
		}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictReturnPreferencesFake(test.fault)
			result := runStrictReturnPreferencesCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			for _, summary := range test.summaries {
				if !strings.Contains(result.Detail, summary) {
					t.Errorf("detail omitted %q: %s", summary, result.Detail)
				}
			}
			strictReturnCheckSnapshot(t, fake, test.want, 0, 0, 0)
		})
	}
}

func TestStrictReturnPreferencesSkip(t *testing.T) {
	for _, test := range []struct {
		fault string
		want  strictReturnFakeCounters
	}{
		{fault: "mkcol-refused", want: strictReturnFakeCounters{total: 1, mkcol: 1}},
		{fault: "put-refused", want: strictReturnFakeCounters{total: 6, put: 1, delete: 2, mkcol: 1, get: 2}},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictReturnPreferencesFake(test.fault)
			result := runStrictReturnPreferencesCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "fixture unsupported by server") {
				t.Errorf("detail omitted fixture refusal: %s", result.Detail)
			}
			strictReturnCheckSnapshot(t, fake, test.want, 0, 0, 0)
		})
	}
}

func TestStrictReturnPreferencesFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictReturnFakeCounters
	}{
		{fault: "post-minimal-body", detail: "response returned a 7-byte representation", want: strictReturnFullCounters()},
		{fault: "post-representation-empty", detail: "response did not contain the current representation", want: strictReturnFullCounters()},
		{fault: "patch-wrong-body", detail: "response body differs from current GET representation", want: strictReturnFullCounters()},
		{fault: "post-missing-type", detail: "response Content-Type differs from current GET metadata", want: strictReturnFullCounters()},
		{fault: "copy-missing-location", detail: "destination representation omitted a same-origin Content-Location", want: strictReturnFullCounters()},
		{fault: "move-wrong-location", detail: "destination representation omitted a same-origin Content-Location", want: strictReturnFullCounters()},
		{fault: "proppatch-wrong-marker", detail: "response is not the current marker representation with XML metadata", want: strictReturnFullCounters()},
		{fault: "acl-missing-read", detail: "response is not the current ACL representation with XML metadata", want: strictReturnFullCounters()},
		{fault: "lock-token-mismatch", detail: `lockdiscovery has no activelock for token "urn:uuid:wrong"`, want: strictReturnExtraUnlockCounters()},
		{fault: "mkcol-wrong-type", detail: "response is not the current collection representation with XML metadata", want: strictReturnFullCounters()},
		{fault: "unlock-wrong-body", detail: "UNLOCK representation reported return=representation", want: strictReturnFullCounters()},
		{fault: "conflict-both-applied", detail: "reported mutually exclusive return preferences as both applied", want: strictReturnFullCounters()},
		{fault: "conflict-unknown-applied", detail: "reported unrequested or unknown Preference-Applied token caldavtest-unknown", want: strictReturnFullCounters()},
		{fault: "post-not-stored", detail: `GET returned 200/"seed", want 200/"updated"`, want: strictReturnFullCounters()},
		{fault: "no-vary", detail: "omitted Vary: Prefer or Vary: *", want: strictReturnFullCounters()},
		{fault: "delete-minimal-body", detail: "DELETE minimal reported return=minimal", want: strictReturnFullCounters()},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictReturnPreferencesFake(test.fault)
			result := runStrictReturnPreferencesCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictReturnCheckSnapshot(t, fake, test.want, 0, 0, 0)
		})
	}
}

func TestStrictReturnPreferencesCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault      string
		detail     string
		want       strictReturnFakeCounters
		nodes      int
		lockErrors int
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictReturnCleanupRefusedCounters(), nodes: 42},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictReturnHiddenResidualCounters(), nodes: 42},
		{fault: "lock-cleanup-refused", detail: "cleanup UNLOCK", want: strictReturnFullCounters(), lockErrors: 7},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictReturnPreferencesFake(test.fault)
			result := runStrictReturnPreferencesCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictReturnCheckSnapshot(t, fake, test.want, test.nodes, 0, test.lockErrors)
		})
	}
}

func TestStrictReturnPreferencesMetadata(t *testing.T) {
	for _, test := range []struct {
		name       string
		wantValid  bool
		wantNotes  int
		wantReason string
	}{
		{name: "match", wantValid: true},
		{name: "wrong-etag", wantReason: "ETag differs from current GET metadata"},
		{name: "wrong-last-modified", wantReason: "Last-Modified differs from current GET metadata"},
		{name: "missing-validators", wantValid: true, wantNotes: 2},
		{name: "wrong-type", wantReason: "response Content-Type differs from current GET metadata"},
	} {
		t.Run(test.name, func(t *testing.T) {
			get := &client.Response{Status: 200, Body: []byte("seed"), Headers: http.Header{
				"Content-Type":  []string{"text/plain; charset=utf-8"},
				"Etag":          []string{`"current"`},
				"Last-Modified": []string{"Wed, 01 Jan 2025 00:00:00 GMT"},
			}}
			resp := &client.Response{Status: 200, Body: []byte("seed"), Headers: get.Headers.Clone()}
			switch test.name {
			case "wrong-etag":
				resp.Headers.Set("ETag", `"wrong"`)
			case "wrong-last-modified":
				resp.Headers.Set("Last-Modified", "Thu, 02 Jan 2025 00:00:00 GMT")
			case "missing-validators":
				resp.Headers.Del("ETag")
				resp.Headers.Del("Last-Modified")
			case "wrong-type":
				resp.Headers.Set("Content-Type", "text/plain")
			}
			observation := strictReturnGETObservation(nil, &strictReturnProfile{readback: "get"}, "dav/resource.txt", resp, get, "seed")
			if !observation.stateValid || observation.representationValid != test.wantValid || len(observation.notes) != test.wantNotes {
				t.Errorf("observation = %+v, want valid=%t notes=%d", observation, test.wantValid, test.wantNotes)
			}
			if test.wantReason != "" && !strings.Contains(observation.reason, test.wantReason) {
				t.Errorf("reason = %q, want %q", observation.reason, test.wantReason)
			}
		})
	}
}

func TestStrictReturnPreferencesMethodProfiles(t *testing.T) {
	methods := strings.Join(strictReturnMethods(), ",")
	want := "POST,PROPPATCH,COPY,MOVE,PATCH,LOCK,UNLOCK,DELETE,MKCOL,ACL"
	if methods != want {
		t.Errorf("methods = %q, want %q", methods, want)
	}
	for _, test := range []struct {
		mediaType string
		body      string
	}{
		{mediaType: "application/merge-patch+json", body: `{}`},
		{mediaType: "application/json-patch+json", body: `[]`},
		{mediaType: "application/xml", body: `<?xml version="1.0"?><D:patch xmlns:D="DAV:"/>`},
	} {
		profile := &strictReturnProfile{headers: map[string]string{}}
		strictReturnPatchProfile(profile, test.mediaType)
		if profile.patchType != test.mediaType || profile.headers["Content-Type"] != test.mediaType || string(profile.body) != test.body {
			t.Errorf("PATCH profile = %+v, headers %v, body %q", profile, profile.headers, profile.body)
		}
	}
}

func TestStrictReturnPreferencesRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictReturnPreferencesCaseID {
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
