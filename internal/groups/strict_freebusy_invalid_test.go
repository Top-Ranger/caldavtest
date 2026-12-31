package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func TestStrictFreeBusyClassifierReferences(t *testing.T) {
	probes := strictFreeBusyProbes()
	if len(probes) != 28 {
		t.Fatalf("probe count = %d, want 28", len(probes))
	}
	seen := map[string]bool{}
	uid := "freebusy-uid@caldavtest.local"
	organizer := "mailto:alice@example.test"
	attendee := "mailto:bob@example.test"
	for _, variant := range []int{0, 1} {
		valid := strictFreeBusyLexical(strictFreeBusyRequestBody(uid, organizer, attendee), variant)
		if got := strictFreeBusyClassify(valid, organizer); got.status != 200 {
			t.Fatalf("valid variant %d classified as %+v", variant, got)
		}
		for _, probe := range probes {
			if variant == 0 {
				if seen[probe.name] {
					t.Fatalf("duplicate probe name %q", probe.name)
				}
				seen[probe.name] = true
			}
			mutated, err := probe.mutate(strictFreeBusyRequestBody(uid, organizer, attendee))
			if err != nil {
				t.Fatalf("%s fixture: %v", probe.name, err)
			}
			body := strictFreeBusyLexical(mutated, variant)
			if got := strictFreeBusyClassify(body, organizer); got.status != probe.status || got.precondition != probe.precondition {
				t.Errorf("%s variant %d classified as %+v, want %d %s", probe.name, variant, got, probe.status, probe.precondition)
			}
		}
	}
	multipleAttendees, err := strictFreeBusyDuplicate(strictFreeBusyRequestBody(uid, organizer, attendee), "VFREEBUSY", "ATTENDEE", "mailto:other@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if got := strictFreeBusyClassify(multipleAttendees, organizer); got.status != 200 {
		t.Fatalf("multiple ATTENDEE values classified as %+v", got)
	}
	allowed, err := strictFreeBusyEdit(strictFreeBusyRequestBody(uid, organizer, attendee), "VFREEBUSY", "CONTACT", "add", "mailto:contacts@example.test")
	if err != nil {
		t.Fatal(err)
	}
	allowed, err = strictFreeBusyEdit(allowed, "VFREEBUSY", "COMMENT", "add", "first")
	if err != nil {
		t.Fatal(err)
	}
	allowed, err = strictFreeBusyDuplicate(allowed, "VFREEBUSY", "COMMENT", "second")
	if err != nil {
		t.Fatal(err)
	}
	allowed, err = strictFreeBusyEdit(allowed, "VFREEBUSY", "X-CUSTOM", "add", "preserved")
	if err != nil {
		t.Fatal(err)
	}
	if got := strictFreeBusyClassify(allowed, organizer); got.status != 200 {
		t.Fatalf("allowed optional properties classified as %+v", got)
	}
}

func strictFreeBusyReferenceBody() []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:REPLY\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nATTENDEE:mailto:bob@example.test\r\nORGANIZER:mailto:alice@example.test\r\nDTEND:20260203T000000Z\r\nDTSTART:20260202T000000Z\r\nDTSTAMP:20260202T000000Z\r\nUID:freebusy-uid@caldavtest.local\r\nFREEBUSY:20260202T090000Z/20260202T100000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
}

func strictFreeBusyReferenceResponse(body []byte, recipient string, includeData bool) []byte {
	var response strings.Builder
	response.WriteString(`<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>`)
	response.WriteString(xmlEsc(recipient))
	response.WriteString(`</D:href></C:recipient><C:request-status>2.0;Success</C:request-status>`)
	if includeData {
		response.WriteString(`<C:calendar-data>`)
		response.WriteString(xmlEsc(string(body)))
		response.WriteString(`</C:calendar-data>`)
	}
	response.WriteString(`</C:response></C:schedule-response>`)
	return []byte(response.String())
}

func TestStrictFreeBusyControlReferences(t *testing.T) {
	body := strictFreeBusyReferenceBody()
	resp := &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse(body, "mailto:bob@example.test", true)}
	if !strictFreeBusyVerifyControl(&harness.T{}, "reference", resp, "freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test") {
		t.Fatal("hardcoded free-busy response failed")
	}
	for _, probe := range []struct {
		name string
		resp *client.Response
	}{
		{name: "wrong status", resp: &client.Response{Status: 202, Body: strictFreeBusyReferenceResponse(body, "mailto:bob@example.test", true)}},
		{name: "malformed XML", resp: &client.Response{Status: 200, Body: []byte(`<broken`)}},
		{name: "wrong recipient", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse(body, "mailto:other@example.test", true)}},
		{name: "missing calendar data", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse(body, "mailto:bob@example.test", false)}},
		{name: "wrong METHOD", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "METHOD:REPLY", "METHOD:REQUEST", 1)), "mailto:bob@example.test", true)}},
		{name: "missing VERSION", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "VERSION:2.0\r\n", "", 1)), "mailto:bob@example.test", true)}},
		{name: "missing PRODID", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "PRODID:-//caldavtest//EN\r\n", "", 1)), "mailto:bob@example.test", true)}},
		{name: "wrong UID", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "freebusy-uid@caldavtest.local", "wrong@caldavtest.local", 1)), "mailto:bob@example.test", true)}},
		{name: "non-UTC DTSTART", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "DTSTART:20260202T000000Z", "DTSTART:20260202T000000", 1)), "mailto:bob@example.test", true)}},
		{name: "forbidden SEQUENCE", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "END:VFREEBUSY", "SEQUENCE:1\r\nEND:VFREEBUSY", 1)), "mailto:bob@example.test", true)}},
		{name: "outside period", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "20260202T090000Z/20260202T100000Z", "20260204T090000Z/20260204T100000Z", 1)), "mailto:bob@example.test", true)}},
		{name: "period chronology", resp: &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse([]byte(strings.Replace(string(body), "20260202T090000Z/20260202T100000Z", "20260202T100000Z/20260202T090000Z", 1)), "mailto:bob@example.test", true)}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if strictFreeBusyVerifyControl(&harness.T{}, probe.name, probe.resp, "freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test") {
				t.Fatal("mutated free-busy response passed")
			}
		})
	}
}

func TestStrictFreeBusyInvalidEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictSchedulingFake)
		want       harness.Status
		wantDetail string
		wantPosts  int
		exactPosts bool
	}{
		{name: "compliant", want: harness.StatusPass, wantPosts: 29, exactPosts: true},
		{name: "normalized messages and response", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidNormalize = true }, want: harness.StatusPass, wantPosts: 29, exactPosts: true},
		{name: "missing second-user inbox", setup: func(fake *strictSchedulingFake) { fake.agentFault = "no-inbox" }, want: harness.StatusSkip, wantDetail: "second-user scheduling inbox", exactPosts: true},
		{name: "valid control rejected", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "valid-rejected" }, want: harness.StatusFail, wantDetail: "valid control returned HTTP 400", wantPosts: 1, exactPosts: true},
		{name: "wrong success status", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-success-status" }, want: harness.StatusFail, wantDetail: "valid control returned HTTP 202", wantPosts: 1, exactPosts: true},
		{name: "malformed success", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "malformed-success" }, want: harness.StatusFail, wantDetail: "malformed schedule-response", wantPosts: 1, exactPosts: true},
		{name: "missing calendar data", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "missing-calendar-data" }, want: harness.StatusFail, wantDetail: "calendar-data counts", wantPosts: 1, exactPosts: true},
		{name: "wrong recipient", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-recipient" }, want: harness.StatusFail, wantDetail: "recipient hrefs", wantPosts: 1, exactPosts: true},
		{name: "wrong response METHOD", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-response-method" }, want: harness.StatusFail, wantDetail: "METHOD values", wantPosts: 1, exactPosts: true},
		{name: "non-UTC response", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "nonUTC-response" }, want: harness.StatusFail, wantDetail: "DTSTART values", wantPosts: 1, exactPosts: true},
		{name: "response SEQUENCE", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "success-sequence" }, want: harness.StatusFail, wantDetail: "forbidden SEQUENCE", wantPosts: 1, exactPosts: true},
		{name: "response scheduling agent", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "success-schedule-agent" }, want: harness.StatusFail, wantDetail: "retains SCHEDULE-AGENT", wantPosts: 1, exactPosts: true},
		{name: "control calendar leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "control-calendar-leak" }, want: harness.StatusFail, wantDetail: "valid control organizer calendar"},
		{name: "wrong error status", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-status" }, want: harness.StatusFail, wantDetail: "want [400]"},
		{name: "wrong precondition", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-precondition" }, want: harness.StatusFail, wantDetail: "missing direct child"},
		{name: "wrong namespace", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "wrong-namespace" }, want: harness.StatusFail, wantDetail: "missing direct child"},
		{name: "missing precondition", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "missing-precondition" }, want: harness.StatusFail, wantDetail: "missing direct child"},
		{name: "malformed error", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "malformed-error" }, want: harness.StatusFail, wantDetail: "malformed error XML"},
		{name: "selective acceptance", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "selective-accept" }, want: harness.StatusFail, wantDetail: "want [400]"},
		{name: "accept all", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "accept-all" }, want: harness.StatusFail, wantDetail: "want [400]"},
		{name: "organizer inbox leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "state-leak" }, want: harness.StatusFail, wantDetail: "state changed"},
		{name: "organizer calendar leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "calendar-state-leak" }, want: harness.StatusFail, wantDetail: "state changed"},
		{name: "recipient inbox leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyInvalidFault = "recipient-state-leak" }, want: harness.StatusFail, wantDetail: "state changed"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19e.17b-freebusy-invalid-post", func(fake *strictSchedulingFake) {
				fake.freeBusyInvalidModel = true
				if profile.setup != nil {
					profile.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("free-busy invalid result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if profile.exactPosts && fake.freeBusyInvalidPosts != profile.wantPosts {
				t.Errorf("POST count = %d, want %d", fake.freeBusyInvalidPosts, profile.wantPosts)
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
