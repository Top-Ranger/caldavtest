package groups

import (
	"context"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingTransferCaseID = "19l.9-sharing-property-transfers"

func strictResourceSharingTransferWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches, copies, moves int) strictResourceSharingEnforcementCounters {
	want := strictResourceSharingAccessWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes, proppatches)
	want.copies = copies
	want.moves = moves
	return want
}

func TestStrictResourceSharingTransferCompliant(t *testing.T) {
	full := strictResourceSharingTransferWant(241, 3, 3, 3, 83, 111, 0, 6, 26, 0, 3, 3)
	for _, test := range []struct {
		name  string
		fault string
		setup func(*strictResourceSharingEnforcementFake)
		want  strictResourceSharingEnforcementCounters
		notes []string
	}{
		{name: "default", fault: "default", want: full, notes: []string{"COPY returned HTTP 201", "MOVE returned HTTP 201"}},
		{name: "status 204", fault: "transfer-status-204", want: full, notes: []string{"COPY returned HTTP 204", "MOVE returned HTTP 204"}},
		{name: "semantic rewrite", fault: "transfer-semantic-rewrite", want: full},
		{name: "URI absent", fault: "transfer-uri-absent", want: full, notes: []string{"source share-resource-uri is absent", "share-resource-uri remains absent"}},
		{name: "URI URN", fault: "transfer-uri-urn", want: full, notes: []string{"urn:uuid:"}},
		{name: "mount invite empty", fault: "transfer-mount-invite-empty", want: full},
		{name: "instant", fault: "access-instant", want: strictResourceSharingTransferWant(241, 3, 3, 3, 83, 117, 0, 3, 23, 0, 3, 3), notes: []string{"server uses instant-accepted sharing"}},
		{name: "instant without notifications", fault: "access-instant", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, want: strictResourceSharingTransferWant(187, 3, 3, 3, 59, 87, 0, 3, 23, 0, 3, 3), notes: []string{"instant sharing emitted no observable invitation notification"}},
		{name: "owner notifications missing", fault: "access-owner-notifications-missing", want: strictResourceSharingTransferWant(226, 3, 3, 3, 77, 102, 0, 6, 26, 0, 3, 3), notes: []string{"owner notification collection is not advertised"}},
		{name: "explicit not shared", fault: "explicit-not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", want: full, notes: []string{"DAV:invite is omitted"}},
		{name: "abstract protected", fault: "abstract-protected", want: full},
		{name: "ACL unadvertised", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.aclFeature = false }, want: full},
		{name: "unrelated state", fault: "default", setup: strictResourceSharingInviteUnrelatedSetup, want: strictResourceSharingTransferWant(253, 3, 3, 3, 95, 111, 0, 6, 26, 0, 3, 3)},
		{name: "absolute path reply", fault: "access-reply-absolute", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingTransferFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingTransferCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusPass, "mount-write completed COPY stripping", test.want, [5]int{})
			notes := append([]string{}, test.notes...)
			notes = append(notes,
				"share-resource-uri presence is SHOULD",
				"protected sharing-property PROPPATCH behavior remains separate in 19l.9a",
				"owner completed COPY stripping",
				"mount-read completed COPY stripping",
			)
			for _, note := range notes {
				if !strings.Contains(result.Detail, note) {
					t.Errorf("detail omitted note %q", note)
				}
			}
		})
	}
}

func TestStrictResourceSharingTransferSkip(t *testing.T) {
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
		{name: "second principal missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingTransferWant(9, 0, 0, 0, 1, 8, 0, 0, 0, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingTransferWant(10, 0, 0, 0, 1, 9, 0, 0, 0, 0, 0, 0)},
		{name: "notifications undiscoverable", fault: "default", setup: func(f *strictResourceSharingEnforcementFake) { f.notifications = false }, detail: "invite-noresponse sharing has no discoverable notification collection or reply-url", want: strictResourceSharingTransferWant(30, 1, 1, 1, 7, 15, 0, 1, 4, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingTransferWant(20, 0, 1, 0, 4, 14, 0, 0, 1, 0, 0, 0)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingTransferWant(23, 1, 1, 0, 5, 14, 0, 0, 2, 0, 0, 0)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingTransferWant(24, 1, 1, 0, 5, 15, 0, 0, 2, 0, 0, 0)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingTransferWant(30, 1, 1, 1, 8, 15, 0, 0, 4, 0, 0, 0)},
		{name: "preaccept mount", fault: "access-preaccept-mount", detail: "a sharee home member already exists before accept", want: strictResourceSharingTransferWant(50, 1, 1, 1, 17, 23, 0, 1, 6, 0, 0, 0)},
		{name: "cross-origin reply", fault: "access-reply-cross-origin", detail: "outside the authenticated origin", want: strictResourceSharingTransferWant(47, 1, 1, 1, 15, 23, 0, 1, 5, 0, 0, 0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingTransferFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingTransferCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingTransferFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "COPY preserves access", fault: "transfer-copy-preserves-access", detail: "COPY preserved share-access", want: strictResourceSharingTransferWant(65, 1, 1, 1, 21, 30, 0, 2, 8, 0, 1, 0)},
		{name: "COPY preserves invite", fault: "transfer-copy-preserves-invite", detail: "COPY preserved a nonempty invite", want: strictResourceSharingTransferWant(65, 1, 1, 1, 21, 30, 0, 2, 8, 0, 1, 0)},
		{name: "COPY drops URI", fault: "transfer-copy-drops-uri", detail: "share-resource-uri was not preserved", want: strictResourceSharingTransferWant(65, 1, 1, 1, 21, 30, 0, 2, 8, 0, 1, 0)},
		{name: "MOVE drops access", fault: "transfer-move-drops-access", detail: "MOVE did not preserve share-access", want: strictResourceSharingTransferWant(78, 1, 1, 1, 27, 34, 0, 2, 10, 0, 1, 1)},
		{name: "MOVE drops invite", fault: "transfer-move-drops-invite", detail: "MOVE did not preserve invite", want: strictResourceSharingTransferWant(78, 1, 1, 1, 27, 34, 0, 2, 10, 0, 1, 1)},
		{name: "MOVE drops URI", fault: "transfer-move-drops-uri", detail: "share-resource-uri was not preserved", want: strictResourceSharingTransferWant(78, 1, 1, 1, 27, 34, 0, 2, 10, 0, 1, 1)},
		{name: "MOVE source remains", fault: "transfer-move-source-remains", detail: "MOVE source postcondition GET returned HTTP 200", want: strictResourceSharingTransferWant(76, 1, 1, 1, 27, 32, 0, 2, 10, 0, 1, 1)},
		{name: "MOVE content mismatch", fault: "transfer-move-content-mismatch", detail: "MOVE destination baseline changed or returned different calendar data", want: strictResourceSharingTransferWant(79, 1, 1, 1, 28, 34, 0, 2, 10, 0, 1, 1)},
		{name: "COPY content mismatch", fault: "transfer-copy-content-mismatch", detail: "COPY destination baseline changed or returned different calendar data", want: strictResourceSharingTransferWant(67, 1, 1, 1, 23, 30, 0, 2, 8, 0, 1, 0)},
		{name: "COPY source mutated", fault: "transfer-copy-source-mutated", detail: "source after COPY changed sharing properties", want: strictResourceSharingTransferWant(64, 1, 1, 1, 21, 29, 0, 2, 8, 0, 1, 0)},
		{name: "other instance mutated", fault: "transfer-other-instance-mutated", detail: "other instance after MOVE changed sharing properties", want: strictResourceSharingTransferWant(81, 1, 1, 1, 28, 36, 0, 2, 10, 0, 1, 1)},
		{name: "URI wrong resource", fault: "transfer-uri-wrong", detail: "does not identify the shared resource", want: strictResourceSharingTransferWant(55, 1, 1, 1, 18, 26, 0, 2, 6, 0, 0, 0)},
		{name: "URI multiple hrefs", fault: "transfer-uri-multiple", detail: "share-resource-uri must contain exactly one nonempty DAV:href", want: strictResourceSharingTransferWant(55, 1, 1, 1, 18, 26, 0, 2, 6, 0, 0, 0)},
		{name: "URI unstable after COPY", fault: "transfer-uri-unstable", detail: "urn:uuid:unstable-after-transfer", want: strictResourceSharingTransferWant(64, 1, 1, 1, 21, 29, 0, 2, 8, 0, 1, 0)},
		{name: "COPY refused", fault: "transfer-copy-refused", detail: "COPY returned HTTP 403", want: strictResourceSharingTransferWant(63, 1, 1, 1, 21, 28, 0, 2, 8, 0, 1, 0)},
		{name: "MOVE refused", fault: "transfer-move-refused", detail: "MOVE returned HTTP 403", want: strictResourceSharingTransferWant(75, 1, 1, 1, 26, 32, 0, 2, 10, 0, 1, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingTransferFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingTransferCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingTransferCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "cleanup refused", fault: "access-cleanup-refused", detail: "explicit cleanup", want: strictResourceSharingTransferWant(80, 1, 1, 1, 26, 37, 0, 2, 10, 0, 1, 1), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "hidden moved collection", fault: "access-cleanup-hidden", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingTransferWant(86, 1, 1, 1, 29, 40, 0, 2, 10, 0, 1, 1), residual: [5]int{1, 0, 0, 0, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingTransferFake(test.fault)
			result := runStrictResourceSharingCase(t, fake, strictResourceSharingTransferCaseID)
			strictResourceSharingAccessCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingTransferProfileReferences(t *testing.T) {
	if len(strictResourceSharingTransferProfiles) != 3 {
		t.Fatalf("transfer profiles = %d, want three", len(strictResourceSharingTransferProfiles))
	}
	want := []strictResourceSharingAccessProfile{{name: "owner", access: "read-write"}, {name: "mount-read", access: "read"}, {name: "mount-write", access: "read-write"}}
	for index := range want {
		if strictResourceSharingTransferProfiles[index] != want[index] {
			t.Errorf("profile %d = %+v, want %+v", index, strictResourceSharingTransferProfiles[index], want[index])
		}
	}
	features := &discovery.Features{DAVTokens: map[string]bool{"resource-sharing": true, "calendar-access": true}, HasCalendar: true, CalendarHome: "/calendars/alice/", CalendarHomeSet: []string{"/calendars/alice/"}, CurrentPrincipal: "/principals/alice/", HasSecondUser: true}
	if !strictResourceSharingTransferRequired(features) {
		t.Errorf("transfer case incorrectly requires ACL")
	}
	features.HasSecondUser = false
	if strictResourceSharingTransferRequired(features) {
		t.Errorf("transfer case accepted a missing second user")
	}
}

func TestStrictResourceSharingTransferDocumentReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	original := "/calendars/alice/shared"
	for _, test := range []struct {
		value string
		want  string
	}{
		{value: original, want: "original:" + original},
		{value: "http://example.test" + original, want: "original:" + original},
		{value: "urn:uuid:shared-resource", want: "opaque:urn:uuid:shared-resource"},
	} {
		got, err := strictResourceSharingInviteResourceURI(cl, original, test.value)
		if err != nil || got != test.want {
			t.Errorf("resource URI %q = %q, %v; want %q", test.value, got, err, test.want)
		}
	}
	if _, err := strictResourceSharingInviteResourceURI(cl, original, "/calendars/alice/other"); err == nil {
		t.Errorf("wrong original-resource URI was accepted")
	}
}

func TestStrictResourceSharingTransferWireReferences(t *testing.T) {
	fake := newStrictResourceSharingTransferFake("default")
	result := runStrictResourceSharingCase(t, fake, strictResourceSharingTransferCaseID)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	requests := fake.transfer.requests
	if len(requests) != 6 {
		t.Fatalf("transfer requests = %d, want six", len(requests))
	}
	destinations := []string{"owner-copy", "owner-move", "mount-read-copy", "mount-read-move", "mount-write-copy", "mount-write-move"}
	for index, request := range requests {
		wantMethod := "COPY"
		if index%2 == 1 {
			wantMethod = "MOVE"
		}
		if request.method != wantMethod {
			t.Errorf("request %d method = %s, want %s", index, request.method, wantMethod)
		}
		if !strings.HasSuffix(request.destination, destinations[index]) {
			t.Errorf("request %d destination = %s, want suffix %s", index, request.destination, destinations[index])
		}
		if !strings.HasPrefix(request.destinationHeader, "http://") {
			t.Errorf("request %d Destination = %q, want absolute same-origin URL", index, request.destinationHeader)
		}
		if request.overwrite != "F" || request.depth != "infinity" {
			t.Errorf("request %d Overwrite/Depth = %q/%q", index, request.overwrite, request.depth)
		}
		if index%2 == 0 && index+1 < len(requests) && requests[index+1].source != request.source {
			t.Errorf("COPY/MOVE source changed within profile %d", index/2)
		}
		wantHome := "/calendars/bob/"
		if index < 2 {
			wantHome = "/calendars/alice/"
		}
		if !strings.Contains(request.source, wantHome) || !strings.Contains(request.destination, wantHome) {
			t.Errorf("request %d source/destination = %s/%s, want home %s", index, request.source, request.destination, wantHome)
		}
	}
}

func TestStrictResourceSharingTransferRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingTransferCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive || results[0].Case.Group != "sharing-dav" {
		t.Fatalf("registration results = %+v", results)
	}
}
