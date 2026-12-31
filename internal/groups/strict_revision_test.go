package groups

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictRevisionReferenceComponent(uid, recurrenceID string, sequence int, stamp string) strictRevisionComponent {
	parsed, err := time.Parse("20060102T150405Z", stamp)
	if err != nil {
		panic(err)
	}
	key := strictRevisionKey{uid: uid, recurrenceID: recurrenceID}
	return strictRevisionComponent{key: key, sequence: sequence, dtstamp: parsed, summary: "reference"}
}

func strictRevisionReferenceMessage() []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nMETHOD:REQUEST\r\n" +
		"BEGIN:VEVENT\r\nSUMMARY:Revision master\r\nATTENDEE:mailto:alice@example.test\r\nORGANIZER:mailto:bob@example.test\r\n" +
		"RRULE:FREQ=WEEKLY;COUNT=3\r\nDTEND:20260202T100000Z\r\nDTSTART:20260202T090000Z\r\nDTSTAMP:20260102T030405Z\r\n" +
		"SEQUENCE:1\r\nUID:revision-reference@caldavtest.local\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:revision-reference@caldavtest.local\r\nSEQUENCE:2\r\nDTSTAMP:20260102T030405Z\r\n" +
		"RECURRENCE-ID:20260203T090000Z\r\nDTSTART:20260203T090000Z\r\nDTEND:20260203T100000Z\r\n" +
		"ORGANIZER:mailto:bob@example.test\r\nATTENDEE:mailto:alice@example.test\r\nSUMMARY:Revision baseline\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictRevisionReferenceExpectations() map[strictRevisionKey]strictRevisionExpectation {
	uid := "revision-reference@caldavtest.local"
	return map[strictRevisionKey]strictRevisionExpectation{
		{uid: uid}: {sequence: 1, summary: "Revision master"},
		{uid: uid, recurrenceID: "20260203T090000Z"}: {sequence: 2, summary: "Revision baseline"},
	}
}

func strictRevisionTestRemoveComponent(body []byte, recurrenceID string) []byte {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: recurrenceID})
	if !found {
		return body
	}
	updated := append([]string{}, lines[:frame.start]...)
	updated = append(updated, lines[frame.end+1:]...)
	return []byte(strings.Join(updated, "\r\n") + "\r\n")
}

func strictRevisionTestDuplicateProperty(body []byte, target strictAllowedChangeTarget, name, value string) []byte {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, target)
	if !found {
		return body
	}
	lines = append(lines, "")
	copy(lines[frame.end+1:], lines[frame.end:])
	lines[frame.end] = name + ":" + value
	return []byte(strings.Join(lines, "\r\n"))
}

func TestStrictRevisionRequired(t *testing.T) {
	features := discovery.Features{HasCalendar: true, CalendarHome: "/calendars/", ScheduleInboxURL: "/inbox/", HasSecondUser: true, CalendarUserAddresses: []string{"mailto:alice@example.test"}}
	if !strictRevisionRequired(&features) {
		t.Fatal("implicit revision processing incorrectly requires outbox support")
	}
	features.ScheduleInboxURL = ""
	if strictRevisionRequired(&features) {
		t.Fatal("revision processing passed without an inbox")
	}
	features.ScheduleInboxURL = "/inbox/"
	features.HasSecondUser = false
	if strictRevisionRequired(&features) {
		t.Fatal("revision processing passed without a second user")
	}
}

func TestStrictRevisionCompareReferences(t *testing.T) {
	stored := strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 5, "20260105T000000Z")
	for _, probe := range []struct {
		name     string
		incoming strictRevisionComponent
		want     int
		wantErr  bool
	}{
		{name: "higher sequence beats newer stored stamp", incoming: strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 6, "20260101T000000Z"), want: 1},
		{name: "lower sequence loses to newer incoming stamp", incoming: strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 4, "20260106T000000Z"), want: -1},
		{name: "equal sequence newer stamp wins", incoming: strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 5, "20260106T000000Z"), want: 1},
		{name: "equal sequence older stamp loses", incoming: strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 5, "20260104T000000Z"), want: -1},
		{name: "exact revision tie", incoming: strictRevisionReferenceComponent("revision@example.test", "20260203T090000Z", 5, "20260105T000000Z"), want: 0},
		{name: "different UID", incoming: strictRevisionReferenceComponent("other@example.test", "20260203T090000Z", 6, "20260106T000000Z"), wantErr: true},
		{name: "different recurrence ID", incoming: strictRevisionReferenceComponent("revision@example.test", "20260204T090000Z", 6, "20260106T000000Z"), wantErr: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			got, err := strictRevisionCompare(probe.incoming, stored)
			if (err != nil) != probe.wantErr || err == nil && got != probe.want {
				t.Fatalf("comparison = %d, %v; want %d, error=%v", got, err, probe.want, probe.wantErr)
			}
		})
	}
}

func TestStrictRevisionParserReferences(t *testing.T) {
	uid := "revision-reference@caldavtest.local"
	components, err := strictRevisionReadComponents(strictRevisionReferenceMessage())
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 2 || components[strictRevisionKey{uid: uid}].sequence != 1 || components[strictRevisionKey{uid: uid, recurrenceID: "20260203T090000Z"}].sequence != 2 {
		t.Fatalf("reference components = %+v", components)
	}
	plain := strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260102T030405Z", "Revision master", "Revision baseline", 1, 2, false)
	reordered := strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260102T030405Z", "Revision master", "Revision baseline", 1, 2, true)
	plainComponents, err := strictRevisionReadComponents(plain)
	if err != nil {
		t.Fatal(err)
	}
	reorderedComponents, err := strictRevisionReadComponents(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plainComponents, reorderedComponents) {
		t.Fatalf("folded/reordered components differ: %+v %+v", plainComponents, reorderedComponents)
	}
	for _, line := range strings.Split(string(reordered), "\r\n") {
		if len([]byte(line)) > 75 {
			t.Fatalf("folded line has %d octets: %q", len([]byte(line)), line)
		}
	}
	withoutSequences := strictRevisionFakeEdit(plain, strictAllowedChangeTarget{component: "VEVENT"}, "SEQUENCE", "remove", "")
	withoutSequences = strictRevisionFakeEdit(withoutSequences, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SEQUENCE", "remove", "")
	zeroSequences := strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260102T030405Z", "Revision master", "Revision baseline", 0, 0, false)
	withoutComponents, err := strictRevisionReadComponents(withoutSequences)
	if err != nil {
		t.Fatal(err)
	}
	zeroComponents, err := strictRevisionReadComponents(zeroSequences)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(withoutComponents, zeroComponents) {
		t.Fatalf("default and explicit zero SEQUENCE differ: %+v %+v", withoutComponents, zeroComponents)
	}
}

func TestStrictRevisionParserMutations(t *testing.T) {
	uid := "revision-reference@caldavtest.local"
	master := strictAllowedChangeTarget{component: "VEVENT"}
	override := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}
	plain := strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260102T030405Z", "Revision master", "Revision baseline", 1, 2, false)
	for _, probe := range []struct {
		name string
		body []byte
	}{
		{name: "negative SEQUENCE", body: strictRevisionFakeEdit(plain, master, "SEQUENCE", "modify", "-1")},
		{name: "non-UTC DTSTAMP", body: strictRevisionFakeEdit(plain, master, "DTSTAMP", "modify", "20260102T030405")},
		{name: "duplicate DTSTAMP", body: strictRevisionTestDuplicateProperty(plain, master, "DTSTAMP", "20260102T030405Z")},
		{name: "missing SUMMARY", body: strictRevisionFakeEdit(plain, override, "SUMMARY", "remove", "")},
		{name: "duplicate UID", body: strictRevisionTestDuplicateProperty(plain, override, "UID", uid)},
		{name: "duplicate revision key", body: strictRevisionFakeEdit(plain, override, "RECURRENCE-ID", "remove", "")},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if _, err := strictRevisionReadComponents(probe.body); err == nil {
				t.Fatal("invalid revision component passed")
			}
		})
	}
}

func TestStrictRevisionMessageReferences(t *testing.T) {
	message := strictRevisionReferenceMessage()
	started, _ := time.Parse("20060102T150405Z", "20260102T030404Z")
	ended, _ := time.Parse("20060102T150405Z", "20260102T030406Z")
	result := strictRevisionResult{message: message, started: started, ended: ended}
	ht := &harness.T{}
	if _, valid := strictRevisionExpectMessage(ht, "reference", result, "revision-reference@caldavtest.local", "mailto:bob@example.test", "mailto:alice@example.test", "REQUEST", strictRevisionReferenceExpectations()); !valid {
		t.Fatal("hardcoded reference message failed")
	}
	master := strictAllowedChangeTarget{component: "VEVENT"}
	override := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}
	for _, probe := range []struct {
		name string
		body []byte
	}{
		{name: "wrong METHOD", body: strictRevisionFakeEdit(message, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "modify", "CANCEL")},
		{name: "old DTSTAMP", body: strictRevisionFakeEdit(message, master, "DTSTAMP", "modify", "20260101T030405Z")},
		{name: "wrong SEQUENCE", body: strictRevisionFakeEdit(message, override, "SEQUENCE", "modify", "9")},
		{name: "missing DTSTAMP", body: strictRevisionFakeEdit(message, override, "DTSTAMP", "remove", "")},
		{name: "wrong UID", body: strictRevisionFakeEdit(message, override, "UID", "modify", "wrong@example.test")},
		{name: "missing override", body: strictRevisionTestRemoveComponent(message, "20260203T090000Z")},
		{name: "missing ATTENDEE", body: strictRevisionFakeEdit(message, override, "ATTENDEE", "remove", "")},
	} {
		t.Run(probe.name, func(t *testing.T) {
			ht := &harness.T{}
			result := strictRevisionResult{message: probe.body, started: started, ended: ended}
			if _, valid := strictRevisionExpectMessage(ht, probe.name, result, "revision-reference@caldavtest.local", "mailto:bob@example.test", "mailto:alice@example.test", "REQUEST", strictRevisionReferenceExpectations()); valid {
				t.Fatal("mutated message passed")
			}
		})
	}
	stored := strictRevisionFakeEdit(message, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "remove", "")
	if !strictRevisionExpectStored(&harness.T{}, "reference stored", stored, strictRevisionReferenceExpectations()) {
		t.Fatal("hardcoded stored reference failed")
	}
	for _, probe := range []struct {
		name string
		body []byte
	}{
		{name: "stored METHOD", body: message},
		{name: "stored summary mismatch", body: strictRevisionFakeEdit(stored, override, "SUMMARY", "modify", "Wrong")},
		{name: "stored override missing", body: strictRevisionTestRemoveComponent(stored, "20260203T090000Z")},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if strictRevisionExpectStored(&harness.T{}, probe.name, probe.body, strictRevisionReferenceExpectations()) {
				t.Fatal("mutated stored object passed")
			}
		})
	}
	differentRevisionStamp := strictRevisionFakeEdit(stored, override, "DTSTAMP", "modify", "20260103T030405Z")
	if !strictRevisionExpectStored(&harness.T{}, "stored revision timestamp", differentRevisionStamp, strictRevisionReferenceExpectations()) {
		t.Fatal("stored revision DTSTAMP was incorrectly compared with generated message DTSTAMP")
	}
}

func TestStrictRevisionCancelMessageReference(t *testing.T) {
	message := strictRevisionReferenceMessage()
	message = strictRevisionFakeEdit(message, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "modify", "CANCEL")
	message = strictRevisionFakeEdit(message, strictAllowedChangeTarget{component: "VEVENT"}, "SEQUENCE", "modify", "2")
	message = strictRevisionFakeEdit(message, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SEQUENCE", "modify", "3")
	started, _ := time.Parse("20060102T150405Z", "20260102T030404Z")
	ended, _ := time.Parse("20060102T150405Z", "20260102T030406Z")
	uid := "revision-reference@caldavtest.local"
	expected := map[strictRevisionKey]strictRevisionExpectation{
		{uid: uid}: {sequence: 2, summary: "Revision master"},
		{uid: uid, recurrenceID: "20260203T090000Z"}: {sequence: 3, summary: "Revision baseline"},
	}
	result := strictRevisionResult{message: message, started: started, ended: ended}
	if _, valid := strictRevisionExpectMessage(&harness.T{}, "CANCEL reference", result, uid, "mailto:bob@example.test", "mailto:alice@example.test", "CANCEL", expected); !valid {
		t.Fatal("hardcoded CANCEL reference failed")
	}
	for _, target := range []strictAllowedChangeTarget{{component: "VEVENT"}, {component: "VEVENT", recurrenceID: "20260203T090000Z"}} {
		mutated := strictRevisionFakeEdit(message, target, "SEQUENCE", "modify", "0")
		result := strictRevisionResult{message: mutated, started: started, ended: ended}
		if _, valid := strictRevisionExpectMessage(&harness.T{}, "CANCEL sequence mutation", result, uid, "mailto:bob@example.test", "mailto:alice@example.test", "CANCEL", expected); valid {
			t.Fatalf("non-incremented CANCEL SEQUENCE passed for %+v", target)
		}
	}
}

func TestStrictRevisionFakeMergeReferences(t *testing.T) {
	uid := "revision-reference@caldavtest.local"
	stored := strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260102T000000Z", "Revision master", "Revision higher", 2, 4, false)
	for _, probe := range []struct {
		name          string
		incoming      []byte
		fault         string
		wantSummary   string
		wantSequence  int
		wantUnchanged bool
	}{
		{name: "lower SEQUENCE", incoming: strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260103T000000Z", "Revision master lower", "Revision lower", 1, 3, false), wantSummary: "Revision higher", wantSequence: 4, wantUnchanged: true},
		{name: "equal SEQUENCE older DTSTAMP", incoming: strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260101T000000Z", "Revision master stale", "Revision equal stale", 2, 4, false), wantSummary: "Revision higher", wantSequence: 4, wantUnchanged: true},
		{name: "equal SEQUENCE newer DTSTAMP", incoming: strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260103T000000Z", "Revision master", "Revision equal newer", 2, 4, true), wantSummary: "Revision equal newer", wantSequence: 4},
		{name: "higher SEQUENCE", incoming: strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260101T000000Z", "Revision master", "Revision newest", 3, 5, false), wantSummary: "Revision newest", wantSequence: 5},
		{name: "lower SEQUENCE fault", incoming: strictRevisionBody(uid, "mailto:bob@example.test", "mailto:alice@example.test", "20260103T000000Z", "Revision master lower", "Revision lower", 1, 3, false), fault: "accept-lower", wantSummary: "Revision lower", wantSequence: 3},
	} {
		t.Run(probe.name, func(t *testing.T) {
			merged := strictRevisionFakeMerge(stored, probe.incoming, probe.fault)
			if probe.wantUnchanged && !reflect.DeepEqual(merged, stored) {
				t.Fatalf("no-op merge changed bytes\n%q\n%q", merged, stored)
			}
			components, err := strictRevisionReadComponents(merged)
			if err != nil {
				t.Fatal(err)
			}
			override := components[strictRevisionKey{uid: uid, recurrenceID: "20260203T090000Z"}]
			if override.summary != probe.wantSummary || override.sequence != probe.wantSequence {
				t.Fatalf("merged override = %+v, want summary %q sequence %d", override, probe.wantSummary, probe.wantSequence)
			}
		})
	}
}

func TestStrictRevisionProcessingEndToEnd(t *testing.T) {
	t.Parallel()
	for _, profile := range []struct {
		name        string
		setup       func(*strictSchedulingFake)
		want        harness.Status
		wantDetail  string
		exactCounts bool
		counts      [4]int
	}{
		{name: "compliant", want: harness.StatusPass, exactCounts: true, counts: [4]int{5, 1, 1, 6}},
		{name: "folded and reordered", setup: func(fake *strictSchedulingFake) { fake.revisionNormalize = true }, want: harness.StatusPass, exactCounts: true, counts: [4]int{5, 1, 1, 6}},
		{name: "component property absent", setup: func(fake *strictSchedulingFake) { fake.matrixComponentsPresent = false }, want: harness.StatusPass, exactCounts: true, counts: [4]int{5, 1, 1, 6}},
		{name: "VEVENT not advertised", setup: func(fake *strictSchedulingFake) { fake.matrixAdvertised = map[string]bool{"VTODO": true} }, want: harness.StatusPass, wantDetail: "VEVENT is not advertised", exactCounts: true, counts: [4]int{}},
		{name: "missing second-user inbox", setup: func(fake *strictSchedulingFake) { fake.agentFault = "no-inbox" }, want: harness.StatusSkip, wantDetail: "second-user scheduling inbox", exactCounts: true, counts: [4]int{}},
		{name: "valid PUT rejected", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "reject-valid" }, want: harness.StatusFail, wantDetail: "HTTP 403"},
		{name: "wrong create status", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "wrong-status" }, want: harness.StatusFail, wantDetail: "returned HTTP 200"},
		{name: "missing inbox", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "missing-inbox" }, want: harness.StatusFail, wantDetail: "attendee inbox new messages"},
		{name: "extra inbox", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "extra-inbox" }, want: harness.StatusFail, wantDetail: "attendee inbox new messages"},
		{name: "mutated preexisting inbox", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "mutate-inbox" }, want: harness.StatusFail, wantDetail: "preexisting messages changed"},
		{name: "suppressed delivery", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "suppress-delivery" }, want: harness.StatusFail, wantDetail: "state transition"},
		{name: "missing delivery", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "missing-delivery" }, want: harness.StatusFail, wantDetail: "attendee calendar"},
		{name: "extra delivery", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "extra-delivery" }, want: harness.StatusFail, wantDetail: "attendee calendar"},
		{name: "missing update", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "missing-update" }, want: harness.StatusFail, wantDetail: "higher SEQUENCE attendee calendar"},
		{name: "accepted lower SEQUENCE", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "accept-lower" }, want: harness.StatusFail, wantDetail: "lower SEQUENCE attendee calendar"},
		{name: "accepted older equal-sequence DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "accept-equal-stale" }, want: harness.StatusFail, wantDetail: "equal SEQUENCE older DTSTAMP attendee calendar"},
		{name: "ignored CANCEL", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "ignore-cancel" }, want: harness.StatusFail, wantDetail: "organizer CANCEL attendee calendar"},
		{name: "wrong METHOD", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "wrong-method" }, want: harness.StatusFail, wantDetail: "METHOD"},
		{name: "wrong REQUEST SEQUENCE", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "wrong-sequence" }, want: harness.StatusFail, wantDetail: "SEQUENCE/SUMMARY"},
		{name: "wrong CANCEL SEQUENCE", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "cancel-sequence" }, want: harness.StatusFail, wantDetail: "organizer CANCEL attendee calendar"},
		{name: "old generated DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "old-dtstamp" }, want: harness.StatusFail, wantDetail: "current time"},
		{name: "echoed source DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "echo-dtstamp" }, want: harness.StatusFail, wantDetail: "current time"},
		{name: "missing generated DTSTAMP", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "missing-dtstamp" }, want: harness.StatusFail, wantDetail: "invalid message components"},
		{name: "wrong UID", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "wrong-uid" }, want: harness.StatusFail, wantDetail: "missing revision component"},
		{name: "missing override", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "missing-override" }, want: harness.StatusFail, wantDetail: "VEVENT count"},
		{name: "preserved scheduling agent", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "preserve-agent" }, want: harness.StatusFail, wantDetail: "SCHEDULE-AGENT"},
		{name: "stored METHOD", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "stored-method" }, want: harness.StatusFail, wantDetail: "stored object contains METHOD"},
		{name: "stored DTSTAMP mismatch", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "stored-dtstamp" }, want: harness.StatusFail, wantDetail: "DTSTAMP did not advance"},
		{name: "wrong stored summary", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "wrong-summary" }, want: harness.StatusFail, wantDetail: "SEQUENCE/SUMMARY"},
		{name: "cross recurrence update", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "cross-update" }, want: harness.StatusFail, wantDetail: "SEQUENCE/SUMMARY"},
		{name: "source METHOD", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "source-method" }, want: harness.StatusFail, wantDetail: "organizer source"},
		{name: "attendee reply leak", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "attendee-reply" }, want: harness.StatusFail, wantDetail: "organizer inbox new messages"},
		{name: "attendee summary change", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "attendee-summary" }, want: harness.StatusFail, wantDetail: "attendee DTSTAMP-only update changed unexpected data"},
		{name: "attendee source update", setup: func(fake *strictSchedulingFake) { fake.revisionFault = "attendee-source-update" }, want: harness.StatusFail, wantDetail: "attendee future DTSTAMP organizer calendar"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictSchedulingFakeCase(t, "19e.18a-revision-processing", func(fake *strictSchedulingFake) {
				fake.revisionModel = true
				if profile.setup != nil {
					profile.setup(fake)
				}
			})
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("revision result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if profile.exactCounts {
				got := [4]int{fake.revisionOrganizerPuts, fake.revisionAttendeePuts, fake.revisionOrganizerDeletes, fake.revisionMessages}
				if got != profile.counts {
					t.Errorf("organizer PUTs/attendee PUTs/deletes/messages = %v, want %v", got, profile.counts)
				}
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
