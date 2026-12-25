package groups

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

func strictPrivateCommentClearingEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentOrganizerEnableFake(fake, fault)
	private.clearingMode = true
	private.attendeeInbox = true
	fake.objects["/inbox/unrelated.ics"] = strictPrivateCommentsFakeBaselineMessage()
	return private
}

func (f *strictPrivateCommentsFake) serveClearingAttendeeInbox(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	if f.fault == "attendee-inbox-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "attendee-inbox-malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	strictSchedulingWriteResource(w, path, true, false)
	paths := []string{}
	for candidate := range fake.objects {
		if strictSchedulingImmediate(path, candidate) {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	for _, candidate := range paths {
		strictSchedulingWriteResource(w, candidate, false, false)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictPrivateCommentsFake) processClearingComment(fake *strictSchedulingFake, component string) {
	path := f.organizerPaths[component]
	if path == "" {
		return
	}
	body := fake.objects[path]
	body, _ = strictForceSendSetParameter(body, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", "ACCEPTED")
	if f.fault == "clear-not-updated" {
		fake.objects[path] = body
		return
	}
	previous := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(previous) != 1 {
		return
	}
	previousStamp := strictPrivateCommentOrganizerParameters(previous[0], strictPrivateAttendeeCommentDTSTAMP)
	stamp := time.Now().UTC().Format("20060102T150405Z")
	if f.fault == "clear-stale-dtstamp" && len(previousStamp) == 1 {
		stamp = previousStamp[0].value
	}
	if f.fault == "clear-invalid-dtstamp" {
		stamp = "20260102T000000"
	}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateAttendeeCommentProperty, "remove", "")
	if f.fault == "clear-missing" {
		fake.objects[path] = body
		return
	}
	stampLine := strictPrivateAttendeeCommentDTSTAMP + "=" + stamp
	if f.fault == "clear-quoted-dtstamp" {
		stampLine = strictPrivateAttendeeCommentDTSTAMP + `="` + stamp + `"`
	}
	ref := "mailto:alice@example.test"
	if f.fault == "clear-wrong-ref" {
		ref = "mailto:mallory@example.test"
	}
	refLine := strictPrivateAttendeeCommentRef + `="` + ref + `"`
	if f.fault == "clear-unquoted-ref" {
		refLine = strictPrivateAttendeeCommentRef + "=" + ref
	}
	parameters := []string{}
	if f.fault != "clear-missing-dtstamp" {
		parameters = append(parameters, stampLine)
	}
	if f.fault == "clear-duplicate-dtstamp" {
		parameters = append(parameters, stampLine)
	}
	if f.fault != "clear-missing-ref" {
		parameters = append(parameters, refLine)
	}
	if f.fault == "clear-duplicate-ref" {
		parameters = append(parameters, refLine)
	}
	if f.fault == "clear-keep-optional" {
		for _, parameter := range previous[0].parameters {
			if parameter.name != strictPrivateAttendeeCommentDTSTAMP && parameter.name != strictPrivateAttendeeCommentRef {
				parameters = append(parameters, strictPrivateCommentOrganizerFakeParameter(parameter))
			}
		}
	}
	value := ""
	if f.fault == "clear-not-empty" {
		value = previous[0].value
	}
	line := strictPrivateAttendeeCommentProperty + ";" + strings.Join(parameters, ";") + ":" + value
	body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
	if f.fault == "clear-duplicate" {
		body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
	}
	fake.objects[path] = body
}

func (f *strictPrivateCommentsFake) serveClearingAttendeeClear(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, component string) {
	fake.objects[path] = append([]byte(nil), body...)
	f.organizerOperations[component]++
	f.deliver(fake, body, component)
	f.processClearingComment(fake, component)
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateCommentsFake) deliverAttendeeCancel(fake *strictSchedulingFake, payload []byte, component string) {
	f.attendeeMessages++
	f.counters.messages++
	body := strictPrivateCommentClearingRemoveReferences(payload, component, "mailto:alice@example.test", true)
	if f.fault == "removal-leaks-comment" {
		body = payload
	}
	method := "CANCEL"
	if f.fault == "removal-wrong-method" {
		method = "REQUEST"
	}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	if f.fault == "removal-wrong-uid" {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "UID", "modify", "wrong@caldavtest.invalid")
	}
	if f.fault == "cancel-with-attendee" {
		body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:alice@example.test")
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	path := fmt.Sprintf("/inbox/attendee-cancel-%04d.ics", f.attendeeMessages)
	fake.objects[path] = body
}

func (f *strictPrivateCommentsFake) serveClearingRemoval(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, component string) {
	stored := strictPrivateCommentClearingRemoveReferences(body, component, "mailto:alice@example.test", true)
	if f.fault == "removal-keeps-comment" {
		stored = body
	}
	if f.fault == "removal-keeps-attendee" {
		stored, _ = strictAgentInsertPropertyLine(stored, strictAllowedChangeTarget{component: component}, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:alice@example.test")
	}
	fake.objects[path] = stored
	f.organizerOperations[component]++
	count := 1
	if f.fault == "removal-no-message" {
		count = 0
	} else if f.fault == "removal-extra-message" {
		count = 2
	}
	for i := 0; i < count; i++ {
		f.deliverAttendeeCancel(fake, body, component)
	}
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
