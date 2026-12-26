package groups

import (
	"fmt"
	"net/http"
	"strings"
)

func strictPrivateCommentForgeryEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentClearingEnableFake(fake, fault)
	private.forgeryMode = true
	return private
}

func strictPrivateCommentForgeryFakeKind(path string, body []byte, user, component string) string {
	if user == "alice" {
		return "duplicate-private"
	}
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) > 1 || strings.HasSuffix(path, "/duplicate-attendee.ics") {
		return "duplicate-attendee"
	}
	if len(properties) == 1 {
		property := properties[0]
		if property.value == "Client-forged changed value" {
			return "change-value"
		}
		for _, ref := range strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef) {
			if ref.value == "mailto:mallory@example.test" {
				return "change-ref"
			}
		}
		for _, stamp := range strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP) {
			if stamp.value == "20000101T000000Z" {
				return "change-dtstamp"
			}
		}
	}
	return "change"
}

func (f *strictPrivateCommentsFake) deliverForgery(fake *strictSchedulingFake, payload []byte, component string) {
	f.messages++
	f.counters.messages++
	body, _ := strictAllowedChangeEditProperty(payload, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REPLY")
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000Z")
	if component == "VTODO" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "REQUEST-STATUS", "add", "2.0;Success")
	}
	path := fmt.Sprintf("/inbox-bob/private-comment-%04d.ics", f.messages)
	fake.objects[path] = body
}

func strictPrivateCommentForgeryWriteError(w http.ResponseWriter, status int, space, local, fault string) {
	prefix := "CS"
	if space == caldavNamespace {
		prefix = "C"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if fault == "forgery-malformed-error" {
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	root := "error"
	if fault == "forgery-wrong-root" {
		root = "not-error"
	}
	_, _ = fmt.Fprintf(w, `<D:%s xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="http://calendarserver.org/ns/">`, root)
	if fault == "forgery-nested-error" {
		_, _ = fmt.Fprint(w, `<D:wrapper>`)
	}
	_, _ = fmt.Fprintf(w, `<%s:%s/>`, prefix, local)
	if fault == "forgery-nested-error" {
		_, _ = fmt.Fprint(w, `</D:wrapper>`)
	}
	_, _ = fmt.Fprintf(w, `</D:%s>`, root)
}

func (f *strictPrivateCommentsFake) serveForgeryPut(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, user, component string) {
	kind := strictPrivateCommentForgeryFakeKind(path, body, user, component)
	change := strings.HasPrefix(kind, "change-")
	if f.fault == "forgery-accepted" || f.fault == "forgery-change-accepted" && change || f.fault == "forgery-duplicate-accepted" && kind == "duplicate-attendee" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if f.fault == "forgery-duplicate-state" && kind == "duplicate-private" && strings.HasSuffix(path, "/baseline.ics") || f.fault == "forgery-create-residual" && kind == "duplicate-private" && strings.HasSuffix(path, "/duplicate-private.ics") || f.fault == "forgery-attendee-create-residual" && kind == "duplicate-attendee" && strings.HasSuffix(path, "/duplicate-attendee.ics") || f.fault == "forgery-change-state" && kind == "change-value" {
		fake.objects[path] = append([]byte(nil), body...)
	}
	if f.fault == "forgery-duplicate-reply" && kind == "duplicate-private" && strings.HasSuffix(path, "/baseline.ics") || f.fault == "forgery-attendee-reply" && kind == "duplicate-attendee" && strings.HasSuffix(path, "/organizer.ics") || f.fault == "forgery-change-reply" && kind == "change-value" {
		f.deliverForgery(fake, body, component)
	}
	status := http.StatusForbidden
	if f.fault == "alternate-status" {
		status = http.StatusConflict
	}
	space := caldavNamespace
	local := "valid-calendar-data"
	if change {
		space = calendarserverNS
		local = "valid-attendee-comment-change"
	} else if f.fault == "forgery-alternate-duplicate-error" {
		space = calendarserverNS
		local = "no-duplicate-private-comments"
	}
	if f.fault == "forgery-change-wrong-precondition" && change {
		space = calendarserverNS
		local = "wrong-precondition"
	}
	strictPrivateCommentForgeryWriteError(w, status, space, local, f.fault)
}
