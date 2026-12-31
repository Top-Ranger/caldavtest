package groups

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingDeclineCaseID = "19l.7-decline-silent-invitation-delete"

func strictResourceSharingDeclineWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes)
}

func TestStrictResourceSharingDeclineCompliant(t *testing.T) {
	full := strictResourceSharingDeclineWant(187, 3, 3, 3, 62, 93, 0, 5, 18)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", fault: "default", want: full},
		{name: "full status 200", fault: "decline-full-status-200", want: full},
		{name: "full status 202", fault: "decline-full-status-202", want: full, notes: []string{"SHOULD: decline returned HTTP 202 instead of 200 or 204"}},
		{name: "minimal status 204", fault: "decline-minimal-status-204", want: full},
		{name: "owner reply absent", fault: "decline-full-owner-reply-absent", want: strictResourceSharingDeclineWant(184, 3, 3, 3, 60, 93, 0, 5, 17), notes: []string{"SHOULD: owner share-reply-notification was not emitted"}},
		{name: "invite retained", fault: "decline-full-invite-retained", want: strictResourceSharingDeclineWant(188, 3, 3, 3, 63, 93, 0, 5, 18), notes: []string{"SHOULD: server retained the initial invite notification after decline"}},
		{name: "owner comment omitted", fault: "decline-full-owner-comment-omitted", want: full},
		{name: "owner media XML", fault: "decline-full-owner-media-xml", want: full, notes: []string{"actual Content-Type = application/xml"}},
		{name: "owner media absent", fault: "decline-full-owner-media-absent", want: full, notes: []string{"actual Content-Type = (absent)"}},
		{name: "Location not followed", fault: "decline-full-location", want: full, notes: []string{"with 1 Location values; no Location target is followed"}},
		{name: "delete status 200", fault: "delete-silent-status-200", want: full, notes: []string{"silent invite DELETE returned HTTP 200"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingDeclineWant(202, 3, 3, 3, 77, 93, 0, 5, 18)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeclineCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, "delete-silent completed success=false", test.want, [5]int{})
			for _, note := range append(test.notes, "decline success SHOULD be 200 or 204", "silent DELETE removed the initial invite notification", "invite-noreply") {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingDeclineSkip(t *testing.T) {
	zero := strictResourceSharingEnforcementCounters{}
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "token not advertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.token = false }, detail: "not advertised", want: zero},
		{name: "calendar home unavailable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.calendarHome = false }, detail: "not advertised", want: zero},
		{name: "second user not advertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.client2 = false }, detail: "second user is unavailable", want: zero},
		{name: "current principal unavailable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingDeclineWant(9, 0, 0, 0, 1, 8, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingDeclineWant(10, 0, 0, 0, 1, 9, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "draft defines no normative discovery property", want: strictResourceSharingDeclineWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingDeclineWant(20, 0, 1, 0, 4, 14, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingDeclineWant(23, 1, 1, 0, 5, 14, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingDeclineWant(24, 1, 1, 0, 5, 15, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingDeclineWant(30, 1, 1, 1, 8, 15, 0, 0, 4)},
		{name: "instant sharing", fault: "accept-instant", detail: "server uses instant sharing rather than the invitation process", want: strictResourceSharingDeclineWant(43, 1, 1, 1, 13, 22, 0, 1, 4)},
		{name: "preaccept mount", fault: "accept-preaccept-mount", detail: "a sharee home member already exists before reply", want: strictResourceSharingDeclineWant(49, 1, 1, 1, 16, 23, 0, 1, 6)},
		{name: "cross origin reply", fault: "accept-reply-cross-origin", detail: "reply-url is outside the authenticated origin", want: strictResourceSharingDeclineWant(46, 1, 1, 1, 15, 22, 0, 1, 5)},
		{name: "owner notifications missing", fault: "accept-owner-notifications-missing", detail: "silent deletion MUST NOT notify the owner", want: strictResourceSharingDeclineWant(146, 3, 3, 3, 43, 74, 0, 5, 15)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeclineCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingDeclineFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "decline status 500", fault: "decline-full-status-500", detail: "decline returned HTTP 500, want successful decline", want: strictResourceSharingDeclineWant(61, 1, 1, 1, 20, 31, 0, 2, 5)},
		{name: "decline creates mount", fault: "decline-full-mount", detail: "created owner/sharee mounts", want: strictResourceSharingDeclineWant(65, 1, 1, 1, 22, 31, 0, 2, 7)},
		{name: "decline owner status retained", fault: "decline-full-owner-status-retained", detail: "want invite-declined/read", want: strictResourceSharingDeclineWant(65, 1, 1, 1, 21, 33, 0, 2, 6)},
		{name: "malformed owner reply", fault: "decline-full-owner-reply-malformed", detail: "character data outside the XML root", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "owner reply wrong status", fault: "decline-full-owner-reply-wrong-status", detail: "owner reply statuses = [invite-accepted]", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "owner reply wrong sharee", fault: "decline-full-owner-reply-wrong-sharee", detail: "owner reply sharee = \"/principals/alice/\"", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "owner reply wrong href", fault: "decline-full-owner-reply-wrong-href", detail: "does not identify the shared resource", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "owner reply wrong comment", fault: "decline-full-owner-reply-wrong-comment", detail: "owner reply comment = \"Wrong comment\"", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "multiple owner replies", fault: "decline-full-owner-reply-multiple", detail: "owner reply produced 2 added or changed notifications", want: strictResourceSharingDeclineWant(68, 1, 1, 1, 25, 31, 0, 2, 7)},
		{name: "decline object changed", fault: "decline-full-object-change", detail: "owner object preservation changed or returned different calendar data", want: strictResourceSharingDeclineWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "decline sharee notification", fault: "decline-full-second-notification", detail: "sharee notifications added unexpected notification", want: strictResourceSharingDeclineWant(66, 1, 1, 1, 23, 31, 0, 2, 7)},
		{name: "decline unrelated notification", fault: "decline-full-preexisting-notification", detail: "owner reply changed unrelated notification", want: strictResourceSharingDeclineWant(64, 1, 1, 1, 22, 31, 0, 2, 6)},
		{name: "delete status 500", fault: "delete-silent-status-500", detail: "silent invite DELETE returned HTTP 500, want successful removal", want: strictResourceSharingDeclineWant(187, 3, 3, 3, 62, 93, 0, 5, 18)},
		{name: "delete hidden residual", fault: "delete-silent-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingDeclineWant(189, 3, 3, 3, 63, 94, 0, 5, 18)},
		{name: "delete notifies owner", fault: "delete-silent-owner-reply", detail: "owner notifications added unexpected notification", want: strictResourceSharingDeclineWant(190, 3, 3, 3, 64, 93, 0, 5, 19)},
		{name: "delete changes owner status", fault: "delete-silent-owner-status-declined", detail: "want retained invite-noresponse/read", want: strictResourceSharingDeclineWant(187, 3, 3, 3, 62, 93, 0, 5, 18)},
		{name: "delete emits typo status", fault: "delete-silent-owner-status-noreply", detail: "has no recognized invitation status", want: strictResourceSharingDeclineWant(182, 3, 3, 3, 59, 91, 0, 5, 18)},
		{name: "delete creates mount", fault: "delete-silent-mount", detail: "created owner/sharee mounts", want: strictResourceSharingDeclineWant(189, 3, 3, 3, 63, 93, 0, 5, 19)},
		{name: "delete changes object", fault: "delete-silent-object-change", detail: "owner object preservation changed or returned different calendar data", want: strictResourceSharingDeclineWant(187, 3, 3, 3, 62, 93, 0, 5, 18)},
		{name: "delete adds sharee notification", fault: "delete-silent-second-notification", detail: "sharee notifications added unexpected notification", want: strictResourceSharingDeclineWant(190, 3, 3, 3, 64, 93, 0, 5, 19)},
		{name: "delete changes unrelated notification", fault: "delete-silent-preexisting-notification", detail: "owner notifications changed preexisting notification", want: strictResourceSharingDeclineWant(187, 3, 3, 3, 62, 93, 0, 5, 18)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeclineCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingDeclineCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingDeclineWant(61, 1, 1, 1, 19, 31, 0, 2, 6), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingDeclineWant(64, 1, 1, 1, 21, 32, 0, 2, 6), residual: [5]int{}},
		{name: "full notification cleanup refused", fault: "decline-full-notification-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingDeclineWant(64, 1, 1, 1, 21, 31, 0, 2, 7), residual: [5]int{0, 0, 0, 1, 0}},
		{name: "DELETE hides full notification", fault: "decline-full-notification-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingDeclineWant(69, 1, 1, 1, 24, 33, 0, 2, 7), residual: [5]int{0, 0, 0, 1, 0}},
		{name: "minimal notification cleanup refused", fault: "decline-minimal-notification-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingDeclineWant(127, 2, 2, 2, 42, 62, 0, 4, 13), residual: [5]int{0, 0, 0, 1, 0}},
		{name: "DELETE hides minimal notification", fault: "decline-minimal-notification-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingDeclineWant(132, 2, 2, 2, 45, 64, 0, 4, 13), residual: [5]int{0, 0, 0, 1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeclineCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingDeclineWireReferences(t *testing.T) {
	fake := newStrictResourceSharingEnforcementFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeclineCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	requests := append([]strictResourceSharingDeclineRequest(nil), fake.declineRequests...)
	fake.mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("decline/delete requests = %d, want three", len(requests))
	}
	for index, profile := range []string{"decline-full", "decline-minimal"} {
		request := requests[index]
		if request.profile != profile || request.method != http.MethodPost || !strings.HasPrefix(request.target, "/notifications/bob/") || !strings.HasSuffix(request.target, "?invite-reply") || request.contentType != "application/davsharing+xml; charset=utf-8" {
			t.Errorf("%s request = %+v", profile, request)
			continue
		}
		root, err := strictParseXML(request.body)
		if err != nil {
			t.Errorf("%s body: %v", profile, err)
			continue
		}
		if root.Name.Space != davNamespace || root.Name.Local != "invite-reply" || len(strictXMLChildren(root, davNamespace, "invite-declined")) != 1 || strictXMLFirst(root, davNamespace, "invite-accepted") != nil || strictXMLFirst(root, davNamespace, "create-in") != nil || strictXMLFirst(root, davNamespace, "slug") != nil {
			t.Errorf("%s has invalid decline root/action", profile)
		}
		comments := strictXMLChildren(root, davNamespace, "comment")
		if profile == "decline-full" {
			if len(comments) != 1 || !strings.HasSuffix(strictXMLText(comments[0]), "-decline-full comment") {
				t.Errorf("full decline comments = %v", comments)
			}
		} else if len(comments) != 0 {
			t.Errorf("minimal decline contains %d comments", len(comments))
		}
	}
	deleteRequest := requests[2]
	if deleteRequest.profile != "delete-silent" || deleteRequest.method != http.MethodDelete || !strings.HasSuffix(deleteRequest.target, "-delete-silent-invite.xml") || len(deleteRequest.body) != 0 {
		t.Errorf("silent DELETE request = %+v", deleteRequest)
	}
}

func TestStrictResourceSharingDeclineDocumentReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "bob", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	base := &strictResourceSharingEnforcementFixture{calendar: "/calendars/alice/shared", principals: []*strictResourceSharingEnforcementPrincipal{{principal: "/principals/alice/"}, {principal: "/principals/bob/", cl: cl}}}
	invite := &strictResourceSharingInviteFixture{base: base, resourceURI: "original:/calendars/alice/shared"}
	fixture := &strictResourceSharingDeclineFixture{accept: &strictResourceSharingAcceptFixture{base: base, invite: invite, replyComment: "Thanks"}}
	valid := `<D:notification xmlns:D="DAV:"><D:share-reply-notification><D:sharee><D:href>/principals/bob/</D:href><D:invite-declined/></D:sharee><D:href>/calendars/alice/shared</D:href><D:comment>Thanks</D:comment></D:share-reply-notification></D:notification>`
	if err := strictResourceSharingDeclineOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(valid)}); err != nil {
		t.Errorf("valid decline reply rejected: %v", err)
	}
	absolute := strings.Replace(valid, "/calendars/alice/shared</D:href><D:comment>", "http://example.test/calendars/alice/shared</D:href><D:comment>", 1)
	if err := strictResourceSharingDeclineOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(absolute)}); err != nil {
		t.Errorf("absolute decline resource rejected: %v", err)
	}
	omitted := strings.Replace(valid, "<D:comment>Thanks</D:comment>", "", 1)
	if err := strictResourceSharingDeclineOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(omitted)}); err != nil {
		t.Errorf("optional omitted comment rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "accepted", body: strings.Replace(valid, "invite-declined", "invite-accepted", 1)},
		{name: "wrong sharee", body: strings.Replace(valid, "/principals/bob/", "/principals/alice/", 1)},
		{name: "wrong resource", body: strings.Replace(valid, "/calendars/alice/shared", "/calendars/alice/original", 1)},
		{name: "wrong comment", body: strings.Replace(valid, "Thanks", "Wrong", 1)},
		{name: "missing sharee", body: `<D:notification xmlns:D="DAV:"><D:share-reply-notification><D:href>/calendars/alice/shared</D:href></D:share-reply-notification></D:notification>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := strictResourceSharingDeclineOwnerReplyDocument(fixture, strictResourceSharingInviteValue{body: []byte(test.body)}); err == nil {
				t.Errorf("invalid decline reply accepted")
			}
		})
	}
	if strictResourceSharingAcceptInvalidCanonicalInviteStatus(`"invite-noreply"`) != strictResourceSharingAcceptInvalidCanonicalInviteStatus(`"invite-noresponse"`) {
		t.Errorf("typo status was not normalized for home comparison")
	}
}

func TestStrictResourceSharingDeclineProfileReferences(t *testing.T) {
	seen := map[string]bool{}
	modes := map[string]int{}
	for _, profile := range strictResourceSharingDeclineProfiles {
		if seen[profile.name] {
			t.Errorf("duplicate profile %q", profile.name)
		}
		seen[profile.name] = true
		modes[profile.mode]++
	}
	if len(seen) != 3 || modes["decline"] != 2 || modes["delete"] != 1 {
		t.Errorf("profiles = %d modes = %v", len(seen), modes)
	}
}

func TestStrictResourceSharingDeclineRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingDeclineCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
