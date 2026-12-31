package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingMutationCaseID = "19l.3-multiple-sharee-mutations"

func runStrictResourceSharingMutationCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	newClient := func(user, password string) *client.Client {
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: user, Password: password, Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	var cl2 *client.Client
	if fake.secondUser && fake.client2 {
		cl2 = newClient("bob", "secret2")
	}
	var cl3 *client.Client
	if fake.thirdUser && fake.client3 {
		cl3 = newClient("charlie", "secret3")
	}
	tokens := map[string]bool{"calendar-access": true}
	if fake.token {
		tokens["resource-sharing"] = true
	}
	if fake.aclFeature {
		tokens["acl"] = true
	}
	home := ""
	homeSet := []string{}
	if fake.calendarHome {
		home = "/calendars/alice/"
		homeSet = []string{home}
	}
	currentPrincipal := ""
	if fake.currentPrincipal {
		currentPrincipal = "/principals/alice/"
	}
	features := &discovery.Features{
		DAVTokens: tokens, HasACL: fake.aclFeature, HasCalendar: true, CalendarHome: home, CalendarHomeSet: homeSet,
		CurrentPrincipal: currentPrincipal, HasSecondUser: fake.secondUser, HasThirdUser: fake.thirdUser,
	}
	runner := harness.New(harness.Options{
		Client: newClient("alice", "secret"), Client2: cl2, Client3: cl3,
		Features: features, Seed: 103, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingMutationCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingMutationUnrelatedSetup(fake *strictResourceSharingEnforcementFake) {
	fake.invites["/calendars/alice/original"] = `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`
}

func TestStrictResourceSharingMutationCompliant(t *testing.T) {
	full := strictResourceSharingEnforcementWant(94, 1, 1, 1, 38, 34, 0, 5, 14)
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		note   string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "invitation default", fault: "default", detail: "invitation statuses 4 and instant statuses 0", want: full},
		{name: "instant", fault: "mutation-instant", detail: "invitation statuses 0 and instant statuses 4", want: strictResourceSharingEnforcementWant(72, 1, 1, 1, 22, 34, 0, 5, 8)},
		{name: "per-sharee status profiles", fault: "mutation-per-sharee-status", detail: "invitation statuses 2 and instant statuses 2", want: strictResourceSharingEnforcementWant(83, 1, 1, 1, 30, 34, 0, 5, 11)},
		{name: "explicit not shared", fault: "explicit-not-shared", detail: "invitation statuses 4 and instant statuses 0", note: "initial share-access is explicitly DAV:not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", detail: "invitation statuses 4 and instant statuses 0", note: "DAV:invite is omitted on the fresh unshared fixture", want: full},
		{name: "abstract protected share", fault: "abstract-protected", detail: "invitation statuses 4 and instant statuses 0", want: full},
		{name: "unrelated state preserved", fault: "default", setup: strictResourceSharingMutationUnrelatedSetup, detail: "invitation statuses 4 and instant statuses 0", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingMutationCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want, [5]int{})
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
			if !strings.Contains(result.Detail, "mixed-validity atomicity were not asserted") {
				t.Errorf("detail does not record the atomicity scope: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingMutationSkip(t *testing.T) {
	zero := strictResourceSharingEnforcementCounters{}
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "token not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.token = false }, detail: "not advertised", want: zero},
		{name: "calendar home unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.calendarHome = false }, detail: "not advertised", want: zero},
		{name: "ACL not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.aclFeature = false }, detail: "not advertised", want: zero},
		{name: "second user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondUser = false }, detail: "not advertised", want: zero},
		{name: "third user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client2 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "third client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client3 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "current principal unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingEnforcementWant(5, 0, 0, 0, 0, 5, 0, 0, 0)},
		{name: "third principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdPrincipal = false }, detail: "third principal is unavailable", want: strictResourceSharingEnforcementWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingEnforcementWant(6, 0, 0, 0, 0, 6, 0, 0, 0)},
		{name: "third home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdHome = false }, detail: "third calendar home is unavailable", want: strictResourceSharingEnforcementWant(10, 0, 0, 0, 0, 10, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingEnforcementWant(28, 0, 1, 0, 5, 21, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingEnforcementWant(31, 1, 1, 0, 6, 21, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingEnforcementWant(32, 1, 1, 0, 6, 22, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingEnforcementWant(38, 1, 1, 1, 9, 22, 0, 0, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingMutationCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingMutationFailures(t *testing.T) {
	initial := strictResourceSharingEnforcementWant(32, 1, 1, 0, 6, 22, 0, 0, 2)
	addition := strictResourceSharingEnforcementWant(57, 1, 1, 1, 17, 30, 0, 1, 6)
	modification := strictResourceSharingEnforcementWant(66, 1, 1, 1, 22, 31, 0, 2, 8)
	mixed := strictResourceSharingEnforcementWant(93, 1, 1, 1, 37, 34, 0, 5, 14)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "want only DAV:not-shared", want: initial},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(39, 1, 1, 1, 10, 22, 0, 0, 4)},
		{name: "addition status", fault: "mutation-addition-status", detail: "addition POST returned HTTP 200", want: strictResourceSharingEnforcementWant(56, 1, 1, 1, 17, 29, 0, 1, 6)},
		{name: "addition missing sharee", fault: "mutation-addition-missing", detail: "addition DAV:invite contains 1 sharees, want 2", want: addition},
		{name: "addition duplicate sharee", fault: "mutation-addition-duplicate", detail: "addition contains duplicate sharee", want: addition},
		{name: "addition wrong identity", fault: "mutation-addition-wrong-identity", detail: "addition DAV:invite omits sharee", want: addition},
		{name: "addition wrong access", fault: "mutation-addition-wrong-access", detail: "addition sharee", want: addition},
		{name: "addition invalid initial status", fault: "mutation-addition-invalid-status", detail: "addition new sharee", want: addition},
		{name: "addition malformed statuses", fault: "mutation-addition-malformed", detail: "addition sharee", want: addition},
		{name: "modification changes status", fault: "mutation-modification-status", detail: "modification sharee", want: modification},
		{name: "modification wrong access", fault: "mutation-modification-wrong-access", detail: "modification sharee", want: modification},
		{name: "modification missing sharee", fault: "mutation-modification-missing", detail: "modification DAV:invite contains 1 sharees, want 2", want: modification},
		{name: "removal status", fault: "mutation-removal-status", detail: "removal POST returned HTTP 200", want: strictResourceSharingEnforcementWant(74, 1, 1, 1, 27, 31, 0, 3, 10)},
		{name: "removal residual", fault: "mutation-removal-residual", detail: "removal DAV:invite contains 1 sharees, want 0", want: strictResourceSharingEnforcementWant(75, 1, 1, 1, 27, 32, 0, 3, 10)},
		{name: "re-addition invalid status", fault: "mutation-readdition-invalid-status", detail: "re-addition new sharee", want: strictResourceSharingEnforcementWant(84, 1, 1, 1, 32, 33, 0, 4, 12)},
		{name: "mixed changes status", fault: "mutation-mixed-status", detail: "mixed modification and removal sharee", want: mixed},
		{name: "mixed residual sharee", fault: "mutation-mixed-residual", detail: "mixed modification and removal DAV:invite contains 2 sharees, want 1", want: mixed},
		{name: "mixed wrong access", fault: "mutation-mixed-wrong-access", detail: "mixed modification and removal sharee", want: mixed},
		{name: "object mutation", fault: "mutation-object-change", detail: "addition object read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(58, 1, 1, 1, 18, 30, 0, 1, 6)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingMutationCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingMutationCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingEnforcementWant(108, 1, 1, 1, 39, 46, 0, 5, 15), residual: [5]int{1, 0, 0, 0, 1}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingEnforcementWant(114, 1, 1, 1, 43, 47, 0, 5, 16), residual: [5]int{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingMutationCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingMutationResponseReferences(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		valid  bool
	}{
		{name: "empty 204", status: http.StatusNoContent, valid: true},
		{name: "wrong status", status: http.StatusOK},
		{name: "nonempty 204", status: http.StatusNoContent, body: "unexpected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := strictResourceSharingMutationResponse(&harness.T{}, "reference", &client.Response{Status: test.status, Body: []byte(test.body)})
			if test.valid && err != nil {
				t.Errorf("valid response rejected: %v", err)
			}
			if !test.valid && err == nil {
				t.Errorf("invalid response accepted")
			}
		})
	}
}

func TestStrictResourceSharingMutationDocumentReferences(t *testing.T) {
	fixture := &strictResourceSharingMutationFixture{base: &strictResourceSharingEnforcementFixture{
		token: "caldavtest-run-document",
		principals: []*strictResourceSharingEnforcementPrincipal{
			{principal: "/principals/alice/"},
			{principal: "/principals/bob/"},
			{principal: "/principals/charlie/"},
		},
	}}
	operations := map[string][2]string{
		"addition":     {"read", "read-write"},
		"modification": {"read-write", "read"},
		"removal":      {"no-access", "no-access"},
		"readdition":   {"read", "read-write"},
		"mixed":        {"read-write", "no-access"},
	}
	for operation, access := range operations {
		t.Run(operation, func(t *testing.T) {
			body, err := strictResourceSharingMutationBody(fixture, operation)
			if err != nil {
				t.Fatal(err)
			}
			root, err := strictParseXML(body)
			if err != nil {
				t.Fatal(err)
			}
			sharees := strictXMLChildren(root, davNamespace, "sharee")
			if root.Name.Space != davNamespace || root.Name.Local != "share-resource" || len(sharees) != 2 {
				t.Fatalf("root = {%s}%s sharees = %d", root.Name.Space, root.Name.Local, len(sharees))
			}
			for index, sharee := range sharees {
				hrefs := strictXMLHrefs(sharee)
				wantHref := []string{"/principals/bob/", "/principals/charlie/"}[index]
				if len(hrefs) != 1 || hrefs[0] != wantHref {
					t.Errorf("hrefs = %v, want %s", hrefs, wantHref)
				}
				accessNode := strictXMLFirst(sharee, davNamespace, "share-access")
				if accessNode == nil || len(accessNode.Children) != 1 || accessNode.Children[0].Name.Local != access[index] {
					t.Errorf("share-access = %v, want %s", accessNode, access[index])
				}
				comment := strictXMLText(strictXMLFirst(sharee, davNamespace, "comment"))
				if !strings.Contains(comment, fixture.base.token+"-"+operation) {
					t.Errorf("comment = %q lacks operation marker", comment)
				}
			}
			for _, local := range []string{"invite-noresponse", "invite-accepted", "invite-reply", "create-in"} {
				if strictXMLDescendant(root, davNamespace, local) != nil {
					t.Errorf("out-of-scope %s element is present", local)
				}
			}
		})
	}
	if _, err := strictResourceSharingMutationBody(fixture, "unknown"); err == nil {
		t.Errorf("unknown operation was accepted")
	}
}

func TestStrictResourceSharingMutationInviteReferences(t *testing.T) {
	second := "/principals/bob/"
	third := "/principals/charlie/"
	valid := `<D:invite xmlns:D="DAV:"><D:sharee><D:href>` + second + `</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee><D:sharee><D:href>` + third + `</D:href><D:invite-accepted/><D:share-access><D:read-write/></D:share-access><D:prop/></D:sharee></D:invite>`
	invite, err := strictParseXML([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	state := strictResourceSharingMutationInviteValue{invite: invite, present: true}
	statuses, err := strictResourceSharingMutationExpect(&harness.T{}, "valid initial", state, []strictResourceSharingMutationExpectation{
		{href: second, access: "read", initial: true},
		{href: third, access: "read-write", initial: true},
	})
	if err != nil || statuses[strictHrefPath(second)] != "invite-noresponse" || statuses[strictHrefPath(third)] != "invite-accepted" {
		t.Errorf("valid initial statuses = %v, err = %v", statuses, err)
	}
	if _, err := strictResourceSharingMutationExpect(&harness.T{}, "retained", state, []strictResourceSharingMutationExpectation{
		{href: second, access: "read", status: "invite-noresponse"},
		{href: third, access: "read-write", status: "invite-accepted"},
	}); err != nil {
		t.Errorf("valid retained statuses rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		xml  string
		want []strictResourceSharingMutationExpectation
	}{
		{name: "duplicate", xml: `<D:invite xmlns:D="DAV:"><D:sharee><D:href>` + second + `</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access></D:sharee><D:sharee><D:href>` + second + `</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access></D:sharee></D:invite>`, want: nil},
		{name: "no access remains", xml: `<D:invite xmlns:D="DAV:"><D:sharee><D:href>` + second + `</D:href><D:invite-noresponse/><D:share-access><D:no-access/></D:share-access></D:sharee></D:invite>`, want: nil},
		{name: "retained status mismatch", xml: valid, want: []strictResourceSharingMutationExpectation{{href: second, access: "read", status: "invite-accepted"}, {href: third, access: "read-write", status: "invite-accepted"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			node, err := strictParseXML([]byte(test.xml))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := strictResourceSharingMutationExpect(&harness.T{}, test.name, strictResourceSharingMutationInviteValue{invite: node, present: true}, test.want); err == nil {
				t.Errorf("invalid invite was accepted")
			}
		})
	}
	if _, err := strictResourceSharingMutationExpect(&harness.T{}, "omitted removal", strictResourceSharingMutationInviteValue{}, nil); err != nil {
		t.Errorf("omitted empty invite was rejected: %v", err)
	}
}

func TestStrictResourceSharingMutationRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingMutationCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
