package groups

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/ical"
)

type strictSchedulingDenialFakeDelivery struct {
	method    string
	component string
	uid       string
	organizer string
	attendee  string
	payload   []byte
}

func (f *strictSchedulingDenialFake) createResource(path, kind, owner, parent string, body []byte) *strictSchedulingDenialFakeResource {
	path = strictSchedulingDenialFakePath(path)
	collection := ""
	if kind == "inbox" || kind == "outbox" {
		collection = kind
	}
	supported, tree := strictSchedulingDenialFakeSupported(f.t, collection, path, "")
	components := map[string]bool{"VEVENT": true, "VTODO": true, "VFREEBUSY": true}
	if kind == "calendar" && f.fixtureComponents != nil {
		components = map[string]bool{}
		for name, value := range f.fixtureComponents {
			components[name] = value
		}
	}
	resource := &strictSchedulingDenialFakeResource{path: path, kind: kind, owner: owner, parent: parent, body: append([]byte(nil), body...), supported: supported, tree: tree, components: components, transparent: f.transparent, created: true}
	other := "bob"
	if owner == "bob" {
		other = "alice"
	}
	resource.aces = append(resource.aces, strictSchedulingDenialFakeMakeACE("/principals/"+owner, true, true, strictSchedulingDenialDAVKey("all")))
	resource.aces = append(resource.aces, strictSchedulingDenialFakeMakeACE("/principals/"+other, true, false, strictSchedulingDenialDAVKey("read"), strictSchedulingDenialDAVKey("read-current-user-privilege-set")))
	f.resources[path] = resource
	return resource
}

func (f *strictSchedulingDenialFake) serveGET(w http.ResponseWriter, resource *strictSchedulingDenialFakeResource, user string) {
	if !strictSchedulingDenialFakeCurrent(resource, user)[strictSchedulingDenialDAVKey("read")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if resource.kind != "object" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(resource.body)
}

func (f *strictSchedulingDenialFake) serveMKCALENDAR(w http.ResponseWriter, resource *strictSchedulingDenialFakeResource, user, path string, body []byte) {
	if resource != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parent := f.resources[strictSchedulingDenialFakeParent(path)]
	if parent == nil || parent.kind != "home" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	current := strictSchedulingDenialFakeCurrent(parent, user)
	if !current[strictSchedulingDenialDAVKey("bind")] || !current[strictSchedulingDenialDAVKey("write-content")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.createResource(path, "calendar", parent.owner, parent.path, body)
	w.WriteHeader(http.StatusCreated)
}

func strictSchedulingDenialFakeInfo(body []byte) (string, string, string, []strictICalProperty, bool) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		uids := strictSchedulingMatrixProperties(body, component, "UID")
		organizers := strictSchedulingMatrixProperties(body, component, "ORGANIZER")
		if len(uids) != 1 || len(organizers) != 1 {
			continue
		}
		attendees := strictSchedulingMatrixProperties(body, component, "ATTENDEE")
		return component, strings.TrimSpace(uids[0].Value), strings.TrimSpace(organizers[0].Value), attendees, true
	}
	return "", "", "", nil, false
}

func strictSchedulingDenialFakeAgent(property strictICalProperty) string {
	value := strings.ToUpper(strings.TrimSpace(property.Parameters["SCHEDULE-AGENT"]))
	if value == "" {
		return "SERVER"
	}
	return value
}

func strictSchedulingDenialFakeAddressUser(address string) string {
	for _, user := range []string{"alice", "bob"} {
		if strings.EqualFold(strings.TrimSpace(address), "mailto:"+user+"@example.test") {
			return user
		}
	}
	return ""
}

func strictSchedulingDenialFakeAttendee(attendees []strictICalProperty, address string) *strictICalProperty {
	for index := range attendees {
		if strings.EqualFold(strings.TrimSpace(attendees[index].Value), strings.TrimSpace(address)) {
			return &attendees[index]
		}
	}
	return nil
}

func strictSchedulingDenialFakeNeedPrivileges(w http.ResponseWriter, path string, privilege strictACEvaluationKey) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	prefix := "D"
	if privilege.space == caldavNamespace {
		prefix = "C"
	}
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:need-privileges><D:resource><D:href>`+strictSchedulingDenialFakeEscape(path)+`</D:href><D:privilege><`+prefix+`:`+privilege.local+`/></D:privilege></D:resource></D:need-privileges></D:error>`)
}

func (f *strictSchedulingDenialFake) needPrivileges(w http.ResponseWriter, path string, privilege strictACEvaluationKey) {
	switch f.fault {
	case "wrong-error-resource":
		path = "/outbox/other"
	case "wrong-error-privilege":
		privilege = strictSchedulingDenialKey("schedule-send-reply")
	case "error-status":
		w.WriteHeader(http.StatusConflict)
		return
	case "missing-error":
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `<broken`)
		return
	}
	strictSchedulingDenialFakeNeedPrivileges(w, path, privilege)
}

func (f *strictSchedulingDenialFake) sendAllowed(owner, user, method string) (bool, strictACEvaluationKey) {
	outbox := f.resources["/outbox/"+owner]
	aggregate := strictSchedulingDenialKey("schedule-send")
	leaf := strictSchedulingDenialKey("schedule-send-invite")
	if method == "REPLY" {
		leaf = strictSchedulingDenialKey("schedule-send-reply")
	}
	if f.fault == "accept-send" {
		return true, leaf
	}
	return strictSchedulingDenialFakeAllowed(outbox, user, aggregate, leaf), leaf
}

func (f *strictSchedulingDenialFake) servePUT(w http.ResponseWriter, r *http.Request, resource *strictSchedulingDenialFakeResource, user, path string, body []byte) {
	parent := f.resources[strictSchedulingDenialFakeParent(path)]
	if parent == nil || parent.kind != "calendar" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	current := strictSchedulingDenialFakeCurrent(parent, user)
	if !current[strictSchedulingDenialDAVKey("write-content")] || resource == nil && !current[strictSchedulingDenialDAVKey("bind")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	component, uid, organizer, attendees, scheduling := strictSchedulingDenialFakeInfo(body)
	var deliveries []strictSchedulingDenialFakeDelivery
	if scheduling {
		ownerAddress := "mailto:" + parent.owner + "@example.test"
		organizerObject := strings.EqualFold(organizer, ownerAddress)
		attendeeObject := strictSchedulingDenialFakeAttendee(attendees, ownerAddress) != nil
		if organizerObject {
			var oldAttendees []strictICalProperty
			if resource != nil {
				_, _, _, oldAttendees, _ = strictSchedulingDenialFakeInfo(resource.body)
			}
			for _, attendee := range attendees {
				if strictSchedulingDenialFakeAgent(attendee) != "SERVER" || strings.EqualFold(attendee.Value, organizer) {
					continue
				}
				method := "REQUEST"
				if resource != nil {
					old := strictSchedulingDenialFakeAttendee(oldAttendees, attendee.Value)
					if old != nil && strictSchedulingDenialFakeAgent(*old) != "SERVER" {
						method = "ADD"
						if f.addAsRequest {
							method = "REQUEST"
						}
					}
				}
				deliveries = append(deliveries, strictSchedulingDenialFakeDelivery{method: method, component: component, uid: uid, organizer: organizer, attendee: strings.TrimSpace(attendee.Value), payload: body})
			}
		} else if attendeeObject && resource != nil {
			_, _, _, oldAttendees, _ := strictSchedulingDenialFakeInfo(resource.body)
			old := strictSchedulingDenialFakeAttendee(oldAttendees, ownerAddress)
			newAttendee := strictSchedulingDenialFakeAttendee(attendees, ownerAddress)
			if old != nil && newAttendee != nil && !strings.EqualFold(old.Parameters["PARTSTAT"], newAttendee.Parameters["PARTSTAT"]) {
				deliveries = append(deliveries, strictSchedulingDenialFakeDelivery{method: "REPLY", component: component, uid: uid, organizer: organizer, attendee: ownerAddress, payload: body})
			}
		}
	}
	for _, delivery := range deliveries {
		allowed, privilege := f.sendAllowed(parent.owner, user, delivery.method)
		if !allowed {
			f.needPrivileges(w, "/outbox/"+parent.owner, privilege)
			return
		}
	}
	created := resource == nil
	if created {
		resource = f.createResource(path, "object", parent.owner, parent.path, body)
	} else {
		resource.body = append([]byte(nil), body...)
	}
	for _, delivery := range deliveries {
		denied := f.deliver(delivery, parent.owner)
		if !denied || f.fault == "missing-delivery-status" {
			continue
		}
		name := "ATTENDEE"
		address := delivery.attendee
		if delivery.method == "REPLY" {
			name = "ORGANIZER"
			address = delivery.organizer
		}
		status := "3.8"
		if f.fault == "wrong-delivery-status" {
			status = "2.0"
		}
		updated, err := strictForceSendSetParameter(resource.body, name, address, "SCHEDULE-STATUS", status)
		if err != nil {
			f.t.Errorf("denial status update: %v", err)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		resource.body = updated
	}
	if created {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func strictSchedulingDenialFakeRewrite(body []byte, method string) []byte {
	lines := ical.Unfold(string(body))
	output := make([]string, 0, len(lines)+1)
	cancelStatus := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToUpper(trimmed), "METHOD:") {
			continue
		}
		if method == "ADD" && strings.HasPrefix(strings.ToUpper(trimmed), "SEQUENCE:") {
			line = "SEQUENCE:1"
		}
		if method == "CANCEL" && strings.HasPrefix(strings.ToUpper(trimmed), "STATUS:") {
			line = "STATUS:CANCELLED"
			cancelStatus = true
		}
		if method == "CANCEL" && !cancelStatus && (strings.HasPrefix(strings.ToUpper(trimmed), "END:VEVENT") || strings.HasPrefix(strings.ToUpper(trimmed), "END:VTODO")) {
			output = append(output, "STATUS:CANCELLED")
			cancelStatus = true
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) >= 2 {
			nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
			name := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
			if name == "ORGANIZER" || name == "ATTENDEE" {
				kept := []string{nameAndParameters[0]}
				for _, parameter := range nameAndParameters[1:] {
					parameterName, _, _ := strings.Cut(parameter, "=")
					upper := strings.ToUpper(strings.TrimSpace(parameterName))
					if upper == "SCHEDULE-AGENT" || method != "" && upper == "SCHEDULE-STATUS" {
						continue
					}
					kept = append(kept, parameter)
				}
				line = strings.Join(kept, ";") + ":" + strings.Join(parts[1:], ":")
			}
		}
		output = append(output, line)
	}
	if method != "" {
		index := len(output)
		for i, line := range output {
			upper := strings.ToUpper(strings.TrimSpace(line))
			if strings.HasPrefix(upper, "BEGIN:VEVENT") || strings.HasPrefix(upper, "BEGIN:VTODO") {
				index = i
				break
			}
		}
		output = append(output, "")
		copy(output[index+1:], output[index:])
		output[index] = "METHOD:" + method
	}
	for len(output) > 0 && strings.TrimSpace(output[len(output)-1]) == "" {
		output = output[:len(output)-1]
	}
	return []byte(strings.Join(output, "\r\n") + "\r\n")
}

func (f *strictSchedulingDenialFake) nextPath(parent, prefix string) string {
	f.serial++
	return fmt.Sprintf("%s/%s-%d-%x.ics", strings.TrimSuffix(parent, "/"), prefix, f.serial, sha256.Sum256([]byte(fmt.Sprintf("%s/%d", parent, f.serial))))
}

func (f *strictSchedulingDenialFake) findCalendarObject(calendar, uid string) *strictSchedulingDenialFakeResource {
	for _, resource := range f.resources {
		if resource.kind != "object" || resource.parent != calendar {
			continue
		}
		_, value, _, _, ok := strictSchedulingDenialFakeInfo(resource.body)
		if ok && value == uid {
			return resource
		}
	}
	return nil
}

func (f *strictSchedulingDenialFake) deliver(delivery strictSchedulingDenialFakeDelivery, sourceOwner string) bool {
	recipientAddress := delivery.attendee
	if delivery.method == "REPLY" {
		recipientAddress = delivery.organizer
	}
	recipient := strictSchedulingDenialFakeAddressUser(recipientAddress)
	if recipient == "" {
		return false
	}
	inbox := f.resources["/inbox/"+recipient]
	if inbox == nil {
		return false
	}
	leaf := strictSchedulingDenialKey("schedule-deliver-invite")
	if delivery.method == "REPLY" {
		leaf = strictSchedulingDenialKey("schedule-deliver-reply")
	}
	aggregate := strictSchedulingDenialKey("schedule-deliver")
	allowed := strictSchedulingDenialFakeAllowed(inbox, sourceOwner, aggregate, leaf)
	if f.fault == "accept-delivery" || f.fault == "delivery-state-leak" {
		allowed = true
	}
	if f.fault == "drop-deliver-invite" && leaf.local == "schedule-deliver-invite" {
		current := strictSchedulingDenialFakeCurrent(inbox, sourceOwner)
		if !current[aggregate] && current[leaf] {
			allowed = false
		}
	}
	if !allowed {
		return true
	}
	if inbox.defaultHref == "" {
		return false
	}
	calendar := f.resources[inbox.defaultHref]
	if calendar == nil {
		return false
	}
	existing := f.findCalendarObject(calendar.path, delivery.uid)
	switch delivery.method {
	case "REQUEST", "ADD":
		stored := strictSchedulingDenialFakeRewrite(delivery.payload, "")
		if existing == nil {
			f.createResource(f.nextPath(calendar.path, "delivered"), "object", recipient, calendar.path, stored)
		} else {
			existing.body = stored
		}
	case "REPLY":
		if existing != nil {
			partstat := "ACCEPTED"
			_, _, _, attendees, _ := strictSchedulingDenialFakeInfo(delivery.payload)
			if attendee := strictSchedulingDenialFakeAttendee(attendees, delivery.attendee); attendee != nil && attendee.Parameters["PARTSTAT"] != "" {
				partstat = attendee.Parameters["PARTSTAT"]
			}
			body, err := strictForceSendSetParameter(existing.body, "ATTENDEE", delivery.attendee, "PARTSTAT", partstat)
			if err == nil {
				existing.body = body
			}
		}
	case "CANCEL":
		if existing != nil {
			delete(f.resources, existing.path)
		}
	}
	message := strictSchedulingDenialFakeRewrite(delivery.payload, delivery.method)
	f.createResource(f.nextPath(inbox.path, "message"), "object", recipient, inbox.path, message)
	return false
}

func (f *strictSchedulingDenialFake) serveDELETE(w http.ResponseWriter, r *http.Request, resource *strictSchedulingDenialFakeResource, user string) {
	parent := f.resources[resource.parent]
	if resource.kind == "calendar" {
		for _, candidate := range f.resources {
			if candidate.kind == "inbox" && candidate.defaultPresent && candidate.defaultHref == resource.path {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
	}
	if parent != nil {
		current := strictSchedulingDenialFakeCurrent(parent, user)
		if !current[strictSchedulingDenialDAVKey("write-content")] || resource.kind != "object" && !current[strictSchedulingDenialDAVKey("bind")] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}
	var deliveries []strictSchedulingDenialFakeDelivery
	owner := resource.owner
	if resource.kind == "object" && parent != nil && parent.kind == "calendar" {
		component, uid, organizer, attendees, ok := strictSchedulingDenialFakeInfo(resource.body)
		if ok {
			ownerAddress := "mailto:" + owner + "@example.test"
			if strings.EqualFold(organizer, ownerAddress) {
				for _, attendee := range attendees {
					if strictSchedulingDenialFakeAgent(attendee) == "SERVER" && !strings.EqualFold(attendee.Value, organizer) {
						deliveries = append(deliveries, strictSchedulingDenialFakeDelivery{method: "CANCEL", component: component, uid: uid, organizer: organizer, attendee: strings.TrimSpace(attendee.Value), payload: resource.body})
					}
				}
			} else if strictSchedulingDenialFakeAttendee(attendees, ownerAddress) != nil && !strings.EqualFold(r.Header.Get("Schedule-Reply"), "F") {
				body, err := strictForceSendSetParameter(resource.body, "ATTENDEE", ownerAddress, "PARTSTAT", "DECLINED")
				if err == nil {
					deliveries = append(deliveries, strictSchedulingDenialFakeDelivery{method: "REPLY", component: component, uid: uid, organizer: organizer, attendee: ownerAddress, payload: body})
				}
			}
		}
	}
	for _, delivery := range deliveries {
		allowed, privilege := f.sendAllowed(owner, user, delivery.method)
		if !allowed {
			f.needPrivileges(w, "/outbox/"+owner, privilege)
			return
		}
	}
	delete(f.resources, resource.path)
	for path, candidate := range f.resources {
		if candidate.parent == resource.path || strings.HasPrefix(path, strings.TrimSuffix(resource.path, "/")+"/") {
			delete(f.resources, path)
		}
	}
	for _, delivery := range deliveries {
		f.deliver(delivery, owner)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictSchedulingDenialFake) servePROPPATCH(w http.ResponseWriter, resource *strictSchedulingDenialFakeResource, user string, body []byte) {
	if !strictSchedulingDenialFakeCurrent(resource, user)[strictSchedulingDenialDAVKey("write-properties")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	set := strictXMLFirst(root, davNamespace, "set")
	remove := strictXMLFirst(root, davNamespace, "remove")
	instruction := set
	if instruction == nil {
		instruction = remove
	}
	property := strictXMLFirst(instruction, davNamespace, "prop")
	defaultNode := strictXMLFirst(property, caldavNamespace, "schedule-default-calendar-URL")
	if defaultNode == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	mutate := func() bool {
		if remove != nil {
			resource.defaultPresent = false
			resource.defaultHref = ""
			return true
		}
		hrefs := strictXMLHrefs(defaultNode)
		if len(hrefs) > 1 {
			return false
		}
		href := ""
		if len(hrefs) == 1 {
			href = strictSchedulingDenialFakePath(hrefs[0])
			target := f.resources[href]
			if target == nil || target.kind != "calendar" || target.owner != resource.owner {
				return false
			}
		}
		resource.defaultPresent = true
		resource.defaultHref = href
		return true
	}
	faultProbe := strings.Contains(string(body), "caldavtest-run-")
	if f.fault == "refuse-default" || f.fault == "refused-default-mutation" && faultProbe {
		if f.fault == "refused-default-mutation" {
			mutate()
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !mutate() {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	value, _ := strictSchedulingDenialFakeProperty(resource, user, caldavNamespace, "schedule-default-calendar-URL")
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>`+strictSchedulingDenialFakeHref(resource)+`</D:href><D:propstat><D:prop>`+value+`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func strictSchedulingDenialFakeFreeBusyBody(uid, organizer, attendee string) string {
	return "BEGIN:VCALENDAR\r\nMETHOD:REPLY\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nORGANIZER:" + organizer + "\r\nATTENDEE:" + attendee + "\r\nFREEBUSY:20260202T090000Z/20260202T100000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n"
}

func (f *strictSchedulingDenialFake) servePOST(w http.ResponseWriter, resource *strictSchedulingDenialFakeResource, user string, body []byte) {
	if resource.kind != "outbox" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	uids := strictSchedulingMatrixProperties(body, "VFREEBUSY", "UID")
	organizers := strictSchedulingMatrixProperties(body, "VFREEBUSY", "ORGANIZER")
	attendees := strictSchedulingMatrixProperties(body, "VFREEBUSY", "ATTENDEE")
	if len(uids) != 1 || len(organizers) != 1 || len(attendees) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	uid := strings.TrimSpace(uids[0].Value)
	organizer := strings.TrimSpace(organizers[0].Value)
	attendee := strings.TrimSpace(attendees[0].Value)
	if !strings.EqualFold(organizer, "mailto:"+resource.owner+"@example.test") {
		f.needPrivileges(w, resource.path, strictSchedulingDenialKey("schedule-send-freebusy"))
		return
	}
	sendAllowed := strictSchedulingDenialFakeAllowed(resource, user, strictSchedulingDenialKey("schedule-send"), strictSchedulingDenialKey("schedule-send-freebusy"))
	if f.fault == "accept-send" {
		sendAllowed = true
	}
	if !sendAllowed {
		f.needPrivileges(w, resource.path, strictSchedulingDenialKey("schedule-send-freebusy"))
		return
	}
	recipient := strictSchedulingDenialFakeAddressUser(attendee)
	inbox := f.resources["/inbox/"+recipient]
	denied := inbox == nil || !strictSchedulingDenialFakeAllowed(inbox, resource.owner, strictSchedulingDenialKey("schedule-deliver"), strictSchedulingDenialKey("schedule-query-freebusy"))
	if f.fault == "accept-freebusy" {
		denied = false
	}
	if denied {
		if f.fault == "freebusy-top-level" {
			f.needPrivileges(w, inbox.path, strictSchedulingDenialKey("schedule-query-freebusy"))
			return
		}
		status := "3.8;No authority"
		if f.fault == "wrong-freebusy-status" {
			status = "2.0;Success"
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>`+strictSchedulingDenialFakeEscape(attendee)+`</D:href></C:recipient><C:request-status>`+status+`</C:request-status>`)
		if f.fault == "freebusy-data-leak" {
			data := strictSchedulingDenialFakeFreeBusyBody(uid, organizer, attendee)
			_, _ = fmt.Fprint(w, `<C:calendar-data>`+strictSchedulingDenialFakeEscape(data)+`</C:calendar-data>`)
		}
		if f.fault != "freebusy-no-error" {
			errorHref := inbox.path
			if f.fault == "freebusy-cross-origin" {
				errorHref = "http://other.test" + errorHref
			}
			_, _ = fmt.Fprint(w, `<D:error><D:need-privileges><D:resource><D:href>`+strictSchedulingDenialFakeEscape(errorHref)+`</D:href><D:privilege><C:schedule-query-freebusy/></D:privilege></D:resource></D:need-privileges></D:error>`)
		}
		_, _ = fmt.Fprint(w, `</C:response></C:schedule-response>`)
		return
	}
	data := strictSchedulingDenialFakeFreeBusyBody(uid, organizer, attendee)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>`+strictSchedulingDenialFakeEscape(attendee)+`</D:href></C:recipient><C:request-status>2.0;Success</C:request-status><C:calendar-data>`+strictSchedulingDenialFakeEscape(data)+`</C:calendar-data></C:response></C:schedule-response>`)
}
