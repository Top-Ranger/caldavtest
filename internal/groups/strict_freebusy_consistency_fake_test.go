package groups

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func strictFreeBusyConsistencyFakeOrganizers(fake *strictSchedulingFake) []string {
	organizers := []string{"mailto:alice@example.test"}
	if fake.freeBusyConsistencyAlternate {
		organizers = append(organizers, strictFreeBusyConsistencyAlternateAddress)
	}
	return organizers
}

func (f *strictSchedulingFake) strictFreeBusyConsistencyFakeReply(payload []byte, attendee string) []byte {
	value := func(name string) string {
		values := strictFreeBusyValues(payload, "VFREEBUSY", name)
		if len(values) == 0 {
			return ""
		}
		return values[0]
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	if f.freeBusyConsistencyPosts == 1 {
		switch f.freeBusyConsistencyFault {
		case "stale-dtstamp":
			stamp = "20000101T000000Z"
		case "future-dtstamp":
			stamp = "29990101T000000Z"
		case "nonUTC-dtstamp":
			stamp = "20260202T000000"
		}
	}
	organizer := value("ORGANIZER")
	if f.freeBusyConsistencyFault == "alternate-wrong-organizer" && f.freeBusyConsistencyPosts == 2 {
		organizer = "mailto:alice@example.test"
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:REPLY", "BEGIN:VFREEBUSY", "UID:" + value("UID"), "DTSTAMP:" + stamp, "DTSTART:" + value("DTSTART"), "DTEND:" + value("DTEND"), "ORGANIZER:" + organizer, "ATTENDEE:" + attendee, "FREEBUSY:20260202T090000Z/20260202T100000Z"}
	if f.freeBusyConsistencyFault == "response-recurrence-id" && f.freeBusyConsistencyPosts == 1 {
		lines = append(lines, "RECURRENCE-ID:20260202T000000Z")
	}
	lines = append(lines, "END:VFREEBUSY", "END:VCALENDAR")
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	if f.freeBusyConsistencyNormalize {
		body = strictSchedulingMatrixFakeNormalize([]byte(strings.TrimRight(string(body), "\r\n")))
	}
	return body
}

func (f *strictSchedulingFake) strictFreeBusyConsistencyFakeSuccess(w http.ResponseWriter, payload []byte) {
	attendees := strictFreeBusyValues(payload, "VFREEBUSY", "ATTENDEE")
	attendee := ""
	if len(attendees) != 0 {
		attendee = attendees[0]
	}
	body := f.strictFreeBusyConsistencyFakeReply(payload, attendee)
	status := 200
	if f.freeBusyConsistencyFault == "wrong-success-status" && f.freeBusyConsistencyPosts == 1 {
		status = 202
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.freeBusyConsistencyFault == "malformed-success" && f.freeBusyConsistencyPosts == 1 {
		_, _ = fmt.Fprint(w, `<broken`)
		return
	}
	href := attendee
	if f.freeBusyConsistencyNormalize {
		href = "  " + href + "  "
	}
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>2.0;Success</C:request-status><C:calendar-data>%s</C:calendar-data></C:response></C:schedule-response>`, xmlEsc(href), xmlEsc(string(body)))
}

func (f *strictSchedulingFake) strictFreeBusyConsistencyFakePost(w http.ResponseWriter, path string, payload []byte) {
	if path != "/outbox" {
		w.WriteHeader(404)
		return
	}
	f.freeBusyConsistencyPosts++
	if f.freeBusyConsistencyFault == "control-rejected" && f.freeBusyConsistencyPosts == 1 {
		strictFreeBusyInvalidFakeError(w, 400, "valid-scheduling-message", "")
		return
	}
	if f.freeBusyConsistencyFault == "alternate-rejected" && f.freeBusyConsistencyPosts == 2 {
		strictFreeBusyInvalidFakeError(w, 403, "valid-organizer", "")
		return
	}
	if f.freeBusyConsistencyFault == "control-calendar-leak" && f.freeBusyConsistencyPosts == 1 {
		f.objects["/calendars/original/consistency-control.ics"] = payload
	}
	classified := payload
	if f.freeBusyConsistencyNormalize {
		classified = strictSchedulingMatrixFakeNormalize([]byte(strings.TrimRight(string(payload), "\r\n")))
	}
	classification := strictFreeBusyConsistencyClassify(classified, strictFreeBusyConsistencyFakeOrganizers(f))
	accept := classification.status == 200
	if f.freeBusyConsistencyFault == "accept-all" && !accept {
		accept = true
	}
	if f.freeBusyConsistencyFault == "selective-accept" && f.freeBusyConsistencyPosts == 2 {
		accept = true
	}
	if accept {
		f.strictFreeBusyConsistencyFakeSuccess(w, payload)
		return
	}
	fault := f.freeBusyConsistencyFault
	switch fault {
	case "wrong-status", "wrong-precondition", "wrong-namespace", "missing-precondition", "malformed-error", "state-leak", "calendar-state-leak", "recipient-state-leak":
		if f.freeBusyConsistencyPosts != 2 {
			fault = ""
		}
	}
	if f.freeBusyConsistencyPosts == 2 {
		switch fault {
		case "state-leak":
			f.objects["/inbox/consistency-leak.ics"] = payload
		case "calendar-state-leak":
			f.objects["/calendars/original/consistency-leak.ics"] = payload
		case "recipient-state-leak":
			f.objects["/inbox-bob/consistency-leak.ics"] = payload
		}
	}
	strictFreeBusyInvalidFakeError(w, classification.status, classification.precondition, fault)
}
