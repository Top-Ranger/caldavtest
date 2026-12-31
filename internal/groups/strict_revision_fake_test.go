package groups

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/ical"
)

func (f *strictSchedulingFake) strictRevisionFakeNormalize(body []byte) []byte {
	if f.revisionNormalize {
		trimmed := strings.TrimRight(string(body), "\r\n")
		return strictSchedulingMatrixFakeNormalize([]byte(trimmed))
	}
	return body
}

func strictRevisionFakeLines(body []byte) []string {
	lines := ical.Unfold(string(body))
	if len(lines) != 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func strictRevisionFakeEdit(body []byte, target strictAllowedChangeTarget, name, operation, value string) []byte {
	updated, err := strictAllowedChangeEditProperty(body, target, name, operation, value)
	if err != nil {
		return body
	}
	return updated
}

func (f *strictSchedulingFake) strictRevisionFakeMessage(payload []byte, method string) []byte {
	body := payload
	if f.revisionFault != "preserve-agent" {
		body, _ = strictForceSendRewrite(body, true)
	}
	generatedMethod := method
	if f.revisionFault == "wrong-method" {
		if method == "CANCEL" {
			generatedMethod = "REQUEST"
		} else {
			generatedMethod = "CANCEL"
		}
	}
	body = strictRevisionFakeEdit(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", generatedMethod)
	components, err := strictRevisionReadComponents(body)
	if err == nil {
		for key, component := range components {
			target := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: key.recurrenceID}
			if f.revisionFault != "echo-dtstamp" {
				stamp := time.Now().UTC()
				if f.revisionFault == "old-dtstamp" {
					stamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				}
				body = strictRevisionFakeEdit(body, target, "DTSTAMP", "modify", stamp.Format("20060102T150405Z"))
			}
			if method == "CANCEL" {
				if f.revisionFault != "cancel-sequence" {
					body = strictRevisionFakeEdit(body, target, "SEQUENCE", "modify", fmt.Sprintf("%d", component.sequence+1))
				}
				body = strictRevisionFakeEdit(body, target, "STATUS", "add", "CANCELLED")
			} else if f.revisionFault == "wrong-sequence" && key.recurrenceID != "" {
				body = strictRevisionFakeEdit(body, target, "SEQUENCE", "modify", fmt.Sprintf("%d", component.sequence+10))
			}
			if f.revisionFault == "missing-dtstamp" && key.recurrenceID != "" {
				body = strictRevisionFakeEdit(body, target, "DTSTAMP", "remove", "")
			}
			if f.revisionFault == "wrong-uid" && key.recurrenceID != "" {
				body = strictRevisionFakeEdit(body, target, "UID", "modify", "wrong-revision@caldavtest.local")
			}
		}
	}
	if f.revisionFault == "missing-override" {
		body = strictRevisionFakeEdit(body, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SUMMARY", "modify", "Revision baseline")
		lines := ical.Unfold(string(body))
		frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"})
		if found {
			updated := append([]string{}, lines[:frame.start]...)
			updated = append(updated, lines[frame.end+1:]...)
			body = []byte(strings.Join(updated, "\r\n") + "\r\n")
		}
	}
	return f.strictRevisionFakeNormalize(body)
}

func strictRevisionFakeCancelWins(stored, incoming []byte, fault string) bool {
	storedComponents, err := strictRevisionReadComponents(stored)
	if err != nil || len(storedComponents) == 0 {
		return false
	}
	incomingComponents, err := strictRevisionReadComponents(incoming)
	if err != nil || len(incomingComponents) != len(storedComponents) {
		return false
	}
	for key, storedComponent := range storedComponents {
		incomingComponent, exists := incomingComponents[key]
		if !exists {
			return false
		}
		comparison, err := strictRevisionCompare(incomingComponent, storedComponent)
		if err != nil {
			return false
		}
		if fault == "accept-lower" && comparison < 0 {
			comparison = 1
		}
		if fault == "accept-equal-stale" && comparison < 0 && incomingComponent.sequence == storedComponent.sequence {
			comparison = 1
		}
		if comparison <= 0 {
			return false
		}
	}
	return true
}

func strictRevisionFakeMerge(stored, incoming []byte, fault string) []byte {
	storedComponents, err := strictRevisionReadComponents(stored)
	if err != nil {
		return stored
	}
	incomingComponents, err := strictRevisionReadComponents(incoming)
	if err != nil {
		return stored
	}
	storedLines := strictRevisionFakeLines(stored)
	incomingLines := strictRevisionFakeLines(incoming)
	type replacement struct {
		start int
		end   int
		lines []string
	}
	var replacements []replacement
	for key, incomingComponent := range incomingComponents {
		storedComponent, exists := storedComponents[key]
		if !exists {
			continue
		}
		comparison, err := strictRevisionCompare(incomingComponent, storedComponent)
		if err != nil {
			continue
		}
		if fault == "accept-lower" && comparison < 0 {
			comparison = 1
		}
		if fault == "accept-equal-stale" && comparison < 0 && incomingComponent.sequence == storedComponent.sequence {
			comparison = 1
		}
		if comparison <= 0 {
			continue
		}
		target := strictAllowedChangeTarget{component: "VEVENT", recurrenceID: key.recurrenceID}
		storedFrame, storedFound := strictAllowedChangeFindFrame(storedLines, target)
		incomingFrame, incomingFound := strictAllowedChangeFindFrame(incomingLines, target)
		if !storedFound || !incomingFound {
			continue
		}
		replacements = append(replacements, replacement{start: storedFrame.start, end: storedFrame.end, lines: append([]string{}, incomingLines[incomingFrame.start:incomingFrame.end+1]...)})
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start > replacements[j].start })
	if len(replacements) == 0 {
		return stored
	}
	lines := append([]string{}, storedLines...)
	for _, replacement := range replacements {
		updated := append([]string{}, lines[:replacement.start]...)
		updated = append(updated, replacement.lines...)
		updated = append(updated, lines[replacement.end+1:]...)
		lines = updated
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func (f *strictSchedulingFake) strictRevisionFakeStoreDelivery(path string, body []byte) {
	if f.revisionFault == "stored-dtstamp" {
		body = strictRevisionFakeEdit(body, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "DTSTAMP", "modify", "20260101T000000Z")
	}
	f.objects[path] = body
	if f.revisionFault == "extra-delivery" {
		slash := strings.LastIndex(path, "/")
		f.objects[path[:slash+1]+"revision-extra.ics"] = body
	}
}

func (f *strictSchedulingFake) strictRevisionFakeDeliver(payload []byte, method string) {
	message := f.strictRevisionFakeMessage(payload, method)
	if f.revisionFault == "mutate-inbox" {
		for path, body := range f.objects {
			if strings.HasPrefix(path, "/inbox/revision-") {
				f.objects[path] = strictRevisionFakeEdit(body, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SUMMARY", "modify", "Mutated inbox")
			}
		}
	}
	if f.revisionFault != "missing-inbox" && f.revisionFault != "suppress-delivery" {
		f.revisionMessages++
		inboxPath := fmt.Sprintf("/inbox/revision-%04d.ics", f.revisionMessages)
		f.objects[inboxPath] = message
		if f.revisionFault == "extra-inbox" {
			f.revisionMessages++
			f.objects[fmt.Sprintf("/inbox/revision-%04d.ics", f.revisionMessages)] = message
		}
	}
	if f.revisionFault == "suppress-delivery" {
		return
	}
	deliverySource := message
	if method != "CANCEL" {
		deliverySource, _ = strictForceSendRewrite(payload, true)
	}
	delivery := strictRevisionFakeEdit(deliverySource, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "remove", "")
	if f.revisionFault == "stored-method" {
		delivery = strictRevisionFakeEdit(delivery, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	}
	if f.revisionFault == "wrong-summary" && strings.Contains(string(payload), "SUMMARY:Revision higher") {
		delivery = strictRevisionFakeEdit(delivery, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SUMMARY", "modify", "Fault summary")
	}
	if f.revisionFault == "cross-update" && strings.Contains(string(payload), "SUMMARY:Revision higher") {
		delivery = strictRevisionFakeEdit(delivery, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Revision higher")
	}
	delivery = f.strictRevisionFakeNormalize(delivery)
	target := "/calendars/original"
	if f.state.Present && f.state.Href != "" {
		target = strictDefaultCalendarHref(f.state.Href)
	}
	deliveryPath := strictSchedulingMatrixFakeDeliveryPath(target, payload)
	existing := f.objects[deliveryPath]
	if existing == nil {
		if f.revisionFault != "missing-delivery" {
			f.strictRevisionFakeStoreDelivery(deliveryPath, delivery)
		}
		return
	}
	if method == "CANCEL" {
		if f.revisionFault != "ignore-cancel" && strictRevisionFakeCancelWins(existing, delivery, f.revisionFault) {
			f.strictRevisionFakeStoreDelivery(deliveryPath, f.strictRevisionFakeNormalize(strictRevisionFakeMerge(existing, delivery, f.revisionFault)))
		}
		return
	}
	if f.revisionFault == "missing-update" {
		return
	}
	f.strictRevisionFakeStoreDelivery(deliveryPath, f.strictRevisionFakeNormalize(strictRevisionFakeMerge(existing, delivery, f.revisionFault)))
}

func (f *strictSchedulingFake) strictRevisionFakePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	username, _, _ := r.BasicAuth()
	_, exists := f.objects[path]
	if username == "bob" && strings.HasPrefix(path, "/calendars/bob/") {
		f.revisionOrganizerPuts++
		if f.revisionFault == "reject-valid" && f.revisionOrganizerPuts == 2 {
			w.WriteHeader(403)
			return
		}
		stored := payload
		if f.revisionFault != "source-method" {
			stored, _ = strictForceSendSetParameter(stored, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "2.0")
		} else {
			stored = strictRevisionFakeEdit(stored, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REQUEST")
		}
		f.objects[path] = f.strictRevisionFakeNormalize(stored)
		f.strictRevisionFakeDeliver(payload, "REQUEST")
		if f.revisionFault == "wrong-status" && !exists {
			w.WriteHeader(200)
			return
		}
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
		return
	}
	if username == "alice" && strings.HasPrefix(path, "/calendars/") {
		f.revisionAttendeePuts++
		stored := payload
		if f.revisionFault == "attendee-summary" {
			stored = strictRevisionFakeEdit(stored, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: "20260203T090000Z"}, "SUMMARY", "modify", "Attendee fault")
		}
		f.objects[path] = f.strictRevisionFakeNormalize(stored)
		if f.revisionFault == "attendee-source-update" {
			uid := strictSchedulingMatrixFakeUID(payload)
			for candidate, body := range f.objects {
				if strings.HasPrefix(candidate, "/calendars/bob/") && strictSchedulingMatrixFakeUID(body) == uid {
					f.objects[candidate] = strictRevisionFakeEdit(body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Source fault")
				}
			}
		}
		if f.revisionFault == "attendee-reply" {
			f.revisionMessages++
			f.objects["/inbox-bob/revision-reply.ics"] = f.strictRevisionFakeMessage(payload, "REPLY")
		}
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
		return
	}
	w.WriteHeader(405)
}

func (f *strictSchedulingFake) strictRevisionFakeDelete(w http.ResponseWriter, r *http.Request, path string) {
	if f.calendars[path] {
		delete(f.calendars, path)
		delete(f.matrixComponents, path)
		prefix := path + "/"
		for candidate := range f.calendars {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.calendars, candidate)
			}
		}
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		w.WriteHeader(204)
		return
	}
	payload := f.objects[path]
	if payload != nil && !strings.HasPrefix(path, "/inbox") {
		username, _, _ := r.BasicAuth()
		if username == "bob" && strings.HasPrefix(path, "/calendars/bob/") {
			f.revisionOrganizerDeletes++
			f.strictRevisionFakeDeliver(payload, "CANCEL")
		}
	}
	delete(f.objects, path)
	w.WriteHeader(204)
}
