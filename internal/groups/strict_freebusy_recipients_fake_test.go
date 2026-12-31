package groups

import (
	"fmt"
	"net/http"
	"strings"
)

type strictFreeBusyRecipientFakeResponse struct {
	href    string
	status  string
	data    []byte
	hasData bool
}

func (f *strictSchedulingFake) strictFreeBusyRecipientFakeReply(payload []byte, attendee string) []byte {
	value := func(name string) string {
		values := strictFreeBusyValues(payload, "VFREEBUSY", name)
		if len(values) == 0 {
			return ""
		}
		return values[0]
	}
	uid := value("UID")
	if f.freeBusyRecipientFault == "known-wrong-uid" && f.freeBusyRecipientPosts == 3 {
		uid = "wrong-recipient@caldavtest.local"
	}
	method := "REPLY"
	if f.freeBusyRecipientFault == "known-wrong-method" && f.freeBusyRecipientPosts == 3 {
		method = "REQUEST"
	}
	if f.freeBusyRecipientFault == "known-wrong-attendee" && f.freeBusyRecipientPosts == 3 {
		attendee = strictFreeBusyUnknownRecipient
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:" + method, "BEGIN:VFREEBUSY", "UID:" + uid, "DTSTAMP:20260202T000000Z", "DTSTART:" + value("DTSTART"), "DTEND:" + value("DTEND"), "ORGANIZER:" + value("ORGANIZER"), "ATTENDEE:" + attendee, "END:VFREEBUSY", "END:VCALENDAR"}
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	if f.freeBusyRecipientNormalize {
		body = strictSchedulingMatrixFakeNormalize([]byte(strings.TrimRight(string(body), "\r\n")))
	}
	return body
}

func (f *strictSchedulingFake) strictFreeBusyRecipientFakePost(w http.ResponseWriter, path string, payload []byte) {
	if path != "/outbox" {
		w.WriteHeader(404)
		return
	}
	f.freeBusyRecipientPosts++
	if f.freeBusyRecipientFault == "control-rejected" && f.freeBusyRecipientPosts == 1 {
		strictFreeBusyInvalidFakeError(w, 400, "valid-scheduling-message", "")
		return
	}
	if f.freeBusyRecipientFault == "unknown-top-level" && f.freeBusyRecipientPosts == 2 {
		strictFreeBusyInvalidFakeError(w, 400, "valid-scheduling-message", "")
		return
	}
	if f.freeBusyRecipientFault == "unknown-malformed" && f.freeBusyRecipientPosts == 2 {
		w.WriteHeader(200)
		_, _ = fmt.Fprint(w, `<broken`)
		return
	}
	if f.freeBusyRecipientFault == "unknown-root" && f.freeBusyRecipientPosts == 2 {
		w.WriteHeader(200)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
		return
	}
	attendees := strictFreeBusyValues(payload, "VFREEBUSY", "ATTENDEE")
	responses := []strictFreeBusyRecipientFakeResponse{}
	for _, attendee := range attendees {
		if attendee == "mailto:bob@example.test" {
			response := strictFreeBusyRecipientFakeResponse{href: attendee, status: "2.0;Success", data: f.strictFreeBusyRecipientFakeReply(payload, attendee), hasData: true}
			if f.freeBusyRecipientFault == "known-failure" && f.freeBusyRecipientPosts == 3 {
				response.status = "3.8;Insufficient privilege"
				response.hasData = false
				response.data = nil
			}
			if f.freeBusyRecipientFault == "known-missing-data" && f.freeBusyRecipientPosts == 3 {
				response.hasData = false
				response.data = nil
			}
			responses = append(responses, response)
			continue
		}
		response := strictFreeBusyRecipientFakeResponse{href: attendee, status: "3.7;Invalid calendar user"}
		switch f.freeBusyRecipientFault {
		case "unknown-3.8":
			response.status = "3.8;Insufficient privilege"
		case "unknown-success":
			response.status = "2.0;Success"
			response.data = f.strictFreeBusyRecipientFakeReply(payload, attendee)
			response.hasData = true
		case "unknown-data":
			response.data = f.strictFreeBusyRecipientFakeReply(payload, attendee)
			response.hasData = true
		case "unknown-invalid-status":
			response.status = "invalid"
		case "mixed-unknown-3.8":
			if f.freeBusyRecipientPosts == 3 {
				response.status = "3.8;Insufficient privilege"
			}
		case "mixed-unknown-data":
			if f.freeBusyRecipientPosts == 3 {
				response.data = f.strictFreeBusyRecipientFakeReply(payload, attendee)
				response.hasData = true
			}
		}
		if f.freeBusyRecipientFault == "unknown-state-leak" && f.freeBusyRecipientPosts == 2 {
			f.objects["/inbox/recipient-unknown.ics"] = payload
		}
		if f.freeBusyRecipientFault == "missing-unknown" && f.freeBusyRecipientPosts == 3 {
			continue
		}
		responses = append(responses, response)
		if f.freeBusyRecipientFault == "duplicate-unknown" && f.freeBusyRecipientPosts == 3 {
			responses = append(responses, response)
		}
	}
	if f.freeBusyRecipientFault == "extra-response" && f.freeBusyRecipientPosts == 3 {
		responses = append(responses, strictFreeBusyRecipientFakeResponse{href: "mailto:extra@example.invalid", status: "3.7;Invalid calendar user"})
	}
	if f.freeBusyRecipientFault == "mixed-calendar-leak" && f.freeBusyRecipientPosts == 3 {
		f.objects["/calendars/original/recipient-mixed.ics"] = payload
	}
	if f.freeBusyRecipientNormalize {
		for i, j := 0, len(responses)-1; i < j; i, j = i+1, j-1 {
			responses[i], responses[j] = responses[j], responses[i]
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(200)
	_, _ = fmt.Fprint(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, response := range responses {
		href := response.href
		if f.freeBusyRecipientNormalize {
			href = "  " + href + "  "
		}
		_, _ = fmt.Fprintf(w, `<C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>%s</C:request-status>`, xmlEsc(href), xmlEsc(response.status))
		if response.hasData {
			_, _ = fmt.Fprintf(w, `<C:calendar-data>%s</C:calendar-data>`, xmlEsc(string(response.data)))
		}
		_, _ = fmt.Fprint(w, `</C:response>`)
	}
	_, _ = fmt.Fprint(w, `</C:schedule-response>`)
}
