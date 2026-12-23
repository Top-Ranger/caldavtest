package groups

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type strictAvailabilityFake struct {
	mu                   sync.Mutex
	fault                string
	calendars            map[string]map[string]bool
	objects              map[string][]byte
	availability         string
	availabilitySet      bool
	requests             []string
	unexpected           []string
	putCount             int
	complexityWrites     int
	patchCount           int
	restoreFailed        bool
	propertyFaultApplied bool
	cleanupResidual      bool
}

type strictAvailabilitySnapshot struct {
	requests        []string
	unexpected      []string
	calendars       int
	objects         int
	availability    string
	availabilitySet bool
}

func newStrictAvailabilityFake(fault string) *strictAvailabilityFake {
	return &strictAvailabilityFake{
		fault:           fault,
		calendars:       map[string]map[string]bool{},
		objects:         map[string][]byte{},
		availability:    string(strictAvailabilityDocument("original-availability@caldavtest.local")),
		availabilitySet: true,
	}
}

func (f *strictAvailabilityFake) snapshot() strictAvailabilitySnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictAvailabilitySnapshot{
		requests:        append([]string(nil), f.requests...),
		unexpected:      append([]string(nil), f.unexpected...),
		calendars:       len(f.calendars),
		objects:         len(f.objects),
		availability:    f.availability,
		availabilitySet: f.availabilitySet,
	}
}

func strictAvailabilityFakePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

func strictAvailabilityFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if user == "bob" {
		return "bob"
	}
	return "alice"
}

func strictAvailabilityFakeStatus(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d Status", code)
}

func strictAvailabilityFakeMultistatus(w http.ResponseWriter, path, property string, code int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>%s</D:status>`, xmlEsc(path), property, strictAvailabilityFakeStatus(code))
	if precondition != "" {
		_, _ = fmt.Fprintf(w, `<D:error><D:%s/></D:error>`, precondition)
	}
	_, _ = fmt.Fprint(w, `</D:propstat></D:response></D:multistatus>`)
}

func strictAvailabilityFakePrincipal(w http.ResponseWriter, user, property string) {
	path := "/principals/" + user + "/"
	value := ""
	switch {
	case strings.Contains(property, "current-user-principal"):
		value = `<D:current-user-principal><D:href>` + path + `</D:href></D:current-user-principal>`
	case strings.Contains(property, "calendar-user-address-set"):
		value = `<C:calendar-user-address-set><D:href>mailto:` + user + `@example.test</D:href></C:calendar-user-address-set>`
	case strings.Contains(property, "calendar-home-set"):
		value = `<C:calendar-home-set><D:href>/calendars/` + user + `/</D:href></C:calendar-home-set>`
	case strings.Contains(property, "schedule-inbox-URL"):
		value = `<C:schedule-inbox-URL><D:href>/inbox/` + user + `/</D:href></C:schedule-inbox-URL>`
	case strings.Contains(property, "schedule-outbox-URL"):
		value = `<C:schedule-outbox-URL><D:href>/outbox/` + user + `/</D:href></C:schedule-outbox-URL>`
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, value)
}

func strictAvailabilityFakeFreeBusy(start, end string, periods []strictAvailabilityPeriod, method string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	if method != "" {
		lines = append(lines, "METHOD:"+method)
	}
	lines = append(lines, "BEGIN:VFREEBUSY", "UID:availability-freebusy@caldavtest.local", "DTSTAMP:20260202T000000Z", "DTSTART:"+start, "DTEND:"+end)
	for _, period := range periods {
		lines = append(lines, "FREEBUSY;FBTYPE="+period.kind+":"+period.start.UTC().Format("20060102T150405Z")+"/"+period.end.UTC().Format("20060102T150405Z"))
	}
	lines = append(lines, "END:VFREEBUSY", "END:VCALENDAR")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictAvailabilityFakeFreeBusyDuration(start, end string, periods []strictAvailabilityPeriod, method string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	if method != "" {
		lines = append(lines, "METHOD:"+method)
	}
	lines = append(lines, "BEGIN:VFREEBUSY", "UID:availability-freebusy@caldavtest.local", "DTSTAMP:20260202T000000Z", "DTSTART:"+start, "DTEND:"+end)
	for _, period := range periods {
		lines = append(lines, "FREEBUSY;FBTYPE="+period.kind+":"+period.start.UTC().Format("20060102T150405Z")+"/"+strictAvailabilityFakeDuration(period.end.Sub(period.start)))
	}
	lines = append(lines, "END:VFREEBUSY", "END:VCALENDAR")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictAvailabilityFakePeriods(start, end time.Time) []strictAvailabilityPeriod {
	dayStart := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	dayEnd := time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)
	availableStart := time.Date(2026, 2, 2, 9, 0, 0, 0, time.UTC)
	availableEnd := time.Date(2026, 2, 2, 17, 0, 0, 0, time.UTC)
	if !start.Before(dayEnd) || !end.After(dayStart) {
		return nil
	}
	periods := []strictAvailabilityPeriod{}
	firstEnd := availableStart
	if end.Before(firstEnd) {
		firstEnd = end
	}
	firstStart := start
	if firstStart.Before(dayStart) {
		firstStart = dayStart
	}
	if firstStart.Before(firstEnd) {
		periods = append(periods, strictAvailabilityPeriod{start: firstStart, end: firstEnd, kind: "BUSY-UNAVAILABLE"})
	}
	secondStart := availableEnd
	if start.After(secondStart) {
		secondStart = start
	}
	secondEnd := end
	if secondEnd.After(dayEnd) {
		secondEnd = dayEnd
	}
	if secondStart.Before(secondEnd) {
		periods = append(periods, strictAvailabilityPeriod{start: secondStart, end: secondEnd, kind: "BUSY-UNAVAILABLE"})
	}
	return periods
}

func strictAvailabilityFakeQuery(body []byte) (time.Time, time.Time, bool) {
	text := string(body)
	startText := ""
	endText := ""
	if index := strings.Index(text, `start="`); index >= 0 {
		text = text[index+len(`start="`):]
		if end := strings.Index(text, `"`); end >= 0 {
			startText = text[:end]
		}
	}
	text = string(body)
	if index := strings.Index(text, `end="`); index >= 0 {
		text = text[index+len(`end="`):]
		if end := strings.Index(text, `"`); end >= 0 {
			endText = text[:end]
		}
	}
	start, startErr := strictAvailabilityParseTime(startText)
	end, endErr := strictAvailabilityParseTime(endText)
	return start, end, startErr == nil && endErr == nil && start.Before(end)
}

func (f *strictAvailabilityFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictAvailabilityFakePath(r.URL.Path)
	user := strictAvailabilityFakeUser(r)
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, r.Method+" "+path+" "+user)

	if r.Method == "PROPFIND" && (path == "/" || path == "/principals/alice" || path == "/principals/bob") {
		principalUser := user
		if path != "/" {
			principalUser = strings.TrimPrefix(path, "/principals/")
		}
		strictAvailabilityFakePrincipal(w, principalUser, string(body))
		return
	}

	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2, calendar-access, calendar-availability, calendar-auto-schedule")
		if f.fault == "missing-token" {
			w.Header().Set("DAV", "1, 2, calendar-access, calendar-auto-schedule")
		}
		w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCALENDAR, PROPFIND, PROPPATCH, REPORT, POST")
		w.WriteHeader(http.StatusOK)
	case "MKCALENDAR":
		if !strings.HasPrefix(path, "/calendars/"+user+"/") {
			f.unexpected = append(f.unexpected, "cross-home MKCALENDAR "+path+" "+user)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "fixture-refused" || f.fault == "itip-fixture-refused" && user == "bob" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		components := map[string]bool{"VAVAILABILITY": true, "VEVENT": true}
		if f.fault == "missing-component" {
			components["VAVAILABILITY"] = false
		}
		f.calendars[path] = components
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		if !strings.HasPrefix(path, "/calendars/"+user+"/") {
			f.unexpected = append(f.unexpected, "cross-home PUT "+path+" "+user)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parent := path[:strings.LastIndex(path, "/")]
		if f.calendars[parent] == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.putCount++
		if strings.Contains(path, "/complexity-") {
			f.complexityWrites++
		}
		if f.fault == "itip-put-refused" && user == "bob" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "complexity-control-mutation" && f.complexityWrites >= 2 {
			for objectPath, objectBody := range f.objects {
				if strings.Contains(objectPath, "/complexity-control.ics") {
					f.objects[objectPath] = []byte(strings.Replace(string(objectBody), "BUSYTYPE:BUSY-UNAVAILABLE", "BUSYTYPE:BUSY", 1))
				}
			}
		}
		if f.complexityWrites >= 2 && (f.fault == "complexity-limit" || f.fault == "complexity-mutation" || f.fault == "complexity-generic") {
			if f.fault == "complexity-mutation" {
				f.objects[path] = append([]byte(nil), body...)
			}
			if f.fault == "complexity-generic" {
				w.WriteHeader(http.StatusForbidden)
			} else {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
			}
			return
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(http.StatusCreated)
	case "GET":
		if body, ok := f.objects[path]; ok {
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
		if f.calendars[path] != nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "DELETE":
		if f.fault == "cleanup-residual" && user == "bob" {
			w.WriteHeader(http.StatusConflict)
			return
		}
		delete(f.objects, path)
		delete(f.calendars, path)
		prefix := path + "/"
		for candidate := range f.objects {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.objects, candidate)
			}
		}
		for candidate := range f.calendars {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.calendars, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		f.servePropfind(w, r, path, user, body)
	case "PROPPATCH":
		f.serveProppatch(w, path, user, body)
	case "REPORT":
		f.serveReport(w, path, body)
	case "POST":
		f.servePost(w, path, user, body)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+path)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictAvailabilityFake) servePropfind(w http.ResponseWriter, r *http.Request, path, user string, body []byte) {
	if f.calendars[path] != nil && strings.Contains(string(body), "supported-calendar-component-set") {
		components := f.calendars[path]
		var property strings.Builder
		property.WriteString(`<C:supported-calendar-component-set>`)
		for name, present := range components {
			if present {
				_, _ = fmt.Fprintf(&property, `<C:comp name="%s"/>`, name)
			}
		}
		property.WriteString(`</C:supported-calendar-component-set>`)
		strictAvailabilityFakeMultistatus(w, path, property.String(), 200, "")
		return
	}
	if path == "/inbox/"+user {
		text := string(body)
		allprop := strings.Contains(text, "allprop")
		property := `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
		code := 404
		if f.availabilitySet && (!allprop || f.fault == "allprop-include") {
			property = strictAvailabilityProperty(f.availability)
			code = 200
		}
		if allprop && !f.availabilitySet {
			property = `<D:displayname>Inbox</D:displayname>`
			code = 200
		}
		strictAvailabilityFakeMultistatus(w, path+"/", property, code, "")
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictAvailabilityFake) serveProppatch(w http.ResponseWriter, path, user string, body []byte) {
	if path != "/inbox/"+user {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.patchCount++
	if f.fault == "protected" || f.fault == "generic-refusal" {
		precondition := ""
		if f.fault == "protected" {
			precondition = "cannot-modify-protected-property"
		}
		strictAvailabilityFakeMultistatus(w, path+"/", `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, 403, precondition)
		return
	}
	if f.fault == "restore-failure" && f.patchCount > 1 && !f.restoreFailed {
		f.restoreFailed = true
		strictAvailabilityFakeMultistatus(w, path+"/", `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, 403, "")
		return
	}
	text := string(body)
	if strings.Contains(text, "<remove") || strings.Contains(text, ":remove") {
		f.availabilitySet = false
		f.availability = ""
	} else {
		start := strings.Index(text, "<C:calendar-availability")
		end := strings.Index(text, "</C:calendar-availability>")
		if start < 0 || end < 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		root, err := strictParseXML(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		property := strictXMLDescendant(root, caldavNamespace, "calendar-availability")
		if property == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value := strictXMLText(property)
		if f.fault == "invalid-property" && !f.propertyFaultApplied {
			f.propertyFaultApplied = true
			value = strings.Replace(value, "END:VAVAILABILITY", "BEGIN:VEVENT\r\nUID:invalid@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VEVENT\r\nEND:VAVAILABILITY", 1)
		}
		f.availability = value
		f.availabilitySet = true
	}
	strictAvailabilityFakeMultistatus(w, path+"/", `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, 200, "")
}

func (f *strictAvailabilityFake) serveReport(w http.ResponseWriter, path string, body []byte) {
	if f.calendars[path] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	start, end, ok := strictAvailabilityFakeQuery(body)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	periods := strictAvailabilityFakePeriods(start, end)
	storedAvailability := false
	for objectPath, objectBody := range f.objects {
		if strings.HasPrefix(objectPath, path+"/") && strings.Contains(string(objectBody), "BEGIN:VAVAILABILITY") {
			storedAvailability = true
			break
		}
	}
	if !storedAvailability {
		periods = nil
	}
	if f.fault == "available-control-busy" && start.Hour() == 10 {
		periods = []strictAvailabilityPeriod{{start: start, end: end, kind: "BUSY-UNAVAILABLE"}}
	}
	if f.fault == "ignore-report" {
		periods = nil
	}
	if f.fault == "duration-periods" && len(periods) > 0 {
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(strictAvailabilityFakeFreeBusyDuration(start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), periods, ""))
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(strictAvailabilityFakeFreeBusy(start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), periods, ""))
}

func strictAvailabilityFakeDuration(duration time.Duration) string {
	if duration%(7*24*time.Hour) == 0 {
		return fmt.Sprintf("P%dW", duration/(7*24*time.Hour))
	}
	if duration%time.Hour == 0 {
		return fmt.Sprintf("PT%dH", duration/time.Hour)
	}
	if duration%time.Minute == 0 {
		return fmt.Sprintf("PT%dM", duration/time.Minute)
	}
	return fmt.Sprintf("PT%dS", duration/time.Second)
}

func (f *strictAvailabilityFake) servePost(w http.ResponseWriter, path, user string, body []byte) {
	if path != "/outbox/"+user {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "itip-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	values := func(name string) string {
		properties := strictSchedulingMatrixProperties(body, "VFREEBUSY", name)
		if len(properties) == 0 {
			return ""
		}
		return properties[0].Value
	}
	recipient := values("ATTENDEE")
	organizer := values("ORGANIZER")
	start := values("DTSTART")
	end := values("DTEND")
	periods := strictAvailabilityFakePeriods(time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC))
	recipientUser := "alice"
	if strings.Contains(recipient, "bob@") {
		recipientUser = "bob"
	}
	storedAvailability := false
	for objectPath, objectBody := range f.objects {
		if strings.HasPrefix(objectPath, "/calendars/"+recipientUser+"/") && strings.Contains(string(objectBody), "BEGIN:VAVAILABILITY") {
			storedAvailability = true
			break
		}
	}
	if !storedAvailability || f.fault == "ignore-itip" {
		periods = nil
	}
	reply := strictAvailabilityFakeFreeBusy(start, end, periods, "REPLY")
	if f.fault == "itip-duration-periods" {
		reply = strictAvailabilityFakeFreeBusyDuration(start, end, periods, "REPLY")
	}
	text := string(reply)
	text = strings.Replace(text, "UID:availability-freebusy@caldavtest.local", "UID:"+values("UID"), 1)
	text = strings.Replace(text, "END:VFREEBUSY", "ORGANIZER:"+organizer+"\r\nATTENDEE:"+recipient+"\r\nEND:VFREEBUSY", 1)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>2.0;Success</C:request-status><C:calendar-data>%s</C:calendar-data></C:response></C:schedule-response>`, xmlEsc(recipient), xmlEsc(text))
}
