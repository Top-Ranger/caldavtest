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

const strictResourceSharingAcceptInvalidCaseID = "19l.6a-invalid-accept-replies"

func strictResourceSharingAcceptInvalidWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes)
}

func TestStrictResourceSharingAcceptInvalidCompliant(t *testing.T) {
	full := strictResourceSharingAcceptInvalidWant(741, 12, 12, 12, 243, 376, 0, 24, 62)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
		final string
	}{
		{name: "default", fault: "default", want: full},
		{name: "control status 200", fault: "invalid-control-status-200", want: full, notes: []string{"SHOULD: successful accept returned HTTP 200 instead of 201"}},
		{name: "control invite retained", fault: "invalid-control-invite-retained", want: strictResourceSharingAcceptInvalidWant(742, 12, 12, 12, 244, 376, 0, 24, 62)},
		{name: "control owner reply absent", fault: "invalid-control-owner-reply-absent", want: strictResourceSharingAcceptInvalidWant(738, 12, 12, 12, 241, 376, 0, 24, 61)},
		{name: "wrong media accepted", fault: "invalid-wrong-media-accepted", want: strictResourceSharingAcceptInvalidWant(747, 12, 12, 12, 246, 377, 0, 24, 64), notes: []string{"SHOULD: server accepted missing/wrong reply media with HTTP 201"}},
		{name: "missing media accepted", fault: "invalid-missing-media-accepted", want: strictResourceSharingAcceptInvalidWant(747, 12, 12, 12, 246, 377, 0, 24, 64), notes: []string{"SHOULD: server accepted missing/wrong reply media with HTTP 201"}, final: "invalid-missing-media completed actual HTTP 201 success=true"},
		{name: "wrong media status 400", fault: "invalid-wrong-media-status-400", want: full, notes: []string{"invalid-wrong-media missing/wrong reply media was rejected with HTTP 400"}},
		{name: "missing media status 400", fault: "invalid-missing-media-status-400", want: full, notes: []string{"invalid-missing-media missing/wrong reply media was rejected with HTTP 400"}, final: "invalid-missing-media completed actual HTTP 400 success=false"},
		{name: "owner notifications missing", fault: "accept-owner-notifications-missing", want: strictResourceSharingAcceptInvalidWant(630, 12, 12, 12, 193, 316, 0, 24, 61), notes: []string{"owner reply observation and cleanup are reduced"}},
		{name: "read only target writable", fault: "invalid-read-only-target-writable", want: strictResourceSharingAcceptInvalidWant(731, 12, 12, 12, 239, 371, 0, 23, 62), notes: []string{"read-only rejection is not applicable", "invalid reply is not sent"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingAcceptInvalidWant(801, 12, 12, 12, 303, 376, 0, 24, 62)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptInvalidCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, "invalid-control completed actual HTTP", test.want, [5]int{})
			final := test.final
			if final == "" {
				final = "invalid-missing-media completed actual HTTP 415 success=false"
			}
			for _, note := range append(test.notes, "accepted replies MUST contain one create-in href", "missing/wrong media rejection is SHOULD", final) {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingAcceptInvalidSkip(t *testing.T) {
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingAcceptInvalidWant(9, 0, 0, 0, 1, 8, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingAcceptInvalidWant(10, 0, 0, 0, 1, 9, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "draft defines no normative discovery property", want: strictResourceSharingAcceptInvalidWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingAcceptInvalidWant(20, 0, 1, 0, 4, 14, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingAcceptInvalidWant(23, 1, 1, 0, 5, 14, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingAcceptInvalidWant(24, 1, 1, 0, 5, 15, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingAcceptInvalidWant(30, 1, 1, 1, 8, 15, 0, 0, 4)},
		{name: "instant sharing", fault: "accept-instant", detail: "server uses instant sharing rather than the invitation process", want: strictResourceSharingAcceptInvalidWant(43, 1, 1, 1, 13, 22, 0, 1, 4)},
		{name: "preaccept mount", fault: "accept-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingAcceptInvalidWant(49, 1, 1, 1, 16, 23, 0, 1, 6)},
		{name: "cross origin reply", fault: "accept-reply-cross-origin", detail: "reply-url is outside the authenticated origin", want: strictResourceSharingAcceptInvalidWant(46, 1, 1, 1, 15, 22, 0, 1, 5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptInvalidCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingAcceptInvalidFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "missing create-in accepted", fault: "invalid-missing-create-in-status-accepted", detail: "invalid-missing-create-in invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(128, 2, 2, 2, 43, 63, 0, 4, 12)},
		{name: "empty create-in accepted", fault: "invalid-empty-create-in-status-accepted", detail: "invalid-empty-create-in invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(189, 3, 3, 3, 63, 94, 0, 6, 17)},
		{name: "empty href accepted", fault: "invalid-empty-href-status-accepted", detail: "invalid-empty-href invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(250, 4, 4, 4, 83, 125, 0, 8, 22)},
		{name: "multiple href accepted", fault: "invalid-multiple-href-status-accepted", detail: "invalid-multiple-href invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(311, 5, 5, 5, 103, 156, 0, 10, 27)},
		{name: "malformed href accepted", fault: "invalid-malformed-href-status-accepted", detail: "invalid-malformed-href invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(372, 6, 6, 6, 123, 187, 0, 12, 32)},
		{name: "missing target accepted", fault: "invalid-missing-target-status-accepted", detail: "invalid-missing-target invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(434, 7, 7, 7, 143, 219, 0, 14, 37)},
		{name: "non collection target accepted", fault: "invalid-non-collection-target-status-accepted", detail: "invalid-non-collection-target invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(496, 8, 8, 8, 163, 251, 0, 16, 42)},
		{name: "read only target accepted", fault: "invalid-read-only-target-status-accepted", detail: "invalid-read-only-target invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(558, 9, 9, 9, 183, 283, 0, 18, 47)},
		{name: "cross origin target accepted", fault: "invalid-cross-origin-target-status-accepted", detail: "invalid-cross-origin-target invalid accept returned HTTP 201, want non-2xx", want: strictResourceSharingAcceptInvalidWant(619, 10, 10, 10, 203, 314, 0, 20, 52)},
		{name: "rejected reply creates mount", fault: "invalid-missing-create-in-mount", detail: "rejected invalid reply created owner/sharee mounts", want: strictResourceSharingAcceptInvalidWant(130, 2, 2, 2, 44, 63, 0, 4, 13)},
		{name: "rejected reply changes owner status", fault: "invalid-missing-create-in-owner-status", detail: "rejected invalid reply changed owner status/access", want: strictResourceSharingAcceptInvalidWant(128, 2, 2, 2, 43, 63, 0, 4, 12)},
		{name: "rejected reply emits owner reply", fault: "invalid-missing-create-in-owner-reply", detail: "owner notifications added unexpected notification", want: strictResourceSharingAcceptInvalidWant(131, 2, 2, 2, 45, 63, 0, 4, 13)},
		{name: "rejected reply removes invite", fault: "invalid-missing-create-in-invite-removed", detail: "sharee notifications removed notification", want: strictResourceSharingAcceptInvalidWant(127, 2, 2, 2, 42, 63, 0, 4, 12)},
		{name: "rejected reply changes object", fault: "invalid-missing-create-in-object-change", detail: "owner object preservation changed or returned different calendar data", want: strictResourceSharingAcceptInvalidWant(128, 2, 2, 2, 43, 63, 0, 4, 12)},
		{name: "rejected reply adds sharee notification", fault: "invalid-missing-create-in-second-notification", detail: "sharee notifications added unexpected notification", want: strictResourceSharingAcceptInvalidWant(131, 2, 2, 2, 45, 63, 0, 4, 13)},
		{name: "rejected reply changes unrelated notification", fault: "invalid-missing-create-in-preexisting-notification", detail: "owner notifications changed preexisting notification", want: strictResourceSharingAcceptInvalidWant(128, 2, 2, 2, 43, 63, 0, 4, 12)},
		{name: "control missing Location", fault: "invalid-control-missing-location", detail: "Location contains 0 values", want: strictResourceSharingAcceptInvalidWant(65, 1, 1, 1, 22, 31, 0, 2, 7)},
		{name: "control relative Location", fault: "invalid-control-relative-location", detail: "want an absolute HTTP(S) URL", want: strictResourceSharingAcceptInvalidWant(65, 1, 1, 1, 22, 31, 0, 2, 7)},
		{name: "control mount missing", fault: "invalid-control-mount-missing", detail: "created 0 sharee-home mounts, want one", want: strictResourceSharingAcceptInvalidWant(63, 1, 1, 1, 21, 31, 0, 2, 6)},
		{name: "control owner status retained", fault: "invalid-control-owner-status-retained", detail: "want invite-accepted/read", want: strictResourceSharingAcceptInvalidWant(69, 1, 1, 1, 23, 34, 0, 2, 7)},
		{name: "control object changed", fault: "invalid-control-object-change", detail: "owner object preservation changed or returned different calendar data", want: strictResourceSharingAcceptInvalidWant(67, 1, 1, 1, 23, 32, 0, 2, 7)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptInvalidCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingAcceptInvalidCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptInvalidWant(65, 1, 1, 1, 20, 32, 0, 2, 8), residual: [5]int{2, 1, 1, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptInvalidWant(68, 1, 1, 1, 23, 33, 0, 2, 7), residual: [5]int{}},
		{name: "mount cleanup refused", fault: "invalid-control-mount-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptInvalidWant(67, 1, 1, 1, 22, 32, 0, 2, 8), residual: [5]int{1, 1, 1, 0, 0}},
		{name: "DELETE hides residual mount", fault: "invalid-control-mount-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptInvalidWant(71, 1, 1, 1, 24, 34, 0, 2, 8), residual: [5]int{1, 1, 1, 0, 0}},
		{name: "notification cleanup refused", fault: "invalid-control-notification-cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingAcceptInvalidWant(68, 1, 1, 1, 23, 32, 0, 2, 8), residual: [5]int{0, 0, 0, 1, 0}},
		{name: "DELETE hides residual notification", fault: "invalid-control-notification-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAcceptInvalidWant(73, 1, 1, 1, 26, 34, 0, 2, 8), residual: [5]int{0, 0, 0, 1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptInvalidCaseID)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingAcceptInvalidWireReferences(t *testing.T) {
	fake := newStrictResourceSharingEnforcementFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingAcceptInvalidCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	requests := append([]strictResourceSharingAcceptInvalidRequest(nil), fake.acceptInvalidRequests...)
	fake.mu.Unlock()
	if len(requests) != len(strictResourceSharingAcceptInvalidProfiles) {
		t.Fatalf("reply requests = %d, want %d", len(requests), len(strictResourceSharingAcceptInvalidProfiles))
	}
	for index, request := range requests {
		profile := strictResourceSharingAcceptInvalidProfiles[index]
		if request.profile != profile.name {
			t.Errorf("request %d profile = %q, want %q", index, request.profile, profile.name)
			continue
		}
		if !strings.HasPrefix(request.target, "/notifications/bob/") || !strings.HasSuffix(request.target, "?invite-reply") {
			t.Errorf("%s reply target = %q", profile.name, request.target)
		}
		if request.contentType != profile.contentType || request.contentTypePresent != (profile.contentType != "") {
			t.Errorf("%s Content-Type = %q present=%t, want %q present=%t", profile.name, request.contentType, request.contentTypePresent, profile.contentType, profile.contentType != "")
		}
		root, err := strictParseXML(request.body)
		if err != nil {
			t.Errorf("%s body: %v", profile.name, err)
			continue
		}
		if root.Name.Space != davNamespace || root.Name.Local != "invite-reply" || len(strictXMLChildren(root, davNamespace, "invite-accepted")) != 1 || strictXMLFirst(root, davNamespace, "invite-declined") != nil {
			t.Errorf("%s has invalid invite-reply root/action", profile.name)
		}
		createIn := strictXMLFirst(root, davNamespace, "create-in")
		if profile.bodyKind == "missing-create-in" {
			if createIn != nil {
				t.Errorf("%s unexpectedly contains create-in", profile.name)
			}
			continue
		}
		if createIn == nil {
			t.Errorf("%s omits create-in", profile.name)
			continue
		}
		hrefs := strictXMLChildren(createIn, davNamespace, "href")
		wantHrefs := 1
		if profile.bodyKind == "empty-create-in" {
			wantHrefs = 0
		} else if profile.bodyKind == "multiple-href" {
			wantHrefs = 2
		}
		if len(hrefs) != wantHrefs {
			t.Errorf("%s create-in hrefs = %d, want %d", profile.name, len(hrefs), wantHrefs)
			continue
		}
		if wantHrefs == 0 {
			continue
		}
		value := strings.TrimSpace(strictXMLText(hrefs[0]))
		switch profile.name {
		case "invalid-empty-href":
			if value != "" {
				t.Errorf("%s href = %q, want empty", profile.name, value)
			}
		case "invalid-malformed-href":
			if value != "http://[::1" {
				t.Errorf("%s href = %q", profile.name, value)
			}
		case "invalid-missing-target":
			if !strings.HasSuffix(value, "/strict-resource-sharing-accept-missing-invalid-missing-target") {
				t.Errorf("%s href = %q", profile.name, value)
			}
		case "invalid-non-collection-target":
			if !strings.HasSuffix(value, "/baseline.ics") {
				t.Errorf("%s href = %q", profile.name, value)
			}
		case "invalid-read-only-target":
			if !strings.HasSuffix(value, "-strict-resource-sharing-accept-invalid-read-only-target") {
				t.Errorf("%s href = %q", profile.name, value)
			}
		case "invalid-cross-origin-target":
			if value != "http://example.test/calendars/bob" {
				t.Errorf("%s href = %q", profile.name, value)
			}
		default:
			if value != "/calendars/bob" {
				t.Errorf("%s href = %q, want sharee home", profile.name, value)
			}
		}
	}
}

func TestStrictResourceSharingAcceptInvalidDocumentReferences(t *testing.T) {
	before := `<"DAV:" "invite"><"DAV:" "invite-noresponse">><"DAV:" "displayname">"Same">`
	after := strings.Replace(before, "invite-noresponse", "invite-accepted", 1)
	if strictResourceSharingAcceptInvalidCanonicalInviteStatus(before) != strictResourceSharingAcceptInvalidCanonicalInviteStatus(after) {
		t.Errorf("invite-status normalization retained a status-only difference")
	}
	changed := strings.Replace(after, "Same", "Changed", 1)
	if strictResourceSharingAcceptInvalidCanonicalInviteStatus(before) == strictResourceSharingAcceptInvalidCanonicalInviteStatus(changed) {
		t.Errorf("invite-status normalization hid an unrelated canonical change")
	}
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "bob", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	base := &strictResourceSharingEnforcementFixture{principals: []*strictResourceSharingEnforcementPrincipal{{}, {home: "/calendars/bob/"}}}
	fixture := &strictResourceSharingAcceptInvalidFixture{accept: &strictResourceSharingAcceptFixture{base: base}, profile: strictResourceSharingAcceptInvalidProfile{name: "invalid-control"}}
	response := &client.Response{Status: http.StatusCreated, Headers: http.Header{"Location": []string{"http://example.test/calendars/bob/mount?version=1"}}}
	location, path, err := strictResourceSharingAcceptInvalidLocation(&harness.T{Client2: cl}, fixture, response)
	if err != nil || location != "http://example.test/calendars/bob/mount?version=1" || path != "/calendars/bob/mount" {
		t.Errorf("Location = %q path = %q err = %v", location, path, err)
	}
}

func TestStrictResourceSharingAcceptInvalidProfileReferences(t *testing.T) {
	modes := map[string]int{}
	seen := map[string]bool{}
	for _, profile := range strictResourceSharingAcceptInvalidProfiles {
		if seen[profile.name] || !strings.HasPrefix(profile.name, "invalid-") || strings.Contains(profile.name, "decline") {
			t.Errorf("invalid profile name %q", profile.name)
		}
		seen[profile.name] = true
		modes[profile.mode]++
	}
	if len(seen) != 12 || modes["success"] != 1 || modes["reject"] != 9 || modes["media"] != 2 {
		t.Errorf("profiles = %d modes = %v", len(seen), modes)
	}
}

func TestStrictResourceSharingAcceptInvalidRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingAcceptInvalidCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
