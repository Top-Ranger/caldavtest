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

func strictPrincipalMatchFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens:            map[string]bool{"acl": true},
		HasACL:               true,
		CurrentPrincipal:     "/principals/alice/",
		PrincipalCollections: []string{"/principals/"},
	}
}

func runStrictPrincipalMatchCase(t *testing.T, fake *strictPrincipalMatchFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 41,
		FixturePrefixes: []string{"/principals/"}, Timeout: 30 * time.Second,
	})
	registerACL(runner)
	results := runner.RunSelected(context.Background(), []string{strictPrincipalMatchCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPrincipalMatchCounters(total, propfind, report int) strictPrincipalMatchFakeCounters {
	return strictPrincipalMatchFakeCounters{total: total, propfind: propfind, report: report}
}

func strictPrincipalMatchCheck(t *testing.T, fake *strictPrincipalMatchFake, result harness.Result, status harness.Status, detail string, want strictPrincipalMatchFakeCounters) {
	t.Helper()
	if result.Status != status {
		t.Fatalf("status = %s, want %s: %s", result.Status, status, result.Detail)
	}
	if !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	if got := fake.snapshot(); got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if fake.snapshot().other != 0 {
		t.Errorf("mutating/other requests = %d, want zero", fake.snapshot().other)
	}
	fake.checkBaseline(t)
}

func TestStrictPrincipalMatchCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrincipalMatchFakeCounters
	}{
		{name: "default", detail: "4 matches (2 groups, 1 indirect, 3 nested), 3 verified nonmatches", want: strictPrincipalMatchCounters(15, 14, 1)},
		{name: "absolute-hrefs", fault: "absolute-hrefs", detail: "4 matches (2 groups, 1 indirect, 3 nested)", want: strictPrincipalMatchCounters(15, 14, 1)},
		{name: "relative-report-hrefs", fault: "relative-report-hrefs", detail: "4 matches (2 groups, 1 indirect, 3 nested)", want: strictPrincipalMatchCounters(15, 14, 1)},
		{name: "bound-member", fault: "bound-member", detail: "5 matches (2 groups, 1 indirect, 3 nested), 3 verified nonmatches", want: strictPrincipalMatchCounters(15, 14, 1)},
		{name: "no-indirect", fault: "no-indirect", detail: "3 matches (1 groups, 0 indirect, 2 nested), 4 verified nonmatches", want: strictPrincipalMatchCounters(13, 12, 1)},
		{name: "no-groups", fault: "no-groups", detail: "2 matches (0 groups, 0 indirect, 1 nested), 5 verified nonmatches", want: strictPrincipalMatchCounters(11, 10, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalMatchFake(test.fault)
			result := runStrictPrincipalMatchCase(t, fake, strictPrincipalMatchFeatures())
			strictPrincipalMatchCheck(t, fake, result, harness.StatusPass, test.detail, test.want)
			if test.fault == "no-indirect" && !strings.Contains(result.Detail, "reduced coverage: no indirect matching group") {
				t.Errorf("indirect reduction was not recorded: %s", result.Detail)
			}
			if test.fault == "no-groups" && !strings.Contains(result.Detail, "reduced coverage: no matching group principal") {
				t.Errorf("group reduction was not recorded: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrincipalMatchDuplicateCollection(t *testing.T) {
	fake := newStrictPrincipalMatchFake("")
	features := strictPrincipalMatchFeatures()
	features.PrincipalCollections = []string{"/principals/", "/principals"}
	result := runStrictPrincipalMatchCase(t, fake, features)
	strictPrincipalMatchCheck(t, fake, result, harness.StatusPass, "across 1 collections with 4 matches", strictPrincipalMatchCounters(15, 14, 1))
}

func TestStrictPrincipalMatchSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrincipalMatchFakeCounters
	}{
		{name: "flat", fault: "flat", detail: "no discovered principal collection contained a nested matching principal", want: strictPrincipalMatchCounters(4, 4, 0)},
		{name: "no-nonmatch", fault: "no-nonmatch", detail: "no discovered principal collection contained a verified nonmatching principal", want: strictPrincipalMatchCounters(7, 7, 0)},
		{name: "no-match", fault: "no-match", detail: "no discovered principal collection contained a matching principal", want: strictPrincipalMatchCounters(7, 7, 0)},
		{name: "propfind-refused", fault: "propfind-refused", detail: "no discovered principal collection contained a principal member", want: strictPrincipalMatchCounters(4, 4, 0)},
		{name: "identity-refused", fault: "identity-refused", detail: "returned HTTP 403", want: strictPrincipalMatchCounters(1, 1, 0)},
		{name: "group-refused", fault: "group-refused", detail: "returned HTTP 403", want: strictPrincipalMatchCounters(2, 2, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalMatchFake(test.fault)
			result := runStrictPrincipalMatchCase(t, fake, strictPrincipalMatchFeatures())
			strictPrincipalMatchCheck(t, fake, result, harness.StatusSkip, test.detail, test.want)
		})
	}
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-acl", features: &discovery.Features{DAVTokens: map[string]bool{}, CurrentPrincipal: "/principals/alice/", PrincipalCollections: []string{"/principals/"}}},
		{name: "no-principal", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, PrincipalCollections: []string{"/principals/"}}},
		{name: "no-collections", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, CurrentPrincipal: "/principals/alice/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalMatchFake("")
			result := runStrictPrincipalMatchCase(t, fake, test.features)
			strictPrincipalMatchCheck(t, fake, result, harness.StatusSkip, "not advertised", strictPrincipalMatchFakeCounters{})
		})
	}
}

func TestStrictPrincipalMatchTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPrincipalMatchFakeCounters
	}{
		{fault: "status-500", detail: "returned HTTP 500, want 207", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "malformed", detail: "character data outside the XML root", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "wrong-root", detail: "response root is not DAV:multistatus", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "missing-match", detail: "response href set differs: missing", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "extra-nonmatch", detail: "unexpected [/principals/bob]", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "nonmatching-group-returned", detail: "unexpected [/principals/groups/other]", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "root-returned", detail: "unexpected [/principals]", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "nonprincipal-returned", detail: "unexpected [/principals/readme.txt]", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "duplicate-response", detail: "duplicate response href /principals/alice", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "cross-origin", detail: "cross-origin or non-HTTP principal search href", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "missing-return-prop", detail: "omitted requested {DAV:}displayname propstat", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "wrong-return-value", detail: "requested {DAV:}displayname differs from PROPFIND baseline", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "wrong-return-status", detail: "requested {DAV:}displayname differs from PROPFIND baseline", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "wrong-principal-url", detail: "requested {DAV:}principal-URL differs from PROPFIND baseline", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "malformed-propstat", detail: "propstat omitted DAV:prop", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "depth-limited", detail: "response href set differs: missing", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "group-ignored", detail: "response href set differs: missing", want: strictPrincipalMatchCounters(15, 14, 1)},
		{fault: "report-mutation", detail: "REPORT changed the discovered principal/membership/property baseline", want: strictPrincipalMatchCounters(15, 14, 1)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPrincipalMatchFake(test.fault)
			result := runStrictPrincipalMatchCase(t, fake, strictPrincipalMatchFeatures())
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			if got := fake.snapshot(); got != test.want {
				t.Errorf("counters = %+v, want %+v", got, test.want)
			}
			if test.fault == "report-mutation" {
				fake.restore()
			}
			fake.checkBaseline(t)
		})
	}
}

func TestStrictPrincipalMatchVerificationErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictPrincipalMatchFakeCounters
	}{
		{fault: "post-enumeration-refused", detail: "returned HTTP 403", want: strictPrincipalMatchCounters(12, 11, 1)},
		{fault: "identity-baseline-refused", detail: "returned HTTP 403", want: strictPrincipalMatchCounters(13, 12, 1)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPrincipalMatchFake(test.fault)
			result := runStrictPrincipalMatchCase(t, fake, strictPrincipalMatchFeatures())
			strictPrincipalMatchCheck(t, fake, result, harness.StatusError, test.detail, test.want)
		})
	}
}

func TestStrictPrincipalMatchWire(t *testing.T) {
	fake := newStrictPrincipalMatchFake("")
	result := runStrictPrincipalMatchCase(t, fake, strictPrincipalMatchFeatures())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	reports := 0
	depthZero, depthOne := 0, 0
	for _, request := range fake.requests {
		if request.method != "PROPFIND" && request.method != "REPORT" {
			t.Errorf("unexpected method %s", request.method)
		}
		if request.method == "PROPFIND" {
			switch request.depth {
			case "0":
				depthZero++
			case "1":
				depthOne++
			default:
				t.Errorf("PROPFIND %s Depth = %q", request.path, request.depth)
			}
		}
		if request.method != "REPORT" {
			continue
		}
		reports++
		if request.path != "/principals/" || request.depth != "0" {
			t.Errorf("REPORT path/Depth = %q/%q", request.path, request.depth)
		}
		if strings.Count(request.body, "<D:self/>") != 1 {
			t.Errorf("REPORT body does not contain exactly one self: %s", request.body)
		}
		for _, property := range strictPrincipalMatchProperties {
			if strings.Count(request.body, "<D:"+property.local+" ") != 1 {
				t.Errorf("REPORT body does not contain exactly one %s: %s", property.local, request.body)
			}
		}
	}
	if reports != 1 || depthZero != 6 || depthOne != 8 {
		t.Errorf("REPORT/Depth0/Depth1 = %d/%d/%d, want 1/6/8", reports, depthZero, depthOne)
	}
}

func TestStrictPrincipalMatchRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: strictPrincipalMatchFeatures()})
	registerACL(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictPrincipalMatchCaseID {
				continue
			}
			found++
			if testCase.Group != "acl" || testCase.Kind != harness.Positive || testCase.Run == nil || testCase.RequiresFunc == nil {
				t.Errorf("registration = %+v", testCase)
			}
			if !testCase.RequiresFunc(strictPrincipalMatchFeatures()) {
				t.Error("compliant features were rejected")
			}
			if testCase.RequiresFunc(&discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, CurrentPrincipal: "/principals/alice/"}) {
				t.Error("missing principal collections were accepted")
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}

func TestStrictPrincipalMatchPathReferences(t *testing.T) {
	if strictPrincipalMatchPath("/principals/") != "/principals" || strictPrincipalMatchPath("https://example.test/principals/") != "/principals" {
		t.Error("canonical principal paths differ")
	}
}
