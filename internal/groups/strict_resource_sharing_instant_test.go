package groups

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingInstantCaseID = "19l.3a-instant-sharing-access"

func runStrictResourceSharingInstantCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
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
		CurrentPrincipal: currentPrincipal, HasSecondUser: fake.secondUser,
	}
	runner := harness.New(harness.Options{
		Client: newClient("alice", "secret"), Client2: cl2,
		Features: features, Seed: 107, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInstantCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingInstantUnrelatedSetup(fake *strictResourceSharingEnforcementFake) {
	fake.invites["/calendars/alice/original"] = `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`
	fake.calendars["/calendars/bob/preexisting"] = "bob"
	fake.acls["/calendars/bob/preexisting"] = strictResourceSharingEnforcementACL("bob")
	fake.objects["/calendars/bob/preexisting/keep.ics"] = []byte("preexisting")
}

func TestStrictResourceSharingInstantCompliant(t *testing.T) {
	full := strictResourceSharingEnforcementWant(59, 1, 1, 2, 22, 25, 0, 1, 7)
	notified := strictResourceSharingEnforcementWant(63, 1, 1, 2, 25, 25, 0, 1, 8)
	accepted := "invite status invite-accepted; observed 0 owner and 0 sharee"
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		note   string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "accepted without notifications", fault: "default", detail: accepted, want: full},
		{name: "instant with noresponse status", fault: "instant-noresponse", detail: "invite status invite-noresponse; observed 0 owner and 0 sharee", want: full},
		{name: "folded calendar data", fault: "instant-folded", detail: accepted, want: full},
		{name: "write 200", fault: "instant-write-ok", detail: accepted, note: "immediate mount PUT returned HTTP 200", want: full},
		{name: "write 204", fault: "instant-write-no-content", detail: accepted, note: "immediate mount PUT returned HTTP 204", want: full},
		{name: "optional sharee notification", fault: "instant-notification", detail: "invite status invite-accepted; observed 0 owner and 1 sharee", want: notified},
		{name: "optional owner notification", fault: "instant-owner-notification", detail: "invite status invite-accepted; observed 1 owner and 0 sharee", want: notified},
		{name: "share resource URI omitted", fault: "instant-no-share-uri", detail: accepted, want: full},
		{name: "explicit not shared", fault: "explicit-not-shared", detail: accepted, note: "initial share-access is explicitly DAV:not-shared", want: full},
		{name: "initial invite omitted", fault: "invite-omitted", detail: accepted, note: "DAV:invite is omitted on the fresh unshared fixture", want: full},
		{name: "abstract protected share", fault: "abstract-protected", detail: accepted, want: full},
		{name: "unrelated state preserved", fault: "default", setup: strictResourceSharingInstantUnrelatedSetup, detail: accepted, want: full},
		{name: "notifications unadvertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.notifications = false }, detail: accepted, note: "notification observation is reduced", want: strictResourceSharingEnforcementWant(45, 1, 1, 2, 16, 17, 0, 1, 7)},
		{name: "ACL token unadvertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.aclFeature = false }, detail: accepted, want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInstantCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want, [5]int{})
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
			for _, scope := range []string{"without requiring emission or validating document semantics", "no accept/reply, read-only denial, owner-reflection, or per-instance property assertion was made"} {
				if !strings.Contains(result.Detail, scope) {
					t.Errorf("detail omitted scope %q: %s", scope, result.Detail)
				}
			}
		})
	}
}

func TestStrictResourceSharingInstantSkip(t *testing.T) {
	zero := strictResourceSharingEnforcementCounters{}
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "noresponse read unconfirmed", fault: "instant-noresponse-read-denied", detail: "immediate read access was not confirmable", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 14, 23, 0, 1, 5)},
		{name: "noresponse write unconfirmed", fault: "instant-noresponse-write-denied", detail: "immediate write access was not confirmable", want: strictResourceSharingEnforcementWant(54, 1, 1, 2, 19, 23, 0, 1, 7)},
		{name: "invitation without mount", fault: "instant-invitation", detail: "no instant mount was created", want: strictResourceSharingEnforcementWant(42, 1, 1, 1, 12, 22, 0, 1, 4)},
		{name: "token not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.token = false }, detail: "not advertised", want: zero},
		{name: "calendar home unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.calendarHome = false }, detail: "not advertised", want: zero},
		{name: "second user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client2 = false }, detail: "second user is unavailable", want: zero},
		{name: "current principal unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingEnforcementWant(5, 0, 0, 0, 0, 5, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingEnforcementWant(6, 0, 0, 0, 0, 6, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingEnforcementWant(20, 0, 1, 0, 4, 14, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingEnforcementWant(23, 1, 1, 0, 5, 14, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingEnforcementWant(24, 1, 1, 0, 5, 15, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingEnforcementWant(30, 1, 1, 1, 8, 15, 0, 0, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInstantCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingInstantFailures(t *testing.T) {
	initial := strictResourceSharingEnforcementWant(24, 1, 1, 0, 5, 15, 0, 0, 2)
	invite := strictResourceSharingEnforcementWant(40, 1, 1, 1, 11, 21, 0, 1, 4)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "want only DAV:not-shared", want: initial},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(31, 1, 1, 1, 9, 15, 0, 0, 4)},
		{name: "owner baseline changed by share", fault: "instant-owner-baseline-change", detail: "owner baseline preservation changed or returned different calendar data", want: strictResourceSharingEnforcementWant(43, 1, 1, 1, 13, 21, 0, 1, 5)},
		{name: "POST status", fault: "instant-post-status", detail: "instant sharing POST returned HTTP 200", want: strictResourceSharingEnforcementWant(39, 1, 1, 1, 11, 20, 0, 1, 4)},
		{name: "invite missing", fault: "instant-invite-missing", detail: "DAV:invite contains 0 sharees, want 1", want: invite},
		{name: "invite duplicate", fault: "instant-invite-duplicate", detail: "contains duplicate sharee", want: invite},
		{name: "invite wrong identity", fault: "instant-invite-wrong-identity", detail: "DAV:invite omits sharee", want: invite},
		{name: "invite wrong access", fault: "instant-invite-wrong-access", detail: "access = \"read\", want \"read-write\"", want: invite},
		{name: "invite invalid status", fault: "instant-invite-invalid-status", detail: "status \"invite-declined\"", want: invite},
		{name: "invite malformed statuses", fault: "instant-invite-malformed", detail: "multiple invitation statuses", want: invite},
		{name: "accepted mount missing", fault: "instant-no-mount", detail: "accepted instant share has no new calendar mount", want: strictResourceSharingEnforcementWant(42, 1, 1, 1, 12, 22, 0, 1, 4)},
		{name: "mount not calendar", fault: "instant-mount-not-calendar", detail: "is not a CALDAV calendar collection", want: strictResourceSharingEnforcementWant(45, 1, 1, 1, 13, 23, 0, 1, 5)},
		{name: "read denied", fault: "instant-read-denied", detail: "immediate mount GET: returned HTTP 403", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 14, 23, 0, 1, 5)},
		{name: "read mismatch", fault: "instant-read-mismatch", detail: "immediate mount GET: returned different calendar data", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 14, 23, 0, 1, 5)},
		{name: "mount ambiguous", fault: "instant-mount-ambiguous", detail: "found 2 new home members", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 14, 22, 0, 1, 6)},
		{name: "write denied", fault: "instant-write-denied", detail: "immediate mount PUT: returned HTTP 403", want: strictResourceSharingEnforcementWant(54, 1, 1, 2, 19, 23, 0, 1, 7)},
		{name: "write status", fault: "instant-write-status", detail: "immediate mount PUT: returned HTTP 202", want: strictResourceSharingEnforcementWant(54, 1, 1, 2, 19, 23, 0, 1, 7)},
		{name: "write mismatch", fault: "instant-write-mismatch", detail: "immediate write read-back: returned different calendar data", want: strictResourceSharingEnforcementWant(55, 1, 1, 2, 20, 23, 0, 1, 7)},
		{name: "write read denied", fault: "instant-write-read-denied", detail: "immediate write read-back: returned HTTP 403", want: strictResourceSharingEnforcementWant(55, 1, 1, 2, 20, 23, 0, 1, 7)},
		{name: "owner baseline changed by write", fault: "instant-write-owner-baseline-change", detail: "final owner baseline preservation changed or returned different calendar data", want: strictResourceSharingEnforcementWant(55, 1, 1, 2, 20, 23, 0, 1, 7)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInstantCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingInstantCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingEnforcementWant(74, 1, 1, 2, 23, 33, 0, 1, 13), residual: [5]int{2, 2, 1, 0, 1}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingEnforcementWant(74, 1, 1, 2, 26, 34, 0, 1, 9), residual: [5]int{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInstantCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingInstantResponseReferences(t *testing.T) {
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
			err := strictResourceSharingInstantResponse(&harness.T{}, &client.Response{Status: test.status, Body: []byte(test.body)})
			if test.valid && err != nil {
				t.Errorf("valid response rejected: %v", err)
			}
			if !test.valid && err == nil {
				t.Errorf("invalid response accepted")
			}
		})
	}
}

func TestStrictResourceSharingInstantDocumentReferences(t *testing.T) {
	fixture := &strictResourceSharingInstantFixture{base: &strictResourceSharingEnforcementFixture{
		token: "caldavtest-run-document",
		principals: []*strictResourceSharingEnforcementPrincipal{
			{principal: "/principals/alice/"},
			{principal: "/principals/bob/"},
		},
	}}
	body := strictResourceSharingInstantBody(fixture)
	root, err := strictParseXML(body)
	if err != nil {
		t.Fatal(err)
	}
	sharees := strictXMLChildren(root, davNamespace, "sharee")
	if root.Name.Space != davNamespace || root.Name.Local != "share-resource" || len(sharees) != 1 {
		t.Fatalf("root = {%s}%s sharees = %d", root.Name.Space, root.Name.Local, len(sharees))
	}
	hrefs := strictXMLHrefs(sharees[0])
	if len(hrefs) != 1 || hrefs[0] != "/principals/bob/" {
		t.Errorf("hrefs = %v, want second principal", hrefs)
	}
	access := strictXMLFirst(sharees[0], davNamespace, "share-access")
	if access == nil || len(access.Children) != 1 || access.Children[0].Name.Space != davNamespace || access.Children[0].Name.Local != "read-write" {
		t.Errorf("share-access = %v, want DAV:read-write", access)
	}
	for _, local := range []string{"displayname", "comment"} {
		node := strictXMLDescendant(sharees[0], davNamespace, local)
		if node == nil || !strings.Contains(strictXMLText(node), fixture.base.token+"-instant") {
			t.Errorf("%s lacks the fixture marker", local)
		}
	}
	for _, local := range []string{"invite-reply", "create-in", "invite-accepted", "invite-noresponse", "reply-url"} {
		if strictXMLDescendant(root, davNamespace, local) != nil {
			t.Errorf("out-of-scope %s element is present", local)
		}
	}
}

func TestStrictResourceSharingInstantProbeReferences(t *testing.T) {
	if err := strictResourceSharingInstantProbeFailure(&harness.T{}, false, "reference", "denied"); !errors.Is(err, errStrictResourceSharingInstantUnconfirmed) {
		t.Errorf("optional probe error = %v, want unconfirmed sentinel", err)
	}
	if err := strictResourceSharingInstantProbeFailure(&harness.T{}, true, "reference", "denied"); err == nil || errors.Is(err, errStrictResourceSharingInstantUnconfirmed) {
		t.Errorf("required probe error = %v, want targeted failure", err)
	}
}

func TestStrictResourceSharingInstantRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInstantCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
