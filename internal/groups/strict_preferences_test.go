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

func runStrictPreferencesCase(t *testing.T, fake *strictPreferencesFake) harness.Result {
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
	results := runner.RunSelected(context.Background(), []string{strictPreferencesCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPreferWant(total, mkcol, put, get, propfind, proppatch, delete int) strictPreferFakeCounters {
	return strictPreferFakeCounters{
		total: total, mkcol: mkcol, put: put, get: get,
		propfind: propfind, proppatch: proppatch, delete: delete,
	}
}

func strictPreferFullCounters() strictPreferFakeCounters {
	return strictPreferWant(94, 1, 31, 35, 4, 1, 22)
}

func strictPreferCheckSnapshot(t *testing.T, fake *strictPreferencesFake, want strictPreferFakeCounters, nodes int) {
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

func TestStrictPreferencesCompliant(t *testing.T) {
	fake := newStrictPreferencesFake("default")
	result := runStrictPreferencesCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	wantSummary := "preference support minimal=true representation=true; duplicate evidence first=6 later=0 unconfirmed=0"
	if !strings.Contains(result.Detail, wantSummary) {
		t.Errorf("detail omitted %q: %s", wantSummary, result.Detail)
	}
	strictPreferCheckSnapshot(t, fake, strictPreferFullCounters(), 0)
	withPrefer := 0
	multipleLines := 0
	fake.mu.Lock()
	for _, request := range fake.requests {
		if len(request.preferValues) > 0 {
			withPrefer++
		}
		if len(request.preferValues) > 1 {
			multipleLines++
			if !strings.Contains(request.path, "duplicate-lines-") {
				t.Errorf("unexpected repeated Prefer lines on %s", request.path)
			}
		}
	}
	fake.mu.Unlock()
	if withPrefer != 11 || multipleLines != 2 {
		t.Errorf("Prefer requests/repeated lines = %d/%d, want 11/2", withPrefer, multipleLines)
	}
}

func TestStrictPreferencesAlternatePass(t *testing.T) {
	for _, test := range []struct {
		fault       string
		wantSummary string
	}{
		{fault: "no-applied-header", wantSummary: "preference support minimal=false representation=true; duplicate evidence first=2 later=0 unconfirmed=4"},
		{fault: "default-representation", wantSummary: "preference support minimal=true representation=true; duplicate evidence first=6 later=0 unconfirmed=0"},
		{fault: "ignore-preferences", wantSummary: "preference support minimal=false representation=false; duplicate evidence first=0 later=0 unconfirmed=6"},
		{fault: "later-duplicate", wantSummary: "preference support minimal=true representation=true; duplicate evidence first=1 later=5 unconfirmed=0"},
		{fault: "vary-star", wantSummary: "preference support minimal=true representation=true; duplicate evidence first=6 later=0 unconfirmed=0"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPreferencesFake(test.fault)
			result := runStrictPreferencesCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.wantSummary) {
				t.Errorf("detail omitted %q: %s", test.wantSummary, result.Detail)
			}
			if test.fault == "later-duplicate" && strings.Count(result.Detail, "SHOULD:") != 5 {
				t.Errorf("later-duplicate SHOULD notes are incomplete: %s", result.Detail)
			}
			strictPreferCheckSnapshot(t, fake, strictPreferFullCounters(), 0)
		})
	}
}

func TestStrictPreferencesSkip(t *testing.T) {
	for _, test := range []struct {
		fault string
		want  strictPreferFakeCounters
	}{
		{fault: "mkcol-refused", want: strictPreferWant(1, 1, 0, 0, 0, 0, 0)},
		{fault: "put-refused", want: strictPreferWant(6, 1, 1, 2, 0, 0, 2)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPreferencesFake(test.fault)
			result := runStrictPreferencesCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			strictPreferCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictPreferencesFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "unknown-only", detail: "unknown-only returned HTTP 400"},
		{fault: "unknown-not-stored", detail: `unknown-only stored body = "seed", want "unknown"`},
		{fault: "unknown-reported", detail: "reported unrequested or unknown Preference-Applied token caldavtest-unknown"},
		{fault: "support-minimal", detail: "support-minimal reported return=minimal but response behavior was representation"},
		{fault: "support-representation", detail: "support-representation reported return=representation but response behavior was minimal"},
		{fault: "representation-mismatch", detail: "representation body does not match the current stored representation"},
		{fault: "duplicate-minimal-first", detail: "reported conflicting duplicate preferences as both applied"},
		{fault: "duplicate-representation-first", detail: "reported later preference return=minimal but behavior was representation"},
		{fault: "duplicate-lines-minimal", detail: "invalid Preference-Applied: parameters are forbidden"},
		{fault: "duplicate-lines-representation", detail: "duplicate-lines-representation supported cache-varying preference omitted Vary"},
		{fault: "duplicate-case-name", detail: `reported unrequested or unknown Preference-Applied token return="MINIMAL"`},
		{fault: "duplicate-case-value", detail: "unknown case-sensitive preference value altered processing"},
		{fault: "no-vary", detail: "support-minimal baseline supported cache-varying preference omitted Vary"},
		{fault: "no-vary-without-prefer", detail: "support-minimal baseline supported cache-varying preference omitted Vary"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPreferencesFake(test.fault)
			result := runStrictPreferencesCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPreferCheckSnapshot(t, fake, strictPreferFullCounters(), 0)
		})
	}
}

func TestStrictPreferencesCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPreferFakeCounters
		nodes  int
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictPreferWant(94, 1, 31, 24, 15, 1, 22), nodes: 11},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictPreferWant(116, 1, 31, 35, 26, 1, 22), nodes: 11},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPreferencesFake(test.fault)
			result := runStrictPreferencesCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictPreferCheckSnapshot(t, fake, test.want, test.nodes)
		})
	}
}

func TestStrictPreferencesParser(t *testing.T) {
	headers := http.Header{}
	headers.Add("Preference-Applied", `RETURN="minimal", foo="a,b"`)
	headers.Add("Preference-Applied", `wait=100, empty=""`)
	applied, err := strictParsePreferenceApplied(headers)
	if err != nil {
		t.Fatal(err)
	}
	want := []strictPreferPreference{{name: "return", value: "minimal"}, {name: "foo", value: "a,b"}, {name: "wait", value: "100"}, {name: "empty", value: ""}}
	if len(applied) != len(want) {
		t.Fatalf("applied = %+v, want %+v", applied, want)
	}
	for index := range want {
		if applied[index] != want[index] {
			t.Errorf("applied[%d] = %+v, want %+v", index, applied[index], want[index])
		}
	}
	for _, invalid := range []string{"return=minimal; foo=bar", "return=minimal,,wait=100", `foo="unterminated`, "=value", "foo=bar=baz"} {
		headers := http.Header{"Preference-Applied": []string{invalid}}
		if _, err := strictParsePreferenceApplied(headers); err == nil {
			t.Errorf("invalid Preference-Applied %q was accepted", invalid)
		}
	}
	headers = http.Header{"Preference-Applied": []string{"return=MINIMAL"}}
	applied, err = strictParsePreferenceApplied(headers)
	if err != nil || len(applied) != 1 || applied[0].value != "MINIMAL" {
		t.Errorf("case-sensitive value = %+v, %v", applied, err)
	}
}

func TestStrictPreferencesProbeProfile(t *testing.T) {
	probes := strictPreferDuplicates()
	if len(probes) != 6 {
		t.Fatalf("got %d duplicates, want 6", len(probes))
	}
	seen := map[string]bool{}
	multipleLines := 0
	unknownSecond := 0
	for _, probe := range probes {
		if seen[probe.name] {
			t.Errorf("duplicate probe %q", probe.name)
		}
		seen[probe.name] = true
		if len(probe.headers) > 1 {
			multipleLines++
		}
		if probe.unknownSecond {
			unknownSecond++
		}
	}
	if multipleLines != 2 || unknownSecond != 1 {
		t.Errorf("multiple-line/unknown-second = %d/%d, want 2/1", multipleLines, unknownSecond)
	}
}

func TestStrictPreferencesRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictPreferencesCaseID {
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
