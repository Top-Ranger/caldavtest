package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingDeletionCaseID = "19l.10-sharee-mount-deletion"

func strictResourceSharingDeletionWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingAccessWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches)
}

func TestStrictResourceSharingDeletionCompliant(t *testing.T) {
	full := strictResourceSharingDeletionWant(148, 2, 2, 2, 46, 80, 0, 4, 12, 0)
	for _, test := range []struct {
		name      string
		fault     string
		setup     func(*strictResourceSharingEnforcementFake)
		want      strictResourceSharingEnforcementCounters
		notes     []string
		countNote string
		count     int
	}{
		{name: "default", fault: "default", want: full, notes: []string{"sharee mount DELETE returned HTTP 204", "emitted no additional notification"}, countNote: "owner invite status after sharee mount DELETE: invite-declined", count: 2},
		{name: "status 200", fault: "deletion-status-200", want: full, notes: []string{"sharee mount DELETE returned HTTP 200"}},
		{name: "status 202", fault: "deletion-status-202", want: full, notes: []string{"sharee mount DELETE returned HTTP 202"}},
		{name: "literal noresponse", fault: "deletion-literal-noresponse", want: full, countNote: "owner invite status after sharee mount DELETE: invite-noresponse", count: 2},
		{name: "literal invalid", fault: "deletion-literal-invalid", want: full, countNote: "owner invite status after sharee mount DELETE: invite-invalid", count: 2},
		{name: "notification emitted", fault: "deletion-notification-emitted", want: strictResourceSharingDeletionWant(154, 2, 2, 2, 50, 80, 0, 4, 14, 0), countNote: "observed optional fixture notification", count: 2},
		{name: "semantic rewrite", fault: "deletion-semantic-rewrite", want: full},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "absolute reply", fault: "access-reply-absolute", want: full},
		{name: "instant", fault: "access-instant", want: strictResourceSharingDeletionWant(148, 2, 2, 2, 46, 84, 0, 2, 10, 0), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingDeletionWant(96, 2, 2, 2, 22, 56, 0, 2, 10, 0), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingDeletionWant(130, 2, 2, 2, 38, 70, 0, 4, 12, 0), notes: []string{"owner notification collection is not advertised"}},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingDeletionWant(160, 2, 2, 2, 58, 80, 0, 4, 12, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingDeletionFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeletionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "completed sharee mount DELETE with owner preservation", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes, "section 4.7.4 requires mount removal", "post-revocation access denial remains separate in 19l.10a and is not probed here")
			for _, note := range notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
			if test.countNote != "" && strings.Count(result.Detail, test.countNote) != test.count {
				t.Errorf("detail count for %q = %d, want %d", test.countNote, strings.Count(result.Detail, test.countNote), test.count)
			}
		})
	}
}

func TestStrictResourceSharingDeletionSkip(t *testing.T) {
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingDeletionWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingDeletionWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingDeletionWant(30, 1, 1, 1, 7, 15, 0, 1, 4, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingDeletionWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingDeletionWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingDeletionWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingDeletionWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingDeletionWant(50, 1, 1, 1, 17, 23, 0, 1, 6, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingDeletionWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingDeletionFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeletionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingDeletionFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "read-only refused", fault: "deletion-readonly-refused", detail: "sharee mount DELETE returned HTTP 403, want successful removal", want: strictResourceSharingDeletionWant(64, 1, 1, 1, 20, 32, 0, 2, 7, 0)},
		{name: "status 500", fault: "deletion-status-500", detail: "sharee mount DELETE returned HTTP 500, want successful removal", want: strictResourceSharingDeletionWant(64, 1, 1, 1, 20, 32, 0, 2, 7, 0)},
		{name: "mount remains", fault: "deletion-mount-remains", detail: "remains after DELETE: GET 200 PROPFIND 207, want 404/404", want: strictResourceSharingDeletionWant(66, 1, 1, 1, 21, 33, 0, 2, 7, 0)},
		{name: "hidden mount", fault: "deletion-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207, want 404/404", want: strictResourceSharingDeletionWant(66, 1, 1, 1, 21, 33, 0, 2, 7, 0)},
		{name: "status retained", fault: "deletion-status-retained", detail: "owner invite status remained \"invite-accepted\" after mount DELETE", want: strictResourceSharingDeletionWant(72, 1, 1, 1, 22, 38, 0, 2, 7, 0)},
		{name: "sharee removed", fault: "deletion-sharee-removed", detail: "DAV:invite contains 0 sharees, want one", want: strictResourceSharingDeletionWant(72, 1, 1, 1, 22, 38, 0, 2, 7, 0)},
		{name: "access changed", fault: "deletion-access-changed", detail: "owner invite access changed from \"read\" to \"read-write\"", want: strictResourceSharingDeletionWant(72, 1, 1, 1, 22, 38, 0, 2, 7, 0)},
		{name: "status unknown", fault: "deletion-status-unknown", detail: "has no recognized invitation status", want: strictResourceSharingDeletionWant(72, 1, 1, 1, 22, 38, 0, 2, 7, 0)},
		{name: "owner object changed", fault: "deletion-owner-object-changed", detail: "owner baseline after DELETE changed or returned different calendar data", want: strictResourceSharingDeletionWant(71, 1, 1, 1, 22, 37, 0, 2, 7, 0)},
		{name: "owner collection removed", fault: "deletion-owner-collection-removed", detail: "owner properties after DELETE: PROPFIND", want: strictResourceSharingDeletionWant(67, 1, 1, 1, 21, 34, 0, 2, 7, 0)},
		{name: "second home residual", fault: "deletion-second-home-residual", detail: "sharee home changed beyond removing mount", want: strictResourceSharingDeletionWant(70, 1, 1, 1, 21, 37, 0, 2, 7, 0)},
		{name: "unrelated notification", fault: "deletion-unrelated-notification", detail: "owner notifications changed unrelated notification", want: strictResourceSharingDeletionWant(74, 1, 1, 1, 23, 39, 0, 2, 7, 0)},
		{name: "unexpected notification", fault: "deletion-unexpected-notification", detail: "sharee notifications added unrelated notification", want: strictResourceSharingDeletionWant(77, 1, 1, 1, 25, 40, 0, 2, 7, 0)},
		{name: "notification malformed", fault: "deletion-notification-malformed", detail: "sharee notifications added invalid fixture notification", want: strictResourceSharingDeletionWant(77, 1, 1, 1, 25, 40, 0, 2, 7, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingDeletionFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeletionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingDeletionCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup calendar", want: strictResourceSharingDeletionWant(72, 1, 1, 1, 21, 40, 0, 2, 6, 0), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden baseline", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingDeletionWant(76, 1, 1, 1, 23, 42, 0, 2, 6, 0), residual: [5]int{0, 1, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingDeletionFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeletionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingDeletionProfileReferences(t *testing.T) {
	want := []strictResourceSharingAccessProfile{{name: "read", access: "read"}, {name: "read-write", access: "read-write"}}
	if len(strictResourceSharingDeletionProfiles) != len(want) {
		t.Fatalf("deletion profiles = %+v", strictResourceSharingDeletionProfiles)
	}
	for index := range want {
		if strictResourceSharingDeletionProfiles[index] != want[index] {
			t.Errorf("profile %d = %+v, want %+v", index, strictResourceSharingDeletionProfiles[index], want[index])
		}
	}
	if len(strictResourceSharingDeletionOwnerProperties) != 8 {
		t.Fatalf("owner property count = %d", len(strictResourceSharingDeletionOwnerProperties))
	}
	for _, name := range strictResourceSharingDeletionOwnerProperties {
		if name.local == "invite" {
			t.Errorf("owner non-invite comparison incorrectly includes DAV:invite")
		}
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"resource-sharing": true, "calendar-access": true}, HasCalendar: true, CalendarHome: "/calendars/alice/", CalendarHomeSet: []string{"/calendars/alice/"}, CurrentPrincipal: "/principals/alice/", HasSecondUser: true}
	if !strictResourceSharingDeletionRequired(features) {
		t.Errorf("deletion case incorrectly requires ACL")
	}
	features.HasSecondUser = false
	if strictResourceSharingDeletionRequired(features) {
		t.Errorf("deletion case accepted a missing second user")
	}
}

func TestStrictResourceSharingDeletionDocumentReferences(t *testing.T) {
	before := strictResourceSharingMutationSharee{href: "/principals/bob/", status: "invite-accepted", access: "read"}
	for _, test := range []struct {
		name  string
		after strictResourceSharingMutationSharee
		want  harness.Status
	}{
		{name: "declined", after: strictResourceSharingMutationSharee{href: before.href, status: "invite-declined", access: "read"}, want: harness.StatusPass},
		{name: "noresponse", after: strictResourceSharingMutationSharee{href: before.href, status: "invite-noresponse", access: "read"}, want: harness.StatusPass},
		{name: "invalid", after: strictResourceSharingMutationSharee{href: before.href, status: "invite-invalid", access: "read"}, want: harness.StatusPass},
		{name: "retained", after: before, want: harness.StatusFail},
		{name: "access changed", after: strictResourceSharingMutationSharee{href: before.href, status: "invite-declined", access: "read-write"}, want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				_ = strictResourceSharingDeletionCheckInvite(ht, "reference", before, test.after)
			})
			if result.Status != test.want {
				t.Errorf("status = %s, want %s: %s", result.Status, test.want, result.Detail)
			}
		})
	}
	for _, test := range []struct {
		name string
		body string
		want harness.Status
	}{
		{name: "valid notification", body: `<D:notification xmlns:D="DAV:"/>`, want: harness.StatusPass},
		{name: "wrong root", body: `<D:wrong xmlns:D="DAV:"/>`, want: harness.StatusFail},
		{name: "malformed", body: `<D:notification`, want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				if err := strictResourceSharingDeletionOptionalDocument(strictResourceSharingInviteValue{body: []byte(test.body)}); err != nil {
					ht.Errorf("%v", err)
				}
			})
			if result.Status != test.want {
				t.Errorf("status = %s, want %s: %s", result.Status, test.want, result.Detail)
			}
		})
	}
	for _, test := range []struct {
		name           string
		fixtureACL     *strictXMLNode
		otherCanonical string
		want           harness.Status
	}{
		{name: "intentional invite change", fixtureACL: strictResourceSharingEnforcementACL("alice"), otherCanonical: "same", want: harness.StatusPass},
		{name: "fixture ACL change", fixtureACL: strictResourceSharingEnforcementACL("bob"), otherCanonical: "same", want: harness.StatusFail},
		{name: "unrelated change", fixtureACL: strictResourceSharingEnforcementACL("alice"), otherCanonical: "changed", want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				before := map[string]strictResourceSharingEnforcementHomeValue{
					"/calendars/alice/fixture": {canonical: "before", acl: strictResourceSharingEnforcementACL("alice")},
					"/calendars/alice/other":   {canonical: "same", acl: strictResourceSharingEnforcementACL("alice")},
				}
				after := map[string]strictResourceSharingEnforcementHomeValue{
					"/calendars/alice/fixture": {canonical: "after", acl: test.fixtureACL},
					"/calendars/alice/other":   {canonical: test.otherCanonical, acl: strictResourceSharingEnforcementACL("alice")},
				}
				_ = strictResourceSharingDeletionCompareOwnerHome(ht, "reference", "/calendars/alice/fixture", before, after)
			})
			if result.Status != test.want {
				t.Errorf("status = %s, want %s: %s", result.Status, test.want, result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingDeletionWireReferences(t *testing.T) {
	fake := newStrictResourceSharingDeletionFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingDeletionCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	requests := fake.deletion.requests
	if len(requests) != 2 {
		t.Fatalf("mount DELETE requests = %d, want two", len(requests))
	}
	for index, request := range requests {
		profile := "read-only"
		marker := "strict-resource-sharing-deletion-read-only-mount"
		if index == 1 {
			profile = "read-write"
			marker = "strict-resource-sharing-deletion-read-write-mount"
		}
		if request.profile != profile || !strings.Contains(request.path, marker) {
			t.Errorf("request %d = %+v, want profile %s and marker %s", index, request, profile, marker)
		}
		if request.depth != "infinity" {
			t.Errorf("request %d Depth = %q, want infinity", index, request.depth)
		}
	}
}

func TestStrictResourceSharingDeletionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingDeletionCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
