package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

func strictPrivateCommentOrganizerEnableFake(fake *strictSchedulingFake, fault string) *strictPrivateCommentsFake {
	private := strictPrivateCommentsEnableFake(fake, fault)
	private.organizerMode = true
	private.organizerHome = true
	private.organizerPaths = map[string]string{}
	private.organizerOperations = map[string]int{}
	fake.calendars["/calendars-bob/original"] = true
	fake.objects["/calendars-bob/original/keep.ics"] = []byte("baseline")
	return private
}

func (f *strictPrivateCommentsFake) serveOrganizerCollection(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	if f.fault == "home-malformed" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	if f.fault == "home-refused" && path == "/calendars-bob" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	strictSchedulingWriteResource(w, path, true, false)
	candidates := map[string]bool{}
	for candidate := range fake.calendars {
		if strictSchedulingImmediate(path, candidate) {
			candidates[candidate] = true
		}
	}
	for candidate := range fake.objects {
		if strictSchedulingImmediate(path, candidate) {
			candidates[candidate] = true
		}
	}
	paths := make([]string, 0, len(candidates))
	for candidate := range candidates {
		paths = append(paths, candidate)
	}
	sort.Strings(paths)
	for _, candidate := range paths {
		collection := fake.calendars[candidate]
		strictSchedulingWriteResource(w, candidate, collection, collection)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictPrivateCommentsFake) serveOrganizerPropfind(w http.ResponseWriter, fake *strictSchedulingFake, r *http.Request, path string, body []byte, user string) {
	f.counters.propfinds++
	if user == "bob" && (path == "" || path == "/principals/bob") {
		f.servePrincipal(w, path, body)
		return
	}
	if path == "/inbox-bob" && r.Header.Get("Depth") == "1" {
		f.serveInbox(w, fake, path)
		return
	}
	if f.clearingMode && path == "/inbox" && r.Header.Get("Depth") == "1" {
		f.serveClearingAttendeeInbox(w, fake, path)
		return
	}
	if (path == "/calendars" || path == "/calendars-bob") && r.Header.Get("Depth") == "1" {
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
	if path == "/calendars" || path == "/calendars-bob" || path == "/inbox-bob" || f.clearingMode && path == "/inbox" || fake.calendars[path] || fake.objects[path] != nil {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		collection := fake.calendars[path] || path == "/calendars" || path == "/calendars-bob" || path == "/inbox-bob" || f.clearingMode && path == "/inbox"
		strictSchedulingWriteResource(w, path, collection, fake.calendars[path])
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateCommentsFake) serveOrganizerGet(w http.ResponseWriter, fake *strictSchedulingFake, path, user string) {
	f.counters.gets++
	body, ok := fake.objects[path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	component := strictPrivateCommentsFakeComponent(body)
	operation := f.organizerOperations[component]
	if user == "bob" && strings.Contains(path, "strict-private-comments-organizer-") && operation > 0 {
		if f.fault == "organizer-object-missing" || f.clearingMode && operation >= 3 && f.fault == "removal-object-missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault == "organizer-object-wrong-uid" {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, "UID", "modify", "wrong@caldavtest.invalid")
		}
		if f.outputMode && operation >= 3 {
			f.outputGets[component]++
			if f.fault == "output-final-non-utc" && f.outputGets[component] >= 2 {
				body = strictPrivateCommentOutputFakeStoredMutation(body, component, "output-stored-non-utc")
			}
		}
	}
	if f.fault == "reordered-folded" {
		body = strictPrivateCommentsFakeFold(body)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func strictPrivateCommentOrganizerFakeParameter(parameter strictPrivateCommentOrganizerParameter) string {
	value := parameter.value
	if parameter.quoted || parameter.name == "ALTREP" {
		value = `"` + value + `"`
	}
	return parameter.name + "=" + value
}

func (f *strictPrivateCommentsFake) processOrganizerComment(fake *strictSchedulingFake, payload []byte, component string, operation int) {
	path := f.organizerPaths[component]
	if path == "" || f.fault == "organizer-comment-missing" && operation == 1 || f.fault == "organizer-update-missing" && operation > 1 {
		return
	}
	sources := strictPrivateCommentOrganizerProperties(payload, component, strictPrivateCommentProperty)
	if len(sources) != 1 {
		return
	}
	source := sources[0]
	body := fake.objects[path]
	keepExisting := f.fault == "organizer-update-duplicate" && operation > 1
	if len(strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)) == 1 && !keepExisting {
		body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateAttendeeCommentProperty, "remove", "")
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	if f.fault == "organizer-comment-stale-dtstamp" {
		stamp = "20000101T000000Z"
	}
	if f.fault == "organizer-comment-invalid-dtstamp" {
		stamp = "20260102T000000"
	}
	stampLine := strictPrivateAttendeeCommentDTSTAMP + "=" + stamp
	if f.fault == "organizer-comment-quoted-dtstamp" {
		stampLine = strictPrivateAttendeeCommentDTSTAMP + `="` + stamp + `"`
	}
	ref := "mailto:alice@example.test"
	if f.fault == "organizer-comment-wrong-ref" {
		ref = "mailto:mallory@example.test"
	}
	refLine := strictPrivateAttendeeCommentRef + `="` + ref + `"`
	if f.fault == "organizer-comment-unquoted-ref" {
		refLine = strictPrivateAttendeeCommentRef + "=" + ref
	}
	includeStamp := f.fault != "organizer-comment-missing-dtstamp"
	includeRef := f.fault != "organizer-comment-missing-ref"
	parameters := []string{}
	if f.fault == "reordered-folded" {
		if includeRef {
			parameters = append(parameters, refLine)
		}
		if includeStamp {
			parameters = append(parameters, stampLine)
		}
	} else {
		if includeStamp {
			parameters = append(parameters, stampLine)
		}
		if includeRef {
			parameters = append(parameters, refLine)
		}
	}
	if f.fault == "organizer-comment-duplicate-dtstamp" {
		parameters = append(parameters, stampLine)
	}
	if f.fault == "organizer-comment-duplicate-ref" {
		parameters = append(parameters, refLine)
	}
	copyAll := f.clearingMode && f.fault != "no-optional-copy" || f.fault == "copy-optional" || f.fault == "reordered-folded"
	for _, parameter := range source.parameters {
		include := copyAll || f.fault == "copy-language" && parameter.name == "LANGUAGE" || f.fault == "organizer-comment-wrong-optional" && parameter.name == "LANGUAGE" || f.fault == "organizer-comment-duplicate-optional" && parameter.name == "LANGUAGE"
		if !include {
			continue
		}
		if f.fault == "organizer-comment-wrong-optional" && parameter.name == "LANGUAGE" {
			parameter.value = "fr"
		}
		parameters = append(parameters, strictPrivateCommentOrganizerFakeParameter(parameter))
	}
	if f.fault == "organizer-comment-unexpected-param" {
		parameters = append(parameters, "X-FIXTURE-INVENTED=unexpected")
	}
	if f.fault == "organizer-comment-duplicate-optional" {
		parameters = append(parameters, "LANGUAGE=en")
	}
	if f.fault == "organizer-comment-stale-optional" && operation > 1 {
		parameters = append(parameters, `ALTREP="https://example.test/`+strings.ToLower(component)+`/initial"`)
	}
	value := source.value
	if f.fault == "organizer-comment-wrong-value" {
		value = "wrong comment"
	}
	line := strictPrivateAttendeeCommentProperty + ";" + strings.Join(parameters, ";") + ":" + value
	body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
	if f.fault == "organizer-comment-duplicate" {
		body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: component}, line)
	}
	fake.objects[path] = body
}

func (f *strictPrivateCommentsFake) serveOrganizerPut(w http.ResponseWriter, fake *strictSchedulingFake, path string, body []byte, user string) {
	f.counters.puts++
	component := strictPrivateCommentsFakeComponent(body)
	if component == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	comments := strictICalProperties(body, strictPrivateCommentProperty)
	_, exists := fake.objects[path]
	if user == "bob" {
		if f.outputMode && exists {
			f.serveOutputOrganizerUpdate(w, fake, path, body, component)
			return
		}
		if f.forgeryMode && (exists || len(strictICalProperties(body, strictPrivateAttendeeCommentProperty)) != 0) {
			f.serveForgeryPut(w, fake, path, body, user, component)
			return
		}
		if !strings.Contains(path, "strict-private-comments-organizer-") || !strings.HasSuffix(path, "/organizer.ics") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.clearingMode && exists {
			f.serveClearingRemoval(w, fake, path, body, component)
			return
		}
		if f.fault == "organizer-baseline-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fake.objects[path] = append([]byte(nil), body...)
		f.organizerPaths[component] = path
		w.WriteHeader(http.StatusCreated)
		return
	}
	if user != "alice" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.outputMode && exists && len(comments) == 1 {
		f.serveOutputAttendeeComment(w, fake, path, body, component)
		return
	}
	if f.forgeryMode && len(comments) > 1 {
		f.serveForgeryPut(w, fake, path, body, user, component)
		return
	}
	if f.fault == "baseline-refused" && len(comments) == 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.noNoMode && exists && len(comments) == 0 {
		f.serveNoNoAttendee(w, fake, path, body, component)
		return
	}
	if f.clearingMode && exists && len(comments) == 0 {
		f.serveClearingAttendeeClear(w, fake, path, body, component)
		return
	}
	fake.objects[path] = append([]byte(nil), body...)
	if len(comments) == 0 {
		if f.initialReply && component != "VJOURNAL" {
			if f.noNoMode {
				f.deliverNoNo(fake, body, component)
			} else {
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
	f.organizerOperations[component]++
	operation := f.organizerOperations[component]
	count := 1
	if f.fault == "missing-reply" {
		count = 0
	} else if f.fault == "extra-reply" {
		count = 2
	}
	for i := 0; i < count; i++ {
		f.deliver(fake, body, component)
	}
	if count > 0 {
		f.processOrganizerComment(fake, body, component, operation)
	}
	if f.fault == "alternate-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateCommentsFake) serveOrganizerDelete(w http.ResponseWriter, fake *strictSchedulingFake, path string) {
	f.counters.deletes++
	if f.fault == "cleanup-refused" && fake.calendars[path] && strings.Contains(path, "strict-private-comments-") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if fake.objects[path] != nil {
		hidden := strings.HasSuffix(path, "/baseline.ics") || strings.HasSuffix(path, "/organizer.ics")
		if f.fault != "cleanup-hidden-residual" || !hidden {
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

func (f *strictPrivateCommentsFake) serveOrganizerHTTP(fake *strictSchedulingFake, w http.ResponseWriter, r *http.Request, path string) {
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
		f.serveOrganizerPropfind(w, fake, r, path, body, user)
	case "GET":
		f.serveOrganizerGet(w, fake, path, user)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.serveOrganizerPut(w, fake, path, body, user)
	case "DELETE":
		f.serveOrganizerDelete(w, fake, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
