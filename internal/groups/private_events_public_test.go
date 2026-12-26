package groups

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictPrivateEventsPublicRunConfig struct {
	token      bool
	acl        bool
	secondUser bool
	client2    bool
}

func strictPrivateEventsPublicDefaultConfig() strictPrivateEventsPublicRunConfig {
	return strictPrivateEventsPublicRunConfig{token: true, acl: true, secondUser: true, client2: true}
}

func runStrictPrivateEventsCaseID(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig, id string) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var cl2 *client.Client
	if cfg.client2 {
		cl2, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	tokens := map[string]bool{"calendar-access": true}
	if cfg.token {
		tokens["calendarserver-private-events"] = true
	}
	if cfg.acl {
		tokens["acl"] = true
	}
	features := &discovery.Features{
		DAVTokens: tokens, HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: "/principals/alice/",
		HasACL: cfg.acl, HasSecondUser: cfg.secondUser,
	}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 102, FixturePrefixes: []string{"/calendars/alice/"}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func runStrictPrivateEventsPublicCase(t *testing.T, fake *strictPrivateEventsPublicFake, cfg strictPrivateEventsPublicRunConfig) harness.Result {
	t.Helper()
	return runStrictPrivateEventsCaseID(t, fake, cfg, "19j.1a-public-normal-acls")
}

func strictPrivateEventsPublicCheckResult(t *testing.T, result harness.Result, fake *strictPrivateEventsPublicFake, status harness.Status, detail string, want strictPrivateEventsPublicCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	got, calendars, objects, baseline, _ := fake.snapshot()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if !baseline {
		t.Errorf("unrelated baseline fixtures changed")
	}
	if status != harness.StatusError && (calendars != 0 || objects != 0) {
		t.Errorf("residual dynamic fixtures = %d calendars and %d objects", calendars, objects)
	}
}

func TestStrictPrivateEventsPublicACLRequest(t *testing.T) {
	root, err := strictParseXML([]byte(strictPrivateEventsPublicBaselineACL))
	if err != nil {
		t.Fatal(err)
	}
	body, expected, err := strictPrivateEventsPublicACLRequest(root, "/principals/bob/")
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := strictParseXML(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(submitted.Children) != 2 {
		t.Errorf("submitted ACE count = %d, want unrelated and new grant only", len(submitted.Children))
	}
	for _, ace := range submitted.Children {
		if strictXMLFirst(ace, davNamespace, "protected") != nil || strictXMLFirst(ace, davNamespace, "inherited") != nil {
			t.Errorf("submitted protected or inherited ACE")
		}
	}
	merged := &strictXMLNode{Name: root.Name, Children: []*strictXMLNode{root.Children[0], root.Children[2]}}
	merged.Children = append(merged.Children, submitted.Children...)
	actual, err := strictPrivateEventsPublicACECanonicals(merged)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("merged ACL does not match expected baseline plus grant")
	}
}

func TestStrictPrivateEventsPublicACLOrder(t *testing.T) {
	grant := `<D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant>`
	deny := `<D:ace><D:principal><D:all/></D:principal><D:deny><D:privilege><D:write/></D:privilege></D:deny>`
	invalid, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:">` + grant + `</D:ace>` + deny + `</D:ace></D:acl>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictPrivateEventsPublicACECanonicals(invalid); err == nil || !strings.Contains(err.Error(), "DAV:deny follows") {
		t.Errorf("non-inherited deny after grant error = %v", err)
	}
	valid, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:">` + grant + `<D:inherited><D:href>/baseline</D:href></D:inherited></D:ace>` + deny + `</D:ace></D:acl>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictPrivateEventsPublicACECanonicals(valid); err != nil {
		t.Errorf("inherited grant before deny was rejected: %v", err)
	}
}

func TestStrictPrivateEventsPublicCompliant(t *testing.T) {
	want := strictPrivateEventsPublicCounters{total: 33, mkcalendars: 1, acl: 1, puts: 3, gets: 10, propfinds: 14, deletes: 4}
	for _, test := range []struct {
		name       string
		fault      string
		wantDetail string
	}{
		{name: "default", wantDetail: "non-owner PUBLIC create returned HTTP 201"},
		{name: "reordered and folded non-owner data", fault: "public-reordered-get", wantDetail: "completed unfiltered non-owner PUBLIC GET"},
		{name: "alternate successful statuses", fault: "public-alternate-status", wantDetail: "non-owner PUBLIC create returned HTTP 204"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusPass, test.wantDetail, want)
			if !strings.Contains(result.Detail, "unchanged ACL and privilege baselines") {
				t.Errorf("detail omitted unchanged baselines: %s", result.Detail)
			}
		})
	}
}

func TestStrictPrivateEventsPublicSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		mutate func(*strictPrivateEventsPublicRunConfig)
		detail string
		want   strictPrivateEventsPublicCounters
	}{
		{name: "token not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.token = false }, detail: "not advertised"},
		{name: "ACL not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.acl = false }, detail: "not advertised"},
		{name: "second user not advertised", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.secondUser = false }, detail: "not advertised"},
		{name: "second client unavailable", mutate: func(cfg *strictPrivateEventsPublicRunConfig) { cfg.client2 = false }, detail: "second user is unavailable"},
		{name: "principal unavailable", fault: "public-principal-unavailable", detail: "second-principal discovery unavailable", want: strictPrivateEventsPublicCounters{total: 4, mkcalendars: 1, gets: 1, propfinds: 1, deletes: 1}},
		{name: "owner hidden", fault: "public-owner-hidden", detail: "DAV:owner unavailable", want: strictPrivateEventsPublicCounters{total: 5, mkcalendars: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "ACL hidden", fault: "public-acl-hidden", detail: "DAV:acl baseline unavailable", want: strictPrivateEventsPublicCounters{total: 5, mkcalendars: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "ACL refused", fault: "public-acl-refused", detail: "ACL fixture returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 6, mkcalendars: 1, acl: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "baseline privileges hidden", fault: "public-privileges-hidden", detail: "second-user baseline privileges unavailable", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := strictPrivateEventsPublicDefaultConfig()
			if test.mutate != nil {
				test.mutate(&cfg)
			}
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPublicCase(t, fake, cfg)
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsPublicFailures(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		detail    string
		want      strictPrivateEventsPublicCounters
		mutations int
	}{
		{name: "owner mismatch", fault: "public-owner-mismatch", detail: "fixture owner", want: strictPrivateEventsPublicCounters{total: 5, mkcalendars: 1, gets: 1, propfinds: 2, deletes: 1}},
		{name: "ACL drops unrelated ACE", fault: "public-acl-drop-unrelated", detail: "ACL grant read-back changed the ACL baseline", want: strictPrivateEventsPublicCounters{total: 7, mkcalendars: 1, acl: 1, gets: 1, propfinds: 3, deletes: 1}},
		{name: "ACL grant ineffective", fault: "public-acl-ineffective", detail: "did not provide effective read and write", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
		{name: "malformed privilege set", fault: "public-privileges-malformed", detail: "invalid privilege shape", want: strictPrivateEventsPublicCounters{total: 8, mkcalendars: 1, acl: 1, gets: 1, propfinds: 4, deletes: 1}},
		{name: "owner PUBLIC create refused", fault: "public-owner-create-refused", detail: "owner PUBLIC create returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 12, mkcalendars: 1, acl: 1, puts: 1, gets: 3, propfinds: 4, deletes: 2}},
		{name: "PUBLIC create changes ACL", fault: "public-create-changes-acl", detail: "after owner PUBLIC create ACL changed the ACL baseline", want: strictPrivateEventsPublicCounters{total: 14, mkcalendars: 1, acl: 1, puts: 1, gets: 4, propfinds: 5, deletes: 2}},
		{name: "PUBLIC create changes privileges", fault: "public-create-changes-privileges", detail: "changed normal ACL privileges", want: strictPrivateEventsPublicCounters{total: 15, mkcalendars: 1, acl: 1, puts: 1, gets: 4, propfinds: 6, deletes: 2}},
		{name: "non-owner GET filtered", fault: "public-filtered-get", detail: "non-owner PUBLIC GET changed or filtered hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 16, mkcalendars: 1, acl: 1, puts: 1, gets: 5, propfinds: 6, deletes: 2}},
		{name: "non-owner GET moves VALARM", fault: "public-misplaced-alarm", detail: "non-owner PUBLIC GET changed or filtered hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 16, mkcalendars: 1, acl: 1, puts: 1, gets: 5, propfinds: 6, deletes: 2}},
		{name: "object write privilege missing", fault: "public-object-write-missing", detail: "PUBLIC object did not retain normal read and write privileges", want: strictPrivateEventsPublicCounters{total: 17, mkcalendars: 1, acl: 1, puts: 1, gets: 5, propfinds: 7, deletes: 2}},
		{name: "non-owner create refused", fault: "public-second-create-refused", detail: "non-owner PUBLIC create returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 21, mkcalendars: 1, acl: 1, puts: 2, gets: 7, propfinds: 7, deletes: 3}},
		{name: "non-owner create filtered", fault: "public-second-create-filtered", detail: "owner read of non-owner create owner GET changed hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 22, mkcalendars: 1, acl: 1, puts: 2, gets: 8, propfinds: 7, deletes: 3}},
		{name: "non-owner overwrite refused", fault: "public-second-overwrite-refused", detail: "non-owner PUBLIC overwrite returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 25, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 9, deletes: 3}},
		{name: "refused overwrite mutates", fault: "public-second-overwrite-mutation", detail: "non-owner PUBLIC overwrite returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 25, mkcalendars: 1, acl: 1, puts: 3, gets: 8, propfinds: 9, deletes: 3}, mutations: 1},
		{name: "non-owner overwrite stale", fault: "public-second-overwrite-stale", detail: "owner read of non-owner overwrite owner GET changed hierarchical iCalendar data", want: strictPrivateEventsPublicCounters{total: 26, mkcalendars: 1, acl: 1, puts: 3, gets: 9, propfinds: 9, deletes: 3}},
		{name: "non-owner DELETE refused", fault: "public-second-delete-refused", detail: "non-owner PUBLIC DELETE returned HTTP 403", want: strictPrivateEventsPublicCounters{total: 29, mkcalendars: 1, acl: 1, puts: 3, gets: 9, propfinds: 11, deletes: 4}},
		{name: "non-owner DELETE leaves residual", fault: "public-second-delete-residual", detail: "DELETE left the object accessible", want: strictPrivateEventsPublicCounters{total: 30, mkcalendars: 1, acl: 1, puts: 3, gets: 10, propfinds: 11, deletes: 4}},
		{name: "final membership omitted", fault: "public-membership-omitted", detail: "final collection membership", want: strictPrivateEventsPublicCounters{total: 33, mkcalendars: 1, acl: 1, puts: 3, gets: 10, propfinds: 14, deletes: 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			strictPrivateEventsPublicCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			_, _, _, _, mutations := fake.snapshot()
			if mutations != test.mutations {
				t.Errorf("refused mutations = %d, want %d", mutations, test.mutations)
			}
		})
	}
}

func TestStrictPrivateEventsPublicCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		want          strictPrivateEventsPublicCounters
		wantCalendars int
		wantObjects   int
		detail        string
	}{
		{name: "calendar DELETE refused", fault: "public-cleanup-refused", want: strictPrivateEventsPublicCounters{total: 32, mkcalendars: 1, acl: 1, puts: 3, gets: 9, propfinds: 14, deletes: 4}, wantCalendars: 1, detail: "status 403"},
		{name: "DELETE hides residual object", fault: "public-cleanup-hidden-residual", want: strictPrivateEventsPublicCounters{total: 34, mkcalendars: 1, acl: 1, puts: 3, gets: 10, propfinds: 15, deletes: 4}, wantObjects: 1, detail: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsPublicFake(test.fault)
			result := runStrictPrivateEventsPublicCase(t, fake, strictPrivateEventsPublicDefaultConfig())
			if result.Status != harness.StatusError {
				t.Errorf("status = %s, want ERROR; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "teardown") || !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want teardown and %q", result.Detail, test.detail)
			}
			got, calendars, objects, baseline, _ := fake.snapshot()
			if got != test.want {
				t.Errorf("counters = %+v, want %+v", got, test.want)
			}
			if calendars != test.wantCalendars || objects != test.wantObjects {
				t.Errorf("residual = %d calendars and %d objects, want %d and %d", calendars, objects, test.wantCalendars, test.wantObjects)
			}
			if !baseline {
				t.Errorf("unrelated baseline fixtures changed")
			}
			fake.resetDynamic()
		})
	}
}

func TestStrictPrivateEventsPublicRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.1a-public-normal-acls"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip || results[0].Case.Kind != harness.Positive {
		t.Fatalf("registration results = %+v", results)
	}
}
