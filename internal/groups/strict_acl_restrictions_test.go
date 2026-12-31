package groups

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictACLRestrictionFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens:        map[string]bool{"acl": true},
		HasACL:           true,
		HasSecondUser:    true,
		CurrentPrincipal: "/principals/alice",
		PlainHome:        "/home/",
	}
}

func runStrictACLRestrictionCase(t *testing.T, fake *strictACLRestrictionFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var second *client.Client
	if features.HasSecondUser {
		second, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	runner := harness.New(harness.Options{
		Client: owner, Client2: second, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 30 * time.Second,
	})
	registerACL(runner)
	results := runner.RunSelected(context.Background(), []string{strictACLRestrictionCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func TestStrictACLRestrictionCompliantVariants(t *testing.T) {
	counts := map[string]int{"relative-hrefs": 11, "descriptive-error": 11, "inherited-accepted": 11, "adaptive-accepted": 8, "grant-only": 9, "no-restrictions": 8, "no-abstract-tree": 10, "no-protected": 10, "no-required": 10, "status-409": 11, "limit-wrong-error": 10, "no-inheritance": 10, "copied-inheritance": 10}
	for _, fault := range []string{"relative-hrefs", "descriptive-error", "inherited-accepted", "adaptive-accepted", "grant-only", "no-restrictions", "no-abstract-tree", "no-protected", "no-required", "status-409", "limit-wrong-error", "no-inheritance", "copied-inheritance"} {
		t.Run(fault, func(t *testing.T) {
			fake := newStrictACLRestrictionFake(fault)
			result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
			if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "completed "+strconv.Itoa(counts[fault])+" applicable") {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictACLRestrictionFakeClean(t, fake)
			strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters(fault))
		})
	}
}

func TestStrictACLRestrictionCompliantDefault(t *testing.T) {
	fake := newStrictACLRestrictionFake("")
	result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "completed 11 applicable") {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACLRestrictionFakeClean(t, fake)
	strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters(""))
	t.Logf("detail = %s", result.Detail)
}

func TestStrictACLRestrictionNoSecondUserReduced(t *testing.T) {
	fake := newStrictACLRestrictionFake("")
	features := strictACLRestrictionFeatures()
	features.HasSecondUser = false
	result := runStrictACLRestrictionCase(t, fake, features)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "second user is unavailable") || !strings.Contains(result.Detail, "completed 9 applicable") {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACLRestrictionFakeClean(t, fake)
	strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters("no-second-user"))
}

func TestStrictACLRestrictionSkip(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "home-refused", detail: "original home membership returned HTTP 403"},
		{fault: "mkcol-refused", detail: "no ACL precondition profile was applicable"},
		{fault: "put-refused", detail: "server refuses fixture"},
		{fault: "all-controls-refused", detail: "no ACL precondition profile was applicable"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictACLRestrictionFake(test.fault)
			result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictACLRestrictionFakeClean(t, fake)
			strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters(test.fault))
		})
	}
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-acl", features: &discovery.Features{DAVTokens: map[string]bool{}, CurrentPrincipal: "/principals/alice", PlainHome: "/home/", HasSecondUser: true}},
		{name: "no-current-principal", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, PlainHome: "/home/", HasSecondUser: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictACLRestrictionFake("")
			result := runStrictACLRestrictionCase(t, fake, test.features)
			if result.Status != harness.StatusSkip || len(fake.requests) != 0 {
				t.Fatalf("status = %s, requests = %d, detail = %s", result.Status, len(fake.requests), result.Detail)
			}
		})
	}
}

func TestStrictACLRestrictionTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		reset  bool
	}{
		{fault: "wrong-precondition", detail: "returned preconditions"},
		{fault: "missing-error", detail: "returned preconditions"},
		{fault: "malformed-error", detail: "malformed DAV:error"},
		{fault: "wrong-root", detail: "response root"},
		{fault: "status-500", detail: "returned HTTP 500"},
		{fault: "accept-not-supported", reset: true},
		{fault: "protected-accepted", detail: "required rejection", reset: true},
		{fault: "mutation-on-reject", reset: true},
		{fault: "sentinel-mutation", detail: "sentinel", reset: true},
		{fault: "member-mutation", detail: "member baseline", reset: true},
		{fault: "adaptive-mutation", reset: true},
		{fault: "inherited-wrong-error", detail: "returned preconditions"},
		{fault: "inherited-current-extra", detail: "current-user privileges differ", reset: true},
		{fault: "adaptive-accepted-reset-refused", detail: "reset", reset: true},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictACLRestrictionFake(test.fault)
			result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
			if result.Status != harness.StatusFail || test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.reset {
				strictACLRestrictionFakeReset(fake)
			}
			strictACLRestrictionFakeClean(t, fake)
			strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters(test.fault))
		})
	}
}

func TestStrictACLRestrictionVerificationErrors(t *testing.T) {
	fake := newStrictACLRestrictionFake("cleanup-refused")
	result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
	if result.Status != harness.StatusError || !strings.Contains(result.Detail, "DELETE returned HTTP 403") {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACLRestrictionFakeReset(fake)
	strictACLRestrictionFakeClean(t, fake)
	strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters("cleanup-refused"))
}

type strictACLRestrictionCounters struct {
	total    int
	acl      int
	propfind int
	mkcol    int
	put      int
	get      int
	delete   int
}

func strictACLRestrictionCheckCounters(t *testing.T, fake *strictACLRestrictionFake, want strictACLRestrictionCounters) {
	t.Helper()
	values := strictACLRestrictionFakeCounters(fake)
	got := strictACLRestrictionCounters{
		total: values["total"], acl: values["ACL"], propfind: values["PROPFIND"], mkcol: values["MKCOL"],
		put: values["PUT"], get: values["GET"], delete: values["DELETE"],
	}
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
}

func strictACLRestrictionExpectedCounters(fault string) strictACLRestrictionCounters {
	switch fault {
	case "", "relative-hrefs", "descriptive-error", "status-409", "limit-wrong-error":
		return strictACLRestrictionCounters{total: 258, acl: 27, propfind: 71, mkcol: 13, put: 14, get: 79, delete: 54}
	case "inherited-accepted":
		return strictACLRestrictionCounters{total: 263, acl: 28, propfind: 74, mkcol: 13, put: 14, get: 80, delete: 54}
	case "adaptive-accepted":
		return strictACLRestrictionCounters{total: 303, acl: 48, propfind: 95, mkcol: 13, put: 14, get: 79, delete: 54}
	case "grant-only":
		return strictACLRestrictionCounters{total: 244, acl: 23, propfind: 64, mkcol: 13, put: 14, get: 76, delete: 54}
	case "no-restrictions":
		return strictACLRestrictionCounters{total: 240, acl: 21, propfind: 62, mkcol: 13, put: 14, get: 76, delete: 54}
	case "no-abstract-tree", "no-protected", "no-required":
		return strictACLRestrictionCounters{total: 252, acl: 25, propfind: 68, mkcol: 13, put: 14, get: 78, delete: 54}
	case "no-inheritance", "copied-inheritance":
		return strictACLRestrictionCounters{total: 250, acl: 25, propfind: 67, mkcol: 13, put: 14, get: 77, delete: 54}
	case "no-second-user":
		return strictACLRestrictionCounters{total: 208, acl: 18, propfind: 54, mkcol: 11, put: 12, get: 67, delete: 46}
	case "home-refused":
		return strictACLRestrictionCounters{total: 1, propfind: 1}
	case "mkcol-refused":
		return strictACLRestrictionCounters{total: 22, propfind: 5, mkcol: 12, put: 1, get: 2, delete: 2}
	case "put-refused":
		return strictACLRestrictionCounters{total: 3, propfind: 2, put: 1}
	case "all-controls-refused":
		return strictACLRestrictionCounters{total: 178, acl: 11, propfind: 30, mkcol: 12, put: 13, get: 62, delete: 50}
	case "wrong-precondition", "missing-error", "malformed-error", "wrong-root", "status-500", "member-mutation":
		return strictACLRestrictionCounters{total: 27, acl: 2, propfind: 8, mkcol: 1, put: 2, get: 8, delete: 6}
	case "accept-not-supported":
		return strictACLRestrictionCounters{total: 30, acl: 3, propfind: 10, mkcol: 1, put: 2, get: 8, delete: 6}
	case "protected-accepted":
		return strictACLRestrictionCounters{total: 158, acl: 15, propfind: 43, mkcol: 8, put: 9, get: 49, delete: 34}
	case "mutation-on-reject":
		return strictACLRestrictionCounters{total: 25, acl: 2, propfind: 7, mkcol: 1, put: 2, get: 7, delete: 6}
	case "sentinel-mutation":
		return strictACLRestrictionCounters{total: 26, acl: 2, propfind: 7, mkcol: 1, put: 2, get: 8, delete: 6}
	case "adaptive-mutation":
		return strictACLRestrictionCounters{total: 172, acl: 16, propfind: 45, mkcol: 9, put: 10, get: 54, delete: 38}
	case "inherited-wrong-error":
		return strictACLRestrictionCounters{total: 256, acl: 27, propfind: 70, mkcol: 13, put: 14, get: 78, delete: 54}
	case "inherited-current-extra":
		return strictACLRestrictionCounters{total: 260, acl: 28, propfind: 73, mkcol: 13, put: 14, get: 78, delete: 54}
	case "adaptive-accepted-reset-refused":
		return strictACLRestrictionCounters{total: 174, acl: 17, propfind: 46, mkcol: 9, put: 10, get: 54, delete: 38}
	case "cleanup-refused":
		return strictACLRestrictionCounters{total: 204, acl: 27, propfind: 71, mkcol: 13, put: 14, get: 25, delete: 54}
	}
	return strictACLRestrictionCounters{}
}

func TestStrictACLRestrictionErrorReference(t *testing.T) {
	for _, test := range []struct {
		name     string
		body     string
		expected string
		matched  bool
		actual   string
		wantErr  bool
	}{
		{name: "descriptive-child", body: `<D:error xmlns:D="DAV:" xmlns:X="urn:example"><D:no-abstract><X:detail>text</X:detail></D:no-abstract></D:error>`, expected: "no-abstract", matched: true, actual: "no-abstract"},
		{name: "extension-sibling", body: `<D:error xmlns:D="DAV:" xmlns:X="urn:example"><X:detail/><D:grant-only/></D:error>`, expected: "grant-only", matched: true, actual: "grant-only"},
		{name: "nested-is-not-top-level", body: `<D:error xmlns:D="DAV:"><D:description><D:no-abstract/></D:description></D:error>`, expected: "no-abstract", matched: false},
		{name: "duplicate", body: `<D:error xmlns:D="DAV:"><D:no-invert/><D:no-invert/></D:error>`, expected: "no-invert", actual: "no-invert,no-invert", wantErr: true},
		{name: "wrong-root", body: `<D:multistatus xmlns:D="DAV:"/>`, expected: "no-abstract", wantErr: true},
		{name: "malformed", body: `<D:error>`, expected: "no-abstract", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			matched, actual, err := strictACLRestrictionParseError(&client.Response{Body: []byte(test.body)}, test.expected)
			if matched != test.matched || strings.Join(actual, ",") != test.actual || (err != nil) != test.wantErr {
				t.Fatalf("matched=%v actual=%v err=%v", matched, actual, err)
			}
		})
	}
}

func TestStrictACLRestrictionSetReference(t *testing.T) {
	valid := `<D:acl-restrictions xmlns:D="DAV:"><D:grant-only/><D:no-invert/><D:deny-before-grant/><D:required-principal><D:href>/principals/alice</D:href><D:href>/principals/bob</D:href></D:required-principal></D:acl-restrictions>`
	root, err := strictParseXML([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	set, err := strictACLRestrictionParseSet(root)
	if err != nil || !set.grantOnly || !set.noInvert || !set.denyBeforeGrant || len(set.required) != 2 {
		t.Fatalf("set=%+v err=%v", set, err)
	}
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "out-of-order", body: `<D:acl-restrictions xmlns:D="DAV:"><D:no-invert/><D:grant-only/></D:acl-restrictions>`},
		{name: "duplicate", body: `<D:acl-restrictions xmlns:D="DAV:"><D:grant-only/><D:grant-only/></D:acl-restrictions>`},
		{name: "nonempty-marker", body: `<D:acl-restrictions xmlns:D="DAV:"><D:grant-only>text</D:grant-only></D:acl-restrictions>`},
		{name: "mixed-required", body: `<D:acl-restrictions xmlns:D="DAV:"><D:required-principal><D:href>/principals/alice</D:href><D:property><D:owner/></D:property></D:required-principal></D:acl-restrictions>`},
		{name: "multiple-pseudo", body: `<D:acl-restrictions xmlns:D="DAV:"><D:required-principal><D:all/><D:authenticated/></D:required-principal></D:acl-restrictions>`},
		{name: "unknown", body: `<D:acl-restrictions xmlns:D="DAV:"><D:unknown/></D:acl-restrictions>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, err := strictParseXML([]byte(test.body))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := strictACLRestrictionParseSet(root); err == nil {
				t.Fatal("invalid restrictions passed")
			}
		})
	}
}

func TestStrictACLRestrictionPrincipalReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	relative, err := strictParseXML([]byte(`<D:href xmlns:D="DAV:">/principals/alice</D:href>`))
	if err != nil {
		t.Fatal(err)
	}
	absolute, err := strictParseXML([]byte(`<D:href xmlns:D="DAV:">http://example.test/principals/alice</D:href>`))
	if err != nil {
		t.Fatal(err)
	}
	relativeKey, err := strictACLRestrictionPrincipalKey(cl, "/home/resource", relative)
	if err != nil {
		t.Fatal(err)
	}
	absoluteKey, err := strictACLRestrictionPrincipalKey(cl, "/home/resource", absolute)
	if err != nil {
		t.Fatal(err)
	}
	if relativeKey != absoluteKey {
		t.Fatalf("relative key %q differs from absolute %q", relativeKey, absoluteKey)
	}
}

func TestStrictACLRestrictionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerACL(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictACLRestrictionCaseID {
				continue
			}
			found++
			if group.Name != "acl" || registered.Group != "acl" || registered.Kind != harness.Negative || registered.Run == nil || registered.RequiresFunc == nil {
				t.Fatalf("unexpected registration group=%s case=%+v", group.Name, registered)
			}
			if !registered.RequiresFunc(strictACLRestrictionFeatures()) {
				t.Fatal("complete features did not satisfy registration gate")
			}
			withoutCurrent := strictACLRestrictionFeatures()
			withoutCurrent.CurrentPrincipal = ""
			if registered.RequiresFunc(withoutCurrent) {
				t.Fatal("registration gate accepted missing current principal")
			}
			withoutSecond := strictACLRestrictionFeatures()
			withoutSecond.HasSecondUser = false
			if !registered.RequiresFunc(withoutSecond) {
				t.Fatal("registration gate incorrectly requires a second user")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19c.6 cases, want one", found)
	}
}

func TestStrictACLRestrictionWire(t *testing.T) {
	fake := newStrictACLRestrictionFake("")
	result := runStrictACLRestrictionCase(t, fake, strictACLRestrictionFeatures())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACLRestrictionFakeClean(t, fake)
	strictACLRestrictionCheckCounters(t, fake, strictACLRestrictionExpectedCounters(""))
	fake.mu.Lock()
	requests := append([]strictACLRestrictionFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	profiles := []string{"not-supported-privilege", "no-abstract", "recognized-principal", "grant-only", "no-invert", "deny-before-grant", "missing-required-principal", "no-protected-ace-conflict", "no-ace-conflict", "allowed-principal", "limited-number-of-aces", "no-inherited-ace-conflict"}
	seenProfiles := map[string]bool{}
	markers := map[string]bool{}
	maxACES := 0
	emptyACL := false
	inheritedConflict := false
	for _, request := range requests {
		switch request.method {
		case "ACL", "PROPFIND", "MKCOL", "PUT", "GET", "DELETE":
		default:
			t.Errorf("unexpected method %s", request.method)
		}
		for _, profile := range profiles {
			if strings.Contains(request.path, profile) {
				seenProfiles[profile] = true
			}
		}
		if request.method == "PROPFIND" && request.depth != "0" && request.depth != "1" {
			t.Errorf("PROPFIND Depth = %q", request.depth)
		}
		if request.method != "ACL" {
			continue
		}
		if request.contentType != "application/xml; charset=utf-8" {
			t.Errorf("ACL Content-Type = %q", request.contentType)
		}
		root, err := strictParseXML([]byte(request.body))
		if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "acl" {
			t.Errorf("invalid ACL request XML: %v", err)
			continue
		}
		count := len(strictXMLChildren(root, davNamespace, "ace"))
		if count > maxACES {
			maxACES = count
		}
		if count == 0 {
			emptyACL = true
		}
		bob := false
		deny := false
		var walk func(*strictXMLNode)
		walk = func(node *strictXMLNode) {
			if node.Name.Local == "unsupported-19c-6" {
				markers["unsupported"] = true
			}
			if node.Name.Space == davNamespace {
				switch node.Name.Local {
				case "all":
					markers["abstract"] = true
				case "invert":
					markers["invert"] = true
				case "unauthenticated":
					markers["unauthenticated"] = true
				case "owner":
					markers["owner"] = true
				case "deny":
					deny = true
				case "href":
					text := strictXMLText(node)
					if strings.Contains(text, "acl-restrictions-missing-principal") {
						markers["unknown"] = true
					}
					if strings.Contains(text, "/principals/bob") {
						bob = true
					}
				}
			}
			for _, child := range node.Children {
				walk(child)
			}
		}
		walk(root)
		if strings.Contains(request.path, "/child") && bob && deny {
			inheritedConflict = true
		}
	}
	for _, profile := range profiles {
		if !seenProfiles[profile] {
			t.Errorf("profile %s had no wire request", profile)
		}
	}
	for _, marker := range []string{"unsupported", "abstract", "unknown", "invert", "unauthenticated", "owner"} {
		if !markers[marker] {
			t.Errorf("wire marker %s was not exercised", marker)
		}
	}
	if maxACES < 4 || !emptyACL || !inheritedConflict {
		t.Errorf("maxACES=%d emptyACL=%v inheritedConflict=%v", maxACES, emptyACL, inheritedConflict)
	}
}
