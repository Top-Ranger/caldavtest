package groups

import (
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictFreeBusyConsistencyReferenceBody() []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nMETHOD:REQUEST\r\nBEGIN:VFREEBUSY\r\nATTENDEE:mailto:bob@example.test\r\nX-CUSTOM:preserved\r\nCONTACT:mailto:contacts@example.test\r\nCOMMENT:folded and reordered \r\n  control\r\nORGANIZER:mailto:alice@example.test\r\nDTEND;VALUE=DATE-TIME:20260203T000000Z\r\nDTSTART;VALUE=DATE-TIME:20260202T000000Z\r\nDTSTAMP;X-CUSTOM=allowed:20260202T000000Z\r\nUID:freebusy-uid@caldavtest.local\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
}

func TestStrictFreeBusyConsistencyReferences(t *testing.T) {
	reference := strictFreeBusyConsistencyReferenceBody()
	organizers := []string{"mailto:alice@example.test", strictFreeBusyConsistencyAlternateAddress}
	for _, variant := range []int{0, 1} {
		body := strictFreeBusyLexical(reference, variant)
		if got := strictFreeBusyConsistencyClassify(body, organizers); got.status != 200 {
			t.Errorf("valid variant %d classified as %+v", variant, got)
		}
	}
	alternate := []byte(strings.Replace(string(reference), "ORGANIZER:mailto:alice@example.test", "ORGANIZER:"+strictFreeBusyConsistencyAlternateAddress, 1))
	if got := strictFreeBusyConsistencyClassify(alternate, organizers); got.status != 200 {
		t.Errorf("alternate organizer classified as %+v", got)
	}
	if got := strictFreeBusyConsistencyClassify(alternate, organizers[:1]); got.status != 403 || got.precondition != "valid-organizer" {
		t.Errorf("unowned alternate organizer classified as %+v", got)
	}
	mutations := []struct {
		name string
		old  string
		new  string
	}{
		{name: "forbidden SEQUENCE", old: "END:VFREEBUSY", new: "SEQUENCE:1\r\nEND:VFREEBUSY"},
		{name: "forbidden RECURRENCE-ID", old: "END:VFREEBUSY", new: "RECURRENCE-ID:20260202T000000Z\r\nEND:VFREEBUSY"},
		{name: "floating DTSTAMP", old: "DTSTAMP;X-CUSTOM=allowed:20260202T000000Z", new: "DTSTAMP;X-CUSTOM=allowed:20260202T000000"},
		{name: "TZID DTSTAMP", old: "DTSTAMP;X-CUSTOM=allowed:", new: "DTSTAMP;X-CUSTOM=allowed;TZID=America/New_York:"},
		{name: "DATE DTSTAMP", old: "DTSTAMP;X-CUSTOM=allowed:20260202T000000Z", new: "DTSTAMP;X-CUSTOM=allowed:20260202"},
		{name: "malformed DTSTAMP", old: "DTSTAMP;X-CUSTOM=allowed:20260202T000000Z", new: "DTSTAMP;X-CUSTOM=allowed:not-a-time"},
		{name: "malformed DTSTART", old: "DTSTART;VALUE=DATE-TIME:20260202T000000Z", new: "DTSTART;VALUE=DATE-TIME:not-a-time"},
		{name: "malformed DTEND", old: "DTEND;VALUE=DATE-TIME:20260203T000000Z", new: "DTEND;VALUE=DATE-TIME:not-a-time"},
		{name: "equal DTSTART and DTEND", old: "DTEND;VALUE=DATE-TIME:20260203T000000Z", new: "DTEND;VALUE=DATE-TIME:20260202T000000Z"},
		{name: "reversed DTSTART and DTEND", old: "DTEND;VALUE=DATE-TIME:20260203T000000Z", new: "DTEND;VALUE=DATE-TIME:20260201T000000Z"},
	}
	for _, probe := range mutations {
		t.Run(probe.name, func(t *testing.T) {
			mutated := []byte(strings.Replace(string(reference), probe.old, probe.new, 1))
			if mutated == nil || string(mutated) == string(reference) {
				t.Fatal("reference mutation did not change the body")
			}
			for _, variant := range []int{0, 1} {
				body := strictFreeBusyLexical(mutated, variant)
				if got := strictFreeBusyConsistencyClassify(body, organizers); got.status != 400 || got.precondition != "valid-scheduling-message" {
					t.Errorf("variant %d classified as %+v", variant, got)
				}
			}
		})
	}
}

func TestStrictFreeBusyConsistencyProbeReferences(t *testing.T) {
	probes := strictFreeBusyConsistencyProbes()
	if len(probes) != 10 {
		t.Fatalf("probe count = %d, want 10", len(probes))
	}
	seen := map[string]bool{}
	for i, probe := range probes {
		if seen[probe.name] {
			t.Fatalf("duplicate probe name %q", probe.name)
		}
		seen[probe.name] = true
		base, err := strictFreeBusyConsistencyRequestBody("freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test")
		if err != nil {
			t.Fatal(err)
		}
		mutated, err := probe.mutate(base)
		if err != nil {
			t.Fatalf("%s fixture: %v", probe.name, err)
		}
		body := strictFreeBusyLexical(mutated, i%2)
		if got := strictFreeBusyConsistencyClassify(body, []string{"mailto:alice@example.test"}); got.status != probe.status || got.precondition != probe.precondition {
			t.Errorf("%s classified as %+v, want %d %s", probe.name, got, probe.status, probe.precondition)
		}
	}
	valid, err := strictFreeBusyConsistencyRequestBody("freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if got := strictFreeBusyConsistencyClassify(strictFreeBusyLexical(valid, 1), []string{"mailto:alice@example.test"}); got.status != 200 {
		t.Fatalf("generated valid control classified as %+v", got)
	}
}

func TestStrictFreeBusyConsistencyReplyReferences(t *testing.T) {
	body := strictFreeBusyReferenceBody()
	started := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	ended := started.Add(2 * time.Second)
	for _, variant := range []int{0, 1} {
		if !strictFreeBusyConsistencyVerifyReply(&harness.T{}, "reference", strictFreeBusyLexical(body, variant), started, ended) {
			t.Errorf("hardcoded reply variant %d failed", variant)
		}
	}
	resp := &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse(body, "mailto:bob@example.test", true)}
	if !strictFreeBusyConsistencyVerifyControl(&harness.T{}, "reference", resp, "freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test", started, ended) {
		t.Fatal("hardcoded schedule-response failed")
	}
	for _, probe := range []struct {
		name string
		old  string
		new  string
	}{
		{name: "stale DTSTAMP", old: "DTSTAMP:20260202T000000Z", new: "DTSTAMP:20260201T235959Z"},
		{name: "future DTSTAMP", old: "DTSTAMP:20260202T000000Z", new: "DTSTAMP:20260202T000003Z"},
		{name: "non-UTC DTSTAMP", old: "DTSTAMP:20260202T000000Z", new: "DTSTAMP:20260202T000000"},
		{name: "missing DTSTAMP", old: "DTSTAMP:20260202T000000Z\r\n", new: ""},
		{name: "forbidden RECURRENCE-ID", old: "END:VFREEBUSY", new: "RECURRENCE-ID:20260202T000000Z\r\nEND:VFREEBUSY"},
		{name: "equal window", old: "DTEND:20260203T000000Z", new: "DTEND:20260202T000000Z"},
		{name: "reversed window", old: "DTEND:20260203T000000Z", new: "DTEND:20260201T000000Z"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			mutated := []byte(strings.Replace(string(body), probe.old, probe.new, 1))
			if string(mutated) == string(body) {
				t.Fatal("reply mutation did not change the body")
			}
			if strictFreeBusyConsistencyVerifyReply(&harness.T{}, probe.name, mutated, started, ended) {
				t.Fatal("mutated reply passed")
			}
			resp := &client.Response{Status: 200, Body: strictFreeBusyReferenceResponse(mutated, "mailto:bob@example.test", true)}
			if strictFreeBusyConsistencyVerifyControl(&harness.T{}, probe.name, resp, "freebusy-uid@caldavtest.local", "mailto:alice@example.test", "mailto:bob@example.test", started, ended) {
				t.Fatal("mutated schedule-response passed")
			}
		})
	}
}

func TestStrictFreeBusyConsistencyEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		alternate  bool
		setup      func(*strictSchedulingFake)
		want       harness.Status
		wantDetail string
		wantPosts  int
	}{
		{name: "compliant", want: harness.StatusPass, wantPosts: 11},
		{name: "normalized messages and response", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyNormalize = true }, want: harness.StatusPass, wantPosts: 11},
		{name: "alternate organizer", alternate: true, want: harness.StatusPass, wantPosts: 12},
		{name: "missing second-user inbox", setup: func(fake *strictSchedulingFake) { fake.agentFault = "no-inbox" }, want: harness.StatusSkip, wantDetail: "second-user scheduling inbox", wantPosts: 0},
		{name: "control rejected", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "control-rejected" }, want: harness.StatusFail, wantDetail: "valid control failed with HTTP 400", wantPosts: 1},
		{name: "wrong success status", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "wrong-success-status" }, want: harness.StatusFail, wantDetail: "valid control failed with HTTP 202", wantPosts: 1},
		{name: "malformed success", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "malformed-success" }, want: harness.StatusFail, wantDetail: "malformed schedule-response", wantPosts: 1},
		{name: "stale response DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "stale-dtstamp" }, want: harness.StatusFail, wantDetail: "want generation time", wantPosts: 1},
		{name: "future response DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "future-dtstamp" }, want: harness.StatusFail, wantDetail: "want generation time", wantPosts: 1},
		{name: "non-UTC response DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "nonUTC-dtstamp" }, want: harness.StatusFail, wantDetail: "DTSTAMP", wantPosts: 1},
		{name: "response RECURRENCE-ID", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "response-recurrence-id" }, want: harness.StatusFail, wantDetail: "forbidden RECURRENCE-ID", wantPosts: 1},
		{name: "control calendar leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "control-calendar-leak" }, want: harness.StatusFail, wantDetail: "changed calendar objects", wantPosts: 1},
		{name: "alternate organizer rejected", alternate: true, setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "alternate-rejected" }, want: harness.StatusFail, wantDetail: "alternate organizer returned valid-organizer", wantPosts: 2},
		{name: "alternate wrong response organizer", alternate: true, setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "alternate-wrong-organizer" }, want: harness.StatusFail, wantDetail: "ORGANIZER values", wantPosts: 2},
		{name: "wrong error status", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "wrong-status" }, want: harness.StatusFail, wantDetail: "want [400]", wantPosts: 11},
		{name: "wrong precondition", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "wrong-precondition" }, want: harness.StatusFail, wantDetail: "missing direct child", wantPosts: 11},
		{name: "wrong namespace", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "wrong-namespace" }, want: harness.StatusFail, wantDetail: "missing direct child", wantPosts: 11},
		{name: "missing precondition", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "missing-precondition" }, want: harness.StatusFail, wantDetail: "missing direct child", wantPosts: 11},
		{name: "malformed error", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "malformed-error" }, want: harness.StatusFail, wantDetail: "malformed error XML", wantPosts: 11},
		{name: "selective acceptance", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "selective-accept" }, want: harness.StatusFail, wantDetail: "want [400]", wantPosts: 11},
		{name: "accept all", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "accept-all" }, want: harness.StatusFail, wantDetail: "want [400]", wantPosts: 11},
		{name: "organizer inbox leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "state-leak" }, want: harness.StatusFail, wantDetail: "state changed", wantPosts: 11},
		{name: "organizer calendar leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "calendar-state-leak" }, want: harness.StatusFail, wantDetail: "state changed", wantPosts: 11},
		{name: "recipient inbox leak", setup: func(fake *strictSchedulingFake) { fake.freeBusyConsistencyFault = "recipient-state-leak" }, want: harness.StatusFail, wantDetail: "state changed", wantPosts: 11},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19e.18c-freebusy-property-consistency", func(fake *strictSchedulingFake) {
				fake.freeBusyConsistencyModel = true
				fake.freeBusyConsistencyAlternate = profile.alternate
				if profile.setup != nil {
					profile.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("consistency result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.freeBusyConsistencyPosts != profile.wantPosts {
				t.Errorf("POST count = %d, want %d", fake.freeBusyConsistencyPosts, profile.wantPosts)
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
