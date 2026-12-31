package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingProtectionCaseID = "19l.9a-protected-sharing-properties"

func strictResourceSharingProtectionWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingAccessWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches)
}

func TestStrictResourceSharingProtectionCompliant(t *testing.T) {
	full := strictResourceSharingProtectionWant(122, 1, 1, 1, 44, 55, 0, 2, 6, 12)
	for _, test := range []struct {
		name      string
		fault     string
		setup     func(*strictResourceSharingEnforcementFake)
		want      strictResourceSharingEnforcementCounters
		notes     []string
		countNote string
		count     int
		absent    []string
	}{
		{name: "default", fault: "default", want: full, absent: []string{"SHOULD NOT: 19l.9a", "protected-property error omitted"}},
		{name: "alternate propstat", fault: "protection-alternate-propstat", want: full, notes: []string{"used propstat HTTP 409 instead of the usual 403"}, countNote: "protected-property error omitted", count: 12},
		{name: "no error element", fault: "protection-no-error-element", want: full, countNote: "protected-property error omitted", count: 12},
		{name: "high level", fault: "protection-high-level", want: full, notes: []string{"owner share-access set returned HTTP 403", "mount share-resource-uri remove returned HTTP 403"}},
		{name: "high level without error", fault: "protection-high-level-no-error", want: full, notes: []string{"owner share-access set returned HTTP 403"}, countNote: "did not return well-formed XML", count: 12},
		{name: "allprop includes", fault: "protection-allprop-includes", want: full, countNote: "SHOULD NOT: 19l.9a", count: 6},
		{name: "URI absent", fault: "protection-uri-absent", want: full, countNote: "share-resource-uri is absent", count: 2},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "absolute reply", fault: "access-reply-absolute", want: full},
		{name: "instant", fault: "access-instant", want: strictResourceSharingProtectionWant(122, 1, 1, 1, 44, 57, 0, 1, 5, 12), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingProtectionWant(104, 1, 1, 1, 36, 47, 0, 1, 5, 12), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingProtectionWant(117, 1, 1, 1, 42, 52, 0, 2, 6, 12), notes: []string{"owner notification collection is not advertised"}},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingProtectionWant(126, 1, 1, 1, 48, 55, 0, 2, 6, 12)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingProtectionFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingProtectionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "completed protected sharing-property set/remove refusals", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes, "MUST be protected", "allprop inclusion is SHOULD NOT", "COPY/MOVE transfers remain separate in 19l.9")
			for _, note := range notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
			if test.countNote != "" && strings.Count(result.Detail, test.countNote) != test.count {
				t.Errorf("detail count for %q = %d, want %d", test.countNote, strings.Count(result.Detail, test.countNote), test.count)
			}
			for _, note := range test.absent {
				if strings.Contains(result.Detail, note) {
					t.Errorf("detail unexpectedly contains %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingProtectionSkip(t *testing.T) {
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingProtectionWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingProtectionWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingProtectionWant(30, 1, 1, 1, 7, 15, 0, 1, 4, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingProtectionWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingProtectionWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingProtectionWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingProtectionWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingProtectionWant(50, 1, 1, 1, 17, 23, 0, 1, 6, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingProtectionWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingProtectionFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingProtectionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingProtectionFailures(t *testing.T) {
	responseFailure := strictResourceSharingProtectionWant(67, 1, 1, 1, 22, 33, 0, 2, 6, 1)
	mutationFailure := strictResourceSharingProtectionWant(65, 1, 1, 1, 20, 33, 0, 2, 6, 1)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "high-level success", fault: "protection-high-level-success", detail: "returned HTTP 200, want 207 property failure or high-level 4xx rejection", want: responseFailure},
		{name: "high-level server error", fault: "protection-high-level-server", detail: "returned HTTP 500, want 207 property failure or high-level 4xx rejection", want: responseFailure},
		{name: "malformed multistatus", fault: "protection-malformed-multistatus", detail: "returned malformed multistatus", want: responseFailure},
		{name: "missing propstat", fault: "protection-missing-propstat", detail: "omitted the failing propstat for DAV:share-access", want: responseFailure},
		{name: "successful propstat", fault: "protection-successful-propstat", detail: "unexpectedly succeeded with propstat HTTP 200", want: responseFailure},
		{name: "server propstat", fault: "protection-server-propstat", detail: "returned propstat HTTP 500, want a 4xx failure", want: responseFailure},
		{name: "extra successful propstat", fault: "protection-extra-success", detail: "contained successful propstat HTTP 200", want: responseFailure},
		{name: "target mutation", fault: "protection-mutate-target", detail: "owner changed DAV:share-access", want: mutationFailure},
		{name: "other instance mutation", fault: "protection-mutate-other", detail: "mount changed DAV:share-access", want: mutationFailure},
		{name: "displayname mutation", fault: "protection-mutate-displayname", detail: "owner changed DAV:displayname", want: mutationFailure},
		{name: "content mutation", fault: "protection-mutate-content", detail: "owner baseline changed or returned different calendar data", want: strictResourceSharingProtectionWant(66, 1, 1, 1, 21, 33, 0, 2, 6, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingProtectionFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingProtectionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingProtectionCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup calendar", want: strictResourceSharingProtectionWant(120, 1, 1, 1, 42, 55, 0, 2, 6, 12), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden baseline", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingProtectionWant(124, 1, 1, 1, 44, 57, 0, 2, 6, 12), residual: [5]int{0, 1, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingProtectionFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingProtectionCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingProtectionProfileReferences(t *testing.T) {
	if len(strictResourceSharingProtectionProfiles) != 1 || strictResourceSharingProtectionProfiles[0].name != "read-write" || strictResourceSharingProtectionProfiles[0].access != "read-write" {
		t.Fatalf("protection profiles = %+v", strictResourceSharingProtectionProfiles)
	}
	if len(strictResourceSharingProtectionProperties) != 3 || len(strictResourceSharingProtectionSnapshotProperties) != 4 {
		t.Fatalf("property counts = %d/%d", len(strictResourceSharingProtectionProperties), len(strictResourceSharingProtectionSnapshotProperties))
	}
	for index, local := range []string{"share-access", "invite", "share-resource-uri"} {
		if strictResourceSharingProtectionProperties[index].space != davNamespace || strictResourceSharingProtectionProperties[index].local != local || strictResourceSharingProtectionSnapshotProperties[index] != strictResourceSharingProtectionProperties[index] {
			t.Errorf("property %d does not match DAV:%s", index, local)
		}
	}
	if strictResourceSharingProtectionSnapshotProperties[3].local != "displayname" {
		t.Errorf("unrelated snapshot property = %q", strictResourceSharingProtectionSnapshotProperties[3].local)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"resource-sharing": true, "calendar-access": true}, HasCalendar: true, CalendarHome: "/calendars/alice/", CalendarHomeSet: []string{"/calendars/alice/"}, CurrentPrincipal: "/principals/alice/", HasSecondUser: true}
	if !strictResourceSharingProtectionRequired(features) {
		t.Errorf("protection case incorrectly requires ACL")
	}
	features.HasSecondUser = false
	if strictResourceSharingProtectionRequired(features) {
		t.Errorf("protection case accepted a missing second user")
	}
}

func TestStrictResourceSharingProtectionDocumentReferences(t *testing.T) {
	for _, name := range strictResourceSharingProtectionProperties {
		root, err := strictParseXML([]byte(strictResourceSharingProtectionSetProperty(name)))
		if err != nil || root.Name.Space != name.space || root.Name.Local != name.local {
			t.Errorf("set property DAV:%s = %+v, %v", name.local, root, err)
		}
	}
	target := strictResourceSharingProtectionTarget{label: "owner", path: "/calendars/alice/shared"}
	name := strictResourceSharingProtectionProperties[0]
	multistatus := func(code int, protectedError bool) []byte {
		body := `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/calendars/alice/shared</D:href><D:propstat><D:prop><D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access></D:prop><D:status>HTTP/1.1 ` + strictResourceSharingProtectionStatus(code) + `</D:status>`
		if protectedError {
			body += `<D:error><D:cannot-modify-protected-property/></D:error>`
		}
		return []byte(body + `</D:propstat></D:response></D:multistatus>`)
	}
	for _, test := range []struct {
		name     string
		response *client.Response
		want     harness.Status
	}{
		{name: "protected propstat", response: &client.Response{Status: 207, Body: multistatus(403, true)}, want: harness.StatusPass},
		{name: "alternate propstat", response: &client.Response{Status: 207, Body: multistatus(409, false)}, want: harness.StatusPass},
		{name: "successful propstat", response: &client.Response{Status: 207, Body: multistatus(200, false)}, want: harness.StatusFail},
		{name: "high-level refusal", response: &client.Response{Status: 403}, want: harness.StatusPass},
		{name: "high-level success", response: &client.Response{Status: 200}, want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				_ = strictResourceSharingProtectionResponse(ht, target, name, test.response, false)
			})
			if result.Status != test.want {
				t.Errorf("status = %s, want %s: %s", result.Status, test.want, result.Detail)
			}
		})
	}
}

func strictResourceSharingProtectionStatus(code int) string {
	switch code {
	case 200:
		return "200 OK"
	case 403:
		return "403 Forbidden"
	case 409:
		return "409 Conflict"
	}
	return "500 Status"
}

func TestStrictResourceSharingProtectionWireReferences(t *testing.T) {
	fake := newStrictResourceSharingProtectionFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingProtectionCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	requests := fake.protection.requests
	if len(requests) != 12 {
		t.Fatalf("PROPPATCH requests = %d, want twelve", len(requests))
	}
	for index, request := range requests {
		target := index / 6
		within := index % 6
		name := strictResourceSharingProtectionProperties[within/2]
		action := "set"
		if within%2 == 1 {
			action = "remove"
		}
		if request.local != name.local || request.action != action {
			t.Errorf("request %d = %s/%s, want %s/%s", index, request.local, request.action, name.local, action)
		}
		home := "/calendars/alice/"
		if target == 1 {
			home = "/calendars/bob/"
		}
		if !strings.Contains(request.path, home) {
			t.Errorf("request %d path = %s, want home %s", index, request.path, home)
		}
		if request.contentType != "application/xml; charset=utf-8" {
			t.Errorf("request %d Content-Type = %q", index, request.contentType)
		}
		root, err := strictParseXML(request.body)
		if err != nil || root.Name.Space != davNamespace || root.Name.Local != "propertyupdate" {
			t.Errorf("request %d body is invalid propertyupdate: %v", index, err)
			continue
		}
		container := strictXMLFirst(root, davNamespace, action)
		prop := strictXMLFirst(container, davNamespace, "prop")
		if prop == nil || len(prop.Children) != 1 || prop.Children[0].Name.Space != name.space || prop.Children[0].Name.Local != name.local {
			t.Errorf("request %d does not contain exactly DAV:%s in DAV:%s", index, name.local, action)
		}
	}
}

func TestStrictResourceSharingProtectionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingProtectionCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
