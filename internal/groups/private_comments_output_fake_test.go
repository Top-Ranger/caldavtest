package groups

import (
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/ical"
)

func strictPrivateCommentOutputEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentClearingEnableFake(fake, fault)
	private.outputMode = true
	private.outputGets = map[string]int{}
	return private
}

func strictPrivateCommentOutputFakeLine(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		name, _, _ := strictAllowedChangeLineProperty(line)
		if name == strictPrivateAttendeeCommentProperty {
			return line
		}
	}
	return ""
}

func strictPrivateCommentOutputFakeDuplicateParameter(body []byte, parameter string) []byte {
	lines := ical.Unfold(string(body))
	for index, line := range lines {
		name, _, nameAndParameters := strictAllowedChangeLineProperty(line)
		if name != strictPrivateAttendeeCommentProperty {
			continue
		}
		for _, candidate := range nameAndParameters[1:] {
			candidateName, _, ok := strings.Cut(candidate, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(candidateName), parameter) {
				continue
			}
			lines[index] = strings.Replace(line, candidate, candidate+";"+candidate, 1)
			return []byte(strings.Join(lines, "\r\n"))
		}
	}
	return body
}

func strictPrivateCommentOutputFakeStoredMutation(body []byte, component, fault string) []byte {
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) == 0 {
		return body
	}
	value := properties[0].value
	var updated []byte
	var err error
	switch fault {
	case "output-stored-component-non-utc":
		updated, err = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000")
	case "output-stored-non-utc":
		updated, err = strictForceSendSetParameter(body, strictPrivateAttendeeCommentProperty, value, strictPrivateAttendeeCommentDTSTAMP, "20260102T000000")
	case "output-stored-missing-dtstamp":
		updated, err = strictAllowedChangeRemoveParameter(body, strictPrivateAttendeeCommentProperty, value, strictPrivateAttendeeCommentDTSTAMP)
	case "output-stored-duplicate-dtstamp":
		return strictPrivateCommentOutputFakeDuplicateParameter(body, strictPrivateAttendeeCommentDTSTAMP)
	case "output-stored-missing-ref":
		updated, err = strictAllowedChangeRemoveParameter(body, strictPrivateAttendeeCommentProperty, value, strictPrivateAttendeeCommentRef)
	case "output-stored-wrong-ref":
		updated, err = strictForceSendSetParameter(body, strictPrivateAttendeeCommentProperty, value, strictPrivateAttendeeCommentRef, `"mailto:mallory@example.test"`)
	case "output-stored-unquoted-ref":
		updated, err = strictForceSendSetParameter(body, strictPrivateAttendeeCommentProperty, value, strictPrivateAttendeeCommentRef, "mailto:alice@example.test")
	case "output-stored-duplicate-ref":
		return strictPrivateCommentOutputFakeDuplicateParameter(body, strictPrivateAttendeeCommentRef)
	case "output-stored-duplicate-comment":
		line := strictPrivateCommentOutputFakeLine(body)
		if line != "" {
			updated, err = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
		}
	}
	if err == nil && updated != nil {
		return updated
	}
	return body
}

func strictPrivateCommentOutputFakeReplyComment(fault string, index int) string {
	stamp := "20260102T000000Z"
	if fault == "output-reply-non-utc" {
		stamp = "20260102T000000"
	}
	parameters := strictPrivateAttendeeCommentDTSTAMP + "=" + stamp
	if fault != "output-reply-missing-ref" {
		ref := `"mailto:alice@example.test"`
		if fault == "output-reply-wrong-ref" {
			ref = `"mailto:mallory@example.test"`
		}
		parameters += ";" + strictPrivateAttendeeCommentRef + "=" + ref
	}
	return strictPrivateAttendeeCommentProperty + ";" + parameters + fmt.Sprintf(":Reply output comment %d", index)
}

func (f *strictPrivateCommentsFake) deliverOutputReply(fake *strictSchedulingFake, payload []byte, component string) {
	body, _ := strictAllowedChangeEditProperty(payload, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REPLY")
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000Z")
	if component == "VTODO" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "REQUEST-STATUS", "add", "2.0;Success")
	}
	if f.fault == "output-valid-comment-in-reply" || strings.HasPrefix(f.fault, "output-reply-") {
		count := 1
		if f.fault == "output-reply-duplicate-comment" {
			count = 2
		}
		for index := 0; index < count; index++ {
			body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentOutputFakeReplyComment(f.fault, index+1))
		}
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	f.messages++
	f.counters.messages++
	path := fmt.Sprintf("/inbox-bob/private-comment-%04d.ics", f.messages)
	fake.objects[path] = body
}

func (f *strictPrivateCommentsFake) serveOutputAttendeeComment(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, component string) {
	fake.objects[path] = append([]byte(nil), body...)
	f.organizerOperations[component]++
	operation := f.organizerOperations[component]
	f.processOrganizerComment(fake, body, component, operation)
	if strings.HasPrefix(f.fault, "output-stored-") {
		organizerPath := f.organizerPaths[component]
		fake.objects[organizerPath] = strictPrivateCommentOutputFakeStoredMutation(fake.objects[organizerPath], component, f.fault)
	}
	f.deliverOutputReply(fake, body, component)
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateCommentsFake) deliverOutputAttendeeRequest(fake *strictSchedulingFake, payload []byte, component string) {
	body := append([]byte(nil), payload...)
	if f.fault != "output-attendee-request-leak" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateAttendeeCommentProperty, "remove", "")
	}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REQUEST")
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000Z")
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	f.attendeeMessages++
	f.counters.messages++
	path := fmt.Sprintf("/inbox/attendee-request-%04d.ics", f.attendeeMessages)
	fake.objects[path] = body
}

func (f *strictPrivateCommentsFake) serveOutputOrganizerUpdate(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, component string) {
	fake.objects[path] = append([]byte(nil), body...)
	f.organizerOperations[component]++
	if f.fault == "output-organizer-update-changes-comment" {
		fake.objects[path], _ = strictAllowedChangeEditProperty(fake.objects[path], strictAllowedChangeTarget{component: component}, strictPrivateAttendeeCommentProperty, "modify", "Changed during organizer update")
	}
	f.deliverOutputAttendeeRequest(fake, fake.objects[path], component)
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
