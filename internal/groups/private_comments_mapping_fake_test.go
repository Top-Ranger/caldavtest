package groups

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"caldavtest/internal/ical"
)

func strictPrivateCommentMappingEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentOrganizerEnableFake(fake, fault)
	private.mappingMode = true
	private.thirdUser = true
	private.client3 = true
	private.thirdAddress = true
	private.thirdHome = true
	private.mappingPaths = map[string]string{}
	fake.calendars["/calendars-charlie/original"] = true
	fake.objects["/calendars-charlie/original/keep.ics"] = []byte("baseline")
	return private
}

func (f *strictPrivateCommentsFake) serveMappingPrincipal(w http.ResponseWriter, path string, body []byte) {
	href := "/principals/charlie/"
	if path == "" || path == "/" {
		href = "/"
	}
	property := `<D:current-user-principal xmlns:D="DAV:"><D:href>/principals/charlie/</D:href></D:current-user-principal>`
	text := string(body)
	if strings.Contains(text, "calendar-user-address-set") {
		property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:charlie@example.test</D:href></C:calendar-user-address-set>`
		if !f.thirdAddress {
			property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	if strings.Contains(text, "calendar-home-set") {
		property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/calendars-charlie/</D:href></C:calendar-home-set>`
		if !f.thirdHome {
			property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, href, property)
}

func (f *strictPrivateCommentsFake) serveMappingPropfind(w http.ResponseWriter, fake *strictSchedulingFake, r *http.Request, path string, body []byte, user string) {
	f.counters.propfinds++
	if user == "charlie" && (path == "" || path == "/" || path == "/principals/charlie") {
		f.serveMappingPrincipal(w, path, body)
		return
	}
	if user == "bob" && (path == "" || path == "/principals/bob") {
		f.servePrincipal(w, path, body)
		return
	}
	if path == "/inbox-bob" && r.Header.Get("Depth") == "1" {
		f.serveInbox(w, fake, path)
		return
	}
	if (path == "/calendars" || path == "/calendars-bob" || path == "/calendars-charlie") && r.Header.Get("Depth") == "1" {
		if f.fault == "home-refused" && path == "/calendars-bob" || f.fault == "third-home-refused" && path == "/calendars-charlie" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.serveOrganizerCollection(w, fake, path)
		return
	}
	if strings.Contains(string(body), "supported-calendar-component-set") {
		if !fake.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.serveComponents(w, fake, path)
		return
	}
	if path == "/calendars" || path == "/calendars-bob" || path == "/calendars-charlie" || path == "/inbox-bob" || fake.calendars[path] || fake.objects[path] != nil {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		collection := fake.calendars[path] || path == "/calendars" || path == "/calendars-bob" || path == "/calendars-charlie" || path == "/inbox-bob"
		strictSchedulingWriteResource(w, path, collection, fake.calendars[path])
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateCommentsFake) serveMappingGet(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	f.counters.gets++
	body, ok := fake.objects[path]
	if !ok || f.fault == "mapping-organizer-missing" && f.mappingPaths["VEVENT"] == path || f.fault == "mapping-organizer-missing" && f.mappingPaths["VTODO"] == path {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func strictPrivateCommentMappingFakeCommentLine(body []byte, target strictPrivateCommentMappingTarget) string {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID})
	if !found {
		return ""
	}
	depth := 0
	for index := frame.start + 1; index < frame.end; index++ {
		trimmed := strings.TrimSpace(lines[index])
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		name, _, _ := strictAllowedChangeLineProperty(lines[index])
		if name == strictPrivateCommentProperty {
			return lines[index]
		}
	}
	return ""
}

func (f *strictPrivateCommentsFake) mappingReply(payload []byte, component string) []byte {
	body, _ := strictAllowedChangeEditProperty(payload, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REPLY")
	for _, target := range strictPrivateCommentMappingTargets(component, true) {
		if strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: component, recurrenceID: target.recurrenceID}) != 1 {
			continue
		}
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component, recurrenceID: target.recurrenceID}, "DTSTAMP", "modify", "20260102T000000Z")
		if component == "VTODO" {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component, recurrenceID: target.recurrenceID}, "REQUEST-STATUS", "add", "2.0;Success")
		}
	}
	if f.fault == "mapping-reply-cross" {
		source := strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideTwo)
		line := strictPrivateCommentMappingFakeCommentLine(body, source)
		if line != "" {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component, recurrenceID: source.recurrenceID}, strictPrivateCommentProperty, "remove", "")
			body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
		}
	}
	if f.fault == "mapping-reply-missing-comment" {
		target := strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideOne)
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component, recurrenceID: target.recurrenceID}, strictPrivateCommentProperty, "remove", "")
	}
	if f.fault == "mapping-reply-wrong-attendee" {
		target := strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideOne)
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component, recurrenceID: target.recurrenceID}, "ATTENDEE", "modify", "mailto:mallory@example.test")
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	return body
}

func (f *strictPrivateCommentsFake) deliverMapping(fake *strictSchedulingFake, payload []byte, component string) {
	f.messages++
	f.counters.messages++
	path := fmt.Sprintf("/inbox-bob/private-comment-%04d.ics", f.messages)
	fake.objects[path] = f.mappingReply(payload, component)
}

func strictPrivateCommentMappingFakeAttendeeLine(source strictPrivateCommentOrganizerProperty, respondent, fault string) string {
	ref := respondent
	if fault == "mapping-attendee-cross" && respondent == "mailto:charlie@example.test" {
		ref = "mailto:alice@example.test"
	}
	value := source.value
	if fault == "mapping-stored-wrong-value" {
		value = "wrong mapped comment"
	}
	return strictPrivateAttendeeCommentProperty + ";" + strictPrivateAttendeeCommentDTSTAMP + "=20260102T030405Z;" + strictPrivateAttendeeCommentRef + `="` + ref + `":` + value
}

func (f *strictPrivateCommentsFake) mappingCreateOverride(body, payload []byte, target strictPrivateCommentMappingTarget, other string, preserveAttendee bool) []byte {
	component, err := strictAllowedChangeComponentBody(payload, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID})
	if err != nil {
		return body
	}
	component, _ = strictAllowedChangeEditProperty(component, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}, strictPrivateCommentProperty, "remove", "")
	if preserveAttendee {
		component, _ = strictAgentInsertPropertyLine(component, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}, "ATTENDEE;PARTSTAT=NEEDS-ACTION;RSVP=FALSE:"+other)
	}
	body, _ = strictAllowedChangeInsertComponent(body, strictAllowedChangeTarget{component: "VCALENDAR"}, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}, ical.Unfold(string(component)))
	return body
}

func (f *strictPrivateCommentsFake) processMapping(fake *strictSchedulingFake, payload []byte, component, respondent, other string) {
	if f.fault == "mapping-stored-missing" {
		return
	}
	path := f.mappingPaths[component]
	if path == "" {
		return
	}
	body := fake.objects[path]
	for _, sourceTarget := range strictPrivateCommentMappingTargets(component, true) {
		sources := strictPrivateCommentMappingProperties(payload, sourceTarget, strictPrivateCommentProperty)
		if len(sources) != 1 {
			continue
		}
		target := sourceTarget
		if f.fault == "mapping-master-cross" && sourceTarget.name == "override-one" {
			target = strictPrivateCommentMappingTargetFor(component, "")
		}
		if f.fault == "mapping-override-cross" && sourceTarget.name == "master" {
			target = strictPrivateCommentMappingTargetFor(component, strictPrivateCommentMappingOverrideOne)
		}
		if strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}) == 0 {
			if f.fault == "mapping-override-missing" && sourceTarget.recurrenceID == strictPrivateCommentMappingOverrideTwo {
				continue
			}
			body = f.mappingCreateOverride(body, payload, target, other, f.fault != "mapping-override-attendee")
		}
		line := strictPrivateCommentMappingFakeAttendeeLine(sources[0], respondent, f.fault)
		body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}, line)
		if f.fault == "mapping-stored-duplicate" && sourceTarget.name == "override-one" {
			body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: target.component, recurrenceID: target.recurrenceID}, line)
		}
	}
	fake.objects[path] = body
	if f.fault == "mapping-component-cross" {
		otherComponent := "VTODO"
		if component == "VTODO" {
			otherComponent = "VEVENT"
		}
		otherPath := f.mappingPaths[otherComponent]
		if otherPath != "" {
			sourceTarget := strictPrivateCommentMappingTargetFor(component, "")
			sources := strictPrivateCommentMappingProperties(payload, sourceTarget, strictPrivateCommentProperty)
			if len(sources) == 1 {
				line := strictPrivateCommentMappingFakeAttendeeLine(sources[0], respondent, "default")
				otherBody, _ := strictAgentInsertPropertyLine(fake.objects[otherPath], strictAllowedChangeTarget{component: otherComponent}, line)
				fake.objects[otherPath] = otherBody
			}
		}
	}
}

func (f *strictPrivateCommentsFake) serveMappingPut(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, user string) {
	f.counters.puts++
	component := strictPrivateCommentsFakeComponent(body)
	if component == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, exists := fake.objects[path]
	if !exists {
		if f.fault == "organizer-baseline-refused" && user == "bob" || f.fault == "baseline-refused" && user != "bob" || f.fault == "third-baseline-refused" && user == "charlie" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fake.objects[path] = append([]byte(nil), body...)
		if user == "bob" {
			f.mappingPaths[component] = path
		} else if f.initialReply {
			f.deliverMapping(fake, body, component)
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	if user == "bob" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	comments := strictICalProperties(body, strictPrivateCommentProperty)
	if len(comments) != 3 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fake.objects[path] = append([]byte(nil), body...)
	respondent := "mailto:alice@example.test"
	other := "mailto:charlie@example.test"
	if user == "charlie" {
		respondent, other = other, respondent
	}
	count := 1
	if f.fault == "missing-reply" {
		count = 0
	} else if f.fault == "extra-reply" {
		count = 2
	}
	for index := 0; index < count; index++ {
		f.deliverMapping(fake, body, component)
	}
	f.processMapping(fake, body, component, respondent, other)
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateCommentsFake) serveMappingDelete(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	f.counters.deletes++
	if f.fault == "cleanup-refused" && fake.calendars[path] && strings.Contains(path, "strict-private-comments-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fake.objects[path] != nil {
		if f.fault != "cleanup-hidden-residual" || !strings.HasSuffix(path, ".ics") || strings.HasPrefix(path, "/inbox-bob/") {
			delete(fake.objects, path)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if fake.calendars[path] {
		delete(fake.calendars, path)
		delete(fake.matrixComponents, path)
		prefix := path + "/"
		for candidate := range fake.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(fake.objects, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateCommentsFake) serveMappingHTTP(fake *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) {
	user, _, _ := r.BasicAuth()
	switch r.Method {
	case "OPTIONS":
		f.serveOptions(w, path)
	case "MKCALENDAR":
		body, _ := io.ReadAll(r.Body)
		f.counters.mkcalendars++
		if f.fault == "calendar-refused" || f.fault == "vtodo-refused" && strings.Contains(string(body), "VTODO") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		components := strictSchedulingMatrixFakeReadComponents(body)
		if f.fault == "vevent-not-advertised" {
			delete(components, "VEVENT")
			components["VTODO"] = true
		}
		fake.calendars[path] = true
		if fake.matrixComponents == nil {
			fake.matrixComponents = map[string]map[string]bool{}
		}
		fake.matrixComponents[path] = components
		w.WriteHeader(http.StatusCreated)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		f.serveMappingPropfind(w, fake, r, path, body, user)
	case "GET":
		f.serveMappingGet(w, fake, path)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.serveMappingPut(w, fake, path, body, user)
	case "DELETE":
		f.serveMappingDelete(w, fake, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
