package groups

import (
	"fmt"
	"mime"
	"net/http"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictImplicitFailureReferenceMedia struct {
	contentType string
	version     string
}

type strictImplicitFailureReferenceStructure struct {
	components []string
	uid        string
	version    string
	method     bool
	validData  bool
}

func strictImplicitFailureReferenceParent(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	index := strings.LastIndex(trimmed, "/")
	if index <= 0 {
		return "/"
	}
	return trimmed[:index]
}

func strictImplicitFailureReferenceStructureFor(payload []byte) strictImplicitFailureReferenceStructure {
	result := strictImplicitFailureReferenceStructure{validData: true}
	depth := 0
	calendar := false
	for _, line := range ical.Unfold(string(payload)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			if depth == 1 && name == "VCALENDAR" {
				calendar = true
			}
			if depth == 2 {
				result.components = append(result.components, name)
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
			if depth < 0 {
				result.validData = false
				depth = 0
			}
			continue
		}
		parts := strings.SplitN(trimmed, ":", 2)
		if len(parts) != 2 {
			if trimmed != "" {
				result.validData = false
			}
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(parts[0]))
		if index := strings.Index(name, ";"); index >= 0 {
			name = name[:index]
		}
		value := strings.TrimSpace(parts[1])
		switch {
		case depth == 1 && name == "VERSION":
			result.version = value
		case depth == 1 && name == "METHOD":
			result.method = true
		case depth == 2 && name == "UID" && result.uid == "":
			result.uid = value
		case depth == 2 && (name == "DTSTART" || name == "DTEND" || name == "DUE" || name == "DTSTAMP"):
			valid := false
			for _, layout := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
				if _, err := time.Parse(layout, value); err == nil {
					valid = true
					break
				}
			}
			if !valid {
				result.validData = false
			}
		}
	}
	if depth != 0 || !calendar || result.version == "" || result.uid == "" || len(result.components) == 0 {
		result.validData = false
	}
	return result
}

func strictImplicitFailureReferenceMediaSupported(media []strictImplicitFailureReferenceMedia, contentType, version string) bool {
	for _, candidate := range media {
		if strings.EqualFold(candidate.contentType, contentType) && candidate.version == version {
			return true
		}
	}
	return false
}

func strictImplicitFailureReference(path, contentType string, payload []byte, components map[string]bool, componentsPresent bool, media []strictImplicitFailureReferenceMedia, objects map[string][]byte) string {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "supported-calendar-data"
	}
	version := parameters["version"]
	if version == "" {
		version = "2.0"
	}
	structure := strictImplicitFailureReferenceStructureFor(payload)
	if structure.version != "" {
		version = structure.version
	}
	if !strictImplicitFailureReferenceMediaSupported(media, mediaType, version) {
		return "supported-calendar-data"
	}
	if !structure.validData {
		return "valid-calendar-data"
	}
	componentTypes := map[string]bool{}
	for _, component := range structure.components {
		if component != "VTIMEZONE" && component != "VALARM" && component != "STANDARD" && component != "DAYLIGHT" {
			componentTypes[component] = true
		}
	}
	if structure.method || len(componentTypes) > 1 {
		return "valid-calendar-object-resource"
	}
	if componentsPresent {
		for component := range componentTypes {
			if !components[component] {
				return "supported-calendar-component"
			}
		}
	}
	if existing, exists := objects[path]; exists {
		if strictImplicitFailureReferenceStructureFor(existing).uid != structure.uid {
			return "no-uid-conflict"
		}
	}
	parent := strictImplicitFailureReferenceParent(path)
	for otherPath, body := range objects {
		if otherPath == path || strictImplicitFailureReferenceParent(otherPath) != parent {
			continue
		}
		if strictImplicitFailureReferenceStructureFor(body).uid == structure.uid {
			return "no-uid-conflict"
		}
	}
	return ""
}

func (f *strictSchedulingFake) strictImplicitFailureFakeDeliver(payload []byte) {
	uid := strictImplicitFailureReferenceStructureFor(payload).uid
	if uid == "" {
		uid = "unknown@caldavtest.local"
	}
	body := strictImplicitFailureReferenceBody(uid, "VEVENT")
	body = []byte(strings.Replace(string(body), "BEGIN:VCALENDAR\r\n", "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\n", 1))
	f.deliveries++
	f.agentMessages++
	f.objects[fmt.Sprintf("/inbox/implicit-leak-%04d.ics", f.agentMessages)] = body
	f.objects[fmt.Sprintf("/calendars/original/implicit-leak-%04d.ics", f.agentMessages)] = body
}

func (f *strictSchedulingFake) strictImplicitFailureFakePut(w http.ResponseWriter, r *http.Request, path string, payload []byte) bool {
	if !f.implicitFailureModel {
		return false
	}
	username, _, _ := r.BasicAuth()
	if username != "bob" {
		return false
	}
	parent := strictImplicitFailureReferenceParent(path)
	if !f.calendars[parent] {
		return false
	}
	media := f.implicitMedia
	if !f.implicitMediaPresent {
		media = []strictImplicitFailureReferenceMedia{{contentType: "text/calendar", version: "2.0"}}
	}
	precondition := strictImplicitFailureReference(path, r.Header.Get("Content-Type"), payload, f.matrixComponents[parent], f.matrixComponentsPresent, media, f.objects)
	if precondition == "" {
		return false
	}
	if f.implicitFault == "accept" {
		_, exists := f.objects[path]
		f.objects[path] = payload
		f.strictImplicitFailureFakeDeliver(payload)
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
		return true
	}
	f.rejected++
	if f.implicitFault == "source" {
		f.objects[path] = payload
	}
	if f.implicitFault == "delivery" {
		f.strictImplicitFailureFakeDeliver(payload)
	}
	status := 403
	if strings.Contains(path, "-overwrite.ics") {
		status = 409
	}
	local := precondition
	switch f.implicitFault {
	case "wrong-status":
		status = 400
	case "wrong-precondition":
		local = "valid-scheduling-message"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.implicitFault == "missing-precondition" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return true
	}
	if f.implicitFault == "wrong-namespace" {
		_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><D:%s/></D:error>`, local)
		return true
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, local)
	return true
}

func (f *strictSchedulingFake) strictImplicitFailureFakeProperty(w http.ResponseWriter, path string, payload []byte) bool {
	if !f.implicitFailureModel || !f.calendars[path] || !strings.Contains(string(payload), "supported-calendar-data") {
		return false
	}
	code := 404
	if f.implicitMediaPresent {
		code = 200
	}
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data>`, path)
	if code == 200 {
		for _, media := range f.implicitMedia {
			_, _ = fmt.Fprintf(w, `<C:calendar-data content-type="%s" version="%s"/>`, media.contentType, media.version)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
	return true
}

func strictImplicitFailureReferenceBody(uid, component string) []byte {
	end := "DTEND:20260202T100000Z"
	if component == "VTODO" {
		end = "DUE:20260202T100000Z"
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//reference//EN\r\nBEGIN:" + component + "\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\n" + end + "\r\nORGANIZER;SCHEDULE-AGENT=SERVER:mailto:bob@example.test\r\nATTENDEE;SCHEDULE-AGENT=SERVER;PARTSTAT=NEEDS-ACTION:mailto:alice@example.test\r\nSUMMARY:Reference\r\nEND:" + component + "\r\nEND:VCALENDAR\r\n")
}

func TestStrictImplicitFailureReferenceClassification(t *testing.T) {
	media := []strictImplicitFailureReferenceMedia{{contentType: "text/calendar", version: "2.0"}}
	components := map[string]bool{"VEVENT": true}
	path := "/calendars/bob/implicit/target.ics"
	uid := "reference@example.test"
	valid := strictImplicitFailureReferenceBody(uid, "VEVENT")
	method := []byte(strings.Replace(string(valid), "BEGIN:VCALENDAR\r\n", "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\n", 1))
	malformed := []byte(strings.Replace(string(valid), "DTSTART:20260202T090000Z", "DTSTART:not-a-date", 1))
	unsupported := strictImplicitFailureReferenceBody(uid, "VTODO")
	version := []byte(strings.Replace(string(valid), "VERSION:2.0", "VERSION:9.9", 1))
	changedUID := []byte(strings.Replace(string(valid), "UID:"+uid, "UID:changed@example.test", 1))
	for _, probe := range []struct {
		name              string
		path              string
		contentType       string
		payload           []byte
		components        map[string]bool
		componentsPresent bool
		media             []strictImplicitFailureReferenceMedia
		objects           map[string][]byte
		want              string
	}{
		{name: "valid", path: path, contentType: "text/calendar; charset=utf-8", payload: valid, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}},
		{name: "folded and reordered", path: path, contentType: "text/calendar", payload: strictSchedulingMatrixFakeNormalize(valid), components: components, componentsPresent: true, media: media, objects: map[string][]byte{}},
		{name: "same UID overwrite", path: path, contentType: "text/calendar", payload: valid, components: components, componentsPresent: true, media: media, objects: map[string][]byte{path: valid}},
		{name: "component property absent", path: path, contentType: "text/calendar", payload: unsupported, componentsPresent: false, media: media, objects: map[string][]byte{}},
		{name: "METHOD", path: path, contentType: "text/calendar", payload: method, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}, want: "valid-calendar-object-resource"},
		{name: "malformed date", path: path, contentType: "text/calendar", payload: malformed, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}, want: "valid-calendar-data"},
		{name: "unsupported component", path: path, contentType: "text/calendar", payload: unsupported, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}, want: "supported-calendar-component"},
		{name: "unsupported media", path: path, contentType: "application/x-caldavtest", payload: valid, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}, want: "supported-calendar-data"},
		{name: "unsupported version", path: path, contentType: "text/calendar; version=9.9", payload: version, components: components, componentsPresent: true, media: media, objects: map[string][]byte{}, want: "supported-calendar-data"},
		{name: "duplicate UID", path: path, contentType: "text/calendar", payload: valid, components: components, componentsPresent: true, media: media, objects: map[string][]byte{"/calendars/bob/implicit/other.ics": valid}, want: "no-uid-conflict"},
		{name: "UID changing overwrite", path: path, contentType: "text/calendar", payload: changedUID, components: components, componentsPresent: true, media: media, objects: map[string][]byte{path: valid}, want: "no-uid-conflict"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if got := strictImplicitFailureReference(probe.path, probe.contentType, probe.payload, probe.components, probe.componentsPresent, probe.media, probe.objects); got != probe.want {
				t.Fatalf("precondition = %q, want %q", got, probe.want)
			}
		})
	}
}

func TestStrictImplicitFailureEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		setup        func(*strictSchedulingFake)
		want         harness.Status
		wantDetail   string
		wantRejected int
		wantMessages int
		skipCounts   bool
	}{
		{name: "compliant", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
		}, want: harness.StatusPass, wantRejected: 10, wantMessages: 6},
		{name: "folded and reordered", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.matrixNormalize = true
		}, want: harness.StatusPass, wantRejected: 10, wantMessages: 6},
		{name: "component property absent", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.matrixComponentsPresent = false
		}, want: harness.StatusPass, wantRejected: 8, wantMessages: 5, wantDetail: "unsupported-component variants skipped"},
		{name: "custom media advertised", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitMediaPresent = true
			fake.implicitMedia = []strictImplicitFailureReferenceMedia{{contentType: "text/calendar", version: "2.0"}, {contentType: strictCalendarDataMediaType, version: "2.0"}}
		}, want: harness.StatusPass, wantRejected: 10, wantMessages: 6},
		{name: "wrong status", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "wrong-status"
		}, want: harness.StatusFail, wantDetail: "status", skipCounts: true},
		{name: "wrong precondition", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "wrong-precondition"
		}, want: harness.StatusFail, wantDetail: "DAV:error missing direct child", skipCounts: true},
		{name: "missing precondition", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "missing-precondition"
		}, want: harness.StatusFail, wantDetail: "DAV:error missing direct child", skipCounts: true},
		{name: "wrong precondition namespace", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "wrong-namespace"
		}, want: harness.StatusFail, wantDetail: "DAV:error missing direct child", skipCounts: true},
		{name: "accepted invalid", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "accept"
		}, want: harness.StatusFail, wantDetail: "rejection", skipCounts: true},
		{name: "stored invalid", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "source"
		}, want: harness.StatusFail, wantDetail: "state changed", skipCounts: true},
		{name: "delivery leak", setup: func(fake *strictSchedulingFake) {
			fake.implicitFailureModel = true
			fake.implicitFault = "delivery"
		}, want: harness.StatusFail, wantDetail: "recipient", skipCounts: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19e.17a-implicit-scheduling-failures", profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("implicit failure result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if !profile.skipCounts && (fake.rejected != profile.wantRejected || fake.agentMessages != profile.wantMessages) {
				t.Errorf("rejections/messages = %d/%d, want %d/%d", fake.rejected, fake.agentMessages, profile.wantRejected, profile.wantMessages)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") || strings.Contains(path, "strict-implicit") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
