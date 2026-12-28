package groups

import (
	"context"
	"encoding/xml"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictACEvaluationFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens:        map[string]bool{"acl": true},
		HasACL:           true,
		HasSecondUser:    true,
		CurrentPrincipal: "/principals/alice",
		PlainHome:        "/home/",
	}
}

func runStrictACEvaluationCase(t *testing.T, fake *strictACEvaluationFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: owner, Client2: second, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 30 * time.Second,
	})
	registerACL(runner)
	results := runner.RunSelected(context.Background(), []string{strictACEvaluationCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func TestStrictACEvaluationCompliantDefault(t *testing.T) {
	fake := newStrictACEvaluationFake("")
	result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACEvaluationFakeClean(t, fake)
	strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(""))
	t.Logf("detail = %s", result.Detail)
}

func TestStrictACEvaluationCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "absolute-hrefs", fault: "absolute-hrefs", detail: "ordered direct/inherited profiles"},
		{name: "no-expanded", fault: "no-expanded", detail: "reduced coverage"},
		{name: "no-mixed", fault: "no-mixed", detail: "reduced coverage"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictACEvaluationFake(test.fault)
			result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
			if result.Status != harness.StatusPass || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictACEvaluationFakeClean(t, fake)
			strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(test.fault))
		})
	}
}

func TestStrictACEvaluationSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "home-refused", fault: "home-refused", detail: "original home membership returned HTTP 403"},
		{name: "mkcol-refused", fault: "mkcol-refused", detail: "server refuses fixture"},
		{name: "put-refused", fault: "put-refused", detail: "server refuses fixture"},
		{name: "hidden-current", fault: "hidden-current", detail: "returned HTTP 403"},
		{name: "baseline-mismatch", fault: "baseline-mismatch", detail: "visible ACL"},
		{name: "baseline-confounded", fault: "baseline-confounded", detail: "baseline ACE"},
		{name: "no-common-aggregate", fault: "no-common-aggregate", detail: "no common non-abstract aggregate"},
		{name: "grant-only", fault: "grant-only", detail: "grant-only"},
		{name: "deny-before-grant", fault: "deny-before-grant", detail: "deny-before-grant"},
		{name: "refuse-central", fault: "refuse-central", detail: "refused without mutation"},
		{name: "target-refused", fault: "target-refused", detail: "refused without mutation"},
		{name: "no-inheritance", fault: "no-inheritance", detail: "did not dynamically inherit"},
		{name: "copied-inheritance", fault: "copied-inheritance", detail: "without DAV:inherited"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictACEvaluationFake(test.fault)
			result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want SKIP substring %q", result.Status, result.Detail, test.detail)
			}
			strictACEvaluationFakeClean(t, fake)
			strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(test.fault))
		})
	}
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-acl", features: &discovery.Features{DAVTokens: map[string]bool{}, CurrentPrincipal: "/principals/alice", PlainHome: "/home/", HasSecondUser: true}},
		{name: "no-second-user", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, CurrentPrincipal: "/principals/alice", PlainHome: "/home/"}},
		{name: "no-current-principal", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, HasSecondUser: true, PlainHome: "/home/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictACEvaluationFake("")
			result := runStrictACEvaluationCase(t, fake, test.features)
			if result.Status != harness.StatusSkip || len(fake.requests) != 0 {
				t.Fatalf("status = %s, requests = %d, detail = %s", result.Status, len(fake.requests), result.Detail)
			}
		})
	}
}

func TestStrictACEvaluationTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
	}{
		{fault: "grant-first-denied", detail: "completed-grant MOVE returned HTTP 403"},
		{fault: "deny-first-allowed", detail: "leading-deny MOVE returned HTTP 201"},
		{fault: "aggregate-ignored", detail: "completed-grant MOVE returned HTTP 403"},
		{fault: "deny-aggregate-ignored", detail: "leading-deny MOVE returned HTTP 201"},
		{fault: "early-termination-ignored", detail: "completed-grant MOVE returned HTTP 403"},
		{fault: "later-grant-rescues", detail: "leading-deny MOVE returned HTTP 201"},
		{fault: "current-missing", detail: "effective privilege set differs: missing"},
		{fault: "current-extra", detail: "unexpected"},
		{fault: "acl-reordered", detail: "test ACE order"},
		{fault: "baseline-mutation", detail: "baseline ACE sequence changed"},
		{fault: "move-partial", detail: "denied source"},
		{fault: "move-mutation", detail: "post-MOVE source ACL"},
		{fault: "inherited-root-mutation", detail: "post-MOVE inherited root ACL"},
		{fault: "sentinel-mutation", detail: "sentinel GET"},
		{fault: "refused-mutation", detail: "original ACL"},
		{fault: "refused-target-mutation", detail: "original ACL"},
		{fault: "status-500", detail: "returned HTTP 500"},
		{fault: "wrong-inherited-href", detail: "inherited test ACE href"},
		{fault: "cross-origin-inherited", detail: "cross-origin"},
		{fault: "current-shape", detail: "invalid DAV:privilege wrapper"},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictACEvaluationFake(test.fault)
			result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want FAIL substring %q", result.Status, result.Detail, test.detail)
			}
			strictACEvaluationFakeClean(t, fake)
			strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(test.fault))
		})
	}
}

func TestStrictACEvaluationVerificationErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		reset  bool
	}{
		{fault: "malformed-acl", detail: "malformed XML"},
		{fault: "wrong-root", detail: "response root is not DAV:multistatus"},
		{fault: "cleanup-refused", detail: "DELETE returned HTTP 403", reset: true},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictACEvaluationFake(test.fault)
			result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
			if result.Status != harness.StatusError || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want ERROR substring %q", result.Status, result.Detail, test.detail)
			}
			if test.reset {
				strictACEvaluationFakeReset(fake)
			}
			strictACEvaluationFakeClean(t, fake)
			strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(test.fault))
		})
	}
}

type strictACEvaluationCounters struct {
	total    int
	acl      int
	propfind int
	mkcol    int
	put      int
	move     int
	get      int
	delete   int
}

func strictACEvaluationCheckCounters(t *testing.T, fake *strictACEvaluationFake, want strictACEvaluationCounters) {
	t.Helper()
	values := strictACEvaluationFakeCounters(fake)
	got := strictACEvaluationCounters{
		total: values["total"], acl: values["ACL"], propfind: values["PROPFIND"], mkcol: values["MKCOL"],
		put: values["PUT"], move: values["MOVE"], get: values["GET"], delete: values["DELETE"],
	}
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
}

func strictACEvaluationExpectedCounters(fault string) strictACEvaluationCounters {
	switch fault {
	case "", "absolute-hrefs":
		return strictACEvaluationCounters{total: 265, acl: 20, propfind: 125, mkcol: 6, put: 7, move: 6, get: 63, delete: 38}
	case "no-expanded", "no-mixed":
		return strictACEvaluationCounters{total: 243, acl: 17, propfind: 111, mkcol: 6, put: 7, move: 5, get: 59, delete: 38}
	case "home-refused":
		return strictACEvaluationCounters{total: 3, propfind: 3}
	case "mkcol-refused":
		return strictACEvaluationCounters{total: 11, propfind: 5, mkcol: 1, put: 1, get: 2, delete: 2}
	case "put-refused":
		return strictACEvaluationCounters{total: 5, propfind: 4, put: 1}
	case "hidden-current":
		return strictACEvaluationCounters{total: 46, propfind: 11, mkcol: 6, put: 1, get: 14, delete: 14}
	case "baseline-mismatch", "baseline-confounded", "no-common-aggregate", "grant-only", "deny-before-grant":
		return strictACEvaluationCounters{total: 49, propfind: 14, mkcol: 6, put: 1, get: 14, delete: 14}
	case "refuse-central":
		return strictACEvaluationCounters{total: 63, acl: 1, propfind: 18, mkcol: 6, put: 2, get: 18, delete: 18}
	case "target-refused":
		return strictACEvaluationCounters{total: 69, acl: 4, propfind: 21, mkcol: 6, put: 2, get: 18, delete: 18}
	case "no-inheritance", "copied-inheritance", "wrong-inherited-href":
		return strictACEvaluationCounters{total: 206, acl: 17, propfind: 89, mkcol: 6, put: 6, move: 4, get: 50, delete: 34}
	case "grant-first-denied", "aggregate-ignored", "early-termination-ignored":
		return strictACEvaluationCounters{total: 69, acl: 2, propfind: 21, mkcol: 6, put: 2, move: 1, get: 19, delete: 18}
	case "deny-first-allowed", "deny-aggregate-ignored", "later-grant-rescues":
		return strictACEvaluationCounters{total: 105, acl: 6, propfind: 39, mkcol: 6, put: 3, move: 2, get: 27, delete: 22}
	case "current-missing", "current-extra":
		return strictACEvaluationCounters{total: 79, acl: 2, propfind: 28, mkcol: 6, put: 2, move: 1, get: 22, delete: 18}
	case "acl-reordered", "baseline-mutation", "malformed-acl", "wrong-root":
		return strictACEvaluationCounters{total: 60, acl: 1, propfind: 15, mkcol: 6, put: 2, get: 18, delete: 18}
	case "move-partial":
		return strictACEvaluationCounters{total: 106, acl: 6, propfind: 39, mkcol: 6, put: 3, move: 2, get: 28, delete: 22}
	case "move-mutation":
		return strictACEvaluationCounters{total: 77, acl: 2, propfind: 26, mkcol: 6, put: 2, move: 1, get: 22, delete: 18}
	case "inherited-root-mutation":
		return strictACEvaluationCounters{total: 220, acl: 17, propfind: 98, mkcol: 6, put: 6, move: 5, get: 54, delete: 34}
	case "sentinel-mutation":
		return strictACEvaluationCounters{total: 74, acl: 2, propfind: 23, mkcol: 6, put: 2, move: 1, get: 22, delete: 18}
	case "refused-mutation":
		return strictACEvaluationCounters{total: 133, acl: 9, propfind: 52, mkcol: 6, put: 4, move: 2, get: 34, delete: 26}
	case "refused-target-mutation":
		return strictACEvaluationCounters{total: 62, acl: 2, propfind: 16, mkcol: 6, put: 2, get: 18, delete: 18}
	case "status-500":
		return strictACEvaluationCounters{total: 59, acl: 1, propfind: 14, mkcol: 6, put: 2, get: 18, delete: 18}
	case "cross-origin-inherited":
		return strictACEvaluationCounters{total: 205, acl: 17, propfind: 88, mkcol: 6, put: 6, move: 4, get: 50, delete: 34}
	case "current-shape":
		return strictACEvaluationCounters{total: 78, acl: 2, propfind: 27, mkcol: 6, put: 2, move: 1, get: 22, delete: 18}
	case "cleanup-refused":
		return strictACEvaluationCounters{total: 227, acl: 20, propfind: 125, mkcol: 6, put: 7, move: 6, get: 25, delete: 38}
	}
	return strictACEvaluationCounters{}
}

func strictACEvaluationReferenceTree(t *testing.T) *strictACEvaluationTree {
	t.Helper()
	root, err := strictParseXML([]byte(strictACEvaluationFakeSupported("")))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := strictACEvaluationParseTree(root)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func strictACEvaluationReferenceACE(principal string, grant bool, privileges ...string) strictACEvaluationACE {
	keys := make([]strictACEvaluationKey, 0, len(privileges))
	for _, privilege := range privileges {
		keys = append(keys, strictACEvaluationKey{space: davNamespace, local: privilege})
	}
	node := strictACEvaluationMakeACE(principal, grant, keys)
	return strictACEvaluationACE{principal: node.Children[0], grant: grant, privileges: keys}
}

func strictACEvaluationReferenceKeys(locals ...string) map[strictACEvaluationKey]bool {
	keys := map[strictACEvaluationKey]bool{}
	for _, local := range locals {
		keys[strictACEvaluationKey{space: davNamespace, local: local}] = true
	}
	return keys
}

func TestStrictACEvaluationReferenceEvaluation(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	identity := &strictACEvaluationIdentity{matches: map[string]bool{"/principals/bob": true, "/principals/group": true}}
	write := strictACEvaluationReferenceACE("/principals/bob", true, "write")
	denyWrite := strictACEvaluationReferenceACE("/principals/bob", false, "write")
	read := strictACEvaluationReferenceACE("/principals/bob", true, "read")
	denyRead := strictACEvaluationReferenceACE("/principals/bob", false, "read")
	for _, test := range []struct {
		name     string
		aces     []strictACEvaluationACE
		required map[strictACEvaluationKey]bool
		want     bool
	}{
		{name: "completed-grant-stops-before-deny", aces: []strictACEvaluationACE{write, denyWrite}, required: strictACEvaluationReferenceKeys("unbind", "bind"), want: true},
		{name: "leading-deny-stops-before-grant", aces: []strictACEvaluationACE{denyWrite, write}, required: strictACEvaluationReferenceKeys("unbind"), want: false},
		{name: "partial-grant-does-not-block-deny", aces: []strictACEvaluationACE{read, denyWrite, write}, required: strictACEvaluationReferenceKeys("read", "unbind"), want: false},
		{name: "deny-of-granted-privilege-does-not-revoke", aces: []strictACEvaluationACE{read, denyRead, write}, required: strictACEvaluationReferenceKeys("read", "unbind"), want: true},
		{name: "ungranted-required-privilege-denies", aces: []strictACEvaluationACE{write, denyRead}, required: strictACEvaluationReferenceKeys("read", "unbind"), want: false},
		{name: "unrelated-deny-is-ignored", aces: []strictACEvaluationACE{denyWrite, read}, required: strictACEvaluationReferenceKeys("read"), want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			resource := &strictACEvaluationResource{path: "/resource", tree: strictACEvaluationReferenceTree(t), aces: test.aces}
			got, err := strictACEvaluationEvaluate(resource, identity, cl, test.required)
			if err != nil || got != test.want {
				t.Fatalf("got %v, err %v, want %v", got, err, test.want)
			}
		})
	}
	aggregate := &strictACEvaluationResource{path: "/resource", tree: strictACEvaluationReferenceTree(t), aces: []strictACEvaluationACE{write, denyWrite}}
	expandedPrivileges := []string{"bind", "unbind", "write", "write-content", "write-properties"}
	expanded := &strictACEvaluationResource{path: "/resource", tree: strictACEvaluationReferenceTree(t), aces: []strictACEvaluationACE{
		strictACEvaluationReferenceACE("/principals/bob", true, expandedPrivileges...),
		strictACEvaluationReferenceACE("/principals/bob", false, expandedPrivileges...),
	}}
	aggregateCurrent, err := strictACEvaluationReferenceCurrent(aggregate, identity, cl)
	if err != nil {
		t.Fatal(err)
	}
	expandedCurrent, err := strictACEvaluationReferenceCurrent(expanded, identity, cl)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(aggregateCurrent, expandedCurrent) {
		t.Fatalf("aggregate current = %v, expanded = %v", aggregateCurrent, expandedCurrent)
	}
	for _, local := range expandedPrivileges {
		key := strictACEvaluationKey{space: davNamespace, local: local}
		if !aggregateCurrent[key] {
			t.Errorf("completed aggregate grant omitted %s", local)
		}
	}
	denyFirst := &strictACEvaluationResource{path: "/resource", tree: strictACEvaluationReferenceTree(t), aces: []strictACEvaluationACE{denyWrite, write}}
	denyCurrent, err := strictACEvaluationReferenceCurrent(denyFirst, identity, cl)
	if err != nil {
		t.Fatal(err)
	}
	for _, local := range expandedPrivileges {
		key := strictACEvaluationKey{space: davNamespace, local: local}
		if denyCurrent[key] {
			t.Errorf("leading aggregate deny granted %s", local)
		}
	}
}

func TestStrictACEvaluationReferenceXMLAndPrincipals(t *testing.T) {
	tree := strictACEvaluationReferenceTree(t)
	duplicate := `<D:current-user-privilege-set xmlns:D="DAV:"><D:privilege><D:read/></D:privilege><D:privilege><D:read/></D:privilege></D:current-user-privilege-set>`
	root, err := strictParseXML([]byte(duplicate))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictACEvaluationParseCurrent(root, tree); err == nil {
		t.Fatal("duplicate current-user privilege passed")
	}
	abstract := `<D:current-user-privilege-set xmlns:D="DAV:"><D:privilege><D:all/></D:privilege></D:current-user-privilege-set>`
	root, err = strictParseXML([]byte(abstract))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictACEvaluationParseCurrent(root, tree); err == nil {
		t.Fatal("abstract current-user privilege passed")
	}
	missingBind := `<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:write/></D:privilege><D:description xml:lang="en">write</D:description><D:supported-privilege><D:privilege><D:unbind/></D:privilege><D:description xml:lang="en">unbind</D:description></D:supported-privilege></D:supported-privilege></D:supported-privilege-set>`
	root, err = strictParseXML([]byte(missingBind))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictACEvaluationParseTree(root); err == nil || !strings.Contains(err.Error(), "DAV:write omits required aggregated DAV:bind") {
		t.Fatalf("missing mandatory write child error = %v", err)
	}
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	identity := &strictACEvaluationIdentity{matches: map[string]bool{"/principals/bob": true, "/principals/group": true}}
	resource := &strictACEvaluationResource{path: "/resource", owner: []string{"/principals/bob"}}
	groupACE := strictACEvaluationReferenceACE("/principals/group", true, "read")
	matched, known, err := strictACEvaluationMatchPrincipal(resource, groupACE, identity, cl)
	if err != nil || !known || !matched {
		t.Fatalf("group match = %v, known = %v, err = %v", matched, known, err)
	}
	propertyPrincipal := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "principal"}}
	propertyPrincipal.Children = []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "property"}, Children: []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "owner"}}}}}
	propertyACE := strictACEvaluationACE{principal: propertyPrincipal, grant: true}
	matched, known, err = strictACEvaluationMatchPrincipal(resource, propertyACE, identity, cl)
	if err != nil || !known || !matched {
		t.Fatalf("owner property match = %v, known = %v, err = %v", matched, known, err)
	}
	unknownPrincipal := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "principal"}}
	unknownPrincipal.Children = []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "property"}, Children: []*strictXMLNode{{Name: xml.Name{Space: "urn:unknown", Local: "owner"}}}}}
	matched, known, err = strictACEvaluationMatchPrincipal(resource, strictACEvaluationACE{principal: unknownPrincipal}, identity, cl)
	if err != nil || known || matched {
		t.Fatalf("unknown property match = %v, known = %v, err = %v", matched, known, err)
	}
}

func TestStrictACEvaluationRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerACL(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictACEvaluationCaseID {
				continue
			}
			found++
			if group.Name != "acl" || registered.Group != "acl" || registered.Kind != harness.Positive || registered.Run == nil || registered.RequiresFunc == nil {
				t.Fatalf("unexpected registration group=%s case=%+v", group.Name, registered)
			}
			if !registered.RequiresFunc(strictACEvaluationFeatures()) {
				t.Fatal("complete features did not satisfy registration gate")
			}
			withoutSecond := strictACEvaluationFeatures()
			withoutSecond.HasSecondUser = false
			if registered.RequiresFunc(withoutSecond) {
				t.Fatal("registration gate accepted missing second user")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19c.5 cases, want one", found)
	}
}

func TestStrictACEvaluationWire(t *testing.T) {
	fake := newStrictACEvaluationFake("")
	result := runStrictACEvaluationCase(t, fake, strictACEvaluationFeatures())
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictACEvaluationFakeClean(t, fake)
	strictACEvaluationCheckCounters(t, fake, strictACEvaluationExpectedCounters(""))
	fake.mu.Lock()
	requests := append([]strictACEvaluationFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	moves, testACL, resetACL := 0, 0, 0
	destinations := map[string]bool{}
	for _, request := range requests {
		switch request.method {
		case "MOVE":
			moves++
			if request.depth != "infinity" {
				t.Errorf("MOVE Depth = %q", request.depth)
			}
			destination, err := url.Parse(request.destination)
			if err != nil || !destination.IsAbs() || destination.Host == "" {
				t.Errorf("MOVE Destination = %q", request.destination)
				continue
			}
			if destinations[request.destination] {
				t.Errorf("duplicate MOVE destination %s", request.destination)
			}
			destinations[request.destination] = true
		case "ACL":
			acl, err := strictACEvaluationFakeParseACL([]byte(request.body))
			if err != nil {
				t.Errorf("ACL body: %v", err)
				continue
			}
			if strictACEvaluationFakeBobWrite(acl, true) && strictACEvaluationFakeBobWrite(acl, false) {
				testACL++
			} else {
				resetACL++
			}
		case "PROPFIND":
			if request.depth != "0" && request.depth != "1" {
				t.Errorf("PROPFIND Depth = %q", request.depth)
			}
		case "MKCOL", "PUT", "GET", "DELETE":
		default:
			t.Errorf("unexpected method %s", request.method)
		}
	}
	if moves != 6 || testACL != 10 || resetACL != 10 || len(destinations) != 6 {
		t.Errorf("wire moves=%d testACL=%d resetACL=%d destinations=%d", moves, testACL, resetACL, len(destinations))
	}
}
