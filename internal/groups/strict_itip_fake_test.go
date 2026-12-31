package groups

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"caldavtest/internal/ical"
)

type strictITIPWireRequest struct {
	Method      string
	Path        string
	Host        string
	ContentType string
	Destination string
	Overwrite   string
	Depth       string
	Body        []byte
}

type strictITIPFake struct {
	general        map[string]bool
	extended       bool
	freeBusy       bool
	implicit       bool
	source         bool
	components     map[string]bool
	fault          string
	crossOrigin    string
	cleanupDeletes int
	requests       map[string]int
	wire           []strictITIPWireRequest
}

func newStrictITIPFake() *strictITIPFake {
	return &strictITIPFake{general: map[string]bool{}, components: map[string]bool{"VEVENT": true}, requests: map[string]int{}}
}

func strictITIPFakeMethod(root *strictITIPNode) string {
	for _, line := range root.Properties {
		if strictITIPPropertyName(line) == "METHOD" {
			return strings.ToUpper(strings.TrimSpace(strictITIPPropertyValue(line)))
		}
	}
	return ""
}

func strictITIPFakeUID(body []byte) string {
	values := strictICalProperties(body, "UID")
	if len(values) == 0 {
		return ""
	}
	return values[0].Value
}

func strictITIPFakeError(w http.ResponseWriter, status int, precondition string) {
	strictEntryPointFakeError(w, status, precondition)
}

func (f *strictITIPFake) serveHTTP(parent *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) bool {
	if f.requests == nil {
		f.requests = map[string]int{}
	}
	f.requests[r.Method]++
	var payload []byte
	if r.Method == "PUT" || r.Method == "POST" || r.Method == "MKCALENDAR" || r.Method == "PROPFIND" {
		payload, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(payload))
	}
	switch r.Method {
	case "PUT", "POST", "COPY", "MOVE", "MKCALENDAR", "MKCOL":
		f.wire = append(f.wire, strictITIPWireRequest{Method: r.Method, Path: path, Host: r.Host, ContentType: r.Header.Get("Content-Type"), Destination: r.Header.Get("Destination"), Overwrite: r.Header.Get("Overwrite"), Depth: r.Header.Get("Depth"), Body: append([]byte(nil), payload...)})
	}
	switch r.Method {
	case "POST":
		f.servePOST(parent, w, path, payload)
		return true
	case "PUT":
		f.servePUT(parent, w, path, payload)
		return true
	case "COPY", "MOVE":
		f.serveCopyMove(parent, w, r, path)
		return true
	case "MKCALENDAR":
		f.serveMKCALENDAR(parent, w, path, payload)
		return true
	case "MKCOL":
		f.serveMKCOL(parent, w, path)
		return true
	case "PROPFIND":
		if f.crossOrigin != "" && (path == "/calendars" || path == "/calendars/bob") {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>`+xmlEsc(f.crossOrigin+"/outside.ics")+`</D:href></D:response></D:multistatus>`)
			return true
		}
		if path == "/outbox" {
			parent.strictEntryPointFakeOutbox(w, r, path)
			return true
		}
		if (path == "/inbox" || path == "/inbox-bob") && r.Header.Get("Depth") == "0" && strings.Contains(string(payload), "schedule-default-calendar-URL") {
			parent.strictEntryPointFakeDefault(w, path)
			return true
		}
	case "DELETE":
		if f.fault == "cleanup-refused" && strings.Contains(path, "caldavtest-run-") {
			strictITIPFakeError(w, 403, "need-privileges")
			return true
		}
		if f.fault == "cleanup-teardown" && path == "/inbox/itip-cleanup.ics" {
			f.cleanupDeletes++
			if f.cleanupDeletes >= 3 {
				f.fault = ""
				strictITIPFakeError(w, 403, "need-privileges")
				return true
			}
		}
	}
	return false
}

func (f *strictITIPFake) serveMKCALENDAR(parent *strictSchedulingFake, w http.ResponseWriter, path string, payload []byte) {
	if f.fault == "setup-mutation" {
		parent.calendars[path] = true
		f.fault = ""
		strictITIPFakeError(w, 403, "need-privileges")
		return
	}
	if !f.implicit {
		strictITIPFakeError(w, 403, "need-privileges")
		return
	}
	components := f.components
	if len(components) == 0 {
		components = map[string]bool{"VEVENT": true}
	}
	parent.calendars[path] = true
	if parent.matrixComponents == nil {
		parent.matrixComponents = map[string]map[string]bool{}
	}
	parent.matrixComponents[path] = components
	w.WriteHeader(201)
}

func (f *strictITIPFake) serveMKCOL(parent *strictSchedulingFake, w http.ResponseWriter, path string) {
	if !f.source {
		strictITIPFakeError(w, 403, "need-privileges")
		return
	}
	parent.plainCollections[path] = true
	w.WriteHeader(201)
}

func (f *strictITIPFake) servePUT(parent *strictSchedulingFake, w http.ResponseWriter, path string, payload []byte) {
	root, err := strictITIPParse(payload)
	hasMethod := err == nil && strictITIPPropertyCount(root, "METHOD") != 0
	parentPath := strictScheduleReplyParent(path)
	if hasMethod && parent.calendars[parentPath] {
		if f.fault == "accept-implicit" {
			parent.objects[path] = payload
			w.WriteHeader(201)
			return
		}
		if f.fault == "implicit-state-leak" {
			parent.objects["/inbox/itip-implicit-leak.ics"] = payload
		}
		status := 403
		precondition := "valid-calendar-object-resource"
		if f.fault == "implicit-wrong-status" {
			status = 400
		}
		if f.fault == "implicit-wrong-precondition" {
			precondition = "valid-calendar-data"
		}
		strictITIPFakeError(w, status, precondition)
		return
	}
	if f.fault == "setup-put-refused" {
		f.fault = ""
		strictITIPFakeError(w, 403, "need-privileges")
		return
	}
	_, exists := parent.objects[path]
	parent.objects[path] = payload
	if exists {
		w.WriteHeader(204)
	} else {
		w.WriteHeader(201)
	}
}

func (f *strictITIPFake) serveCopyMove(parent *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) {
	payload := parent.objects[path]
	if payload == nil {
		w.WriteHeader(404)
		return
	}
	destination, ok := strictScheduleReplyDestination(r.Header.Get("Destination"))
	if !ok {
		w.WriteHeader(400)
		return
	}
	root, err := strictITIPParse(payload)
	if err == nil && strictITIPPropertyCount(root, "METHOD") != 0 && parent.calendars[strictScheduleReplyParent(destination)] {
		if f.fault == "accept-copy" {
			parent.objects[destination] = payload
			w.WriteHeader(201)
			return
		}
		if f.fault == "implicit-source-mutation" && r.Method == "MOVE" {
			delete(parent.objects, path)
		}
		if f.fault == "implicit-state-leak" {
			parent.objects["/inbox/itip-copy-leak.ics"] = payload
		}
		strictITIPFakeError(w, 403, "valid-calendar-object-resource")
		return
	}
	_, exists := parent.objects[destination]
	parent.objects[destination] = payload
	if r.Method == "MOVE" {
		delete(parent.objects, path)
	}
	if exists {
		w.WriteHeader(204)
	} else {
		w.WriteHeader(201)
	}
}

func (f *strictITIPFake) servePOST(parent *strictSchedulingFake, w http.ResponseWriter, path string, payload []byte) {
	if path != "/outbox" {
		w.WriteHeader(404)
		return
	}
	uid := strictITIPFakeUID(payload)
	if strings.Contains(uid, ":freebusy:") {
		f.serveFreeBusy(parent, w, payload)
		return
	}
	f.serveGeneral(parent, w, payload)
}

func (f *strictITIPFake) serveGeneral(parent *strictSchedulingFake, w http.ResponseWriter, payload []byte) {
	root, err := strictITIPParse(payload)
	if err != nil || len(root.Children) == 0 {
		strictITIPFakeError(w, 400, "valid-scheduling-message")
		return
	}
	component := root.Children[0].Name
	method := strictITIPFakeMethod(root)
	key := component + "/" + method
	table, tableErr := strictITIPTableFor(component, method)
	valid := false
	extended := false
	if tableErr == nil {
		violations := strictITIPValidate(root, table)
		valid = len(violations) == 0
		if valid {
			uid := strictITIPFakeUID(payload)
			organizer := ""
			attendee := ""
			for _, property := range strictICalProperties(payload, "ORGANIZER") {
				organizer = property.Value
				break
			}
			for _, property := range strictICalProperties(payload, "ATTENDEE") {
				attendee = property.Value
				break
			}
			base, baseErr := strictITIPBuildBase(table, uid, organizer, attendee)
			if baseErr == nil {
				extended = !ical.EqualUnordered(strictITIPSerialize(base), payload)
			}
		}
	}
	if valid {
		accepted := f.general[key] && (!extended || f.extended)
		if accepted && f.fault == "general-control-mutation" {
			parent.state = strictDefaultCalendarState{}
		}
		if accepted && f.fault == "cleanup-teardown" {
			parent.objects["/inbox/itip-cleanup.ics"] = payload
		}
		if !accepted && f.fault == "general-refusal-mutation" {
			parent.objects["/inbox/itip-general-refusal.ics"] = payload
		}
		if accepted {
			w.WriteHeader(200)
		} else {
			strictITIPFakeError(w, 403, "need-privileges")
		}
		return
	}
	if f.fault == "general-accept-invalid" {
		w.WriteHeader(200)
		return
	}
	if f.fault == "general-state-leak" {
		parent.objects["/inbox/itip-general-leak.ics"] = payload
	}
	status := 400
	precondition := "valid-scheduling-message"
	if f.fault == "general-nondefault-error" {
		status = 422
		precondition = "valid-calendar-data"
	}
	strictITIPFakeError(w, status, precondition)
}

func (f *strictITIPFake) serveFreeBusy(parent *strictSchedulingFake, w http.ResponseWriter, payload []byte) {
	root, err := strictITIPParse(payload)
	valid := false
	if err == nil {
		table, tableErr := strictITIPTableFor("VFREEBUSY", "REQUEST")
		classification := strictFreeBusyClassify(payload, "mailto:alice@example.test")
		valid = tableErr == nil && classification.status == 200 && len(strictITIPValidate(root, table)) == 0
	}
	if valid {
		if !f.freeBusy {
			strictITIPFakeError(w, 403, "need-privileges")
			return
		}
		if f.fault == "freebusy-control-mutation" {
			parent.state = strictDefaultCalendarState{}
		}
		parent.strictFreeBusyInvalidFakeSuccess(w, payload)
		return
	}
	if f.fault == "freebusy-accept-invalid" {
		w.WriteHeader(200)
		return
	}
	if f.fault == "freebusy-state-leak" {
		parent.objects["/inbox/itip-freebusy-leak.ics"] = payload
	}
	status := 400
	precondition := "valid-scheduling-message"
	if f.fault == "freebusy-wrong-status" {
		status = 403
	}
	if f.fault == "freebusy-wrong-precondition" {
		precondition = "valid-calendar-data"
	}
	strictITIPFakeError(w, status, precondition)
}
