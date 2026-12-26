package groups

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingRoleCaseID = "19l.8a-instance-sharing-roles"

func TestStrictResourceSharingRoleCompliant(t *testing.T) {
	full := strictResourceSharingAccessWant(198, 2, 2, 6, 76, 84, 4, 4, 20, 0)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", fault: "default", want: full, notes: []string{"refused the owner principal with HTTP 403", "allowed the owner principal with HTTP 201", "allowed the sharee with HTTP 201"}},
		{name: "write status 204", fault: "role-write-status-204", want: full, notes: []string{"allowed the owner principal with HTTP 204", "allowed the sharee with HTTP 204"}},
		{name: "ACL status 204", fault: "role-acl-status-204", want: full, notes: []string{"ACL returned HTTP 204"}},
		{name: "semantic rewrite", fault: "role-semantic-rewrite", want: full},
		{name: "instant", fault: "access-instant", want: strictResourceSharingAccessWant(198, 2, 2, 6, 76, 88, 4, 2, 18, 0), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingAccessWant(146, 2, 2, 6, 52, 60, 4, 2, 18, 0), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingAccessWant(180, 2, 2, 6, 68, 74, 4, 4, 20, 0), notes: []string{"owner notification collection is not advertised"}},
		{name: "current privileges omitted", fault: "role-current-omitted", want: full, notes: []string{"current-user-privilege-set is omitted"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full, notes: []string{"DAV:invite is omitted"}},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingAccessWant(210, 2, 2, 6, 88, 84, 4, 4, 20, 0)},
		{name: "absolute path reply", fault: "access-reply-absolute", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRoleFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRoleCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "read-write completed instance-property", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes,
				"DAV:share-access describes the accessed instance, not the logged-in principal",
				"shared-owner does not itself grant DAV:share or content privileges",
				"owner-on-mount share-access = DAV:read",
				"sharee-on-owner share-access = DAV:shared-owner",
				"read-only completed instance-property",
			)
			for _, note := range notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingRoleSkip(t *testing.T) {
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
		{name: "ACL not advertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingAccessWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingAccessWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingAccessWant(30, 1, 1, 1, 7, 15, 0, 1, 4, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingAccessWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingAccessWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingAccessWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingAccessWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0)},
		{name: "mount ACL refused", fault: "role-mount-acl-refused", detail: "direct cross-access precondition is unavailable", want: strictResourceSharingAccessWant(55, 1, 1, 1, 18, 25, 1, 2, 6, 0)},
		{name: "owner ACL refused", fault: "role-owner-acl-refused", detail: "direct cross-access precondition is unavailable", want: strictResourceSharingAccessWant(57, 1, 1, 1, 19, 25, 2, 2, 6, 0)},
		{name: "cross-access GET denied", fault: "role-cross-get-denied", detail: "instance-role profile cannot be established", want: strictResourceSharingAccessWant(56, 1, 1, 1, 19, 25, 1, 2, 6, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingAccessWant(50, 1, 1, 1, 17, 23, 0, 1, 6, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingAccessWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRoleFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRoleCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingRoleFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "mount shared owner", fault: "role-mount-shared-owner", detail: "owner-on-mount share-access does not contain exactly DAV:read", want: strictResourceSharingAccessWant(59, 1, 1, 1, 20, 26, 2, 2, 6, 0)},
		{name: "mount wrong access", fault: "role-mount-wrong-access", detail: "mount share-access does not contain exactly DAV:read", want: strictResourceSharingAccessWant(52, 1, 1, 1, 16, 25, 0, 2, 6, 0)},
		{name: "share access missing", fault: "role-share-access-missing", detail: "mount share-access omitted required", want: strictResourceSharingAccessWant(52, 1, 1, 1, 16, 25, 0, 2, 6, 0)},
		{name: "owner reads sharee role", fault: "role-owner-read-bob", detail: "sharee-on-owner share-access does not contain exactly DAV:shared-owner", want: strictResourceSharingAccessWant(61, 1, 1, 1, 20, 28, 2, 2, 6, 0)},
		{name: "owner instance principal dependent", fault: "role-owner-read-alice", detail: "owner-on-owner share-access does not contain exactly DAV:shared-owner", want: strictResourceSharingAccessWant(62, 1, 1, 1, 20, 29, 2, 2, 6, 0)},
		{name: "read-only owner write allowed", fault: "role-mount-readonly-allowed", detail: "returned HTTP 201 for the owner on a read instance", want: strictResourceSharingAccessWant(77, 1, 1, 2, 26, 35, 2, 2, 8, 0)},
		{name: "read-only hidden object", fault: "role-mount-readonly-hidden", detail: "mount postcondition GET returned HTTP 200", want: strictResourceSharingAccessWant(78, 1, 1, 2, 27, 35, 2, 2, 8, 0)},
		{name: "read-write owner write denied", fault: "role-mount-readwrite-denied", detail: "returned HTTP 403 for the owner on a read-write instance", want: strictResourceSharingAccessWant(177, 2, 2, 5, 64, 78, 4, 4, 18, 0)},
		{name: "read-write owner reflection missing", fault: "role-mount-readwrite-owner-missing", detail: "owner reflection returned HTTP 404", want: strictResourceSharingAccessWant(179, 2, 2, 5, 66, 78, 4, 4, 18, 0)},
		{name: "read-write owner reflection mismatch", fault: "role-mount-write-mismatch", detail: "owner reflection changed or returned different calendar data", want: strictResourceSharingAccessWant(179, 2, 2, 5, 66, 78, 4, 4, 18, 0)},
		{name: "owner-instance write denied", fault: "role-owner-write-denied", detail: "returned HTTP 403 despite the independent direct read-write ACL grant", want: strictResourceSharingAccessWant(90, 1, 1, 3, 32, 39, 2, 2, 10, 0)},
		{name: "owner-instance mount reflection missing", fault: "role-owner-write-mount-missing", detail: "mount reflection returned HTTP 404", want: strictResourceSharingAccessWant(92, 1, 1, 3, 34, 39, 2, 2, 10, 0)},
		{name: "owner-instance mount reflection mismatch", fault: "role-owner-write-mismatch", detail: "mount reflection changed or returned different calendar data", want: strictResourceSharingAccessWant(92, 1, 1, 3, 34, 39, 2, 2, 10, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRoleFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRoleCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingRoleCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup calendar", want: strictResourceSharingAccessWant(98, 1, 1, 3, 36, 43, 2, 2, 10, 0), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden baseline residual", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAccessWant(102, 1, 1, 3, 38, 45, 2, 2, 10, 0), residual: [5]int{0, 1, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRoleFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRoleCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingRoleProfileReferences(t *testing.T) {
	if len(strictResourceSharingRoleProfiles) != 2 || strictResourceSharingRoleProfiles[0].access != "read" || strictResourceSharingRoleProfiles[1].access != "read-write" {
		t.Fatalf("role profiles = %+v, want read-only followed by read-write", strictResourceSharingRoleProfiles)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"resource-sharing": true, "calendar-access": true, "acl": true}, HasACL: true, HasCalendar: true, CalendarHome: "/calendars/alice/", CalendarHomeSet: []string{"/calendars/alice/"}, CurrentPrincipal: "/principals/alice/", HasSecondUser: true}
	if !strictResourceSharingRoleRequired(features) {
		t.Errorf("complete role requirements were rejected")
	}
	features.HasACL = false
	if strictResourceSharingRoleRequired(features) {
		t.Errorf("role case does not require ACL for explicit cross-access grants")
	}
}

func TestStrictResourceSharingRoleDocumentReferences(t *testing.T) {
	for _, test := range []struct {
		access     string
		wantWrite  bool
		wantBind   bool
		wantUnbind bool
	}{
		{access: "read", wantWrite: false, wantBind: false, wantUnbind: false},
		{access: "read-write", wantWrite: true, wantBind: true, wantUnbind: true},
	} {
		root, err := strictParseXML(strictResourceSharingRoleACL("/principals/alice/", "/principals/bob/", test.access))
		if err != nil {
			t.Fatal(err)
		}
		aces := strictXMLChildren(root, davNamespace, "ace")
		if len(aces) != 2 {
			t.Fatalf("ACL contains %d ACEs, want two", len(aces))
		}
		grant := strictXMLFirst(aces[1], davNamespace, "grant")
		privileges := strictXMLChildren(grant, davNamespace, "privilege")
		values := map[string]bool{}
		for _, privilege := range privileges {
			for _, child := range privilege.Children {
				values[child.Name.Local] = true
			}
		}
		if values["read"] != true || values["read-current-user-privilege-set"] != true || values["write"] != test.wantWrite || values["bind"] != test.wantBind || values["unbind"] != test.wantUnbind {
			t.Errorf("%s ACL privileges = %v", test.access, values)
		}
	}
}

func TestStrictResourceSharingRoleWireReferences(t *testing.T) {
	fake := newStrictResourceSharingRoleFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingRoleCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	requests := fake.role.requests
	if len(requests) != 8 {
		t.Fatalf("role requests = %d, want eight", len(requests))
	}
	methods := []string{"ACL", "ACL", http.MethodPut, http.MethodPut, "ACL", "ACL", http.MethodPut, http.MethodPut}
	for index, request := range requests {
		if request.method != methods[index] {
			t.Errorf("request %d method = %s, want %s", index, request.method, methods[index])
		}
		switch request.method {
		case "ACL":
			if request.contentType != "application/xml; charset=utf-8" {
				t.Errorf("ACL %s Content-Type = %q", request.path, request.contentType)
			}
			if index%4 == 0 && !strings.Contains(string(request.body), "/principals/alice/") || index%4 == 1 && !strings.Contains(string(request.body), "/principals/bob/") {
				t.Errorf("ACL %s has wrong grantee document: %s", request.path, request.body)
			}
		case http.MethodPut:
			if request.contentType != "text/calendar; charset=utf-8" {
				t.Errorf("PUT %s Content-Type = %q", request.path, request.contentType)
			}
			if index%4 == 2 && !strings.HasSuffix(request.path, "owner-cross-write.ics") || index%4 == 3 && !strings.HasSuffix(request.path, "owner-instance-write.ics") {
				t.Errorf("unexpected role PUT path %s", request.path)
			}
			if index%4 == 2 && !strings.Contains(request.path, "/calendars/bob/") || index%4 == 3 && !strings.Contains(request.path, "/calendars/alice/") {
				t.Errorf("role PUT targeted the wrong instance %s", request.path)
			}
		}
	}
}

func TestStrictResourceSharingRoleRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingRoleCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
