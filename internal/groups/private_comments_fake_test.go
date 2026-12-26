package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/ical"
)

type strictPrivateCommentsCounters struct {
	total       int
	options     int
	mkcalendars int
	puts        int
	gets        int
	propfinds   int
	deletes     int
	messages    int
}

type strictPrivateCommentsFake struct {
	fault               string
	token               bool
	secondUser          bool
	primaryAddress      bool
	calendarHome        bool
	client2             bool
	organizerAddress    bool
	organizerInbox      bool
	componentsPresent   bool
	initialReply        bool
	organizerMode       bool
	clearingMode        bool
	noNoMode            bool
	forgeryMode         bool
	outputMode          bool
	mappingMode         bool
	thirdUser           bool
	client3             bool
	thirdAddress        bool
	thirdHome           bool
	attendeeInbox       bool
	organizerHome       bool
	organizerPaths      map[string]string
	organizerOperations map[string]int
	outputGets          map[string]int
	mappingPaths        map[string]string
	attendeeMessages    int
	counters            strictPrivateCommentsCounters
	messages            int
}

func strictPrivateCommentsFakeBaselineMessage() []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//unrelated//EN\r\nMETHOD:REPLY\r\nBEGIN:VEVENT\r\nUID:unrelated@caldavtest.invalid\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:mailto:bob@example.test\r\nATTENDEE:mailto:alice@example.test\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictPrivateCommentsEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := &strictPrivateCommentsFake{
		fault: fault, token: true, secondUser: true, primaryAddress: true, calendarHome: true, client2: true,
		organizerAddress: true, organizerInbox: true, componentsPresent: true,
		initialReply: fault == "initial-normal-replies" || fault == "initial-reply-extra" || fault == "initial-comment",
	}
	fake.privateComments = private
	fake.secondUser = true
	fake.objects["/calendars/original/keep.ics"] = []byte("baseline")
	fake.objects["/inbox-bob/unrelated.ics"] = strictPrivateCommentsFakeBaselineMessage()
	return private
}

func strictPrivateCommentsFakeComponent(body []byte) string {
	for _, component := range strictSchedulingMatrixComponents(body) {
		if component == "VEVENT" || component == "VTODO" || component == "VJOURNAL" {
			return component
		}
	}
	return ""
}

func strictPrivateCommentsFakeFold(body []byte) []byte {
	lines := []string{}
	for _, line := range ical.Unfold(string(body)) {
		for len(line) > 60 {
			lines = append(lines, line[:60])
			line = " " + line[60:]
		}
		lines = append(lines, line)
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateCommentsFakeDropParameters(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		name, value, _ := strictAllowedChangeLineProperty(line)
		if name == strictPrivateCommentProperty {
			lines[i] = strictPrivateCommentProperty + ":" + value
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func (f *strictPrivateCommentsFake) reply(fake *strictSchedulingFake, payload []byte, component string) []byte {
	method := "REPLY"
	if f.fault == "wrong-method" {
		method = "REQUEST"
	}
	body, _ := strictAllowedChangeEditProperty(payload, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "DTSTAMP", "modify", "20260102T000000Z")
	if component == "VTODO" && f.fault != "missing-request-status" {
		status := "2.0;Success"
		if f.fault == "invalid-request-status" {
			status = "invalid"
		}
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "REQUEST-STATUS", "add", status)
	}
	target := strictAllowedChangeTarget{component: component}
	switch f.fault {
	case "wrong-uid":
		body, _ = strictAllowedChangeEditProperty(body, target, "UID", "modify", "wrong@caldavtest.invalid")
	case "missing-comment":
		body, _ = strictAllowedChangeEditProperty(body, target, strictPrivateCommentProperty, "remove", "")
	case "wrong-comment":
		body, _ = strictAllowedChangeEditProperty(body, target, strictPrivateCommentProperty, "modify", "wrong comment")
	case "drop-params":
		body = strictPrivateCommentsFakeDropParameters(body)
	case "wrong-organizer":
		body, _ = strictAllowedChangeEditProperty(body, target, "ORGANIZER", "modify", "mailto:mallory@example.test")
	case "wrong-attendee":
		body, _ = strictAllowedChangeEditProperty(body, target, "ATTENDEE", "modify", "mailto:mallory@example.test")
	case "wrong-partstat":
		body, _ = strictForceSendSetParameter(body, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", "DECLINED")
	case "duplicate-comment":
		body, _ = strictAgentInsertPropertyLine(body, target, strictPrivateCommentProperty+";LANGUAGE=en;X-FIXTURE=duplicate:duplicate")
	case "missing-dtstamp":
		body, _ = strictAllowedChangeEditProperty(body, target, "DTSTAMP", "remove", "")
	case "invalid-dtstamp":
		body, _ = strictAllowedChangeEditProperty(body, target, "DTSTAMP", "modify", "20260102T000000")
	case "initial-comment":
		body, _ = strictAgentInsertPropertyLine(body, target, strictPrivateCommentProperty+";LANGUAGE=en;X-FIXTURE=initial:unexpected")
	}
	if f.fault == "vtodo-multiple-attendees" && component == "VTODO" {
		body, _ = strictAgentInsertPropertyLine(body, target, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:other@example.test")
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	return body
}

func (f *strictPrivateCommentsFake) deliver(fake *strictSchedulingFake, payload []byte, component string) {
	f.messages++
	f.counters.messages++
	path := fmt.Sprintf("/inbox-bob/private-comment-%04d.ics", f.messages)
	fake.objects[path] = f.reply(fake, payload, component)
}

func (f *strictPrivateCommentsFake) serveOptions(w http.ResponseWriter, path string) {
	f.counters.options++
	w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, PROPFIND, MKCALENDAR")
	if f.fault == "reordered-folded" {
		w.Header().Set("DAV", "1, 2, calendar-access")
		w.Header().Add("DAV", "CALENDARSERVER-PRIVATE-COMMENTS")
	} else if f.fault != "options-missing" && !(f.fault == "options-object-missing" && strings.HasSuffix(path, ".ics")) {
		w.Header().Set("DAV", "1, 2, calendar-access, calendar-schedule, calendarserver-private-comments")
	} else {
		w.Header().Set("DAV", "1, 2, calendar-access, calendar-schedule")
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictPrivateCommentsFake) servePrincipal(w http.ResponseWriter, path string, body []byte) {
	property := `<D:current-user-principal xmlns:D="DAV:"><D:href>/principals/bob/</D:href></D:current-user-principal>`
	text := string(body)
	if strings.Contains(text, "calendar-user-address-set") {
		property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>`
		if !f.organizerAddress {
			property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	if strings.Contains(text, "schedule-inbox-URL") {
		property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/inbox-bob/</D:href></C:schedule-inbox-URL>`
		if !f.organizerInbox {
			property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	if strings.Contains(text, "calendar-home-set") {
		property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/calendars-bob/</D:href></C:calendar-home-set>`
		if !f.organizerHome {
			property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/principals/bob/</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, property)
}

func (f *strictPrivateCommentsFake) serveInbox(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	if f.fault == "inbox-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "inbox-malformed" {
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

func (f *strictPrivateCommentsFake) serveComponents(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	if !f.componentsPresent {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, path)
		return
	}
	components := fake.matrixComponents[path]
	var builder strings.Builder
	builder.WriteString(`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	names := make([]string, 0, len(components))
	for name := range components {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		builder.WriteString(`<C:comp name="` + name + `"/>`)
	}
	builder.WriteString(`</C:supported-calendar-component-set>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, builder.String())
}

func (f *strictPrivateCommentsFake) servePropfind(w http.ResponseWriter, fake *strictSchedulingFake, r *http.Request, path string, body []byte, user string) {
	f.counters.propfinds++
	if user == "bob" && (path == "" || path == "/principals/bob") {
		f.servePrincipal(w, path, body)
		return
	}
	if path == "/inbox-bob" && r.Header.Get("Depth") == "1" {
		f.serveInbox(w, fake, path)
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
	if path == "/calendars" || path == "/inbox-bob" || fake.calendars[path] || fake.objects[path] != nil {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		strictSchedulingWriteResource(w, path, fake.calendars[path] || path == "/calendars" || path == "/inbox-bob", fake.calendars[path])
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateCommentsFake) serveGet(w http.ResponseWriter, fake *strictSchedulingFake, path, user string) {
	f.counters.gets++
	body, ok := fake.objects[path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "stored-comment-missing" && user == "alice" && strings.HasSuffix(path, "/baseline.ics") {
		component := strictPrivateCommentsFakeComponent(body)
		if component != "" && len(strictICalProperties(body, strictPrivateCommentProperty)) != 0 {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentProperty, "remove", "")
		}
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (f *strictPrivateCommentsFake) servePut(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, user string) {
	f.counters.puts++
	if user != "alice" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	component := strictPrivateCommentsFakeComponent(body)
	if component == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	comments := strictICalProperties(body, strictPrivateCommentProperty)
	_, exists := fake.objects[path]
	if f.fault == "baseline-refused" && len(comments) == 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	fake.objects[path] = append([]byte(nil), body...)
	if len(comments) == 0 {
		if f.initialReply {
			count := 1
			if f.fault == "initial-reply-extra" {
				count = 2
			}
			for i := 0; i < count; i++ {
				f.deliver(fake, body, component)
			}
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	if len(comments) != 1 || !exists {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	count := 1
	if f.fault == "missing-reply" {
		count = 0
	} else if f.fault == "extra-reply" {
		count = 2
	}
	for i := 0; i < count; i++ {
		f.deliver(fake, body, component)
	}
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateCommentsFake) serveDelete(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	f.counters.deletes++
	if f.fault == "cleanup-refused" && fake.calendars[path] && strings.Contains(path, "strict-private-comments-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fake.objects[path] != nil {
		if f.fault != "cleanup-hidden-residual" || !strings.HasSuffix(path, "/baseline.ics") {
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

func (f *strictPrivateCommentsFake) serveHTTP(fake *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) {
	f.counters.total++
	if f.mappingMode {
		f.serveMappingHTTP(fake, w, r, path)
		return
	}
	if f.organizerMode {
		f.serveOrganizerHTTP(fake, w, r, path)
		return
	}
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
		if f.fault == "vjournal-only" {
			components = map[string]bool{"VJOURNAL": true}
		}
		fake.calendars[path] = true
		if fake.matrixComponents == nil {
			fake.matrixComponents = map[string]map[string]bool{}
		}
		fake.matrixComponents[path] = components
		w.WriteHeader(http.StatusCreated)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		f.servePropfind(w, fake, r, path, body, user)
	case "GET":
		f.serveGet(w, fake, path, user)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.servePut(w, fake, path, body, user)
	case "DELETE":
		f.serveDelete(w, fake, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrivateCommentsFake) snapshot(fake *strictSchedulingFake) (strictPrivateCommentsCounters, int, int, int, bool) {
	calendars := 0
	objects := 0
	messages := 0
	for path := range fake.calendars {
		if strings.Contains(path, "strict-private-comments-") {
			calendars++
		}
	}
	for path := range fake.objects {
		if strings.Contains(path, "strict-private-comments-") {
			objects++
		}
		if strings.HasPrefix(path, "/inbox-bob/private-comment-") || f.clearingMode && strings.HasPrefix(path, "/inbox/attendee-cancel-") || f.outputMode && strings.HasPrefix(path, "/inbox/attendee-request-") {
			messages++
		}
	}
	baseline := fake.calendars["/calendars/original"] && string(fake.objects["/calendars/original/keep.ics"]) == "baseline" && string(fake.objects["/inbox-bob/unrelated.ics"]) == string(strictPrivateCommentsFakeBaselineMessage())
	if f.organizerMode {
		baseline = baseline && fake.calendars["/calendars-bob/original"] && string(fake.objects["/calendars-bob/original/keep.ics"]) == "baseline"
	}
	if f.mappingMode {
		baseline = baseline && fake.calendars["/calendars-charlie/original"] && string(fake.objects["/calendars-charlie/original/keep.ics"]) == "baseline"
	}
	if f.clearingMode {
		baseline = baseline && string(fake.objects["/inbox/unrelated.ics"]) == string(strictPrivateCommentsFakeBaselineMessage())
	}
	return f.counters, calendars, objects, messages, baseline
}
