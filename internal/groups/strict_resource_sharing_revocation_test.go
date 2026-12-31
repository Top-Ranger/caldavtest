package groups

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictResourceSharingRevocationCaseID = "19l.10a-revocation-access-denial"

func strictResourceSharingRevocationWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingAccessWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches)
}

func TestStrictResourceSharingRevocationCompliant(t *testing.T) {
	full := strictResourceSharingRevocationWant(192, 2, 2, 10, 70, 87, 0, 5, 16, 0)
	hidden := strictResourceSharingRevocationWant(189, 2, 2, 10, 70, 84, 0, 5, 16, 0)
	for _, test := range []struct {
		name      string
		fault     string
		setup     func(*strictResourceSharingEnforcementFake)
		want      strictResourceSharingEnforcementCounters
		notes     []string
		countNote string
		count     int
	}{
		{name: "default", fault: "default", want: full, countNote: "literal owner invite status invite-declined", count: 1},
		{name: "additional alias", fault: "revocation-additional-alias", want: strictResourceSharingRevocationWant(228, 2, 2, 14, 86, 97, 0, 5, 22, 0), countNote: "discovered 2 share-created aliases", count: 2},
		{name: "status 404", fault: "revocation-status-404", want: hidden, notes: []string{"recorded existence-hiding HTTP 404"}},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: hidden, notes: []string{"recorded existence-hiding HTTP 404"}},
		{name: "instant", fault: "access-instant", want: strictResourceSharingRevocationWant(192, 2, 2, 10, 70, 91, 0, 3, 14, 0), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingRevocationWant(140, 2, 2, 10, 46, 63, 0, 3, 14, 0), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingRevocationWant(174, 2, 2, 10, 62, 77, 0, 5, 16, 0), notes: []string{"owner notification collection is not advertised"}},
		{name: "owner mount removed", fault: "revocation-owner-mount-removed", want: full},
		{name: "delete status 200", fault: "revocation-delete-status-200", want: full, notes: []string{"sharee mount DELETE returned HTTP 200"}},
		{name: "literal noresponse", fault: "revocation-literal-noresponse", want: full, countNote: "literal owner invite status invite-noresponse", count: 1},
		{name: "semantic rewrite", fault: "revocation-semantic-rewrite", want: full},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "absolute reply", fault: "access-reply-absolute", want: full},
		{name: "accept status 200", fault: "access-accept-status-200", want: full, notes: []string{"accept returned HTTP 200"}},
		{name: "accept status 204", fault: "access-accept-status-204", want: full, notes: []string{"accept returned HTTP 204"}},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingRevocationWant(204, 2, 2, 10, 82, 87, 0, 5, 16, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRevocationFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "completed post-transition read/write denial", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes, "section 4.3 defines no-access as revocation", "direct owner-URI probes are negative alternate-path checks only")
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

func TestStrictResourceSharingRevocationSkip(t *testing.T) {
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingRevocationWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingRevocationWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingRevocationWant(34, 1, 1, 2, 9, 16, 0, 1, 4, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingRevocationWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingRevocationWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingRevocationWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingRevocationWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingRevocationWant(55, 1, 1, 2, 19, 25, 0, 1, 6, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingRevocationWant(51, 1, 1, 2, 17, 24, 0, 1, 5, 0)},
		{name: "direct read grant", fault: "revocation-direct-read", detail: "separate direct read access or an inconclusive precondition", want: strictResourceSharingRevocationWant(32, 1, 1, 1, 10, 15, 0, 0, 4, 0)},
		{name: "direct write grant", fault: "revocation-direct-write", detail: "separate direct write access or an inconclusive precondition", want: strictResourceSharingRevocationWant(35, 1, 1, 2, 11, 15, 0, 0, 5, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRevocationFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingRevocationFailures(t *testing.T) {
	denial := strictResourceSharingRevocationWant(83, 1, 1, 3, 30, 37, 0, 3, 8, 0)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "control refused", fault: "revocation-control-refused", detail: "accepted-mount control returned HTTP 403", want: strictResourceSharingRevocationWant(68, 1, 1, 3, 24, 29, 0, 2, 8, 0)},
		{name: "GET allowed", fault: "revocation-get-allowed", detail: "returned HTTP 200, want 403", want: denial},
		{name: "additional alias GET allowed", fault: "revocation-alias-get-allowed", detail: "mount-owner-alias/baseline.ics returned HTTP 200", want: strictResourceSharingRevocationWant(101, 1, 1, 5, 38, 42, 0, 3, 11, 0)},
		{name: "PUT allowed", fault: "revocation-put-allowed", detail: "returned HTTP 204, want 403", want: strictResourceSharingRevocationWant(84, 1, 1, 4, 30, 37, 0, 3, 8, 0)},
		{name: "status 500", fault: "revocation-status-500", detail: "returned HTTP 500, want 403", want: denial},
		{name: "denial malformed", fault: "revocation-denial-malformed", detail: "returned malformed error XML", want: denial},
		{name: "denial root", fault: "revocation-denial-root", detail: "403 body root is not DAV:error", want: denial},
		{name: "denial missing need", fault: "revocation-denial-missing-need", detail: "omitted direct DAV:need-privileges", want: denial},
		{name: "denial wrong target", fault: "revocation-denial-wrong-target", detail: "need-privileges does not identify", want: denial},
		{name: "denial wrong privilege", fault: "revocation-denial-wrong-privilege", detail: "need-privileges does not identify", want: denial},
		{name: "denial leak", fault: "revocation-denial-leak", detail: "leaked calendar data in the denial response", want: denial},
		{name: "owner mutation", fault: "revocation-owner-mutation", detail: "owner semantic read-back changed or returned different calendar data", want: strictResourceSharingRevocationWant(87, 1, 1, 5, 32, 37, 0, 3, 8, 0)},
		{name: "sharing mutation", fault: "revocation-sharing-mutation", detail: "changed owner collection sharing state or ordered ACL", want: strictResourceSharingRevocationWant(96, 1, 1, 5, 35, 43, 0, 3, 8, 0)},
		{name: "home mutation", fault: "revocation-home-mutation", detail: "changed owner calendar-home membership or sharing properties", want: strictResourceSharingRevocationWant(98, 1, 1, 5, 36, 43, 0, 3, 9, 0)},
		{name: "notification mutation", fault: "revocation-notification-mutation", detail: "changed owner notifications", want: strictResourceSharingRevocationWant(96, 1, 1, 5, 35, 43, 0, 3, 8, 0)},
		{name: "invite retained", fault: "revocation-invite-retained", detail: "DAV:invite contains 1 sharees after no-access revocation", want: strictResourceSharingRevocationWant(73, 1, 1, 3, 26, 31, 0, 3, 8, 0)},
		{name: "post refused", fault: "revocation-post-refused", detail: "no-access POST returned HTTP 403", want: strictResourceSharingRevocationWant(71, 1, 1, 3, 26, 29, 0, 3, 8, 0)},
		{name: "delete refused", fault: "revocation-delete-refused", detail: "sharee mount DELETE returned HTTP 403", want: strictResourceSharingRevocationWant(167, 2, 2, 8, 61, 72, 0, 5, 17, 0)},
		{name: "mount remains", fault: "revocation-mount-remains", detail: "removed mount remains after DELETE: GET 403 PROPFIND 207", want: strictResourceSharingRevocationWant(170, 2, 2, 8, 62, 74, 0, 5, 17, 0)},
		{name: "status retained", fault: "revocation-status-retained", detail: "owner invite status remained", want: strictResourceSharingRevocationWant(171, 2, 2, 8, 62, 75, 0, 5, 17, 0)},
		{name: "status unknown", fault: "revocation-status-unknown", detail: "has no recognized invitation status", want: strictResourceSharingRevocationWant(171, 2, 2, 8, 62, 75, 0, 5, 17, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRevocationFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingRevocationCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup calendar", want: strictResourceSharingRevocationWant(94, 1, 1, 5, 33, 43, 0, 3, 8, 0), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden baseline", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingRevocationWant(98, 1, 1, 5, 35, 45, 0, 3, 8, 0), residual: [5]int{0, 1, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingRevocationFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingRevocationProfileReferences(t *testing.T) {
	want := []strictResourceSharingAccessProfile{{name: "owner-revocation", access: "read-write"}, {name: "sharee-removal", access: "read-write"}}
	if len(strictResourceSharingRevocationProfiles) != len(want) {
		t.Fatalf("revocation profiles = %+v", strictResourceSharingRevocationProfiles)
	}
	for index := range want {
		if strictResourceSharingRevocationProfiles[index] != want[index] {
			t.Errorf("profile %d = %+v, want %+v", index, strictResourceSharingRevocationProfiles[index], want[index])
		}
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"resource-sharing": true, "calendar-access": true}, HasCalendar: true, CalendarHome: "/calendars/alice/", CalendarHomeSet: []string{"/calendars/alice/"}, CurrentPrincipal: "/principals/alice/", HasSecondUser: true}
	if !strictResourceSharingRevocationRequired(features) {
		t.Errorf("revocation case incorrectly requires ACL")
	}
	features.HasSecondUser = false
	if strictResourceSharingRevocationRequired(features) {
		t.Errorf("revocation case accepted a missing second user")
	}
}

func strictResourceSharingRevocationReferenceDenial(target, privilege string) string {
	return `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + target + `</D:href><D:privilege><D:` + privilege + `/></D:privilege></D:resource></D:need-privileges></D:error>`
}

func TestStrictResourceSharingRevocationDenialReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	target := "/calendars/alice/shared/baseline.ics"
	validRead := strictResourceSharingRevocationReferenceDenial(target, "read")
	for _, test := range []struct {
		name      string
		status    int
		body      string
		privilege string
		want      harness.Status
	}{
		{name: "read", status: http.StatusForbidden, body: validRead, privilege: "read", want: harness.StatusPass},
		{name: "write content", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial(target, "write-content"), privilege: "write-content", want: harness.StatusPass},
		{name: "aggregate write", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial(target, "write"), privilege: "write-content", want: harness.StatusPass},
		{name: "all", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial(target, "all"), privilege: "read", want: harness.StatusPass},
		{name: "absolute href", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial("http://example.test"+target, "read"), privilege: "read", want: harness.StatusPass},
		{name: "hidden", status: http.StatusNotFound, privilege: "read", want: harness.StatusPass},
		{name: "allowed", status: http.StatusOK, body: "BEGIN:VCALENDAR", privilege: "read", want: harness.StatusFail},
		{name: "malformed", status: http.StatusForbidden, body: `<D:error`, privilege: "read", want: harness.StatusFail},
		{name: "wrong root", status: http.StatusForbidden, body: `<D:wrong xmlns:D="DAV:"/>`, privilege: "read", want: harness.StatusFail},
		{name: "missing need", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"/>`, privilege: "read", want: harness.StatusFail},
		{name: "wrong target", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial("/calendars/alice/other", "read"), privilege: "read", want: harness.StatusFail},
		{name: "wrong privilege", status: http.StatusForbidden, body: strictResourceSharingRevocationReferenceDenial(target, "write-content"), privilege: "read", want: harness.StatusFail},
		{name: "hidden leak", status: http.StatusNotFound, body: "BEGIN:VCALENDAR", privilege: "read", want: harness.StatusFail},
		{name: "UID leak", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:comment>uid@example.test</D:comment></D:error>`, privilege: "read", want: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				_ = strictResourceSharingRevocationDenial(ht, cl, &client.Response{Status: test.status, Body: []byte(test.body)}, target, test.privilege, "reference", "uid@example.test", true)
			})
			if result.Status != test.want {
				t.Errorf("status = %s, want %s: %s", result.Status, test.want, result.Detail)
			}
		})
	}
}

func strictResourceSharingRevocationReferenceUID(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(line, "UID:") {
			return strings.TrimPrefix(line, "UID:")
		}
	}
	return ""
}

func TestStrictResourceSharingRevocationDocumentReferences(t *testing.T) {
	fixture := &strictResourceSharingAccessFixture{profile: strictResourceSharingAccessProfile{name: "owner-revocation", access: "read-write"}}
	fixture.baselineBody = icalEvent("same-uid@example.test", "20260909T090000Z", "20260909T100000Z", "Resource sharing revocation owner-revocation")
	denied := strictResourceSharingRevocationDeniedBody(fixture)
	if bytes.Equal(denied, fixture.baselineBody) {
		t.Fatal("denied overwrite body did not change the summary")
	}
	if got, want := strictResourceSharingRevocationReferenceUID(denied), strictResourceSharingRevocationReferenceUID(fixture.baselineBody); got != want || got != "same-uid@example.test" {
		t.Errorf("denied overwrite UID = %q, want %q", got, want)
	}
	if !strings.Contains(string(denied), "Denied revocation write owner-revocation") {
		t.Errorf("denied overwrite body omitted its changed summary")
	}
}

func TestStrictResourceSharingRevocationWireReferences(t *testing.T) {
	fake := newStrictResourceSharingRevocationFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	depthDeletes := 0
	revocations := 0
	directProbes := 0
	controls := 0
	deniedWrites := 0
	for _, request := range fake.revocation.requests {
		if request.method == http.MethodDelete && request.depth == "infinity" {
			depthDeletes++
			if request.user != "bob" || !strings.Contains(request.path, "strict-resource-sharing-revocation-read-write-mount") {
				t.Errorf("Depth infinity DELETE = %+v", request)
			}
		}
		if request.method == http.MethodPost && bytes.Contains(request.body, []byte("<D:no-access")) {
			revocations++
			if request.user != "alice" {
				t.Errorf("no-access POST user = %q", request.user)
			}
		}
		if request.method == http.MethodPut && strings.HasSuffix(request.path, "/direct-probe.ics") {
			directProbes++
		}
		if request.method == http.MethodPut && strings.HasSuffix(request.path, "/control.ics") {
			controls++
		}
		if request.method == http.MethodPut && bytes.Contains(request.body, []byte("Denied revocation write")) {
			deniedWrites++
			if strictResourceSharingRevocationReferenceUID(request.body) == "" {
				t.Errorf("denied write omitted UID: %+v", request)
			}
		}
	}
	if depthDeletes != 1 || revocations != 1 || directProbes != 2 || controls != 2 || deniedWrites != 4 {
		t.Errorf("wire counts Depth DELETE/no-access/direct/control/denied = %d/%d/%d/%d/%d, want 1/1/2/2/4", depthDeletes, revocations, directProbes, controls, deniedWrites)
	}
}

func TestStrictResourceSharingRevocationAdditionalAliasWireReferences(t *testing.T) {
	fake := newStrictResourceSharingRevocationFake("revocation-additional-alias")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingRevocationCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	controls := map[string]int{}
	deniedReads := map[string]int{}
	deniedWrites := map[string]int{}
	for _, request := range fake.revocation.requests {
		scenario := ""
		if strings.Contains(request.path, "-owner-alias") {
			scenario = "owner"
		} else if strings.Contains(request.path, "-sharee-alias") {
			scenario = "sharee"
		}
		if scenario == "" {
			continue
		}
		if request.method == http.MethodPut && strings.HasSuffix(request.path, "/control-1.ics") {
			controls[scenario]++
		}
		if request.method == http.MethodGet && strings.HasSuffix(request.path, "/baseline.ics") {
			deniedReads[scenario]++
		}
		if request.method == http.MethodPut && strings.HasSuffix(request.path, "/baseline.ics") && bytes.Contains(request.body, []byte("Denied revocation write")) {
			deniedWrites[scenario]++
		}
	}
	for _, scenario := range []string{"owner", "sharee"} {
		if controls[scenario] != 1 || deniedReads[scenario] != 1 || deniedWrites[scenario] != 1 {
			t.Errorf("%s secondary alias control/read/write counts = %d/%d/%d, want 1/1/1", scenario, controls[scenario], deniedReads[scenario], deniedWrites[scenario])
		}
	}
}

func TestStrictResourceSharingRevocationRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingRevocationCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
