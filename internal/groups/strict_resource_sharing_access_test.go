package groups

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingAccessCaseID = "19l.8-shared-access-per-instance-properties"

func strictResourceSharingAccessWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches int) strictResourceSharingEnforcementCounters {
	want := strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes)
	want.proppatches = proppatches
	return want
}

func strictResourceSharingAccessCheckResult(t *testing.T, result harness.Result, fake *strictResourceSharingEnforcementFake, status harness.Status, detail string, want strictResourceSharingEnforcementCounters, residual [5]int) {
	t.Helper()
	strictResourceSharingEnforcementCheckResult(t, result, fake, status, detail, want, residual)
	if status == harness.StatusFail && !strings.Contains(result.Detail, "1 assertion(s) failed:") {
		t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
	}
}

func TestStrictResourceSharingAccessCompliant(t *testing.T) {
	full := strictResourceSharingAccessWant(170, 2, 2, 4, 60, 80, 0, 4, 16, 2)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", fault: "default", want: full, notes: []string{"refused the ordinary content write with HTTP 403", "accepted DAV:displayname and propagated"}},
		{name: "read-write status 200", fault: "access-readwrite-status-200", want: full, notes: []string{"child PUT returned HTTP 200"}},
		{name: "read-write status 204", fault: "access-readwrite-status-204", want: full, notes: []string{"child PUT returned HTTP 204"}},
		{name: "read-only status 404", fault: "access-readonly-status-404", want: full, notes: []string{"refused the ordinary content write with HTTP 404"}},
		{name: "read-only status 405", fault: "access-readonly-status-405", want: full, notes: []string{"refused the ordinary content write with HTTP 405"}},
		{name: "semantic owner rewrite", fault: "access-readwrite-semantic-rewrite", want: full},
		{name: "accept status 200", fault: "access-accept-status-200", want: full, notes: []string{"accept returned HTTP 200"}},
		{name: "accept status 204", fault: "access-accept-status-204", want: full, notes: []string{"accept returned HTTP 204"}},
		{name: "invite retained", fault: "access-invite-retained", want: strictResourceSharingAccessWant(174, 2, 2, 4, 64, 80, 0, 4, 16, 2)},
		{name: "live refused", fault: "access-live-refused", want: full, notes: []string{"refused the DAV:displayname probe without mutation"}},
		{name: "live high-level refused", fault: "access-live-high-level-refused", want: full, notes: []string{"refused the DAV:displayname probe without mutation", "PROPPATCH returned HTTP 403"}},
		{name: "instant", fault: "access-instant", want: strictResourceSharingAccessWant(170, 2, 2, 4, 60, 84, 0, 2, 14, 2), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingAccessWant(118, 2, 2, 4, 36, 56, 0, 2, 14, 2), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingAccessWant(152, 2, 2, 4, 52, 70, 0, 4, 16, 2), notes: []string{"owner notification collection is not advertised"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full, notes: []string{"DAV:invite is omitted"}},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingAccessWant(182, 2, 2, 4, 72, 80, 0, 4, 16, 2)},
		{name: "absolute path reply", fault: "access-reply-absolute", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingAccessFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAccessCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "read-only completed access enforcement", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes,
				"arbitrary dead properties are only MAY per-instance",
				"live properties MUST NOT be per-instance",
				"instance-dependent sharing roles remain separate in 19l.8a",
				"confirmed a designated per-instance dead property",
				"read-write completed access enforcement",
			)
			for _, note := range notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingAccessSkip(t *testing.T) {
	zero := strictResourceSharingEnforcementCounters{}
	full := strictResourceSharingAccessWant(170, 2, 2, 4, 60, 80, 0, 4, 16, 2)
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingAccessWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingAccessWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingAccessWant(30, 1, 1, 1, 7, 15, 0, 1, 4, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingAccessWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingAccessWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingAccessWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingAccessWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingAccessWant(50, 1, 1, 1, 17, 23, 0, 1, 6, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingAccessWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0)},
		{name: "dead property refused", fault: "access-dead-refused", detail: "no designated per-instance property was confirmed", want: full},
		{name: "dead property propagated", fault: "access-dead-propagated", detail: "no designated per-instance property was confirmed", want: full},
		{name: "dead property high-level refused", fault: "access-dead-high-level-refused", detail: "no designated per-instance property was confirmed", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingAccessFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAccessCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingAccessFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "read-write refused", fault: "access-readwrite-refused", detail: "returned HTTP 403, want successful read-write creation", want: strictResourceSharingAccessWant(69, 1, 1, 2, 24, 31, 0, 2, 8, 0)},
		{name: "read-write owner missing", fault: "access-readwrite-owner-missing", detail: "owner reflection returned HTTP 404", want: strictResourceSharingAccessWant(71, 1, 1, 2, 26, 31, 0, 2, 8, 0)},
		{name: "read-write owner mismatch", fault: "access-readwrite-owner-mismatch", detail: "owner reflection changed or returned different calendar data", want: strictResourceSharingAccessWant(71, 1, 1, 2, 26, 31, 0, 2, 8, 0)},
		{name: "read-write mount mismatch", fault: "access-readwrite-mount-mismatch", detail: "mount read-back changed or returned different calendar data", want: strictResourceSharingAccessWant(70, 1, 1, 2, 25, 31, 0, 2, 8, 0)},
		{name: "read-only accepted", fault: "access-readonly-accepted", detail: "returned HTTP 201, want a recorded 4xx refusal", want: strictResourceSharingAccessWant(153, 2, 2, 4, 54, 70, 0, 4, 16, 1)},
		{name: "read-only hidden mount object", fault: "access-readonly-hidden", detail: "mount postcondition GET returned HTTP 200", want: strictResourceSharingAccessWant(154, 2, 2, 4, 55, 70, 0, 4, 16, 1)},
		{name: "read-only hidden owner object", fault: "access-readonly-owner-hidden", detail: "owner postcondition GET returned HTTP 200", want: strictResourceSharingAccessWant(156, 2, 2, 4, 56, 71, 0, 4, 16, 1)},
		{name: "read-only baseline change", fault: "access-readonly-baseline-change", detail: "owner baseline preservation changed or returned different calendar data", want: strictResourceSharingAccessWant(158, 2, 2, 4, 57, 72, 0, 4, 16, 1)},
		{name: "read-only status 500", fault: "access-readonly-status-500", detail: "returned HTTP 500, want a recorded 4xx refusal", want: strictResourceSharingAccessWant(153, 2, 2, 4, 54, 70, 0, 4, 16, 1)},
		{name: "live per-instance", fault: "access-live-per-instance", detail: "live properties MUST NOT be per-instance", want: strictResourceSharingAccessWant(84, 1, 1, 2, 30, 39, 0, 2, 8, 1)},
		{name: "live refused mutation", fault: "access-live-refused-mutation", detail: "refused DAV:displayname but changed", want: strictResourceSharingAccessWant(84, 1, 1, 2, 30, 39, 0, 2, 8, 1)},
		{name: "live read-back missing", fault: "access-live-readback-missing", detail: "accepted DAV:displayname but mount read-back", want: strictResourceSharingAccessWant(84, 1, 1, 2, 30, 39, 0, 2, 8, 1)},
		{name: "live owner mismatch", fault: "access-live-owner-mismatch", detail: "wrong-owner-live-value", want: strictResourceSharingAccessWant(84, 1, 1, 2, 30, 39, 0, 2, 8, 1)},
		{name: "dead read-back missing", fault: "access-dead-readback-missing", detail: "accepted the candidate dead property but mount read-back", want: strictResourceSharingAccessWant(170, 2, 2, 4, 60, 80, 0, 4, 16, 2)},
		{name: "dead refused mutation", fault: "access-dead-refused-mutation", detail: "refused the candidate dead property but changed", want: strictResourceSharingAccessWant(170, 2, 2, 4, 60, 80, 0, 4, 16, 2)},
		{name: "dead owner mutation", fault: "access-dead-owner-mutation", detail: "changed the owner candidate", want: strictResourceSharingAccessWant(170, 2, 2, 4, 60, 80, 0, 4, 16, 2)},
		{name: "mount missing", fault: "access-mount-missing", detail: "mount discovery found 0 new home members", want: strictResourceSharingAccessWant(49, 1, 1, 1, 15, 24, 0, 2, 5, 0)},
		{name: "accept status 500", fault: "access-accept-status-500", detail: "accept returned HTTP 500", want: strictResourceSharingAccessWant(48, 1, 1, 1, 15, 23, 0, 2, 5, 0)},
		{name: "wrong access", fault: "access-wrong-access", detail: "initial invite status/access = invite-noresponse/read", want: strictResourceSharingAccessWant(44, 1, 1, 1, 14, 21, 0, 1, 5, 0)},
		{name: "invitation missing reply", fault: "access-invite-missing-reply", detail: "new invite notification has no reply-url", want: strictResourceSharingAccessWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0)},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "fresh fixture has a nonempty or invalid DAV:invite", want: strictResourceSharingAccessWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "initial share-access = {DAV:}shared-owner", want: strictResourceSharingAccessWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingAccessFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAccessCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingAccessCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup calendar", want: strictResourceSharingAccessWant(82, 1, 1, 2, 28, 39, 0, 2, 8, 1), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden baseline residual", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingAccessWant(86, 1, 1, 2, 30, 41, 0, 2, 8, 1), residual: [5]int{0, 1, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingAccessFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingAccessCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingAccessProfileReferences(t *testing.T) {
	if len(strictResourceSharingAccessProfiles) != 2 {
		t.Fatalf("profiles = %d, want two", len(strictResourceSharingAccessProfiles))
	}
	seen := map[string]bool{}
	for index, profile := range strictResourceSharingAccessProfiles {
		if seen[profile.name] {
			t.Errorf("duplicate profile %q", profile.name)
		}
		seen[profile.name] = true
		if index == 0 && profile.access != "read-write" || index == 1 && profile.access != "read" {
			t.Errorf("profile %d = %+v, want read-write followed by read-only", index, profile)
		}
	}
	dead := strictSharingPropertyName{space: strictResourceSharingAccessPropertyNamespace, local: "per-instance"}
	live := strictSharingPropertyName{space: davNamespace, local: "displayname"}
	if dead.space == live.space || dead.local == live.local {
		t.Errorf("dead and live property probes are not distinct: %+v %+v", dead, live)
	}
}

func TestStrictResourceSharingAccessDocumentReferences(t *testing.T) {
	base := &strictResourceSharingEnforcementFixture{token: "access-token", principals: []*strictResourceSharingEnforcementPrincipal{{name: "owner", principal: "/principals/alice/"}, {name: "second", principal: "/principals/bob/", home: "/calendars/bob"}}}
	invite := &strictResourceSharingInviteFixture{base: base}
	share := strictResourceSharingInviteBody(invite, "addition", "read")
	root, err := strictParseXML(share)
	if err != nil {
		t.Fatal(err)
	}
	inputs := strictResourceSharingMutationInputs(root)
	if len(inputs) != 1 || inputs[0].href != "/principals/bob/" || inputs[0].access != "read" {
		t.Errorf("share inputs = %+v", inputs)
	}
	fixture := &strictResourceSharingAccessFixture{base: base}
	accept := strictResourceSharingAccessAcceptBody(fixture)
	root, err = strictParseXML(accept)
	if err != nil {
		t.Fatal(err)
	}
	if strictXMLFirst(root, davNamespace, "invite-accepted") == nil {
		t.Errorf("accept body omitted invite-accepted")
	}
	createIn := strictXMLFirst(root, davNamespace, "create-in")
	hrefs := strictXMLChildren(createIn, davNamespace, "href")
	if len(hrefs) != 1 || strictXMLText(hrefs[0]) != "/calendars/bob" {
		t.Errorf("accept create-in hrefs = %v", hrefs)
	}
	if strictXMLFirst(root, davNamespace, "slug") != nil || strictXMLFirst(root, davNamespace, "comment") != nil {
		t.Errorf("minimal accept contained optional slug or comment")
	}
	for _, test := range []struct {
		name  strictSharingPropertyName
		value string
	}{
		{name: strictSharingPropertyName{space: strictResourceSharingAccessPropertyNamespace, local: "per-instance"}, value: "dead&<value>"},
		{name: strictSharingPropertyName{space: davNamespace, local: "displayname"}, value: "live&<value>"},
	} {
		root, err = strictParseXML([]byte(strictResourceSharingAccessPropertyXML(test.name, test.value)))
		if err != nil {
			t.Fatal(err)
		}
		if root.Name.Space != test.name.space || root.Name.Local != test.name.local || strictXMLText(root) != test.value {
			t.Errorf("property XML = {%s}%s %q, want {%s}%s %q", root.Name.Space, root.Name.Local, strictXMLText(root), test.name.space, test.name.local, test.value)
		}
	}
}

func TestStrictResourceSharingAccessWireReferences(t *testing.T) {
	fake := newStrictResourceSharingAccessFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingAccessCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	requests := fake.access.requests
	if len(requests) != 8 {
		t.Fatalf("recorded requests = %d, want eight", len(requests))
	}
	methods := []string{http.MethodPost, http.MethodPost, http.MethodPut, "PROPPATCH", http.MethodPost, http.MethodPost, http.MethodPut, "PROPPATCH"}
	for index, request := range requests {
		if request.method != methods[index] {
			t.Errorf("request %d method = %s, want %s", index, request.method, methods[index])
		}
		switch request.method {
		case http.MethodPost:
			if request.contentType != "application/davsharing+xml; charset=utf-8" {
				t.Errorf("POST %s Content-Type = %q", request.path, request.contentType)
			}
		case http.MethodPut:
			if request.contentType != "text/calendar; charset=utf-8" {
				t.Errorf("PUT %s Content-Type = %q", request.path, request.contentType)
			}
			if !strings.HasSuffix(request.path, "readwrite-write.ics") && !strings.HasSuffix(request.path, "readonly-write.ics") {
				t.Errorf("unexpected child PUT path %s", request.path)
			}
		case "PROPPATCH":
			if request.contentType != "application/xml; charset=utf-8" {
				t.Errorf("PROPPATCH %s Content-Type = %q", request.path, request.contentType)
			}
			if index == 3 && !strings.Contains(string(request.body), `xmlns:D="DAV:"`) {
				t.Errorf("live-property wire body = %s", request.body)
			}
			if index == 7 && !strings.Contains(string(request.body), strictResourceSharingAccessPropertyNamespace) {
				t.Errorf("dead-property wire body = %s", request.body)
			}
		}
	}
}

func TestStrictResourceSharingAccessRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingAccessCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
