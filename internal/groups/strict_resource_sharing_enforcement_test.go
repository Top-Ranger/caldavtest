package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictResourceSharingEnforcementCaseID = "19l.2-sharing-without-privilege"

func runStrictResourceSharingEnforcementCase(t *testing.T, fake *strictResourceSharingEnforcementFake) harness.Result {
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
		Features: features, Seed: 91, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingEnforcementCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictResourceSharingEnforcementWant(total, options, mkcalendars, puts, gets, propfinds, acls, posts, deletes int) strictResourceSharingEnforcementCounters {
	return strictResourceSharingEnforcementCounters{total: total, options: options, mkcalendars: mkcalendars, puts: puts, gets: gets, propfinds: propfinds, acls: acls, posts: posts, deletes: deletes}
}

func strictResourceSharingEnforcementCheckResult(t *testing.T, result harness.Result, fake *strictResourceSharingEnforcementFake, status harness.Status, detail string, want strictResourceSharingEnforcementCounters, residual [5]int) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	fake.mu.Lock()
	snapshot := fake.snapshot()
	fake.mu.Unlock()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	gotResidual := [5]int{snapshot.calendars, snapshot.objects, snapshot.mounts, snapshot.notifications, snapshot.invites}
	if gotResidual != residual {
		t.Errorf("residual calendars/objects/mounts/notifications/invites = %v, want %v", gotResidual, residual)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated calendar, object, ACL, or notification baselines changed")
	}
}

func TestStrictResourceSharingEnforcementCompliant(t *testing.T) {
	full := strictResourceSharingEnforcementWant(82, 1, 1, 2, 24, 46, 1, 1, 6)
	for _, test := range []struct {
		name   string
		fault  string
		setup  func(*strictResourceSharingEnforcementFake)
		detail string
		note   string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "default", fault: "default", detail: "across 3 discovered notification collections", want: full},
		{name: "existence hiding", fault: "denial-hidden", detail: "across 3 discovered notification collections", note: "second-user read-back is hidden with HTTP 404", want: full},
		{name: "absolute target href", fault: "denial-absolute", detail: "denial identifies the target resource and lacking DAV:share", want: full},
		{name: "multiple privilege resources", fault: "denial-multiple", detail: "denial identifies the target resource and lacking DAV:share", want: full},
		{name: "explicit not shared", fault: "explicit-not-shared", detail: "across 3 discovered notification collections", note: "initial share-access is explicitly DAV:not-shared", want: full},
		{name: "invite omitted", fault: "invite-omitted", detail: "across 3 discovered notification collections", note: "DAV:invite is omitted on the fresh unshared fixture", want: full},
		{name: "abstract protected share", fault: "abstract-protected", detail: "across 3 discovered notification collections", want: full},
		{name: "alternate ACL status", fault: "alternate-acl-status", detail: "across 3 discovered notification collections", want: full},
		{name: "notifications unadvertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.notifications = false }, detail: "notification comparison is reduced because the draft defines no discovery property", want: strictResourceSharingEnforcementWant(61, 1, 1, 2, 15, 34, 1, 1, 6)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingEnforcementCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusPass, test.detail, test.want, [5]int{})
			if test.note != "" && !strings.Contains(result.Detail, test.note) {
				t.Errorf("detail omitted profile note %q: %s", test.note, result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingEnforcementSkip(t *testing.T) {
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
		{name: "ACL not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.aclFeature = false }, detail: "not advertised", want: zero},
		{name: "second user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondUser = false }, detail: "not advertised", want: zero},
		{name: "third user not advertised", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdUser = false }, detail: "not advertised", want: zero},
		{name: "second client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client2 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "third client unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.client3 = false }, detail: "second or third user is unavailable", want: zero},
		{name: "current principal unavailable", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.currentPrincipal = false }, detail: "not advertised", want: zero},
		{name: "second principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondPrincipal = false }, detail: "second principal is unavailable", want: strictResourceSharingEnforcementWant(5, 0, 0, 0, 0, 5, 0, 0, 0)},
		{name: "third principal missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdPrincipal = false }, detail: "third principal is unavailable", want: strictResourceSharingEnforcementWant(9, 0, 0, 0, 0, 9, 0, 0, 0)},
		{name: "second home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.secondHome = false }, detail: "second calendar home is unavailable", want: strictResourceSharingEnforcementWant(6, 0, 0, 0, 0, 6, 0, 0, 0)},
		{name: "third home missing", fault: "default", setup: func(fake *strictResourceSharingEnforcementFake) { fake.thirdHome = false }, detail: "third calendar home is unavailable", want: strictResourceSharingEnforcementWant(10, 0, 0, 0, 0, 10, 0, 0, 0)},
		{name: "calendar refused", fault: "calendar-refused", detail: "MKCALENDAR", want: strictResourceSharingEnforcementWant(28, 0, 1, 0, 5, 21, 0, 0, 1)},
		{name: "collection token missing", fault: "collection-token-missing", detail: "fresh collection does not advertise resource-sharing", want: strictResourceSharingEnforcementWant(31, 1, 1, 0, 6, 21, 0, 0, 2)},
		{name: "owner share absent", fault: "owner-share-missing", detail: "owner does not have DAV:share", want: strictResourceSharingEnforcementWant(32, 1, 1, 0, 6, 22, 0, 0, 2)},
		{name: "actor share present", fault: "actor-share-present", detail: "second user still has DAV:share", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 12, 25, 1, 0, 5)},
		{name: "actor write missing", fault: "actor-write-missing", detail: "required read/write access without DAV:share", want: strictResourceSharingEnforcementWant(46, 1, 1, 1, 12, 25, 1, 0, 5)},
		{name: "ACL refused", fault: "acl-refused", detail: "read/write ACL fixture returned HTTP 403", want: strictResourceSharingEnforcementWant(44, 1, 1, 1, 12, 23, 1, 0, 5)},
		{name: "baseline refused", fault: "baseline-refused", detail: "baseline PUT returned HTTP 403", want: strictResourceSharingEnforcementWant(41, 1, 1, 1, 11, 22, 0, 0, 5)},
		{name: "write control refused", fault: "control-refused", detail: "second-user write control returned HTTP 403", want: strictResourceSharingEnforcementWant(50, 1, 1, 2, 14, 25, 1, 0, 6)},
		{name: "actor read denied", fault: "actor-read-denied", detail: "second-user read control returned HTTP 403", want: strictResourceSharingEnforcementWant(47, 1, 1, 1, 13, 25, 1, 0, 5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			if test.setup != nil {
				test.setup(fake)
			}
			result := runStrictResourceSharingEnforcementCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want, [5]int{})
		})
	}
}

func TestStrictResourceSharingEnforcementFailures(t *testing.T) {
	initial := strictResourceSharingEnforcementWant(32, 1, 1, 0, 6, 22, 0, 0, 2)
	denied := strictResourceSharingEnforcementWant(69, 1, 1, 2, 20, 37, 1, 1, 6)
	full := strictResourceSharingEnforcementWant(82, 1, 1, 2, 24, 46, 1, 1, 6)
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictResourceSharingEnforcementCounters
	}{
		{name: "supported share missing", fault: "supported-missing", detail: "omits DAV:share", want: initial},
		{name: "initial invite nonempty", fault: "initial-invite-nonempty", detail: "nonempty or invalid DAV:invite", want: initial},
		{name: "initial access shared owner", fault: "initial-access-shared-owner", detail: "want only DAV:not-shared", want: initial},
		{name: "ACL read-back mismatch", fault: "acl-readback-mismatch", detail: "changed the ACL baseline", want: strictResourceSharingEnforcementWant(45, 1, 1, 1, 12, 24, 1, 0, 5)},
		{name: "baseline mismatch", fault: "baseline-mismatch", detail: "baseline read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(42, 1, 1, 1, 12, 22, 0, 0, 5)},
		{name: "write control mismatch", fault: "control-mismatch", detail: "write-control owner read-back changed or returned different calendar data", want: strictResourceSharingEnforcementWant(51, 1, 1, 2, 15, 25, 1, 0, 6)},
		{name: "denial accepted", fault: "denial-accepted", detail: "returned HTTP 204", want: denied},
		{name: "accepted invite mutation", fault: "accepted-mutation", detail: "returned HTTP 204", want: denied},
		{name: "wrong denial target", fault: "denial-wrong-target", detail: "need-privileges does not identify", want: denied},
		{name: "wrong denial privilege", fault: "denial-wrong-privilege", detail: "need-privileges does not identify", want: denied},
		{name: "malformed denial", fault: "denial-malformed", detail: "malformed error XML", want: denied},
		{name: "missing need privileges", fault: "denial-missing-need", detail: "omitted direct DAV:need-privileges", want: denied},
		{name: "nested need privileges", fault: "denial-nested", detail: "omitted direct DAV:need-privileges", want: denied},
		{name: "invite mutation", fault: "mutation-invite", detail: "owner collection sharing state or ordered ACL", want: full},
		{name: "ACL mutation", fault: "mutation-acl", detail: "owner collection sharing state or ordered ACL", want: full},
		{name: "mount mutation", fault: "mutation-mount", detail: "third calendar-home membership or sharing properties", want: strictResourceSharingEnforcementWant(84, 1, 1, 2, 25, 46, 1, 1, 7)},
		{name: "notification mutation", fault: "mutation-notification", detail: "third notifications", want: strictResourceSharingEnforcementWant(86, 1, 1, 2, 27, 46, 1, 1, 7)},
		{name: "object mutation", fault: "mutation-object", detail: "changed the baseline object", want: full},
		{name: "actor privilege mutation", fault: "mutation-actor", detail: "second-user effective privileges or target ACL", want: full},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingEnforcementCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want, [5]int{})
			if !strings.Contains(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure was not isolated to one assertion: %s", result.Detail)
			}
		})
	}
}

func TestStrictResourceSharingEnforcementCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		want     strictResourceSharingEnforcementCounters
		residual [5]int
	}{
		{name: "calendar cleanup refused", fault: "cleanup-refused", detail: "DELETE returned HTTP 403", want: strictResourceSharingEnforcementWant(96, 1, 1, 2, 25, 58, 1, 1, 7), residual: [5]int{1, 0, 0, 0, 0}},
		{name: "DELETE hides residual object", fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictResourceSharingEnforcementWant(102, 1, 1, 2, 29, 59, 1, 1, 8), residual: [5]int{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictResourceSharingEnforcementFake(test.fault)
			result := runStrictResourceSharingEnforcementCase(t, fake)
			strictResourceSharingEnforcementCheckResult(t, result, fake, harness.StatusError, test.detail, test.want, test.residual)
		})
	}
}

func TestStrictResourceSharingEnforcementDenialReferences(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "bob", Password: "secret2", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	target := "/calendars/alice/shared"
	validResource := `<D:resource><D:href>` + target + `</D:href><D:privilege><D:share/></D:privilege></D:resource>`
	for _, test := range []struct {
		name   string
		status int
		body   string
		valid  bool
	}{
		{name: "direct", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:need-privileges>` + validResource + `</D:need-privileges></D:error>`, valid: true},
		{name: "absolute", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>http://example.test` + target + `</D:href><D:privilege><D:share/></D:privilege></D:resource></D:need-privileges></D:error>`, valid: true},
		{name: "multiple", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>/other</D:href><D:privilege><D:read/></D:privilege></D:resource>` + validResource + `</D:need-privileges></D:error>`, valid: true},
		{name: "hidden", status: http.StatusNotFound, valid: true},
		{name: "accepted", status: http.StatusNoContent},
		{name: "wrong target", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>/other</D:href><D:privilege><D:share/></D:privilege></D:resource></D:need-privileges></D:error>`},
		{name: "wrong privilege", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + target + `</D:href><D:privilege><D:read/></D:privilege></D:resource></D:need-privileges></D:error>`},
		{name: "nested", status: http.StatusForbidden, body: `<D:error xmlns:D="DAV:"><D:wrapper><D:need-privileges>` + validResource + `</D:need-privileges></D:wrapper></D:error>`},
		{name: "malformed", status: http.StatusForbidden, body: "not-xml"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := strictResourceSharingEnforcementDenial(&harness.T{}, cl, &client.Response{Status: test.status, Body: []byte(test.body)}, target)
			if test.valid && err != nil {
				t.Errorf("valid denial rejected: %v", err)
			}
			if !test.valid && err == nil {
				t.Errorf("invalid denial accepted")
			}
		})
	}
}

func TestStrictResourceSharingEnforcementDocumentReference(t *testing.T) {
	fixture := &strictResourceSharingEnforcementFixture{token: "caldavtest-run-document"}
	body := strictResourceSharingEnforcementBody(fixture, "/principals/charlie/")
	root, err := strictParseXML(body)
	if err != nil {
		t.Fatal(err)
	}
	if root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		t.Fatalf("request root = {%s}%s", root.Name.Space, root.Name.Local)
	}
	sharees := strictXMLChildren(root, davNamespace, "sharee")
	if len(sharees) != 1 {
		t.Fatalf("sharee count = %d, want one", len(sharees))
	}
	if hrefs := strictXMLHrefs(sharees[0]); len(hrefs) != 1 || hrefs[0] != "/principals/charlie/" {
		t.Errorf("sharee hrefs = %v", hrefs)
	}
	if comment := strictXMLFirst(sharees[0], davNamespace, "comment"); strictXMLText(comment) != fixture.token {
		t.Errorf("comment = %q, want %q", strictXMLText(comment), fixture.token)
	}
	access := strictXMLFirst(sharees[0], davNamespace, "share-access")
	if strictXMLFirst(access, davNamespace, "read-write") == nil || len(access.Children) != 1 {
		t.Errorf("share-access does not contain only read-write")
	}
	for _, local := range []string{"invite-reply", "create-in"} {
		if strictXMLDescendant(root, davNamespace, local) != nil {
			t.Errorf("out-of-scope %s element is present", local)
		}
	}
}

func TestStrictResourceSharingEnforcementStateReferences(t *testing.T) {
	first, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/alice/</D:href></D:principal><D:grant><D:privilege><D:all/></D:privilege></D:grant></D:ace><D:ace><D:principal><D:href>/principals/bob/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`))
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/bob/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace><D:ace><D:principal><D:href>/principals/alice/</D:href></D:principal><D:grant><D:privilege><D:all/></D:privilege></D:grant></D:ace></D:acl>`))
	if err != nil {
		t.Fatal(err)
	}
	a := strictResourceSharingEnforcementResource{canonical: "same", acl: first}
	b := strictResourceSharingEnforcementResource{canonical: "same", acl: first}
	if !strictResourceSharingEnforcementResourceEqual(a, b) {
		t.Errorf("identical ordered ACLs differ")
	}
	b.acl = reordered
	if strictResourceSharingEnforcementResourceEqual(a, b) {
		t.Errorf("ACE reordering was not detected")
	}
	homeA := map[string]strictResourceSharingEnforcementHomeValue{"/calendars/alice/original": {canonical: "same", acl: first}}
	homeB := map[string]strictResourceSharingEnforcementHomeValue{"/calendars/alice/original": {canonical: "same", acl: reordered}}
	if strictResourceSharingEnforcementHomesEqual(homeA, homeB) {
		t.Errorf("home-member ACE reordering was not detected")
	}
}

func TestStrictResourceSharingEnforcementRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{strictResourceSharingEnforcementCaseID}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Negative {
		t.Fatalf("registration results = %+v", results)
	}
}
