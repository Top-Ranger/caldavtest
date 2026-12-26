package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingInviteCaseID = "19l.5-invitation-update-notifications"

func runStrictResourceSharingInviteCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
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
		Features: features, Seed: 110, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInviteCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingInviteWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes)
}

func strictResourceSharingInviteUnrelatedSetup(fake *strictResourceSharingEnforcementFake) {
	strictResourceSharingInvalidUnrelatedSetup(fake)
	collection := strictResourceSharingEnforcementNotifications("bob")
	path := collection + "/preexisting.xml"
	notification := strictResourceSharingEnforcementNotification{body: `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-01-01T00:00:00Z</D:dtstamp><D:comment>Preexisting bob</D:comment></D:notification>`, property: `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="low"/></CS:notificationtype>`}
	fake.notificationsByUser[collection][path] = notification
	fake.originalNotifications[path] = notification.body + "\x00" + notification.property
}

func TestStrictResourceSharingInviteCompliant(t *testing.T) {
	full := strictResourceSharingInviteWant(67, 1, 1, 1, 27, 27, 0, 3, 7)
	coalesced := strictResourceSharingInviteWant(60, 1, 1, 1, 22, 27, 0, 3, 5)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", want: full, notes: []string{"actual Content-Type = application/davnotification+xml", "accepted-update-observed=false"}},
		{name: "coalesced update", fault: "invite-coalesce-update", want: coalesced},
		{name: "coalesced replacement", fault: "invite-coalesce-replace", want: coalesced},
		{name: "accepted observed without reply", fault: "invite-accepted-observed", want: full, notes: []string{"independently observed invite-accepted before update", "modification notification status=invite-accepted access=read-write reply-url-present=false", "accepted-update-observed=true"}},
		{name: "alternate media type", fault: "invite-media-xml", want: full, notes: []string{"actual Content-Type = application/xml"}},
		{name: "absent media type", fault: "invite-media-absent", want: full, notes: []string{"actual Content-Type = (absent)"}},
		{name: "share resource URI spelling", fault: "invite-uri-share-resource", want: full, notes: []string{"elements share-resource-uri"}},
		{name: "URN resource identifier", fault: "invite-uri-urn", want: full, notes: []string{"stable resource identifier opaque:urn:uuid:"}},
		{name: "direct resource identifier", fault: "invite-uri-direct", want: full},
		{name: "consistent both URI spellings", fault: "invite-uri-both", want: full, notes: []string{"elements share-resource-uri,sharer-resource-uri"}},
		{name: "optional prop and comment absent", fault: "invite-no-optional", want: full, notes: []string{"SHOULD: invite notification does not expose DAV:resourcetype"}},
		{name: "prop without resourcetype", fault: "invite-prop-no-resourcetype", want: full, notes: []string{"SHOULD: invite notification does not expose DAV:resourcetype"}},
		{name: "owner notifications unadvertised", fault: "invite-owner-notifications-missing", want: strictResourceSharingInviteWant(62, 1, 1, 1, 25, 24, 0, 3, 7), notes: []string{"owner notification observation and cleanup are reduced"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "initial invite omitted", fault: "invite-omitted", want: full},
		{name: "abstract protected share", fault: "abstract-protected", want: full},
		{name: "ACL token unadvertised", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state preserved", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingInviteWant(73, 1, 1, 1, 33, 27, 0, 3, 7)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInviteCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, "completed addition/modification/revocation notifications", test.want, [5]int{})
			for _, note := range append(test.notes, "coalescing is SHOULD rather than MUST", "no accept or invite-reply request is sent", "either spelling or consistent both are accepted") {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingInviteSkip(t *testing.T) {
	zero := strictResourceSharingEnforcementCounters{}
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "token not advertised", setup: func(f *strictResourceSharingEnforcementFake) { f.token = false }, detail: "not advertised", want: zero},
		{name: "calendar home unavailable", setup: func(f *strictResourceSharingEnforcementFake) { f.calendarHome = false }, detail: "not advertised", want: zero},
		{name: "second user not advertised", setup: func(f *strictResourceSharingEnforcementFake) { f.secondUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", setup: func(f *strictResourceSharingEnforcementFake) { f.client2 = false }, detail: "second user is unavailable", want: zero},
		{name: "current principal unavailable", setup: func(f *strictResourceSharingEnforcementFake) { f.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingInviteWant(9, 0, 0, 0, 1, 8, 0, 0, 0)},
		{name: "second home missing", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingInviteWant(10, 0, 0, 0, 1, 9, 0, 0, 0)},
		{name: "notifications undiscoverable", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "draft defines no normative discovery property", want: strictResourceSharingInviteWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingInviteWant(20, 0, 1, 0, 4, 14, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingInviteWant(23, 1, 1, 0, 5, 14, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingInviteWant(24, 1, 1, 0, 5, 15, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingInviteWant(30, 1, 1, 1, 8, 15, 0, 0, 4)},
		{name: "instant sharing", fault: "invite-instant", detail: "server uses instant sharing rather than the invitation process", want: strictResourceSharingInviteWant(47, 1, 1, 1, 15, 24, 0, 1, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInviteCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingInviteFailures(t *testing.T) {
	initial := strictResourceSharingInviteWant(24, 1, 1, 0, 5, 15, 0, 0, 2)
	additionDocument := strictResourceSharingInviteWant(46, 1, 1, 1, 15, 22, 0, 1, 5)
	updateDocument := strictResourceSharingInviteWant(56, 1, 1, 1, 20, 25, 0, 2, 6)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "supported-privilege-set omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "initial share-access", want: initial},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed", want: strictResourceSharingInviteWant(31, 1, 1, 1, 9, 15, 0, 0, 4)},
		{name: "addition wrong owner access", fault: "invite-addition-wrong-access", detail: "addition access", want: strictResourceSharingInviteWant(44, 1, 1, 1, 14, 21, 0, 1, 5)},
		{name: "missing addition notification", fault: "invite-missing-addition", detail: "addition produced 0 added or changed notifications", want: strictResourceSharingInviteWant(47, 1, 1, 1, 15, 24, 0, 1, 4)},
		{name: "wrong principal", fault: "invite-wrong-principal", detail: "invite notification principal", want: additionDocument},
		{name: "missing principal", fault: "invite-missing-principal", detail: "contains 0 principals", want: additionDocument},
		{name: "wrong resource", fault: "invite-wrong-resource", detail: "does not identify the shared resource", want: additionDocument},
		{name: "missing resource", fault: "invite-missing-resource", detail: "has no DAV:sharer-resource-uri or DAV:share-resource-uri", want: additionDocument},
		{name: "conflicting resource spellings", fault: "invite-uri-conflict", detail: "does not identify the shared resource", want: additionDocument},
		{name: "multiple statuses", fault: "invite-multiple-status", detail: "invite notification statuses", want: additionDocument},
		{name: "wrong addition status", fault: "invite-wrong-status-addition", detail: "invite notification status", want: additionDocument},
		{name: "unknown access", fault: "invite-unknown-access", detail: "invite notification access = {DAV:}write", want: additionDocument},
		{name: "malformed document", fault: "invite-malformed-document", detail: "character data outside the XML root", want: additionDocument},
		{name: "addition reply URL missing", fault: "invite-addition-reply-missing", detail: "new invite notification has no reply-url", want: additionDocument},
		{name: "unrelated notification changed", fault: "invite-unrelated-notification", detail: "changed unrelated notification", want: strictResourceSharingInviteWant(47, 1, 1, 1, 16, 22, 0, 1, 5)},
		{name: "missing update notification", fault: "invite-missing-update", detail: "modification produced 0 added or changed notifications", want: strictResourceSharingInviteWant(59, 1, 1, 1, 22, 27, 0, 2, 5)},
		{name: "owner update status changed", fault: "invite-update-owner-status", detail: "modification changed status", want: strictResourceSharingInviteWant(53, 1, 1, 1, 18, 24, 0, 2, 6)},
		{name: "owner update access changed", fault: "invite-update-owner-access", detail: "modification access", want: strictResourceSharingInviteWant(53, 1, 1, 1, 18, 24, 0, 2, 6)},
		{name: "wrong update status", fault: "invite-wrong-status-update", detail: "invite notification status", want: updateDocument},
		{name: "wrong update access", fault: "invite-wrong-access-update", detail: "invite notification access", want: updateDocument},
		{name: "unstable resource identifier", fault: "invite-uri-unstable", detail: "resource identifier changed", want: updateDocument},
		{name: "accepted reply URL present", fault: "invite-accepted-reply-url", detail: "status invite-accepted and access read-write contains forbidden reply-url", want: updateDocument},
		{name: "missing revocation notification", fault: "invite-missing-revocation", detail: "revocation produced 0 added or changed notifications", want: strictResourceSharingInviteWant(71, 1, 1, 1, 30, 29, 0, 3, 6)},
		{name: "revoked sharee remains", fault: "invite-revocation-retains", detail: "revocation DAV:invite contains 1 sharees, want 0", want: strictResourceSharingInviteWant(62, 1, 1, 1, 23, 26, 0, 3, 7)},
		{name: "revocation reply URL present", fault: "invite-revocation-reply-url", detail: "status invite-noresponse and access no-access contains forbidden reply-url", want: strictResourceSharingInviteWant(66, 1, 1, 1, 26, 27, 0, 3, 7)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInviteCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingInviteCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingInviteWant(65, 1, 1, 1, 25, 27, 0, 3, 7), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingInviteWant(68, 1, 1, 1, 27, 28, 0, 3, 7), residual: [5]int{}},
		{name: "notification cleanup refused", fault: "invite-cleanup-notification-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingInviteWant(73, 1, 1, 1, 30, 27, 0, 3, 10), residual: [5]int{0, 0, 0, 3, 0}},
		{name: "DELETE hides residual notification", fault: "invite-cleanup-notification-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingInviteWant(85, 1, 1, 1, 36, 33, 0, 3, 10), residual: [5]int{0, 0, 0, 3, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInviteCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingInviteDocumentReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	calendar := "/calendars/alice/caldavtest-document-strict-resource-sharing-invite-notifications"
	for _, test := range []struct {
		name         string
		fault        string
		stage        string
		status       string
		access       string
		addition     bool
		wantErr      string
		wantElements int
	}{
		{name: "new noresponse invitation", stage: "addition", status: "invite-noresponse", access: "read", addition: true, wantElements: 1},
		{name: "accepted update", stage: "modification", status: "invite-accepted", access: "read-write", wantElements: 1},
		{name: "no access revocation", stage: "revocation", status: "invite-noresponse", access: "no-access", wantElements: 1},
		{name: "consistent URI spellings", fault: "invite-uri-both", stage: "addition", status: "invite-noresponse", access: "read", addition: true, wantElements: 2},
		{name: "new invitation without reply URL", fault: "invite-addition-reply-missing", stage: "addition", status: "invite-noresponse", access: "read", addition: true, wantErr: "new invite notification has no reply-url"},
		{name: "accepted update with reply URL", fault: "invite-accepted-reply-url", stage: "modification", status: "invite-accepted", access: "read-write", wantErr: "contains forbidden reply-url"},
		{name: "conflicting resource identifiers", fault: "invite-uri-conflict", stage: "addition", status: "invite-noresponse", access: "read", addition: true, wantErr: "does not identify the shared resource"},
		{name: "malformed XML", fault: "invite-malformed-document", stage: "addition", status: "invite-noresponse", access: "read", addition: true, wantErr: "character data outside the XML root"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			fake.fixtureToken = "caldavtest-document-" + test.stage
			value := strictResourceSharingInviteValue{body: []byte(fake.inviteNotificationBody(calendar, test.stage, test.status, test.access))}
			document, err := strictResourceSharingInviteParseDocument(cl, calendar, "/principals/alice/", value, test.status, test.access, test.addition)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if document.status != test.status || document.access != test.access || document.resourceURI == "" || len(document.elements) != test.wantElements {
				t.Errorf("document = %+v", document)
			}
			if test.addition && document.replyURL == "" {
				t.Errorf("new invitation has no reply-url")
			}
			if test.status != "invite-noresponse" && document.replyURL != "" {
				t.Errorf("non-noresponse invitation contains reply-url")
			}
		})
	}
	fixture := &strictResourceSharingInviteFixture{base: &strictResourceSharingEnforcementFixture{token: "caldavtest-document", principals: []*strictResourceSharingEnforcementPrincipal{{principal: "/principals/alice/"}, {principal: "/principals/bob/"}}}}
	for _, stage := range []struct {
		name   string
		access string
	}{{"addition", "read"}, {"modification", "read-write"}, {"revocation", "no-access"}} {
		root, err := strictParseXML(strictResourceSharingInviteBody(fixture, stage.name, stage.access))
		if err != nil {
			t.Fatal(err)
		}
		for _, local := range []string{"invite-reply", "create-in", "reply-url"} {
			if strictXMLDescendant(root, davNamespace, local) != nil {
				t.Errorf("%s request contains out-of-scope %s", stage.name, local)
			}
		}
	}
}

func TestStrictResourceSharingInviteRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInviteCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
