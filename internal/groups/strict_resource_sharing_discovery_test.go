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

const strictResourceSharingDiscoveryCaseID = "19l.1-sharing-capability-discovery"

func runStrictResourceSharingDiscoveryCase(t *testing.T, fake *strictResourceSharingFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var cl2 *client.Client
	if fake.secondUser && fake.client2 {
		cl2, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]bool{"calendar-access": true}
	if fake.aclFeature {
		tokens["acl"] = true
	}
	if fake.token {
		tokens["resource-sharing"] = true
	}
	currentPrincipal := ""
	if fake.currentPrincipal {
		currentPrincipal = "/principals/alice/"
	}
	home := ""
	homeSet := []string{}
	if fake.calendarHome {
		home = "/calendars/alice/"
		homeSet = []string{"/calendars/alice/"}
	}
	features := &discovery.Features{
		DAVTokens: tokens, HasACL: fake.aclFeature, HasCalendar: true, CalendarHome: home, CalendarHomeSet: homeSet,
		HasSecondUser: fake.secondUser, CurrentPrincipal: currentPrincipal,
	}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 34, FixturePrefixes: []string{"/calendars/alice/"}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingDiscoveryCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingWant(total, options, mkcalendars, puts, gets, propfinds, acls, deletes int) strictResourceSharingCounters {
	return strictResourceSharingCounters{total: total, options: options, mkcalendars: mkcalendars, puts: puts, gets: gets, propfinds: propfinds, acls: acls, deletes: deletes}
}

func strictResourceSharingCheckResult(t *testing.T, result harness.Result, fake *strictResourceSharingFake, status harness.Status, detail string, want strictResourceSharingCounters, wantCalendars, wantObjects int) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	fake.mu.Lock()
	got, calendars, objects, baseline := fake.snapshot()
	fake.mu.Unlock()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if !baseline {
		t.Errorf("unrelated calendar or object baselines changed")
	}
	if calendars != wantCalendars || objects != wantObjects {
		t.Errorf("residual = %d calendars, %d objects; want %d, %d", calendars, objects, wantCalendars, wantObjects)
	}
}

func TestStrictResourceSharingDiscoveryCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingFake)
		detail string
		note   string
		want   strictResourceSharingCounters
	}{
		{name: "default", fault: "default", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "ACL not advertised", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.aclFeature = false }, detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "DAV:acl is not advertised", want: strictResourceSharingWant(24, 3, 1, 1, 7, 8, 0, 4)},
		{name: "alternate ACL status", fault: "alternate-acl-status", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "abstract and protected share", fault: "abstract-protected", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "abstract and also appears in current-user-privilege-set", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "explicit not shared", fault: "explicit-not-shared", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "initial share-access is explicitly DAV:not-shared", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "non-owner share capable", fault: "nonowner-share-capable", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "read-only absence profile is inconclusive", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "object token absent", fault: "object-token-missing", detail: "completed token, share-privilege, and initial sharing-state discovery on 1 resources", note: "object profile is reduced", want: strictResourceSharingWant(26, 3, 1, 1, 7, 9, 1, 4)},
		{name: "home token absent", fault: "home-token-missing", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "calendar home does not advertise resource-sharing", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "non-owner inaccessible", fault: "nonowner-inaccessible", detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "non-owner profiles are reduced", want: strictResourceSharingWant(26, 3, 1, 1, 7, 9, 1, 4)},
		{name: "second home missing", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.secondHome = false }, detail: "completed token, share-privilege, and initial sharing-state discovery on 2 resources", note: "home baseline comparison is reduced", want: strictResourceSharingWant(26, 3, 1, 1, 7, 9, 1, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingDiscoveryCase(t, fake)
			strictResourceSharingCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want, 0, 0)
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingDiscoverySkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingFake)
		detail string
		want   strictResourceSharingCounters
	}{
		{name: "token not advertised", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.token = false }, detail: "not advertised", want: strictResourceSharingCounters{}},
		{name: "calendar home unavailable", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.calendarHome = false }, detail: "not advertised", want: strictResourceSharingCounters{}},
		{name: "second user not advertised", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.secondUser = false }, detail: "not advertised", want: strictResourceSharingCounters{}},
		{name: "second client unavailable", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.client2 = false }, detail: "second user is unavailable", want: strictResourceSharingCounters{}},
		{name: "current principal unavailable", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.currentPrincipal = false }, detail: "not advertised", want: strictResourceSharingCounters{}},
		{name: "second principal missing", fault: "default", setup: func(fake *strictResourceSharingFake) { fake.secondPrincipal = false }, detail: "second-user principal is unavailable", want: strictResourceSharingWant(1, 0, 0, 0, 0, 1, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingWant(10, 1, 1, 0, 1, 6, 0, 1)},
		{name: "baseline refused", fault: "baseline-refused", detail: "object baseline returned HTTP 403", want: strictResourceSharingWant(20, 2, 1, 1, 5, 7, 0, 4)},
		{name: "ACL refused", fault: "acl-refused", detail: "read-only ACL fixture returned HTTP 403", want: strictResourceSharingWant(24, 3, 1, 1, 6, 8, 1, 4)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingWant(13, 2, 1, 0, 2, 6, 0, 2)},
		{name: "all resource tokens missing", fault: "all-tokens-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingWant(13, 2, 1, 0, 2, 6, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share on the fresh fixture", want: strictResourceSharingWant(14, 2, 1, 0, 2, 7, 0, 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingDiscoveryCase(t, fake)
			strictResourceSharingCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, 0, 0)
		})
	}
}

func TestStrictResourceSharingDiscoveryFailures(t *testing.T) {
	collection := strictResourceSharingWant(14, 2, 1, 0, 2, 7, 0, 2)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "omitted required", want: collection},
		{name: "supported share duplicated", fault: "supported-duplicate", detail: "duplicate supported privilege", want: collection},
		{name: "supported propstat shape", fault: "supported-shape", detail: "invalid propstat shape", want: collection},
		{name: "current propstat shape", fault: "current-shape", detail: "invalid propstat shape", want: collection},
		{name: "current share duplicated", fault: "current-duplicate", detail: "duplicate current-user privilege", want: collection},
		{name: "current property missing", fault: "current-missing", detail: "omitted required", want: collection},
		{name: "initial access shared owner", fault: "share-access-shared-owner", detail: "want only DAV:not-shared", want: collection},
		{name: "initial access multiple values", fault: "share-access-multiple", detail: "invalid shape", want: collection},
		{name: "initial access propstat shape", fault: "share-access-shape", detail: "invalid propstat shape", want: collection},
		{name: "malformed XML", fault: "malformed-xml", detail: "returned malformed XML", want: collection},
		{name: "non-owner supported share missing", fault: "nonowner-supported-missing", detail: "non-owner supported-privilege-set omitted required", want: strictResourceSharingWant(27, 3, 1, 1, 7, 10, 1, 4)},
		{name: "non-owner current share duplicated", fault: "nonowner-current-duplicate", detail: "non-owner duplicate current-user privilege", want: strictResourceSharingWant(27, 3, 1, 1, 7, 10, 1, 4)},
		{name: "object supported share missing", fault: "object-supported-missing", detail: "owner object supported-privilege-set omitted required", want: strictResourceSharingWant(23, 3, 1, 1, 6, 8, 0, 4)},
		{name: "object current share duplicated", fault: "object-current-duplicate", detail: "owner object duplicate current-user privilege", want: strictResourceSharingWant(23, 3, 1, 1, 6, 8, 0, 4)},
		{name: "object initial access wrong", fault: "object-share-access-wrong", detail: "owner object initial share-access", want: strictResourceSharingWant(23, 3, 1, 1, 6, 8, 0, 4)},
		{name: "non-owner object supported share missing", fault: "nonowner-object-supported-missing", detail: "non-owner object non-owner supported-privilege-set omitted required", want: strictResourceSharingWant(28, 3, 1, 1, 7, 11, 1, 4)},
		{name: "ACL read-back mismatch", fault: "acl-readback-mismatch", detail: "ACL read-back changed the ACL baseline", want: strictResourceSharingWant(25, 3, 1, 1, 6, 9, 1, 4)},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "object baseline differs from the fixture", want: strictResourceSharingWant(21, 2, 1, 1, 6, 7, 0, 4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingFake(test.fault)
			result := runStrictResourceSharingDiscoveryCase(t, fake)
			strictResourceSharingCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, 0, 0)
		})
	}
}

func TestStrictResourceSharingDiscoveryCleanup(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		want          strictResourceSharingCounters
		wantCalendars int
		wantObjects   int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingWant(31, 3, 1, 1, 6, 13, 1, 6), wantCalendars: 1},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingWant(35, 3, 1, 1, 9, 14, 1, 6)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingFake(test.fault)
			result := runStrictResourceSharingDiscoveryCase(t, fake)
			strictResourceSharingCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.wantCalendars, test.wantObjects)
		})
	}
}

func TestStrictResourceSharingPrivilegeReferences(t *testing.T) {
	supported, err := strictParseXML([]byte(`<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:all/></D:privilege><D:description xml:lang="en">All</D:description><D:supported-privilege><D:privilege><D:share/></D:privilege><D:abstract/><D:protected/><D:description xml:lang="en">Share</D:description></D:supported-privilege></D:supported-privilege></D:supported-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	share, err := strictResourceSharingRequireSupportedShare(&harness.T{}, "nested abstract protected", supported)
	if err != nil || !share.abstract || !share.protected {
		t.Errorf("nested share = %+v, err = %v", share, err)
	}
	current, err := strictParseXML([]byte(`<D:current-user-privilege-set xmlns:D="DAV:"><D:privilege><D:read/></D:privilege><D:privilege><D:share/></D:privilege></D:current-user-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	counts, err := strictResourceSharingCurrentPrivileges(&harness.T{}, "valid current", current)
	shareName := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if err != nil || counts[shareName] != 1 {
		t.Errorf("current counts = %v, err = %v", counts, err)
	}
	duplicateCurrent, err := strictParseXML([]byte(`<D:current-user-privilege-set xmlns:D="DAV:"><D:privilege><D:share/></D:privilege><D:privilege><D:share/></D:privilege></D:current-user-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictResourceSharingCurrentPrivileges(&harness.T{}, "duplicate current", duplicateCurrent); err == nil {
		t.Errorf("duplicate current privilege was accepted")
	}
	missingLanguage, err := strictParseXML([]byte(`<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:share/></D:privilege><D:description>Share</D:description></D:supported-privilege></D:supported-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictResourceSharingSupportedPrivileges(&harness.T{}, "missing language", missingLanguage); err == nil {
		t.Errorf("description without xml:lang was accepted")
	}
}

func TestStrictResourceSharingInitialAccessReferences(t *testing.T) {
	if err := strictResourceSharingInitialAccess(&harness.T{}, "omitted", nil, false); err != nil {
		t.Errorf("omitted share-access was rejected: %v", err)
	}
	explicit, err := strictParseXML([]byte(`<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := strictResourceSharingInitialAccess(&harness.T{}, "explicit", explicit, true); err != nil {
		t.Errorf("explicit not-shared was rejected: %v", err)
	}
	for _, body := range []string{
		`<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`,
		`<D:share-access xmlns:D="DAV:"><D:not-shared/><D:read/></D:share-access>`,
		`<D:share-access xmlns:D="DAV:"><D:read/></D:share-access>`,
	} {
		property, err := strictParseXML([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if err := strictResourceSharingInitialAccess(&harness.T{}, "invalid", property, true); err == nil {
			t.Errorf("invalid initial share-access was accepted: %s", body)
		}
	}
}

func TestStrictResourceSharingDiscoveryRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingDiscoveryCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
