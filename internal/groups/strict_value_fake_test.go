package groups

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

type strictValueWireRequest struct {
	method      string
	path        string
	host        string
	contentType string
	ifNoneMatch string
	body        []byte
}

type strictValueFake struct {
	mu               sync.Mutex
	general          map[string]bool
	profiles         map[string]bool
	freeBusy         bool
	adaptiveAccept   bool
	disableSecondBox bool
	crossOrigin      bool
	fault            string
	originals        map[string]*strictITIPNode
	requests         map[string]int
	wire             []strictValueWireRequest
	postSerial       int
	staleSerial      int
	deleteCounts     map[string]int
}

func newStrictValueFake() *strictValueFake {
	return &strictValueFake{general: map[string]bool{}, originals: map[string]*strictITIPNode{}, requests: map[string]int{}, deleteCounts: map[string]int{}}
}

func strictValueFakeNeedsSecondCalendar(model *strictValueFake) bool {
	profiles, err := strictValueProfiles()
	if err != nil {
		return false
	}
	for _, profile := range profiles {
		if model.profiles != nil && !model.profiles[profile.name] {
			continue
		}
		if profile.table.Method == "ADD" || profile.table.Method == "DECLINECOUNTER" {
			return true
		}
	}
	return false
}

func strictValueFakeMethod(root *strictITIPNode) string {
	for _, line := range root.Properties {
		if strictITIPPropertyName(line) == "METHOD" {
			return strings.ToUpper(strings.TrimSpace(strictITIPPropertyValue(line)))
		}
	}
	return ""
}

func strictValueFakeUID(body []byte) string {
	values := strictICalProperties(body, "UID")
	if len(values) == 0 {
		return ""
	}
	return values[0].Value
}

func strictValueFakeComponent(root *strictITIPNode) (string, string, strictITIPTable, error) {
	for _, component := range strictITIPComponents {
		if len(strictValueMainComponents(root, component)) == 0 {
			continue
		}
		method := strictValueFakeMethod(root)
		table, err := strictITIPTableFor(component, method)
		return component, method, table, err
	}
	return "", "", strictITIPTable{}, fmt.Errorf("main component not found")
}

func (f *strictValueFake) selectedProfile(uid string) string {
	profiles, err := strictValueProfiles()
	if err != nil {
		return ""
	}
	for _, profile := range profiles {
		if !strings.Contains(uid, ":value:"+profile.name+":") {
			continue
		}
		if f.profiles != nil {
			if _, exists := f.profiles[profile.name]; !exists {
				continue
			}
		}
		return profile.name
	}
	return ""
}

func (f *strictValueFake) profileKind(uid string) string {
	name := f.selectedProfile(uid)
	profiles, err := strictValueProfiles()
	if err == nil {
		for _, profile := range profiles {
			if profile.name == name {
				return profile.kind
			}
		}
	}
	return ""
}

func (f *strictValueFake) profileAllowed(uid, key string) bool {
	if f.profiles != nil {
		name := f.selectedProfile(uid)
		if name == "" || !f.profiles[name] {
			return false
		}
	}
	return f.general[key]
}

func (f *strictValueFake) serveSecondPrincipal(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/principals/bob/</D:href><D:propstat><D:prop><C:calendar-user-address-set><D:href>mailto:bob@example.test</D:href><D:href>mailto:bob-alias@example.test</D:href></C:calendar-user-address-set>`)
	if f.disableSecondBox {
		_, _ = fmt.Fprint(w, `<C:schedule-outbox-URL/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
	} else {
		href := "/outbox-bob/"
		if f.crossOrigin {
			href = "http://127.0.0.1:1/outbox-bob/"
		}
		_, _ = fmt.Fprintf(w, `<C:schedule-outbox-URL><D:href>%s</D:href></C:schedule-outbox-URL></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`, href)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func strictValueFakeHref(path string, serial int, uid string) string {
	digest := sha256.Sum256([]byte(uid))
	return fmt.Sprintf("%s/value-%d-%x.ics", path, serial, digest[:8])
}

func (f *strictValueFake) storeDelivery(parent *strictSchedulingFake, path string, payload []byte, uid string) {
	f.postSerial++
	inbox := "/inbox-bob"
	if path == "/outbox-bob" {
		inbox = "/inbox"
	}
	parent.objects[strictValueFakeHref(inbox, f.postSerial, uid)] = append([]byte(nil), payload...)
}

func (f *strictValueFake) recipientFailure(w http.ResponseWriter, payload []byte) {
	recipient := "mailto:bob@example.test"
	for _, property := range strictICalProperties(payload, "ATTENDEE") {
		recipient = property.Value
		break
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(200)
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>5.1;Failure</C:request-status></C:response></C:schedule-response>`, xmlEsc(recipient))
}

func (f *strictValueFake) servePost(parent *strictSchedulingFake, w http.ResponseWriter, path string, payload []byte) {
	root, err := strictITIPParse(payload)
	if err != nil {
		strictEntryPointFakeError(w, 400, "valid-scheduling-message")
		return
	}
	component, method, table, tableErr := strictValueFakeComponent(root)
	if tableErr != nil {
		strictEntryPointFakeError(w, 400, "valid-scheduling-message")
		return
	}
	key := component + "/" + method
	uid := strictValueFakeUID(payload)
	selected := f.selectedProfile(uid)
	kind := f.profileKind(uid)
	if f.originals[uid] == nil && kind != "independent" && kind != "freebusy-parameters" {
		kind = ""
	}
	roles := strictValueReferenceRoles()
	fixture := &strictValueFixture{table: table, root: root, original: f.originals[uid], roles: roles, kind: kind}
	violations := strictValueAllViolations(fixture)
	parameterInvalid := component == "VFREEBUSY" && method == "REQUEST" && len(strictValueFreeBusyParameterViolations(root)) != 0
	stale := strictValueIsStale(fixture)
	allowed := f.profileAllowed(uid, key)
	if kind == "delegation" && !f.general["DELEGATION"] {
		allowed = false
	}
	if kind == "rsvp" && !f.general["RSVP"] {
		allowed = false
	}
	if component == "VFREEBUSY" && method == "REQUEST" {
		allowed = allowed && f.freeBusy
	}
	ownerMismatch := false
	if kind == "independent" {
		for _, mainComponent := range strictValueMainComponents(root, component) {
			for _, line := range strictValuePropertyLines(mainComponent, "ORGANIZER") {
				value := strictITIPPropertyValue(line)
				if strictValueValidCalAddress(line) && value != roles.owner && value != roles.alternateOrganizer {
					ownerMismatch = true
				}
			}
		}
	}
	if stale && allowed && len(violations) != 0 {
		f.staleSerial++
		inbox := "/inbox-bob"
		if path == "/outbox-bob" {
			inbox = "/inbox"
		}
		parent.objects[fmt.Sprintf("%s/value-stale-%d.ics", inbox, f.staleSerial)] = append([]byte(nil), payload...)
		if f.fault == "stale-mutation" && selected != "" {
			parent.objects["/calendars/original/baseline.ics"] = append([]byte(nil), payload...)
		}
		w.WriteHeader(200)
		return
	}
	valid := len(violations) == 0 && !parameterInvalid
	if !valid {
		if ownerMismatch {
			status := 403
			precondition := "valid-organizer"
			if f.fault == "organizer-wrong-status" && selected != "" {
				status = 409
			}
			if f.fault == "organizer-wrong-precondition" && selected != "" {
				precondition = "valid-calendar-data"
			}
			strictEntryPointFakeError(w, status, precondition)
			return
		}
		if f.fault == "accept-invalid" && selected != "" {
			parent.objects["/inbox/value-leak.ics"] = append([]byte(nil), payload...)
			w.WriteHeader(200)
			return
		}
		if f.fault == "recipient-failure" && selected != "" {
			f.recipientFailure(w, payload)
			return
		}
		if f.fault == "state-leak" && selected != "" {
			parent.objects["/inbox/value-leak.ics"] = append([]byte(nil), payload...)
		}
		status := 400
		precondition := "valid-scheduling-message"
		if f.fault == "wrong-status" && selected != "" {
			status = 422
		}
		if f.fault == "wrong-precondition" && selected != "" {
			precondition = "valid-calendar-data"
		}
		strictEntryPointFakeError(w, status, precondition)
		return
	}
	if !allowed {
		if f.fault == "refusal-mutation" && selected != "" {
			parent.objects["/inbox/value-refusal-leak.ics"] = append([]byte(nil), payload...)
		}
		strictEntryPointFakeError(w, 403, "need-privileges")
		return
	}
	if f.fault == "unrelated-addition" && selected != "" {
		parent.objects["/outbox/value-unrelated.ics"] = []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:unrelated\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
		f.fault = ""
	}
	if f.fault == "control-mutation" && selected != "" {
		parent.objects["/calendars/original/baseline.ics"] = append([]byte(nil), payload...)
		f.fault = ""
	}
	f.originals[uid] = strictITIPClone(root)
	if component == "VFREEBUSY" && method == "REQUEST" {
		if strictValueFreeBusyAdaptive(root) && !f.adaptiveAccept {
			strictEntryPointFakeError(w, 400, "valid-scheduling-message")
			return
		}
		parent.strictFreeBusyInvalidFakeSuccess(w, payload)
		return
	}
	f.storeDelivery(parent, path, payload, uid)
	w.WriteHeader(200)
}

func (f *strictValueFake) serveHTTP(parent *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) bool {
	var payload []byte
	if r.Method == "POST" || r.Method == "PROPFIND" {
		payload, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(payload))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.requests == nil {
		f.requests = map[string]int{}
	}
	f.requests[r.Method]++
	f.wire = append(f.wire, strictValueWireRequest{method: r.Method, path: path, host: r.Host, contentType: r.Header.Get("Content-Type"), ifNoneMatch: r.Header.Get("If-None-Match"), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "POST":
		if path != "/outbox" && path != "/outbox-bob" {
			return false
		}
		f.servePost(parent, w, path, payload)
		return true
	case "PROPFIND":
		if path == "/principals/bob" && strings.Contains(string(payload), "calendar-user-address-set") && strings.Contains(string(payload), "schedule-outbox-URL") {
			f.serveSecondPrincipal(w)
			return true
		}
		if path == "/outbox" || path == "/outbox-bob" {
			parent.strictEntryPointFakeOutbox(w, r, path)
			return true
		}
		if (path == "/inbox" || path == "/inbox-bob") && r.Header.Get("Depth") == "0" && strings.Contains(string(payload), "schedule-default-calendar-URL") {
			parent.strictEntryPointFakeDefault(w, path)
			return true
		}
	case "PUT":
		if f.fault == "original-seed-collision" && strings.Contains(path, "value-") {
			strictEntryPointFakeError(w, 412, "valid-calendar-object-resource")
			return true
		}
	case "DELETE":
		if strings.Contains(path, "value-") && (f.fault == "cleanup-refused" || f.fault == "cleanup-teardown") {
			f.deleteCounts[path]++
			if f.fault == "cleanup-refused" || f.deleteCounts[path] >= 3 {
				strictEntryPointFakeError(w, 403, "need-privileges")
				return true
			}
		}
	}
	return false
}

func strictValueBaselineBody() []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:baseline\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260101T090000Z\r\nSUMMARY:Baseline\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictValueCounters(model *strictValueFake) map[string]int {
	model.mu.Lock()
	defer model.mu.Unlock()
	counters := map[string]int{"total": 0}
	for method, count := range model.requests {
		counters[method] = count
		counters["total"] += count
	}
	return counters
}
