package groups

import (
	"fmt"
	"net/http"
	"time"
)

func strictPrivateCommentNoNoEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentClearingEnableFake(fake, fault)
	private.noNoMode = true
	return private
}

func (f *strictPrivateCommentsFake) replyNoNo(payload []byte, component string) []byte {
	method := "REPLY"
	if f.fault == "no-no-wrong-method" {
		method = "REQUEST"
	}
	body, _ := strictAllowedChangeEditProperty(payload, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000Z")
	if component == "VTODO" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "REQUEST-STATUS", "add", "2.0;Success")
	}
	if f.fault == "no-no-comment-in-reply" {
		body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentProperty+";LANGUAGE=en;X-FIXTURE=no-no:unexpected")
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	return body
}

func (f *strictPrivateCommentsFake) deliverNoNo(fake *strictSchedulingFake, payload []byte, component string) {
	f.messages++
	f.counters.messages++
	path := fmt.Sprintf("/inbox-bob/private-comment-%04d.ics", f.messages)
	fake.objects[path] = f.replyNoNo(payload, component)
}

func (f *strictPrivateCommentsFake) serveNoNoAttendee(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, component string) {
	fake.objects[path] = append([]byte(nil), body...)
	f.organizerOperations[component]++
	partstat := strictAgentFakeAttendeePartstat(body)
	count := 1
	if f.fault == "no-normal-reply" {
		count = 0
	} else if f.fault == "no-no-extra-reply" && partstat == "DECLINED" {
		count = 2
	}
	for i := 0; i < count; i++ {
		f.deliverNoNo(fake, body, component)
	}
	organizerPath := f.organizerPaths[component]
	organizerBody := fake.objects[organizerPath]
	organizerBody, _ = strictForceSendSetParameter(organizerBody, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", partstat)
	if f.fault == "no-no-creates-comment" {
		line := strictPrivateAttendeeCommentProperty + ";" + strictPrivateAttendeeCommentDTSTAMP + "=" + time.Now().UTC().Format("20060102T150405Z") + ";" + strictPrivateAttendeeCommentRef + `="mailto:alice@example.test":unexpected`
		organizerBody, _ = strictAgentInsertPropertyLine(organizerBody, strictAllowedChangeTarget{component: component}, line)
	}
	fake.objects[organizerPath] = organizerBody
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
