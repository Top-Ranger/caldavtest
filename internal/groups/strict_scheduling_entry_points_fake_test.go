package groups

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

type strictEntryPointWireRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

func strictEntryPointFakeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func (f *strictSchedulingFake) strictEntryPointFakeDefault(w http.ResponseWriter, path string) {
	code := 404
	href := ""
	if path == "/inbox" && f.state.Present {
		code = 200
		href = f.state.Href
	}
	if path == "/inbox-bob" && f.valueMatrix != nil && strictValueFakeNeedsSecondCalendar(f.valueMatrix) {
		code = 200
		href = "/calendars/bob/base/"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:schedule-default-calendar-URL>`, path)
	if href != "" {
		_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, href)
	}
	_, _ = fmt.Fprintf(w, `</C:schedule-default-calendar-URL></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictSchedulingFake) strictEntryPointFakeOutbox(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	strictSchedulingWriteResource(w, path, true, false)
	if r.Header.Get("Depth") == "1" {
		for candidate := range f.objects {
			if strictSchedulingImmediate(path, candidate) {
				strictSchedulingWriteResource(w, candidate, false, false)
			}
		}
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictSchedulingFake) strictEntryPointFakeCrossOrigin(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	strictSchedulingWriteResource(w, path, true, false)
	strictSchedulingWriteResource(w, strings.TrimSuffix(f.entryPointCrossOrigin, "/")+"/outside.ics", false, false)
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictSchedulingFake) strictEntryPointFakeSetup(w http.ResponseWriter, path string, payload []byte) bool {
	if f.entryPointFault != "setup-refused" && f.entryPointFault != "setup-mutation" {
		return false
	}
	fault := f.entryPointFault
	f.entryPointFault = ""
	if fault == "setup-mutation" {
		f.calendars[path] = true
		f.matrixComponents[path] = strictSchedulingMatrixFakeReadComponents(payload)
	}
	strictEntryPointFakeError(w, 403, "valid-calendar-data")
	return true
}

func (f *strictSchedulingFake) strictEntryPointTakeFault(applicable ...string) string {
	for _, candidate := range applicable {
		if f.entryPointFault == candidate {
			f.entryPointFault = ""
			return candidate
		}
	}
	return ""
}

func (f *strictSchedulingFake) strictEntryPointFakePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) bool {
	if len(strictSchedulingMatrixTopLevelProperties(payload, "METHOD")) == 0 {
		return false
	}
	f.entryPointRejected++
	fault := f.strictEntryPointTakeFault("accept-implicit", "wrong-status-implicit", "wrong-precondition-implicit", "implicit-state-leak", "implicit-delivery-leak")
	if fault == "accept-implicit" {
		strictEntryPointFakeError(w, 201, "valid-calendar-object-resource")
		return true
	}
	if fault == "implicit-state-leak" {
		f.objects["/calendars/original/entry-implicit-leak.ics"] = payload
	}
	if fault == "implicit-delivery-leak" {
		f.objects["/inbox/entry-implicit-leak.ics"] = payload
	}
	status := 403
	precondition := "valid-calendar-object-resource"
	if fault == "wrong-status-implicit" {
		status = 400
	}
	if fault == "wrong-precondition-implicit" {
		precondition = "valid-calendar-data"
	}
	strictEntryPointFakeError(w, status, precondition)
	return true
}

func (f *strictSchedulingFake) strictEntryPointFakePost(w http.ResponseWriter, r *http.Request, payload []byte) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	classification := strictFreeBusyClassification{status: 403, precondition: "supported-calendar-data"}
	if err == nil && strings.EqualFold(mediaType, "text/calendar") {
		classification = strictFreeBusyClassify(payload, "mailto:alice@example.test")
	}
	if classification.status == 200 {
		if f.entryPointFault == "freebusy-refused" {
			f.entryPointFault = ""
			strictEntryPointFakeError(w, 403, "need-privileges")
			return true
		}
		f.strictFreeBusyInvalidFakeSuccess(w, payload)
		return true
	}
	f.entryPointRejected++
	fault := f.strictEntryPointTakeFault("accept-freebusy", "wrong-status-freebusy", "wrong-precondition-freebusy", "freebusy-state-leak", "freebusy-delivery-leak")
	if fault == "accept-freebusy" {
		strictEntryPointFakeError(w, 200, "valid-scheduling-message")
		return true
	}
	if fault == "freebusy-state-leak" {
		f.objects["/calendars/original/entry-freebusy-leak.ics"] = payload
	}
	if fault == "freebusy-delivery-leak" {
		f.objects["/inbox/entry-freebusy-leak.ics"] = payload
	}
	status := classification.status
	precondition := classification.precondition
	if fault == "wrong-status-freebusy" {
		if status == 400 {
			status = 403
		} else {
			status = 400
		}
	}
	if fault == "wrong-precondition-freebusy" {
		precondition = "valid-calendar-data"
	}
	strictEntryPointFakeError(w, status, precondition)
	return true
}

func (f *strictSchedulingFake) strictEntryPointFakeServeHTTP(w http.ResponseWriter, r *http.Request, path string) bool {
	var payload []byte
	if r.Method == "PUT" || r.Method == "POST" || r.Method == "MKCALENDAR" || r.Method == "PROPFIND" {
		payload, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(payload))
	}
	f.entryPointWire = append(f.entryPointWire, strictEntryPointWireRequest{method: r.Method, path: path, contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), payload...)})
	switch r.Method {
	case "MKCALENDAR":
		return f.strictEntryPointFakeSetup(w, path, payload)
	case "PROPFIND":
		if f.entryPointFault == "cross-origin" && path == "/calendars" {
			f.strictEntryPointFakeCrossOrigin(w, path)
			return true
		}
		if path == "/outbox" {
			f.strictEntryPointFakeOutbox(w, r, path)
			return true
		}
		if (path == "/inbox" || path == "/inbox-bob") && r.Header.Get("Depth") == "0" && strings.Contains(string(payload), "schedule-default-calendar-URL") {
			f.strictEntryPointFakeDefault(w, path)
			return true
		}
	case "PUT":
		return f.strictEntryPointFakePut(w, r, path, payload)
	case "POST":
		f.strictEntryPointFakePost(w, r, payload)
		return true
	case "DELETE":
		if f.entryPointFault == "cleanup-refused" && strings.EqualFold(strings.TrimSpace(r.Header.Get("Schedule-Reply")), "F") && strings.Contains(path, "caldavtest-run-") {
			strictEntryPointFakeError(w, 403, "need-privileges")
			return true
		}
	}
	return false
}
