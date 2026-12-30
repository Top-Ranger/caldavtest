package groups

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictSchedulingDenialTestEntry(space, local string, children ...string) string {
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	}
	return `<D:supported-privilege><D:privilege><` + prefix + `:` + local + `/></D:privilege><D:description xml:lang="en">` + local + `</D:description>` + strings.Join(children, "") + `</D:supported-privilege>`
}

func strictSchedulingDenialTestTree(t *testing.T, collection string) *strictACEvaluationTree {
	t.Helper()
	writeChildren := strictSchedulingDenialTestEntry(davNamespace, "bind") + strictSchedulingDenialTestEntry(davNamespace, "unbind") + strictSchedulingDenialTestEntry(davNamespace, "write-properties") + strictSchedulingDenialTestEntry(davNamespace, "write-content")
	write := strictSchedulingDenialTestEntry(davNamespace, "write", writeChildren)
	branches := ""
	for _, item := range []struct {
		collection string
		branch     string
		children   []string
	}{{"inbox", "schedule-deliver", []string{"schedule-deliver-invite", "schedule-deliver-reply", "schedule-query-freebusy"}}, {"outbox", "schedule-send", []string{"schedule-send-invite", "schedule-send-reply", "schedule-send-freebusy"}}} {
		if item.collection != collection {
			continue
		}
		children := ""
		for _, child := range item.children {
			children += strictSchedulingDenialTestEntry(caldavNamespace, child)
		}
		branches += strictSchedulingDenialTestEntry(caldavNamespace, item.branch, children)
	}
	all := strictSchedulingDenialTestEntry(davNamespace, "all", strictSchedulingDenialTestEntry(davNamespace, "read"), strictSchedulingDenialTestEntry(davNamespace, "read-current-user-privilege-set"), write, branches)
	root, err := strictParseXML([]byte(`<D:supported-privilege-set xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + all + `</D:supported-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := strictACEvaluationParseTree(root)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestStrictSchedulingDenialMatrixModel(t *testing.T) {
	cells := strictSchedulingDenialCells()
	profiles := strictSchedulingDenialProfiles()
	if len(cells) != 18 || len(profiles) != 18 {
		t.Fatalf("cells/profiles = %d/%d, want 18/18", len(cells), len(profiles))
	}
	seen := map[string]bool{}
	for _, profile := range profiles {
		cell := profile.cell
		key := strictSchedulingDenialLabel(profile)
		if seen[key] {
			t.Errorf("duplicate profile %s", key)
		}
		seen[key] = true
		if len(cell.allowed) != 2 || len(cell.unrelated) != 2 {
			t.Errorf("%s allowed/unrelated = %d/%d, want 2/2", key, len(cell.allowed), len(cell.unrelated))
		}
		for _, allowed := range cell.allowed {
			for _, unrelated := range cell.unrelated {
				if allowed == unrelated {
					t.Errorf("%s allows and rejects %s", key, allowed.local)
				}
			}
		}
	}
}

func TestStrictSchedulingDenialExpectedCurrent(t *testing.T) {
	tree := strictSchedulingDenialTestTree(t, "inbox")
	baseline := map[strictACEvaluationKey]bool{
		strictSchedulingDenialDAVKey("read"):                true,
		strictSchedulingDenialKey("schedule-deliver-reply"): true,
	}
	grants := []strictACEvaluationKey{strictSchedulingDenialDAVKey("read"), strictSchedulingDenialDAVKey("read-current-user-privilege-set"), strictSchedulingDenialKey("schedule-deliver-invite")}
	got := strictSchedulingDenialExpectedCurrent(baseline, tree, grants, true)
	want := map[strictACEvaluationKey]bool{
		strictSchedulingDenialDAVKey("read"):                            true,
		strictSchedulingDenialDAVKey("read-current-user-privilege-set"): true,
		strictSchedulingDenialKey("schedule-deliver-invite"):            true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("current = %v, want %v", got, want)
	}
}

func strictSchedulingDenialFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true, "acl": true}, HasACL: true, HasCalendar: true,
		CalendarHomeSet: []string{"/calendars/alice/"}, CalendarHome: "/calendars/alice/", ScheduleInboxURL: "/inbox/alice/", ScheduleOutboxURL: "/outbox/alice/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"}, HasSecondUser: true,
	}
}

func TestStrictSchedulingDenialRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictSchedulingDenial(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictSchedulingDenialCaseID {
				continue
			}
			found++
			if registered.Group != "strict-scheduling-denial" || registered.Kind != harness.Negative || registered.Run == nil || registered.RequiresFunc == nil {
				t.Fatalf("unexpected registration %+v", registered)
			}
			if !registered.RequiresFunc(strictSchedulingDenialFeatures()) {
				t.Errorf("complete features were rejected")
			}
			withoutSecond := strictSchedulingDenialFeatures()
			withoutSecond.HasSecondUser = false
			if registered.RequiresFunc(withoutSecond) {
				t.Errorf("registration accepted a missing second user")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered cases = %d, want one", found)
	}
}

func strictSchedulingDenialTestClient(t *testing.T) *client.Client {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func strictSchedulingDenialTestResponse(status int, body string) *client.Response {
	u, _ := url.Parse("http://example.test/outbox/alice/")
	return &client.Response{Status: status, Body: []byte(body), URL: u}
}

func TestStrictSchedulingDenialTopLevelXML(t *testing.T) {
	cl := strictSchedulingDenialTestClient(t)
	cell := strictSchedulingDenialCell{allowed: []strictACEvaluationKey{strictSchedulingDenialKey("schedule-send"), strictSchedulingDenialKey("schedule-send-invite")}}
	valid := `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:need-privileges><D:resource><D:href>/outbox/alice/</D:href><D:privilege><C:schedule-send-invite/></D:privilege></D:resource></D:need-privileges></D:error>`
	if err := strictSchedulingDenialTopLevel(strictSchedulingDenialTestResponse(403, valid), cl, "/outbox/alice/", cell.allowed); err != nil {
		t.Fatalf("valid top-level error failed: %v", err)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "status", status: 200, body: valid},
		{name: "malformed", status: 403, body: `<broken`},
		{name: "missing href", status: 403, body: `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:need-privileges><D:resource><D:privilege><C:schedule-send-invite/></D:privilege></D:resource></D:need-privileges></D:error>`},
		{name: "wrong resource", status: 403, body: strings.Replace(valid, "/outbox/alice/", "/outbox/bob/", 1)},
		{name: "wrong privilege", status: 403, body: strings.Replace(valid, "schedule-send-invite", "schedule-send-reply", 1)},
		{name: "cross origin", status: 403, body: strings.Replace(valid, "/outbox/alice/", "http://other.test/outbox/alice/", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := strictSchedulingDenialTopLevel(strictSchedulingDenialTestResponse(test.status, test.body), cl, "/outbox/alice/", cell.allowed)
			if err == nil {
				t.Fatal("invalid top-level error passed")
			}
			if test.name == "cross origin" && !errors.Is(err, fixtures.ErrUnsupported) {
				t.Fatalf("cross-origin error = %v", err)
			}
		})
	}
}

func TestStrictSchedulingDenialFreeBusyXML(t *testing.T) {
	cl := strictSchedulingDenialTestClient(t)
	keys := []strictACEvaluationKey{strictSchedulingDenialKey("schedule-deliver"), strictSchedulingDenialKey("schedule-query-freebusy")}
	valid := `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>mailto:bob@example.test</D:href></C:recipient><C:request-status>3.8;No authority</C:request-status></C:response></C:schedule-response>`
	withError := strings.Replace(valid, "</C:response>", `<D:error><D:need-privileges><D:resource><D:href>/inbox/bob/</D:href><D:privilege><C:schedule-query-freebusy/></D:privilege></D:resource></D:need-privileges></D:error></C:response>`, 1)
	for _, body := range []string{valid, withError} {
		if err := strictSchedulingDenialFreeBusy(strictSchedulingDenialTestResponse(200, body), cl, "mailto:bob@example.test", "/inbox/bob/", keys); err != nil {
			t.Fatalf("valid free-busy denial failed: %v", err)
		}
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "top level", status: 403, body: valid},
		{name: "success status", status: 200, body: strings.Replace(valid, "3.8;No authority", "2.0;Success", 1)},
		{name: "data leak", status: 200, body: strings.Replace(valid, "</C:response>", "<C:calendar-data>BEGIN:VCALENDAR</C:calendar-data></C:response>", 1)},
		{name: "wrong recipient", status: 200, body: strings.Replace(valid, "mailto:bob@example.test", "mailto:alice@example.test", 1)},
		{name: "wrong error privilege", status: 200, body: strings.Replace(withError, "schedule-query-freebusy", "schedule-deliver-reply", 1)},
		{name: "cross origin error", status: 200, body: strings.Replace(withError, "/inbox/bob/", "http://other.test/inbox/bob/", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := strictSchedulingDenialFreeBusy(strictSchedulingDenialTestResponse(test.status, test.body), cl, "mailto:bob@example.test", "/inbox/bob/", keys)
			if err == nil {
				t.Fatal("invalid free-busy denial passed")
			}
			if test.name == "cross origin error" && !errors.Is(err, fixtures.ErrUnsupported) {
				t.Fatalf("cross-origin error = %v", err)
			}
		})
	}
}

func TestStrictSchedulingDenialNormalizedBody(t *testing.T) {
	before := []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:denial@example.test\r\nDTSTAMP:20260101T000000Z\r\nSEQUENCE:0\r\nSUMMARY:Keep\r\nORGANIZER:mailto:alice@example.test\r\nATTENDEE;SCHEDULE-STATUS=1.2;PARTSTAT=ACCEPTED:mailto:bob@example.test\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	after := []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:denial@example.test\r\nDTSTAMP:20260102T000000Z\r\nSEQUENCE:1\r\nSUMMARY:Keep\r\nORGANIZER:mailto:alice@example.test\r\nATTENDEE;PARTSTAT=ACCEPTED;SCHEDULE-STATUS=3.8:mailto:bob@example.test\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	if !reflect.DeepEqual(strictSchedulingDenialNormalizedBody(before, "ATTENDEE", "mailto:bob@example.test"), strictSchedulingDenialNormalizedBody(after, "ATTENDEE", "mailto:bob@example.test")) {
		t.Fatalf("managed fields did not normalize: %q %q", strictSchedulingDenialNormalizedBody(before, "ATTENDEE", "mailto:bob@example.test"), strictSchedulingDenialNormalizedBody(after, "ATTENDEE", "mailto:bob@example.test"))
	}
	changed := []byte(strings.Replace(string(after), "SUMMARY:Keep", "SUMMARY:Changed", 1))
	if reflect.DeepEqual(strictSchedulingDenialNormalizedBody(before, "ATTENDEE", "mailto:bob@example.test"), strictSchedulingDenialNormalizedBody(changed, "ATTENDEE", "mailto:bob@example.test")) {
		t.Fatal("unrelated source change normalized away")
	}
	otherStatus := []byte(strings.Replace(string(after), "ORGANIZER:", "ORGANIZER;SCHEDULE-STATUS=2.0:", 1))
	if reflect.DeepEqual(strictSchedulingDenialNormalizedBody(before, "ATTENDEE", "mailto:bob@example.test"), strictSchedulingDenialNormalizedBody(otherStatus, "ATTENDEE", "mailto:bob@example.test")) {
		t.Fatal("unrelated SCHEDULE-STATUS change normalized away")
	}
}
