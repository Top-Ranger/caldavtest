package groups

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingAcceptCaseID = "19l.6-accept-reply-owner-state"

func runStrictResourceSharingCase(t *testing.T, fake *strictResourceSharingEnforcementFake, caseID string) harness.Result {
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
		Features: features, Seed: 111, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{caseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictResourceSharingAcceptCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
	t.Helper()
	return runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptCaseID)
}

func strictResourceSharingAcceptWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes)
}

func TestStrictResourceSharingAcceptCompliant(t *testing.T) {
	full := strictResourceSharingAcceptWant(132, 2, 2, 2, 46, 62, 0, 4, 14)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", want: full, notes: []string{"owner-reply-emitted=true", "initial-invite-removed=true", "share-resource-uri-present=true"}},
		{name: "status 200", fault: "accept-status-200", want: full, notes: []string{"SHOULD: accept returned HTTP 200 instead of 201"}},
		{name: "status 204", fault: "accept-status-204", want: full, notes: []string{"SHOULD: accept returned HTTP 204 instead of 201"}},
		{name: "share URI absent", fault: "accept-share-uri-absent", want: full, notes: []string{"SHOULD: DAV:share-resource-uri is absent", "share-resource-uri-present=false"}},
		{name: "share URI URN", fault: "accept-share-uri-urn", want: full, notes: []string{"DAV:share-resource-uri = urn:uuid:"}},
		{name: "owner reply absent", fault: "accept-owner-reply-absent", want: strictResourceSharingAcceptWant(134, 2, 2, 2, 46, 66, 0, 4, 12), notes: []string{"SHOULD: owner share-reply-notification was not emitted", "owner-reply-emitted=false"}},
		{name: "owner comment omitted", fault: "accept-owner-comment-omitted", want: full},
		{name: "initial invite retained", fault: "accept-initial-invite-retained", want: strictResourceSharingAcceptWant(134, 2, 2, 2, 48, 62, 0, 4, 14), notes: []string{"SHOULD: server retained the initial invite notification", "initial-invite-removed=false"}},
		{name: "absolute path reply", fault: "accept-reply-absolute-path", want: full},
		{name: "absolute URL reply", fault: "accept-reply-absolute-url", want: full},
		{name: "Location query", fault: "accept-location-query", want: full, notes: []string{"?version=1"}},
		{name: "slug honored", fault: "accept-slug-honored", want: full, notes: []string{"Tech-meetups"}},
		{name: "owner media XML", fault: "accept-owner-media-xml", want: full, notes: []string{"actual Content-Type = application/xml"}},
		{name: "owner media absent", fault: "accept-owner-media-absent", want: full, notes: []string{"actual Content-Type = (absent)"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "owner notifications missing", fault: "accept-owner-notifications-missing", want: strictResourceSharingAcceptWant(108, 2, 2, 2, 34, 52, 0, 4, 12), notes: []string{"owner reply observation and cleanup are reduced", "SHOULD: owner share-reply-notification observation is unavailable"}},
		{name: "ACL unadvertised", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingAcceptWant(142, 2, 2, 2, 56, 62, 0, 4, 14)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingAcceptCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, "minimal completed accept", test.want, [5]int{})
			for _, note := range append(test.notes, "full completed accept", "accept status 201 is SHOULD", "owner share-reply-notification and initial-invite removal are SHOULD", "full and minimal requests cover optional slug/comment") {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingAcceptSkip(t *testing.T) {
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
		{name: "second principal missing", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingAcceptWant(9, 0, 0, 0, 1, 8, 0, 0, 0)},
		{name: "second home missing", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingAcceptWant(10, 0, 0, 0, 1, 9, 0, 0, 0)},
		{name: "notifications undiscoverable", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "draft defines no normative discovery property", want: strictResourceSharingAcceptWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingAcceptWant(20, 0, 1, 0, 4, 14, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingAcceptWant(23, 1, 1, 0, 5, 14, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingAcceptWant(24, 1, 1, 0, 5, 15, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingAcceptWant(30, 1, 1, 1, 8, 15, 0, 0, 4)},
		{name: "instant sharing", fault: "accept-instant", detail: "server uses instant sharing rather than the invitation process", want: strictResourceSharingAcceptWant(43, 1, 1, 1, 13, 22, 0, 1, 4)},
		{name: "preaccept mount", fault: "accept-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingAcceptWant(49, 1, 1, 1, 16, 23, 0, 1, 6)},
		{name: "cross origin reply", fault: "accept-reply-cross-origin", detail: "reply-url is outside the authenticated origin", want: strictResourceSharingAcceptWant(46, 1, 1, 1, 15, 22, 0, 1, 5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingAcceptCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingAcceptFailures(t *testing.T) {
	initial := strictResourceSharingAcceptWant(24, 1, 1, 0, 5, 15, 0, 0, 2)
	location := strictResourceSharingAcceptWant(55, 1, 1, 1, 19, 24, 0, 2, 7)
	ownerReply := strictResourceSharingAcceptWant(64, 1, 1, 1, 22, 30, 0, 2, 7)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "supported-privilege-set omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "initial share-access", want: initial},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed", want: strictResourceSharingAcceptWant(31, 1, 1, 1, 9, 15, 0, 0, 4)},
		{name: "addition wrong access", fault: "accept-addition-wrong-access", detail: "initial invite status/access = invite-noresponse/read-write", want: strictResourceSharingAcceptWant(44, 1, 1, 1, 14, 21, 0, 1, 5)},
		{name: "missing invitation", fault: "accept-missing-invite", detail: "invitation produced 0 added or changed notifications", want: strictResourceSharingAcceptWant(47, 1, 1, 1, 15, 24, 0, 1, 4)},
		{name: "invitation missing reply URL", fault: "accept-invite-missing-reply-url", detail: "new invite notification has no reply-url", want: strictResourceSharingAcceptWant(46, 1, 1, 1, 15, 22, 0, 1, 5)},
		{name: "accept non2xx", fault: "accept-non2xx", detail: "accept returned HTTP 500", want: strictResourceSharingAcceptWant(53, 1, 1, 1, 18, 24, 0, 2, 6)},
		{name: "missing Location", fault: "accept-missing-location", detail: "Location contains 0 values", want: location},
		{name: "multiple Location", fault: "accept-multiple-location", detail: "Location contains 2 values", want: location},
		{name: "relative Location", fault: "accept-relative-location", detail: "Location is not a full URL", want: location},
		{name: "cross origin Location", fault: "accept-cross-origin-location", detail: "cross-origin or invalid mount href", want: location},
		{name: "outside home Location", fault: "accept-outside-home-location", detail: "mount href is outside the sharee calendar home", want: location},
		{name: "mount missing", fault: "accept-mount-missing", detail: "did not identify exactly one new home member", want: strictResourceSharingAcceptWant(56, 1, 1, 1, 18, 27, 0, 2, 6)},
		{name: "mount ambiguous", fault: "accept-mount-ambiguous", detail: "did not identify exactly one new home member", want: strictResourceSharingAcceptWant(60, 1, 1, 1, 20, 27, 0, 2, 8)},
		{name: "Location mismatch", fault: "accept-location-mismatch", detail: "did not identify exactly one new home member", want: strictResourceSharingAcceptWant(58, 1, 1, 1, 19, 27, 0, 2, 7)},
		{name: "mount not calendar", fault: "accept-mount-not-calendar", detail: "accepted mount is not a CALDAV calendar collection", want: strictResourceSharingAcceptWant(57, 1, 1, 1, 19, 26, 0, 2, 7)},
		{name: "mount data mismatch", fault: "accept-mount-data-mismatch", detail: "accepted mount baseline object returned different calendar data", want: strictResourceSharingAcceptWant(58, 1, 1, 1, 20, 26, 0, 2, 7)},
		{name: "owner status retained", fault: "accept-owner-status-retained", detail: "owner invite status = \"invite-noresponse\"", want: strictResourceSharingAcceptWant(62, 1, 1, 1, 20, 30, 0, 2, 7)},
		{name: "owner access changed", fault: "accept-owner-access-changed", detail: "owner invite access = \"read-write\"", want: strictResourceSharingAcceptWant(62, 1, 1, 1, 20, 30, 0, 2, 7)},
		{name: "owner object changed", fault: "accept-owner-object-changed", detail: "owner object preservation changed", want: strictResourceSharingAcceptWant(61, 1, 1, 1, 21, 28, 0, 2, 7)},
		{name: "wrong share URI", fault: "accept-share-uri-wrong", detail: "does not identify the shared resource", want: strictResourceSharingAcceptWant(59, 1, 1, 1, 20, 27, 0, 2, 7)},
		{name: "multiple share URI hrefs", fault: "accept-share-uri-multiple", detail: "share-resource-uri must contain one nonempty DAV:href", want: strictResourceSharingAcceptWant(59, 1, 1, 1, 20, 27, 0, 2, 7)},
		{name: "direct share URI", fault: "accept-share-uri-direct", detail: "share-resource-uri must contain one nonempty DAV:href", want: strictResourceSharingAcceptWant(59, 1, 1, 1, 20, 27, 0, 2, 7)},
		{name: "unstable share URI", fault: "accept-share-uri-unstable", detail: "DAV:share-resource-uri changed from", want: strictResourceSharingAcceptWant(62, 1, 1, 1, 21, 29, 0, 2, 7)},
		{name: "malformed owner reply", fault: "accept-owner-reply-malformed", detail: "character data outside the XML root", want: ownerReply},
		{name: "owner reply missing sharee", fault: "accept-owner-reply-missing-sharee", detail: "owner reply contains 0 sharee elements", want: ownerReply},
		{name: "owner reply missing href", fault: "accept-owner-reply-missing-href", detail: "owner reply contains 0 resource hrefs", want: ownerReply},
		{name: "owner reply wrong sharee", fault: "accept-owner-reply-wrong-sharee", detail: "owner reply sharee = \"/principals/alice/\"", want: ownerReply},
		{name: "owner reply wrong status", fault: "accept-owner-reply-wrong-status", detail: "owner reply statuses = [invite-declined]", want: ownerReply},
		{name: "owner reply wrong href", fault: "accept-owner-reply-wrong-href", detail: "owner reply resource href = \"/calendars/alice/original\"", want: ownerReply},
		{name: "multiple owner replies", fault: "accept-owner-reply-multiple", detail: "owner reply produced 2 added or changed notifications", want: strictResourceSharingAcceptWant(69, 1, 1, 1, 26, 30, 0, 2, 8)},
		{name: "owner unrelated notification", fault: "accept-owner-unrelated-notification", detail: "owner reply changed unrelated notification", want: strictResourceSharingAcceptWant(65, 1, 1, 1, 23, 30, 0, 2, 7)},
		{name: "second unrelated notification", fault: "accept-second-unrelated-notification", detail: "changed or removed unrelated sharee notification", want: strictResourceSharingAcceptWant(66, 1, 1, 1, 23, 31, 0, 2, 7)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingAcceptCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingAcceptCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptWant(64, 1, 1, 1, 20, 31, 0, 2, 8), residual: [5]int{2, 1, 1, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptWant(67, 1, 1, 1, 23, 32, 0, 2, 7), residual: [5]int{}},
		{name: "mount cleanup refused", fault: "accept-mount-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptWant(66, 1, 1, 1, 22, 31, 0, 2, 8), residual: [5]int{1, 1, 1, 0, 0}},
		{name: "DELETE hides residual mount", fault: "accept-mount-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptWant(70, 1, 1, 1, 24, 33, 0, 2, 8), residual: [5]int{1, 1, 1, 0, 0}},
		{name: "notification cleanup refused", fault: "accept-notification-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptWant(67, 1, 1, 1, 23, 31, 0, 2, 8), residual: [5]int{0, 0, 0, 1, 0}},
		{name: "DELETE hides residual notification", fault: "accept-notification-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptWant(72, 1, 1, 1, 26, 33, 0, 2, 8), residual: [5]int{0, 0, 0, 1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingAcceptCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingAcceptWireReferences(t *testing.T) {
	fake := newStrictResourceSharingEnforcementFake("default")
	result := runStrictResourceSharingAcceptCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	requests := append([]strictResourceSharingAcceptRequest(nil), fake.acceptRequests...)
	fake.mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("accept requests = %d, want full and minimal", len(requests))
	}
	for _, request := range requests {
		if request.contentType != "application/davsharing+xml; charset=utf-8" || !strings.HasSuffix(request.target, "?invite-reply") {
			t.Errorf("%s target/media = %q / %q", request.profile, request.target, request.contentType)
		}
		root, err := strictParseXML(request.body)
		if err != nil {
			t.Fatal(err)
		}
		if root.Name.Space != davNamespace || root.Name.Local != "invite-reply" || len(strictXMLChildren(root, davNamespace, "invite-accepted")) != 1 || strictXMLFirst(root, davNamespace, "invite-declined") != nil {
			t.Errorf("%s invalid invite-reply root/action", request.profile)
		}
		createIn := strictXMLFirst(root, davNamespace, "create-in")
		hrefs := strictXMLChildren(createIn, davNamespace, "href")
		if len(hrefs) != 1 {
			t.Fatalf("%s create-in hrefs = %d", request.profile, len(hrefs))
		}
		value := strictXMLText(hrefs[0])
		slug := strictXMLFirst(root, davNamespace, "slug")
		comment := strictXMLFirst(root, davNamespace, "comment")
		if request.profile == "full" {
			parsed, err := url.Parse(value)
			if err != nil || !parsed.IsAbs() || slug == nil || strictXMLText(slug) != "Tech meetups" || comment == nil || !strings.HasSuffix(strictXMLText(comment), "-full comment") {
				t.Errorf("full create-in/slug/comment = %q / %v / %v", value, slug, comment)
			}
		} else if request.profile == "minimal" {
			if value != "/calendars/bob" || slug != nil || comment != nil {
				t.Errorf("minimal create-in/slug/comment = %q / %v / %v", value, slug, comment)
			}
		} else {
			t.Errorf("unexpected profile %q", request.profile)
		}
	}
}

func TestStrictResourceSharingAcceptDocumentReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		base   string
		reply  string
		want   string
		unsafe bool
	}{
		{name: "query relative", base: "/notifications/bob/invite.xml", reply: "?invite-reply", want: "http://example.test/notifications/bob/invite.xml?invite-reply"},
		{name: "absolute path", base: "/notifications/bob/invite.xml", reply: "/reply", want: "http://example.test/reply"},
		{name: "absolute URL", base: "/notifications/bob/invite.xml", reply: "http://example.test/reply?x=1", want: "http://example.test/reply?x=1"},
		{name: "cross origin", base: "/notifications/bob/invite.xml", reply: "http://other.test/reply", unsafe: true},
		{name: "fragment", base: "/notifications/bob/invite.xml", reply: "?invite-reply#fragment", unsafe: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := strictResourceSharingAcceptReplyURL(cl, test.base, test.reply)
			if test.unsafe {
				var unsafe *strictResourceSharingAcceptUnsafeURL
				if !errors.As(err, &unsafe) {
					t.Fatalf("error = %v, want unsafe URL", err)
				}
				return
			}
			if err != nil || got != test.want {
				t.Errorf("resolved = %q, err = %v, want %q", got, err, test.want)
			}
		})
	}
	fixture := &strictResourceSharingAcceptFixture{base: &strictResourceSharingEnforcementFixture{calendar: "/calendars/alice/shared", principals: []*strictResourceSharingEnforcementPrincipal{{principal: "/principals/alice/"}, {principal: "/principals/bob/"}}}, replyComment: "Thanks"}
	valid := `<D:notification xmlns:D="DAV:"><D:share-reply-notification><D:sharee><D:href>/principals/bob/</D:href><D:invite-accepted/></D:sharee><D:href>http://example.test/calendars/alice/shared</D:href><D:comment>Thanks</D:comment></D:share-reply-notification></D:notification>`
	if err := strictResourceSharingAcceptOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(valid)}); err != nil {
		t.Errorf("valid owner reply rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "declined", body: strings.Replace(valid, "invite-accepted", "invite-declined", 1)},
		{name: "wrong sharee", body: strings.Replace(valid, "/principals/bob/", "/principals/alice/", 1)},
		{name: "wrong resource", body: strings.Replace(valid, "http://example.test/calendars/alice/shared", "/calendars/alice/original", 1)},
		{name: "wrong comment", body: strings.Replace(valid, "Thanks", "Wrong", 1)},
		{name: "missing sharee", body: `<D:notification xmlns:D="DAV:"><D:share-reply-notification><D:href>/calendars/alice/shared</D:href></D:share-reply-notification></D:notification>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := strictResourceSharingAcceptOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(test.body)}); err == nil {
				t.Errorf("invalid owner reply accepted")
			}
		})
	}
	t.Run("absolute Location with query", func(t *testing.T) {
		harnessT := &harness.T{Client2: cl}
		locationFixture := &strictResourceSharingAcceptFixture{base: &strictResourceSharingEnforcementFixture{principals: []*strictResourceSharingEnforcementPrincipal{{}, {home: "/calendars/bob"}}}, profile: strictResourceSharingAcceptProfile{name: "reference"}}
		response := &client.Response{Status: http.StatusCreated, Headers: http.Header{"Location": []string{"http://example.test/calendars/bob/mount?version=1"}}}
		location, err := strictResourceSharingAcceptLocation(harnessT, locationFixture, response)
		if err != nil || location != "http://example.test/calendars/bob/mount?version=1" {
			t.Errorf("Location = %q, err = %v", location, err)
		}
	})
}

func TestStrictResourceSharingAcceptRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingAcceptCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
