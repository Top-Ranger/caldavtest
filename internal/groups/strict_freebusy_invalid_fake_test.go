package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

func strictFreeBusyInvalidFakeError(w http.ResponseWriter, status int, precondition, fault string) {
	if fault == "wrong-status" {
		if status == 400 {
			status = 403
		} else {
			status = 400
		}
	}
	local := precondition
	if fault == "wrong-precondition" {
		local = "valid-calendar-data"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if fault == "malformed-error" {
		_, _ = fmt.Fprint(w, `<broken`)
		return
	}
	if fault == "missing-precondition" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	if fault == "wrong-namespace" {
		_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><D:%s/></D:error>`, local)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, local)
}

func (f *strictSchedulingFake) strictFreeBusyInvalidFakeSuccess(w http.ResponseWriter, payload []byte) {
	if f.freeBusyInvalidFault == "control-calendar-leak" && f.freeBusyInvalidPosts == 1 {
		f.objects["/calendars/original/freebusy-control.ics"] = payload
	}
	uid := strictFreeBusyValues(payload, "VFREEBUSY", "UID")
	starts := strictFreeBusyValues(payload, "VFREEBUSY", "DTSTART")
	ends := strictFreeBusyValues(payload, "VFREEBUSY", "DTEND")
	organizers := strictFreeBusyValues(payload, "VFREEBUSY", "ORGANIZER")
	attendees := strictFreeBusyValues(payload, "VFREEBUSY", "ATTENDEE")
	value := func(values []string) string {
		if len(values) == 0 {
			return ""
		}
		return values[0]
	}
	uidValue := value(uid)
	start := value(starts)
	end := value(ends)
	organizer := value(organizers)
	attendee := value(attendees)
	method := "REPLY"
	if f.freeBusyInvalidFault == "wrong-response-method" {
		method = "REQUEST"
	}
	if f.freeBusyInvalidFault == "nonUTC-response" {
		start = "20260202T000000"
	}
	recipient := attendee
	if f.freeBusyInvalidFault == "wrong-recipient" {
		recipient = "mailto:other@example.test"
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:" + method, "BEGIN:VFREEBUSY", "UID:" + uidValue, "DTSTAMP:20260202T000000Z", "DTSTART:" + start, "DTEND:" + end, "ORGANIZER:" + organizer, "ATTENDEE:" + attendee}
	if f.freeBusyInvalidFault == "success-sequence" {
		lines = append(lines, "SEQUENCE:1")
	}
	lines = append(lines, "END:VFREEBUSY", "END:VCALENDAR")
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	if f.freeBusyInvalidNormalize {
		body = strictSchedulingMatrixFakeNormalize([]byte(strings.TrimRight(string(body), "\r\n")))
	}
	if f.freeBusyInvalidFault == "success-schedule-agent" {
		body, _ = strictForceSendSetParameter(body, "ATTENDEE", attendee, "SCHEDULE-AGENT", "SERVER")
	}
	status := 200
	if f.freeBusyInvalidFault == "wrong-success-status" {
		status = 202
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.freeBusyInvalidFault == "malformed-success" {
		_, _ = fmt.Fprint(w, `<broken`)
		return
	}
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>2.0;Success</C:request-status>`, xmlEsc(recipient))
	if f.freeBusyInvalidFault != "missing-calendar-data" {
		_, _ = fmt.Fprintf(w, `<C:calendar-data>%s</C:calendar-data>`, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</C:response></C:schedule-response>`)
}

func (f *strictSchedulingFake) strictFreeBusyInvalidFakePost(w http.ResponseWriter, path string, payload []byte) {
	if path != "/outbox" {
		w.WriteHeader(404)
		return
	}
	f.freeBusyInvalidPosts++
	classified := payload
	if f.freeBusyInvalidNormalize {
		classified = strictSchedulingMatrixFakeNormalize([]byte(strings.TrimRight(string(payload), "\r\n")))
	}
	classification := strictFreeBusyClassify(classified, "mailto:alice@example.test")
	if f.freeBusyInvalidFault == "valid-rejected" && classification.status == 200 {
		classification = strictFreeBusyClassification{status: 400, precondition: "valid-scheduling-message"}
	}
	accept := classification.status == 200
	if f.freeBusyInvalidFault == "accept-all" && !accept {
		accept = true
	}
	if f.freeBusyInvalidFault == "selective-accept" && bytes.Contains(payload, []byte("FREEBUSY:")) {
		accept = true
	}
	if accept {
		f.strictFreeBusyInvalidFakeSuccess(w, payload)
		return
	}
	if f.freeBusyInvalidFault == "state-leak" {
		f.objects["/inbox/freebusy-leak.ics"] = payload
	}
	if f.freeBusyInvalidFault == "calendar-state-leak" {
		f.objects["/calendars/original/freebusy-leak.ics"] = payload
	}
	if f.freeBusyInvalidFault == "recipient-state-leak" {
		f.objects["/inbox-bob/freebusy-leak.ics"] = payload
	}
	strictFreeBusyInvalidFakeError(w, classification.status, classification.precondition, f.freeBusyInvalidFault)
}
