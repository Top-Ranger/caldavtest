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

const strictResourceSharingInvalidCaseID = "19l.4-invalid-share-requests"

func runStrictResourceSharingInvalidCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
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
		Features: features, Seed: 109, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInvalidCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingInvalidUnrelatedSetup(fake *strictResourceSharingEnforcementFake) {
	fake.invites["/calendars/alice/original"] = `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`
	fake.calendars["/calendars/bob/preexisting"] = "bob"
	fake.acls["/calendars/bob/preexisting"] = strictResourceSharingEnforcementACL("bob")
	fake.objects["/calendars/bob/preexisting/keep.ics"] = []byte("preexisting")
}

func TestStrictResourceSharingInvalidCompliant(t *testing.T) {
	full := strictResourceSharingEnforcementWant(582, 12, 12, 12, 219, 267, 0, 12, 48)
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		notes  []string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "default rejection", fault: "default", detail: "mixed recorded HTTP 400 and valid-second-applied=false", want: full},
		{name: "accepted without effect", fault: "invalid-accept-no-effect", detail: "mixed recorded HTTP 204 and valid-second-applied=false", notes: []string{"SHOULD: 19l.4 missing-media accepted", "SHOULD: 19l.4 wrong-media accepted"}, want: full},
		{name: "alternate actual statuses", fault: "invalid-alternate-status", detail: "mixed recorded HTTP 200 and valid-second-applied=false", want: full},
		{name: "valid portion applied", fault: "invalid-apply-valid", detail: "mixed recorded HTTP 204 and valid-second-applied=true", notes: []string{"SHOULD: 19l.4 missing-media accepted", "SHOULD: 19l.4 wrong-media accepted"}, want: strictResourceSharingEnforcementWant(579, 12, 12, 12, 219, 264, 0, 12, 48)},
		{name: "valid portion applied instantly", fault: "invalid-apply-instant", detail: "mixed recorded HTTP 204 and valid-second-applied=true", notes: []string{"SHOULD: 19l.4 missing-media accepted", "SHOULD: 19l.4 wrong-media accepted"}, want: strictResourceSharingEnforcementWant(585, 12, 12, 12, 222, 264, 0, 12, 51)},
		{name: "invite invalid records", fault: "invalid-invite-invalid", detail: "mixed recorded HTTP 204 and valid-second-applied=false", notes: []string{"SHOULD: 19l.4 missing-media accepted", "SHOULD: 19l.4 wrong-media accepted"}, want: full},
		{name: "preexisting direct access", fault: "invalid-preexisting-direct", detail: "mixed recorded HTTP 400 and valid-second-applied=false", notes: []string{"direct-access probe is inconclusive because access preexisted"}, want: full},
		{name: "optional notifications", fault: "invalid-notifications", detail: "mixed recorded HTTP 400 and valid-second-applied=false", want: strictResourceSharingEnforcementWant(638, 12, 12, 12, 261, 267, 0, 12, 62)},
		{name: "folded calendar data", fault: "invalid-folded", detail: "mixed recorded HTTP 400 and valid-second-applied=false", want: full},
		{name: "explicit not shared", fault: "explicit-not-shared", detail: "mixed recorded HTTP 400 and valid-second-applied=false", notes: []string{"initial share-access is explicitly DAV:not-shared"}, want: full},
		{name: "initial invite omitted", fault: "invite-omitted", detail: "mixed recorded HTTP 400 and valid-second-applied=false", notes: []string{"DAV:invite is omitted on the fresh unshared fixture"}, want: full},
		{name: "abstract protected share", fault: "abstract-protected", detail: "mixed recorded HTTP 400 and valid-second-applied=false", want: full},
		{name: "unrelated state preserved", fault: "default", setup: strictResourceSharingInvalidUnrelatedSetup, detail: "mixed recorded HTTP 400 and valid-second-applied=false", want: full},
		{name: "notifications unadvertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.notifications = false }, detail: "mixed recorded HTTP 400 and valid-second-applied=false", notes: []string{"notification observation is reduced"}, want: strictResourceSharingEnforcementWant(396, 12, 12, 12, 144, 156, 0, 12, 48)},
		{name: "ACL token unadvertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.aclFeature = false }, detail: "mixed recorded HTTP 400 and valid-second-applied=false", notes: []string{"owner ACL comparison is reduced"}, want: strictResourceSharingEnforcementWant(570, 12, 12, 12, 219, 255, 0, 12, 48)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInvalidCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want, [5]int{})
			for _, note := range test.notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
			for _, scope := range []string{"actual statuses were recorded", "mixed-validity atomicity was not asserted"} {
				if !strings.Contains(result.Detail, scope) {
					t.Errorf("detail omitted scope %q", scope)
				}
			}
		})
	}
}

func TestStrictResourceSharingInvalidSkip(t *testing.T) {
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
		{name: "second user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondUser = false }, detail: "not advertised", want: zero},
		{name: "third user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client2 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "third client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client3 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "current principal unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingEnforcementWant(7, 0, 0, 0, 1, 6, 0, 0, 0)},
		{name: "third principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdPrincipal = false }, detail: "third principal is unavailable", want: strictResourceSharingEnforcementWant(13, 0, 0, 0, 2, 11, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingEnforcementWant(8, 0, 0, 0, 1, 7, 0, 0, 0)},
		{name: "third home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdHome = false }, detail: "third calendar home is unavailable", want: strictResourceSharingEnforcementWant(14, 0, 0, 0, 2, 12, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingEnforcementWant(37, 0, 1, 0, 8, 27, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingEnforcementWant(40, 1, 1, 0, 9, 27, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingEnforcementWant(41, 1, 1, 0, 9, 28, 0, 0, 2)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingEnforcementWant(47, 1, 1, 1, 12, 28, 0, 0, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingInvalidCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingInvalidFailures(t *testing.T) {
	initial := strictResourceSharingEnforcementWant(41, 1, 1, 0, 9, 28, 0, 0, 2)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "want only DAV:not-shared", want: initial},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(48, 1, 1, 1, 13, 28, 0, 0, 4)},
		{name: "valid share wrong access", fault: "invalid-valid-wrong-access", detail: "wrong-media produced invalid valid-sharee state", want: strictResourceSharingEnforcementWant(101, 2, 2, 2, 34, 51, 0, 2, 8)},
		{name: "malformed XML grants access", fault: "invalid-malformed-access", detail: "malformed-xml created unexpected invite state for /principals/bob/", want: strictResourceSharingEnforcementWant(148, 3, 3, 3, 52, 72, 0, 3, 12)},
		{name: "unrelated third invite", fault: "invalid-unrelated-third", detail: "malformed-xml created unexpected invite state for /principals/charlie/", want: strictResourceSharingEnforcementWant(148, 3, 3, 3, 52, 72, 0, 3, 12)},
		{name: "owner object changed", fault: "invalid-owner-object-change", detail: "wrong-root owner baseline preservation changed or returned different calendar data", want: strictResourceSharingEnforcementWant(194, 4, 4, 4, 70, 92, 0, 4, 16)},
		{name: "missing access granted", fault: "invalid-missing-access-grant", detail: "missing-access gave invalid sharee /principals/bob/ status invite-accepted", want: strictResourceSharingEnforcementWant(385, 8, 8, 8, 143, 177, 0, 8, 33)},
		{name: "direct access granted", fault: "invalid-direct-access", detail: "missing-access gave invalid or unrelated sharee second direct read access", want: strictResourceSharingEnforcementWant(386, 8, 8, 8, 143, 179, 0, 8, 32)},
		{name: "owner ACL changed", fault: "invalid-owner-acl-change", detail: "missing-access changed the owner ACL for an invalid-only request", want: strictResourceSharingEnforcementWant(388, 8, 8, 8, 144, 180, 0, 8, 32)},
		{name: "malformed invite", fault: "invalid-malformed-invite", detail: "missing-access invite read-back PROPFIND returned malformed XML", want: strictResourceSharingEnforcementWant(383, 8, 8, 8, 142, 177, 0, 8, 32)},
		{name: "invalid mount", fault: "invalid-mount", detail: "empty-access created mount", want: strictResourceSharingEnforcementWant(433, 9, 9, 9, 161, 199, 0, 9, 37)},
		{name: "unknown access granted", fault: "invalid-unknown-access-grant", detail: "unknown-access gave invalid sharee /principals/bob/ status invite-noresponse", want: strictResourceSharingEnforcementWant(524, 11, 11, 11, 196, 240, 0, 11, 44)},
		{name: "mixed valid wrong access", fault: "invalid-mixed-valid-wrong-access", detail: "mixed valid sharee has invalid state", want: strictResourceSharingEnforcementWant(571, 12, 12, 12, 214, 261, 0, 12, 48)},
		{name: "mixed invalid third granted", fault: "invalid-mixed-third-grant", detail: "mixed invalid sharee /principals/charlie/ has status invite-noresponse", want: strictResourceSharingEnforcementWant(571, 12, 12, 12, 214, 261, 0, 12, 48)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInvalidCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingInvalidCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingEnforcementWant(79, 1, 1, 1, 22, 48, 0, 1, 5), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingEnforcementWant(85, 1, 1, 1, 26, 49, 0, 1, 6), residual: [5]int{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingInvalidCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func strictResourceSharingInvalidReferenceFixture(profile strictResourceSharingInvalidProfile) *strictResourceSharingInvalidFixture {
	return &strictResourceSharingInvalidFixture{
		base: &strictResourceSharingEnforcementFixture{token: "caldavtest-run-document", principals: []*strictResourceSharingEnforcementPrincipal{
			{principal: "/principals/alice/"}, {principal: "/principals/bob/"}, {principal: "/principals/charlie/"},
		}},
		profile:      profile,
		directBefore: map[string]int{},
	}
}

func TestStrictResourceSharingInvalidDocumentReferences(t *testing.T) {
	for _, profile := range strictResourceSharingInvalidProfiles {
		t.Run(profile.name, func(t *testing.T) {
			fixture := strictResourceSharingInvalidReferenceFixture(profile)
			body := strictResourceSharingInvalidBody(fixture)
			root, err := strictParseXML(body)
			if profile.bodyKind == "malformed-xml" {
				if err == nil {
					t.Fatalf("malformed XML parsed successfully")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantRoot := "share-resource"
			if profile.bodyKind == "wrong-root" {
				wantRoot = "not-share-resource"
			}
			if root.Name.Space != davNamespace || root.Name.Local != wantRoot {
				t.Errorf("root = {%s}%s, want %s", root.Name.Space, root.Name.Local, wantRoot)
			}
			sharees := strictXMLChildren(root, davNamespace, "sharee")
			wantCount := 1
			if profile.bodyKind == "empty-share" {
				wantCount = 0
			}
			if profile.bodyKind == "mixed" {
				wantCount = 2
			}
			if len(sharees) != wantCount {
				t.Fatalf("sharees = %d, want %d", len(sharees), wantCount)
			}
			for _, sharee := range sharees {
				comment := strictXMLDescendant(sharee, davNamespace, "comment")
				if comment == nil || !strings.Contains(strictXMLText(comment), fixture.base.token+"-"+profile.name) {
					t.Errorf("sharee comment lacks fixture marker")
				}
			}
			if len(sharees) > 0 {
				first := sharees[0]
				hrefs := strictXMLChildren(first, davNamespace, "href")
				access := strictXMLChildren(first, davNamespace, "share-access")
				switch profile.bodyKind {
				case "missing-href":
					if len(hrefs) != 0 {
						t.Errorf("missing-href has %d hrefs", len(hrefs))
					}
				case "empty-href":
					if len(hrefs) != 1 || strictXMLText(hrefs[0]) != "" {
						t.Errorf("empty-href has invalid hrefs")
					}
				case "missing-access":
					if len(access) != 0 {
						t.Errorf("missing-access has share-access")
					}
				case "empty-access":
					if len(access) != 1 || len(access[0].Children) != 0 {
						t.Errorf("empty-access has invalid shape")
					}
				case "multiple-access":
					if len(access) != 1 || len(access[0].Children) != 2 {
						t.Errorf("multiple-access has invalid shape")
					}
				case "unknown-access":
					if len(access) != 1 || len(access[0].Children) != 1 || access[0].Children[0].Name.Local != "write" {
						t.Errorf("unknown-access has invalid shape")
					}
				}
			}
			if profile.bodyKind == "mixed" {
				thirdAccess := strictXMLChildren(sharees[1], davNamespace, "share-access")
				if len(thirdAccess) != 0 {
					t.Errorf("mixed invalid third has share-access")
				}
			}
			for _, local := range []string{"invite-reply", "create-in", "reply-url"} {
				if strictXMLDescendant(root, davNamespace, local) != nil {
					t.Errorf("out-of-scope %s element is present", local)
				}
			}
		})
	}
}

func TestStrictResourceSharingInvalidInviteReferences(t *testing.T) {
	validXML := `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-noresponse/><D:share-access><D:read-write/></D:share-access></D:sharee><D:sharee><D:href>/principals/charlie/</D:href><D:invite-invalid/><D:share-access><D:no-access/></D:share-access></D:sharee></D:invite>`
	root, err := strictParseXML([]byte(validXML))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := strictResourceSharingInvalidParseInvite(&harness.T{}, "reference", strictResourceSharingMutationInviteValue{invite: root, present: true})
	if err != nil || len(entries) != 2 || entries["/principals/bob"].status != "invite-noresponse" || entries["/principals/charlie"].access != "no-access" {
		t.Fatalf("entries = %+v, err = %v", entries, err)
	}
	mixed := strictResourceSharingInvalidReferenceFixture(strictResourceSharingInvalidProfile{name: "mixed", mode: "mixed", access: "read-write"})
	if err := strictResourceSharingInvalidExpectInvites(&harness.T{}, mixed, entries); err != nil || !mixed.applied {
		t.Errorf("valid mixed entries rejected: applied=%v err=%v", mixed.applied, err)
	}
	invalid := strictResourceSharingInvalidReferenceFixture(strictResourceSharingInvalidProfile{name: "invalid", mode: "invalid"})
	if err := strictResourceSharingInvalidExpectInvites(&harness.T{}, invalid, entries); err == nil {
		t.Errorf("invalid sharee invitation was accepted")
	}
	none := strictResourceSharingInvalidReferenceFixture(strictResourceSharingInvalidProfile{name: "none", mode: "none"})
	if err := strictResourceSharingInvalidExpectInvites(&harness.T{}, none, entries); err == nil {
		t.Errorf("unexpected invite was accepted")
	}
	invalidEntries := map[string]strictResourceSharingInvalidInviteEntry{"/principals/bob": {href: "/principals/bob/", status: "invite-invalid", access: "no-access"}}
	if err := strictResourceSharingInvalidExpectInvites(&harness.T{}, invalid, invalidEntries); err != nil {
		t.Errorf("invite-invalid record rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		xml  string
	}{
		{name: "duplicate", xml: `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-invalid/><D:share-access><D:no-access/></D:share-access></D:sharee><D:sharee><D:href>/principals/bob/</D:href><D:invite-invalid/><D:share-access><D:no-access/></D:share-access></D:sharee></D:invite>`},
		{name: "multiple access", xml: `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-invalid/><D:share-access><D:read/><D:read-write/></D:share-access></D:sharee></D:invite>`},
		{name: "unknown access", xml: `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-invalid/><D:share-access><D:write/></D:share-access></D:sharee></D:invite>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			node, parseErr := strictParseXML([]byte(test.xml))
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			if _, parseErr := strictResourceSharingInvalidParseInvite(&harness.T{}, test.name, strictResourceSharingMutationInviteValue{invite: node, present: true}); parseErr == nil {
				t.Errorf("invalid invite accepted")
			}
		})
	}
}

func TestStrictResourceSharingInvalidContentTypeReferences(t *testing.T) {
	fake := newStrictResourceSharingEnforcementFake("default")
	result := runStrictResourceSharingInvalidCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.invalidContentTypes) != len(strictResourceSharingInvalidProfiles) {
		t.Fatalf("content types = %v", fake.invalidContentTypes)
	}
	for _, profile := range strictResourceSharingInvalidProfiles {
		value, exists := fake.invalidContentTypes[profile.name]
		if !exists || value != profile.contentType {
			t.Errorf("%s Content-Type = %q, want %q", profile.name, value, profile.contentType)
		}
		if present := fake.invalidPresent[profile.name]; present != (profile.contentType != "") {
			t.Errorf("%s Content-Type presence = %v, want %v", profile.name, present, profile.contentType != "")
		}
	}
	if fake.invalidContentTypes["missing-media"] != "" || fake.invalidPresent["missing-media"] {
		t.Errorf("missing-media unexpectedly contained a Content-Type")
	}
}

func TestStrictResourceSharingInvalidRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingInvalidCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
