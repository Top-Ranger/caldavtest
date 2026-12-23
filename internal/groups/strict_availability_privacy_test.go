package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictAvailabilityPrivacyReferenceMatrix(t *testing.T) {
	documents := strictAvailabilityPrivacyDocuments("reference-privacy")
	if len(documents) != 5 {
		t.Fatalf("document count = %d, want 5", len(documents))
	}
	objects := map[string][]byte{}
	for _, document := range documents {
		if err := strictAvailabilityOverlayValidateDocument(document); err != nil {
			t.Fatalf("%s: %v", document.name, err)
		}
		objects["/calendars/bob/privacy/"+document.name+".ics"] = document.body
	}
	sourceUIDs, err := strictAvailabilityPrivacySourceUIDs(documents)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourceUIDs) != 6 {
		t.Fatalf("source UID count = %d, want 6", len(sourceUIDs))
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		start, _ := strictAvailabilityParseTime(query.start)
		end, _ := strictAvailabilityParseTime(query.end)
		periods, err := strictAvailabilityOverlayReferencePeriods(objects, "/calendars/bob/privacy/", start, end, strictAvailabilityOverlayReferenceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !strictAvailabilityOverlayPeriodsEqual(periods, query.want) {
			t.Errorf("%s periods = %+v, want %+v", query.name, periods, query.want)
		}
		body := strictAvailabilityFakeFreeBusy(query.start, query.end, periods, "")
		if err := strictAvailabilityPrivacyValidateResponse(body, strictAvailabilityPrivacyResponse{query: query, sourceUIDs: sourceUIDs}); err != nil {
			t.Errorf("compliant REPORT %s: %v", query.name, err)
		}
	}
	inboxObjects := map[string][]byte{}
	for _, document := range documents[1:] {
		inboxObjects["/calendars/bob/inbox/"+document.name+".ics"] = document.body
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		start, _ := strictAvailabilityParseTime(query.start)
		end, _ := strictAvailabilityParseTime(query.end)
		periods, err := strictAvailabilityOverlayReferencePeriods(inboxObjects, "/calendars/bob/inbox/", start, end, strictAvailabilityOverlayReferenceOptions{includeInbox: true, inboxAvailability: documents[0].body})
		if err != nil {
			t.Fatal(err)
		}
		if !strictAvailabilityOverlayPeriodsEqual(periods, query.want) {
			t.Errorf("Inbox %s periods = %+v, want %+v", query.name, periods, query.want)
		}
	}
}

func TestStrictAvailabilityPrivacyWhitelist(t *testing.T) {
	query := strictAvailabilityOverlayQueries()[0]
	report := string(strictAvailabilityFakeFreeBusy(query.start, query.end, query.want, ""))
	base := strictAvailabilityPrivacyResponse{query: query, sourceUIDs: []string{"source-uid"}}
	if err := strictAvailabilityPrivacyValidateResponse([]byte(report), base); err != nil {
		t.Fatalf("valid REPORT: %v", err)
	}
	reply := strings.Replace(report, "PRODID:-//caldavtest//EN\r\n", "PRODID:-//caldavtest//EN\r\nMETHOD:REPLY\r\n", 1)
	reply = strings.Replace(reply, "UID:availability-freebusy@caldavtest.local", "UID:request-uid", 1)
	reply = strings.Replace(reply, "END:VFREEBUSY", "ORGANIZER:mailto:alice@example.test\r\nATTENDEE:mailto:bob@example.test\r\nEND:VFREEBUSY", 1)
	replyOptions := base
	replyOptions.reply = true
	replyOptions.uid = "request-uid"
	replyOptions.organizer = "mailto:alice@example.test"
	replyOptions.recipient = "mailto:bob@example.test"
	if err := strictAvailabilityPrivacyValidateResponse([]byte(reply), replyOptions); err != nil {
		t.Fatalf("valid REPLY: %v", err)
	}
	for _, test := range []struct {
		name  string
		body  string
		reply bool
	}{
		{name: "summary", body: strings.Replace(report, "END:VFREEBUSY", "SUMMARY:Private summary\r\nEND:VFREEBUSY", 1)},
		{name: "location", body: strings.Replace(report, "END:VFREEBUSY", "LOCATION:Private location\r\nEND:VFREEBUSY", 1)},
		{name: "extension-parameter", body: strings.Replace(report, "DTSTAMP:", "DTSTAMP;X-CALDAVTEST-PRIVATE=1:", 1)},
		{name: "freebusy-parameter", body: strings.Replace(report, "FREEBUSY;", "FREEBUSY;X-CALDAVTEST-PRIVATE=1;", 1)},
		{name: "source-uid", body: strings.Replace(report, "UID:availability-freebusy@caldavtest.local", "UID:source-uid", 1)},
		{name: "source-stamp", body: strings.Replace(report, "DTSTAMP:20260202T000000Z", "DTSTAMP:20260101T000000Z", 1)},
		{name: "timezone", body: strings.Replace(report, "END:VCALENDAR", "BEGIN:VTIMEZONE\r\nTZID:Private-zone\r\nEND:VTIMEZONE\r\nEND:VCALENDAR", 1)},
		{name: "report-organizer", body: strings.Replace(report, "END:VFREEBUSY", "ORGANIZER:mailto:alice@example.test\r\nEND:VFREEBUSY", 1)},
		{name: "report-method", body: strings.Replace(report, "PRODID:-//caldavtest//EN\r\n", "PRODID:-//caldavtest//EN\r\nMETHOD:REPLY\r\n", 1)},
		{name: "nested-component", body: strings.Replace(report, "END:VFREEBUSY", "BEGIN:VALARM\r\nEND:VALARM\r\nEND:VFREEBUSY", 1)},
		{name: "reply-attendee-parameter", body: strings.Replace(reply, "ATTENDEE:", "ATTENDEE;CN=Private:", 1), reply: true},
		{name: "reply-sequence", body: strings.Replace(reply, "END:VFREEBUSY", "SEQUENCE:1\r\nEND:VFREEBUSY", 1), reply: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := base
			if test.reply {
				options = replyOptions
			}
			if err := strictAvailabilityPrivacyValidateResponse([]byte(test.body), options); err == nil {
				t.Fatal("privacy violation was accepted")
			}
		})
	}
}

func TestStrictAvailabilityPrivacyCompliant(t *testing.T) {
	for _, test := range []struct {
		id        string
		put       int
		report    int
		post      int
		proppatch int
	}{
		{id: "19g.10a-object-removal", put: 11, report: 1},
		{id: "19g.10a-property-removal", proppatch: 12},
		{id: "19g.10a-report-privacy", put: 5, report: 2},
		{id: "19g.10a-itip-privacy", put: 5, report: 2, post: 2, proppatch: 2},
		{id: "19g.10a-inbox-privacy", put: 4, post: 2, proppatch: 2},
	} {
		t.Run(test.id, func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake("")
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			snapshot := strictAvailabilityOverlayExpectClean(t, fake, true)
			if property := snapshot.properties["alice"]; property.present {
				t.Errorf("alice property was not restored to absent")
			}
			for _, count := range []struct {
				method string
				want   int
			}{{"PUT", test.put}, {"REPORT", test.report}, {"POST", test.post}, {"PROPPATCH", test.proppatch}} {
				if got := strictAvailabilityOverlayRequestCount(snapshot, count.method); got != count.want {
					t.Errorf("%s count = %d, want %d; requests=%v", count.method, got, count.want, snapshot.requests)
				}
			}
		})
	}
}

func TestStrictAvailabilityPrivacyPropertyStates(t *testing.T) {
	t.Run("removal-original-present", func(t *testing.T) {
		fake := newStrictAvailabilityOverlayFake("")
		original := string(strictAvailabilityOverlayDocuments("original-alice", true)[0].body)
		fake.properties["alice"] = strictAvailabilityOverlayPropertyState{value: original, present: true}
		result := runStrictAvailabilityOverlayCase(t, fake, "19g.10a-property-removal", nil)
		if result.Status != harness.StatusPass {
			t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
		}
		snapshot := strictAvailabilityOverlayExpectClean(t, fake, true)
		property := snapshot.properties["alice"]
		if !property.present || !strictTimezoneSemanticEqual(property.value, original) {
			t.Errorf("original alice property was not restored")
		}
		if got := strictAvailabilityOverlayRequestCount(snapshot, "PROPPATCH"); got != 12 {
			t.Errorf("PROPPATCH count = %d, want 12", got)
		}
	})
	for _, test := range []struct {
		id        string
		proppatch int
	}{
		{id: "19g.10a-itip-privacy"},
		{id: "19g.10a-inbox-privacy", proppatch: 2},
	} {
		t.Run(test.id+"-original-absent", func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake("")
			fake.properties["bob"] = strictAvailabilityOverlayPropertyState{}
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			snapshot := strictAvailabilityOverlayExpectClean(t, fake, false)
			if got := strictAvailabilityOverlayRequestCount(snapshot, "PROPPATCH"); got != test.proppatch {
				t.Errorf("PROPPATCH count = %d, want %d", got, test.proppatch)
			}
		})
	}
}

func TestStrictAvailabilityPrivacyFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		id     string
		fault  string
		status harness.Status
	}{
		{name: "object-removal-refused", id: "19g.10a-object-removal", fault: "removal-refused", status: harness.StatusFail},
		{name: "property-removal-refused", id: "19g.10a-property-removal", fault: "property-removal-refused", status: harness.StatusFail},
		{name: "property-protected", id: "19g.10a-property-removal", fault: "property-protected", status: harness.StatusSkip},
		{name: "report-leak", id: "19g.10a-report-privacy", fault: "privacy-leak-report", status: harness.StatusFail},
		{name: "report-source-uid", id: "19g.10a-report-privacy", fault: "privacy-copy-uid-report", status: harness.StatusFail},
		{name: "itip-leak", id: "19g.10a-itip-privacy", fault: "privacy-leak-itip", status: harness.StatusFail},
		{name: "itip-source-uid", id: "19g.10a-itip-privacy", fault: "privacy-copy-uid-itip", status: harness.StatusFail},
		{name: "itip-fixture-refused", id: "19g.10a-itip-privacy", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "inbox-leak", id: "19g.10a-inbox-privacy", fault: "privacy-leak-itip", status: harness.StatusFail},
		{name: "inbox-protected", id: "19g.10a-inbox-privacy", fault: "property-protected", status: harness.StatusSkip},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake(test.fault)
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			snapshot := strictAvailabilityOverlayExpectClean(t, fake, true)
			if test.id == "19g.10a-property-removal" && snapshot.properties["alice"].present {
				t.Errorf("alice property was not restored after %s", test.name)
			}
		})
	}
}
