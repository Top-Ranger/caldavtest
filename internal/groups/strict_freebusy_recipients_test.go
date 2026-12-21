package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictFreeBusyRecipientTestResponse struct {
	href    string
	status  string
	body    []byte
	hasData bool
}

func strictFreeBusyRecipientTestXML(responses []strictFreeBusyRecipientTestResponse) []byte {
	var xml strings.Builder
	xml.WriteString(`<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, response := range responses {
		xml.WriteString(`<C:response><C:recipient><D:href>`)
		xml.WriteString(xmlEsc(response.href))
		xml.WriteString(`</D:href></C:recipient><C:request-status>`)
		xml.WriteString(xmlEsc(response.status))
		xml.WriteString(`</C:request-status>`)
		if response.hasData {
			xml.WriteString(`<C:calendar-data>`)
			xml.WriteString(xmlEsc(string(response.body)))
			xml.WriteString(`</C:calendar-data>`)
		}
		xml.WriteString(`</C:response>`)
	}
	xml.WriteString(`</C:schedule-response>`)
	return []byte(xml.String())
}

func strictFreeBusyRecipientReferences() (strictFreeBusyRecipientTestResponse, strictFreeBusyRecipientTestResponse) {
	body := strictFreeBusyReferenceBody()
	known := strictFreeBusyRecipientTestResponse{href: "mailto:bob@example.test", status: "2.0;Success", body: body, hasData: true}
	unknown := strictFreeBusyRecipientTestResponse{href: strictFreeBusyUnknownRecipient, status: "3.7;Invalid calendar user"}
	return known, unknown
}

func TestStrictFreeBusyRecipientReferences(t *testing.T) {
	known, unknown := strictFreeBusyRecipientReferences()
	uid := "freebusy-uid@caldavtest.local"
	organizer := "mailto:alice@example.test"
	for _, probe := range []struct {
		name       string
		responses  []strictFreeBusyRecipientTestResponse
		recipients map[string]bool
	}{
		{name: "known", responses: []strictFreeBusyRecipientTestResponse{known}, recipients: map[string]bool{known.href: true}},
		{name: "unknown", responses: []strictFreeBusyRecipientTestResponse{unknown}, recipients: map[string]bool{unknown.href: false}},
		{name: "mixed reversed and whitespace", responses: []strictFreeBusyRecipientTestResponse{unknown, {href: "  " + known.href + "  ", status: known.status, body: known.body, hasData: true}}, recipients: map[string]bool{known.href: true, unknown.href: false}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			resp := &client.Response{Status: 200, Body: strictFreeBusyRecipientTestXML(probe.responses)}
			if !strictFreeBusyVerifyRecipientSet(&harness.T{}, probe.name, resp, uid, organizer, probe.recipients) {
				t.Fatal("hardcoded recipient response failed")
			}
		})
	}
}

func TestStrictFreeBusyRecipientMutations(t *testing.T) {
	known, unknown := strictFreeBusyRecipientReferences()
	uid := "freebusy-uid@caldavtest.local"
	organizer := "mailto:alice@example.test"
	wrongUID := known
	wrongUID.body = []byte(strings.Replace(string(known.body), "freebusy-uid@caldavtest.local", "wrong@caldavtest.local", 1))
	wrongAttendee := known
	wrongAttendee.body = []byte(strings.Replace(string(known.body), "ATTENDEE:mailto:bob@example.test", "ATTENDEE:"+strictFreeBusyUnknownRecipient, 1))
	wrongMethod := known
	wrongMethod.body = []byte(strings.Replace(string(known.body), "METHOD:REPLY", "METHOD:REQUEST", 1))
	unknownData := unknown
	unknownData.body = known.body
	unknownData.hasData = true
	for _, probe := range []struct {
		name       string
		status     int
		body       []byte
		responses  []strictFreeBusyRecipientTestResponse
		recipients map[string]bool
	}{
		{name: "top-level rejection", status: 400, responses: []strictFreeBusyRecipientTestResponse{unknown}, recipients: map[string]bool{unknown.href: false}},
		{name: "malformed", status: 200, body: []byte(`<broken`), responses: []strictFreeBusyRecipientTestResponse{unknown}, recipients: map[string]bool{unknown.href: false}},
		{name: "unknown 3.8", status: 200, responses: []strictFreeBusyRecipientTestResponse{{href: unknown.href, status: "3.8;Insufficient privilege"}}, recipients: map[string]bool{unknown.href: false}},
		{name: "unknown success", status: 200, responses: []strictFreeBusyRecipientTestResponse{{href: unknown.href, status: "2.0;Success"}}, recipients: map[string]bool{unknown.href: false}},
		{name: "unknown data", status: 200, responses: []strictFreeBusyRecipientTestResponse{unknownData}, recipients: map[string]bool{unknown.href: false}},
		{name: "invalid status", status: 200, responses: []strictFreeBusyRecipientTestResponse{{href: unknown.href, status: "invalid"}}, recipients: map[string]bool{unknown.href: false}},
		{name: "missing mixed unknown", status: 200, responses: []strictFreeBusyRecipientTestResponse{known}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "duplicate mixed unknown", status: 200, responses: []strictFreeBusyRecipientTestResponse{known, unknown, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "extra mixed response", status: 200, responses: []strictFreeBusyRecipientTestResponse{known, unknown, {href: "mailto:extra@example.invalid", status: "3.7;Invalid calendar user"}}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "known wrong UID", status: 200, responses: []strictFreeBusyRecipientTestResponse{wrongUID, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "known wrong attendee", status: 200, responses: []strictFreeBusyRecipientTestResponse{wrongAttendee, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "known wrong METHOD", status: 200, responses: []strictFreeBusyRecipientTestResponse{wrongMethod, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "known missing data", status: 200, responses: []strictFreeBusyRecipientTestResponse{{href: known.href, status: known.status}, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
		{name: "known failure", status: 200, responses: []strictFreeBusyRecipientTestResponse{{href: known.href, status: "3.8;Insufficient privilege"}, unknown}, recipients: map[string]bool{known.href: true, unknown.href: false}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			body := probe.body
			if body == nil {
				body = strictFreeBusyRecipientTestXML(probe.responses)
			}
			resp := &client.Response{Status: probe.status, Body: body}
			if strictFreeBusyVerifyRecipientSet(&harness.T{}, probe.name, resp, uid, organizer, probe.recipients) {
				t.Fatal("mutated recipient response passed")
			}
		})
	}
}

func TestStrictFreeBusyRecipientsEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictSchedulingFake)
		want       harness.Status
		wantDetail string
		wantPosts  int
	}{
		{name: "compliant", want: harness.StatusPass, wantPosts: 3},
		{name: "normalized whitespace and response order", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientNormalize = true }, want: harness.StatusPass, wantPosts: 3},
		{name: "missing second-user inbox", setup: func(fake *strictSchedulingFake) { fake.agentFault = "no-inbox" }, want: harness.StatusSkip, wantDetail: "second-user scheduling inbox"},
		{name: "control rejected", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "control-rejected" }, want: harness.StatusFail, wantDetail: "known control returned HTTP 400", wantPosts: 1},
		{name: "unknown top-level rejection", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-top-level" }, want: harness.StatusFail, wantDetail: "want [200]", wantPosts: 2},
		{name: "unknown 3.8", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-3.8" }, want: harness.StatusFail, wantDetail: "want 3.7", wantPosts: 2},
		{name: "unknown success", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-success" }, want: harness.StatusFail, wantDetail: "want 3.7", wantPosts: 2},
		{name: "unknown calendar data", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-data" }, want: harness.StatusFail, wantDetail: "returned calendar-data", wantPosts: 2},
		{name: "unknown malformed XML", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-malformed" }, want: harness.StatusFail, wantDetail: "malformed schedule-response", wantPosts: 2},
		{name: "unknown wrong root", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-root" }, want: harness.StatusFail, wantDetail: "root is not CALDAV:schedule-response", wantPosts: 2},
		{name: "invalid request status", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-invalid-status" }, want: harness.StatusFail, wantDetail: "invalid request-status", wantPosts: 2},
		{name: "unknown state leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "unknown-state-leak" }, want: harness.StatusFail, wantDetail: "changed calendar or inbox state", wantPosts: 2},
		{name: "missing mixed unknown", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "missing-unknown" }, want: harness.StatusFail, wantDetail: "missing response", wantPosts: 3},
		{name: "duplicate mixed unknown", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "duplicate-unknown" }, want: harness.StatusFail, wantDetail: "duplicate recipient", wantPosts: 3},
		{name: "extra mixed response", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "extra-response" }, want: harness.StatusFail, wantDetail: "unexpected recipient", wantPosts: 3},
		{name: "mixed unknown 3.8", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "mixed-unknown-3.8" }, want: harness.StatusFail, wantDetail: "want 3.7", wantPosts: 3},
		{name: "mixed unknown calendar data", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "mixed-unknown-data" }, want: harness.StatusFail, wantDetail: "returned calendar-data", wantPosts: 3},
		{name: "known wrong UID", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "known-wrong-uid" }, want: harness.StatusFail, wantDetail: "UID values", wantPosts: 3},
		{name: "known wrong attendee", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "known-wrong-attendee" }, want: harness.StatusFail, wantDetail: "ATTENDEE values", wantPosts: 3},
		{name: "known wrong METHOD", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "known-wrong-method" }, want: harness.StatusFail, wantDetail: "METHOD values", wantPosts: 3},
		{name: "known missing data", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "known-missing-data" }, want: harness.StatusFail, wantDetail: "omitted calendar-data", wantPosts: 3},
		{name: "known failure", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "known-failure" }, want: harness.StatusFail, wantDetail: "want success", wantPosts: 3},
		{name: "mixed calendar leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyRecipientFault = "mixed-calendar-leak" }, want: harness.StatusFail, wantDetail: "changed calendar objects", wantPosts: 3},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19e.18b-freebusy-recipients", func(fake *strictSchedulingFake) {
				fake.freeBusyRecipientModel = true
				if profile.setup != nil {
					profile.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("recipient result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.freeBusyRecipientPosts != profile.wantPosts {
				t.Errorf("POST count = %d, want %d", fake.freeBusyRecipientPosts, profile.wantPosts)
			}
			if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] {
				t.Errorf("calendar fixtures leaked: %v", fake.calendars)
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
