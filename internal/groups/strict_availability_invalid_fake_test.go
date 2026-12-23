package groups

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

type strictAvailabilityInvalidFake struct {
	mu         sync.Mutex
	fault      string
	calendars  map[string]map[string]bool
	objects    map[string][]byte
	property   strictAvailabilityOverlayPropertyState
	requests   []string
	unexpected []string
	patches    int
}

type strictAvailabilityInvalidSnapshot struct {
	requests   []string
	unexpected []string
	calendars  int
	objects    int
	property   strictAvailabilityOverlayPropertyState
	patches    int
}

func newStrictAvailabilityInvalidFake(fault string) *strictAvailabilityInvalidFake {
	return &strictAvailabilityInvalidFake{
		fault:     fault,
		calendars: map[string]map[string]bool{},
		objects:   map[string][]byte{},
		property: strictAvailabilityOverlayPropertyState{
			value: string(strictAvailabilityDocument("original-invalid@caldavtest.local")), present: true,
		},
	}
}

func (f *strictAvailabilityInvalidFake) snapshot() strictAvailabilityInvalidSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictAvailabilityInvalidSnapshot{
		requests: append([]string(nil), f.requests...), unexpected: append([]string(nil), f.unexpected...),
		calendars: len(f.calendars), objects: len(f.objects), property: f.property, patches: f.patches,
	}
}

func strictAvailabilityInvalidClassifier(body []byte) string {
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return "valid-calendar-data"
	}
	availability := 0
	zones := map[string]bool{}
	for _, component := range root.children {
		switch component.name {
		case "VAVAILABILITY":
			availability++
		case "VTIMEZONE":
			for _, property := range strictAvailabilityProperties(component, "TZID") {
				zones[strings.ToUpper(strings.TrimSpace(property.value))] = true
			}
		default:
			return "valid-calendar-object-resource"
		}
	}
	if availability != 1 {
		return "valid-calendar-object-resource"
	}
	var walk func(*strictAvailabilityComponent, bool) string
	walk = func(component *strictAvailabilityComponent, inZone bool) string {
		inZone = inZone || component.name == "VTIMEZONE"
		for _, property := range component.properties {
			tzid := strings.ToUpper(strings.TrimSpace(property.parameters["TZID"]))
			if tzid != "" && !zones[tzid] {
				return "valid-calendar-object-resource"
			}
			if inZone || tzid != "" {
				continue
			}
			switch property.name {
			case "DTSTART", "DTEND":
				if !strings.HasSuffix(strings.TrimSpace(property.value), "Z") {
					return "valid-calendar-data"
				}
			}
		}
		for _, child := range component.children {
			if result := walk(child, inZone); result != "" {
				return result
			}
		}
		return ""
	}
	if result := walk(root, false); result != "" {
		return result
	}
	var parent *strictAvailabilityComponent
	for _, component := range root.children {
		if component.name == "VAVAILABILITY" {
			parent = component
		}
	}
	if parent == nil {
		return "valid-calendar-object-resource"
	}
	for _, name := range []string{"UID", "DTSTAMP"} {
		if len(strictAvailabilityProperties(parent, name)) != 1 {
			return "valid-calendar-data"
		}
	}
	for _, name := range []string{"DTSTART", "DTEND", "DURATION", "BUSYTYPE", "PRIORITY"} {
		if len(strictAvailabilityProperties(parent, name)) > 1 {
			return "valid-calendar-data"
		}
	}
	startProperties := strictAvailabilityProperties(parent, "DTSTART")
	endProperties := strictAvailabilityProperties(parent, "DTEND")
	durationProperties := strictAvailabilityProperties(parent, "DURATION")
	if len(endProperties) == 1 && len(durationProperties) == 1 || len(durationProperties) == 1 && len(startProperties) == 0 {
		return "valid-calendar-data"
	}
	if len(startProperties) == 1 && len(endProperties) == 1 {
		start, startErr := strictAvailabilityParseTime(startProperties[0].value)
		end, endErr := strictAvailabilityParseTime(endProperties[0].value)
		if startErr != nil || endErr != nil || end.Before(start) {
			return "valid-calendar-data"
		}
	}
	for _, available := range parent.children {
		if available.name != "AVAILABLE" {
			return "valid-calendar-data"
		}
		for _, name := range []string{"UID", "DTSTAMP", "DTSTART"} {
			if len(strictAvailabilityProperties(available, name)) != 1 {
				return "valid-calendar-data"
			}
		}
		ends := strictAvailabilityProperties(available, "DTEND")
		durations := strictAvailabilityProperties(available, "DURATION")
		if len(ends) > 1 || len(durations) > 1 || len(ends) == 1 && len(durations) == 1 || len(available.children) != 0 {
			return "valid-calendar-data"
		}
		if len(ends) == 1 {
			start, startErr := strictAvailabilityParseTime(strictAvailabilityProperties(available, "DTSTART")[0].value)
			end, endErr := strictAvailabilityParseTime(ends[0].value)
			if startErr != nil || endErr != nil || end.Before(start) {
				return "valid-calendar-data"
			}
		}
	}
	return ""
}

func strictAvailabilityInvalidError(w http.ResponseWriter, status int, space, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if precondition == "need-privileges" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>/protected</D:href><D:privilege><D:write/></D:privilege></D:resource></D:need-privileges></D:error>`)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func (f *strictAvailabilityInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	case "MKCALENDAR":
		if f.fault == "fixture-refused" || f.fault == "stored-fixture-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		components, err := strictAvailabilityOverlayFakeComponents(body)
		if err != nil || len(components) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.calendars[path] = components
		w.WriteHeader(http.StatusCreated)
	case "ACL":
		if f.fault == "acl-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.calendars[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "PUT":
		f.servePut(w, path, user, body)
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
		if user == "bob" && strings.HasPrefix(path, "/calendars/alice/") && f.fault != "unauthorized-accept" {
			strictAvailabilityInvalidError(w, http.StatusForbidden, davNamespace, "need-privileges")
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
		f.servePropfind(w, path, user, body)
	case "PROPPATCH":
		f.serveProppatch(w, path, user, body)
	case "REPORT":
		f.serveReport(w, path, body)
	default:
		f.unexpected = append(f.unexpected, r.Method+" "+path+" "+user)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictAvailabilityInvalidFake) servePut(w http.ResponseWriter, path, user string, body []byte) {
	index := strings.LastIndex(path, "/")
	if index <= 0 || f.calendars[path[:index]] == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if user == "bob" && strings.HasPrefix(path, "/calendars/alice/") && f.fault != "unauthorized-accept" {
		strictAvailabilityInvalidError(w, http.StatusForbidden, davNamespace, "need-privileges")
		return
	}
	precondition := strictAvailabilityInvalidClassifier(body)
	if precondition != "" {
		switch f.fault {
		case "accept-invalid", "accept-invalid-property":
			f.objects[path] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusCreated)
			return
		case "mutation-on-refusal", "property-mutation":
			f.objects[path] = append([]byte(nil), body...)
		case "generic-status":
			w.WriteHeader(http.StatusBadRequest)
			return
		case "wrong-precondition":
			precondition = "valid-calendar-data"
		}
		strictAvailabilityInvalidError(w, http.StatusForbidden, caldavNamespace, precondition)
		return
	}
	if strings.Contains(path, "/candidate-") {
		count := strictAvailabilityInvalidCandidateCount(path)
		if f.fault == "complexity-mutation" && count >= 4 {
			f.objects[path] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		if f.fault != "complexity-accepted" && count >= 4 || f.fault == "complexity-generic" && count >= 3 {
			if f.fault == "complexity-generic" {
				w.WriteHeader(http.StatusForbidden)
			} else {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
			}
			return
		}
	}
	if f.fault == "storage-mutation" && strings.HasSuffix(path, "/control.ics") {
		body = []byte(strings.Replace(string(body), "DTEND:20260202T170000Z", "DTEND:20260202T160000Z", 1))
	}
	f.objects[path] = append([]byte(nil), body...)
	w.WriteHeader(http.StatusCreated)
}

func (f *strictAvailabilityInvalidFake) servePropfind(w http.ResponseWriter, path, user string, body []byte) {
	if path == "/inbox/alice" {
		text := string(body)
		if strings.Contains(text, "current-user-privilege-set") {
			privilege := "read"
			if f.fault == "inbox-write-granted" {
				privilege = "write"
			}
			property := `<D:current-user-privilege-set><D:privilege><D:` + privilege + `/></D:privilege></D:current-user-privilege-set>`
			strictAvailabilityFakeMultistatus(w, path+"/", property, 200, "")
			return
		}
		value := `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
		code := 404
		if f.property.present {
			value = strictAvailabilityProperty(f.property.value)
			code = 200
		}
		strictAvailabilityFakeMultistatus(w, path+"/", value, code, "")
		return
	}
	if f.calendars[path] != nil {
		strictAvailabilityFakeMultistatus(w, path, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"><C:comp name="VAVAILABILITY"/></C:supported-calendar-component-set>`, 200, "")
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictAvailabilityInvalidFake) serveProppatch(w http.ResponseWriter, path, user string, body []byte) {
	if path != "/inbox/alice" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.patches++
	property := `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
	if user == "bob" && f.fault != "unauthorized-accept" {
		strictAvailabilityInvalidError(w, http.StatusForbidden, davNamespace, "need-privileges")
		return
	}
	if f.fault == "property-protected" {
		strictAvailabilityFakeMultistatus(w, path+"/", property, 403, "cannot-modify-protected-property")
		return
	}
	if f.fault == "restore-failure" && f.patches > 7 {
		strictAvailabilityFakeMultistatus(w, path+"/", property, 403, "")
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if strictXMLDescendant(root, davNamespace, "remove") != nil {
		f.property = strictAvailabilityOverlayPropertyState{}
		strictAvailabilityFakeMultistatus(w, path+"/", property, 200, "")
		return
	}
	node := strictXMLDescendant(root, caldavNamespace, "calendar-availability")
	if node == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	value := strictXMLText(node)
	precondition := strictAvailabilityInvalidClassifier([]byte(value))
	if precondition != "" && user == "alice" && f.fault != "accept-invalid-property" && f.fault != "property-mutation" {
		strictAvailabilityFakeMultistatus(w, path+"/", property, 403, "")
		return
	}
	f.property = strictAvailabilityOverlayPropertyState{value: value, present: true}
	if precondition != "" {
		code := 403
		if f.fault == "accept-invalid-property" {
			code = 200
		}
		strictAvailabilityFakeMultistatus(w, path+"/", property, code, "")
		return
	}
	strictAvailabilityFakeMultistatus(w, path+"/", property, 200, "")
}

func (f *strictAvailabilityInvalidFake) serveReport(w http.ResponseWriter, path string, body []byte) {
	if f.calendars[path] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	start, end, ok := strictAvailabilityFakeQuery(body)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	stored := false
	for objectPath, objectBody := range f.objects {
		if strings.HasPrefix(objectPath, path+"/") && strings.Contains(string(objectBody), "BEGIN:VAVAILABILITY") {
			stored = true
			break
		}
	}
	var periods []strictAvailabilityPeriod
	if stored {
		periods = strictAvailabilityFakePeriods(start, end)
	}
	if f.fault == "report-mutation" {
		periods = nil
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	response := strictAvailabilityFakeFreeBusy(start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), periods, "")
	if f.fault == "privacy-leak" {
		response = []byte(strings.Replace(string(response), "END:VFREEBUSY", "SUMMARY:Private availability summary\r\nEND:VFREEBUSY", 1))
	}
	_, _ = w.Write(response)
}

func strictAvailabilityInvalidCandidateCount(path string) int {
	name := path[strings.LastIndex(path, "/")+1:]
	value := strings.TrimSuffix(strings.TrimPrefix(name, "candidate-"), ".ics")
	count, _ := strconv.Atoi(value)
	return count
}
