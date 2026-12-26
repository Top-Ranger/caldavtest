package groups

import (
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
)

const (
	strictPrivateEventsTransitionOutbox      = "/calendars/alice/outbox/"
	strictPrivateEventsTransitionInbox       = "/calendars/alice/inbox/"
	strictPrivateEventsTransitionSecondInbox = "/calendars/bob/inbox/"
)

type strictPrivateEventsTransitionCounters struct {
	total       int
	mkcalendars int
	acl         int
	puts        int
	gets        int
	propfinds   int
	deletes     int
	copies      int
	moves       int
	posts       int
	proppatches int
}

type strictPrivateEventsTransitionFake struct {
	mu               sync.Mutex
	fault            string
	calendars        map[string]bool
	objects          map[string][]byte
	access           map[string]string
	acls             map[string][]*strictXMLNode
	granted          map[string]bool
	owners           map[string]string
	messages         map[string]map[string][]byte
	baselineMessages map[string]map[string][]byte
	baselineACL      []*strictXMLNode
	counters         strictPrivateEventsTransitionCounters
}

func strictPrivateEventsTransitionMessage(uid, summary string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//transition fake//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20990202T090000Z\r\nDTEND:20990202T100000Z\r\nORGANIZER:mailto:alice@example.test\r\nATTENDEE:mailto:bob@example.test\r\nSUMMARY:" + summary + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictPrivateEventsTransitionBaselineMessages() map[string]map[string][]byte {
	return map[string]map[string][]byte{
		strictPrivateEventsTransitionOutbox: {
			strictPrivateEventsTransitionOutbox + "baseline.ics": strictPrivateEventsTransitionMessage("baseline-outbox@caldavtest.invalid", "unrelated outbox baseline"),
		},
		strictPrivateEventsTransitionInbox: {
			strictPrivateEventsTransitionInbox + "baseline.ics": strictPrivateEventsTransitionMessage("baseline-inbox@caldavtest.invalid", "unrelated inbox baseline"),
		},
		strictPrivateEventsTransitionSecondInbox: {
			strictPrivateEventsTransitionSecondInbox + "baseline.ics": strictPrivateEventsTransitionMessage("baseline-second-inbox@caldavtest.invalid", "unrelated second inbox baseline"),
		},
	}
}

func newStrictPrivateEventsTransitionFake(fault string) *strictPrivateEventsTransitionFake {
	root, err := strictParseXML([]byte(strictPrivateEventsPublicBaselineACL))
	if err != nil {
		panic(err)
	}
	baseline := append([]*strictXMLNode(nil), root.Children...)
	messages := strictPrivateEventsTransitionBaselineMessages()
	return &strictPrivateEventsTransitionFake{
		fault:            fault,
		calendars:        map[string]bool{"/calendars/alice/unrelated/": true},
		objects:          map[string][]byte{"/calendars/alice/unrelated/keep.ics": []byte("baseline")},
		access:           map[string]string{},
		acls:             map[string][]*strictXMLNode{"/calendars/alice/unrelated/": append([]*strictXMLNode(nil), baseline...)},
		granted:          map[string]bool{},
		owners:           map[string]string{"/calendars/alice/unrelated/": "/principals/alice/"},
		messages:         messages,
		baselineMessages: strictPrivateEventsTransitionBaselineMessages(),
		baselineACL:      baseline,
	}
}

func (f *strictPrivateEventsTransitionFake) dynamic(path string) bool {
	return strings.Contains(path, "strict-private-events-transition-")
}

func (f *strictPrivateEventsTransitionFake) multistatus(w http.ResponseWriter, responses ...string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrivateEventsMultistatus(responses...))
}

func (f *strictPrivateEventsTransitionFake) response(path string, propstats ...string) string {
	return strictPrivateEventsPublicResponse(path, propstats...)
}

func (f *strictPrivateEventsTransitionFake) aclProperty(path string) string {
	var builder strings.Builder
	builder.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range f.acls[path] {
		value, err := strictPrivateEventsPublicRenderXML(ace)
		if err != nil {
			panic(err)
		}
		builder.WriteString(value)
	}
	builder.WriteString(`</D:acl>`)
	return builder.String()
}

func (f *strictPrivateEventsTransitionFake) ownerProperty(path string) string {
	owner := f.owners[path]
	if owner == "" {
		return `<D:owner xmlns:D="DAV:"/>`
	}
	return `<D:owner xmlns:D="DAV:"><D:href>` + xmlEsc(owner) + `</D:href></D:owner>`
}

func (f *strictPrivateEventsTransitionFake) schedulingCollection(path string) bool {
	_, ok := f.messages[path]
	return ok
}

func (f *strictPrivateEventsTransitionFake) message(path string) ([]byte, bool) {
	for _, messages := range f.messages {
		if body, ok := messages[path]; ok {
			return body, true
		}
	}
	return nil, false
}

func (f *strictPrivateEventsTransitionFake) serveSchedulingPropfind(w http.ResponseWriter, path string) {
	responses := []string{f.response(path, strictPrivateEventsPublicPropstat(`<D:resourcetype><D:collection/></D:resourcetype>`, 200))}
	paths := make([]string, 0, len(f.messages[path]))
	for href := range f.messages[path] {
		paths = append(paths, href)
	}
	sort.Strings(paths)
	for _, href := range paths {
		responses = append(responses, f.response(href, strictPrivateEventsPublicPropstat(`<D:resourcetype/>`, 200)))
	}
	f.multistatus(w, responses...)
}

func (f *strictPrivateEventsTransitionFake) objectPrivileges(path string) (bool, bool) {
	switch f.access[path] {
	case "PUBLIC":
		return true, true
	case "PRIVATE":
		if f.fault == "transition-private-write-granted" {
			return false, true
		}
		return false, false
	case "CONFIDENTIAL", "RESTRICTED":
		if f.fault == "transition-partial-write-granted" {
			return true, true
		}
		return true, false
	default:
		return true, f.granted[strings.TrimSuffix(path[:strings.LastIndex(path, "/")], "/")]
	}
}

func (f *strictPrivateEventsTransitionFake) privilegesProperty(path string) string {
	read, write := true, f.granted[path]
	if f.objects[path] != nil {
		read, write = f.objectPrivileges(path)
	}
	if f.fault == "transition-partial-write-granted" && f.objects[path] != nil && (f.access[path] == "CONFIDENTIAL" || f.access[path] == "RESTRICTED") {
		return `<D:current-user-privilege-set xmlns:D="DAV:"><D:privilege><D:read/></D:privilege><D:privilege><D:write-content/></D:privilege></D:current-user-privilege-set>`
	}
	return strictPrivateEventsPublicPrivilegesProperty(read, write)
}

func (f *strictPrivateEventsTransitionFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, body []byte, user string) {
	f.counters.propfinds++
	text := string(body)
	if path == "/" {
		principal := "/principals/alice/"
		if user == "bob" {
			principal = "/principals/bob/"
		}
		property := `<D:current-user-principal xmlns:D="DAV:"><D:href>` + principal + `</D:href></D:current-user-principal>`
		f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(property, 200)))
		return
	}
	if path == "/principals/bob/" {
		property := ""
		if strings.Contains(text, "calendar-user-address-set") {
			property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>`
			if f.fault == "transition-address-missing" {
				property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
			}
		}
		if strings.Contains(text, "schedule-inbox-URL") {
			property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + strictPrivateEventsTransitionSecondInbox + `</D:href></C:schedule-inbox-URL>`
			if f.fault == "transition-inbox-missing" {
				property = `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
			}
		}
		if property == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(property, 200)))
		return
	}
	if f.schedulingCollection(path) {
		if f.fault == "transition-schedule-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "transition-schedule-malformed" && r.Header.Get("Depth") == "1" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte("not-xml"))
			return
		}
		if r.Header.Get("Depth") == "1" {
			f.serveSchedulingPropfind(w, path)
			return
		}
		f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(`<D:resourcetype><D:collection/></D:resourcetype>`, 200)))
		return
	}
	if strings.Contains(text, "current-user-privilege-set") {
		if f.fault == "transition-privileges-hidden" || f.fault == "transition-hidden-private" && f.access[path] == "PRIVATE" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(f.privilegesProperty(path), 200)))
		return
	}
	if f.calendars[path] {
		propstats := []string{}
		if strings.Contains(text, "owner") {
			status := 200
			if f.fault == "transition-owner-hidden" {
				status = 404
			}
			propstats = append(propstats, strictPrivateEventsPublicPropstat(f.ownerProperty(path), status))
		}
		if strings.Contains(text, "acl") {
			propstats = append(propstats, strictPrivateEventsPublicPropstat(f.aclProperty(path), 200))
		}
		if strings.Contains(text, "resourcetype") || len(propstats) == 0 {
			propstats = append(propstats, strictPrivateEventsPublicPropstat(`<D:resourcetype><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/></D:resourcetype>`, 200))
		}
		f.multistatus(w, f.response(path, propstats...))
		return
	}
	if f.objects[path] != nil {
		f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(`<D:resourcetype/>`, 200)))
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsTransitionFake) serveACL(w http.ResponseWriter, path string, body []byte) {
	f.counters.acl++
	if f.fault == "transition-acl-refused" || !f.calendars[path] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "acl" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	preserved := []*strictXMLNode{}
	for _, ace := range f.baselineACL {
		if strictXMLFirst(ace, davNamespace, "protected") != nil || strictXMLFirst(ace, davNamespace, "inherited") != nil {
			preserved = append(preserved, ace)
		}
	}
	f.acls[path] = append(preserved, root.Children...)
	f.granted[path] = true
	if f.fault == "transition-alternate" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func strictPrivateEventsTransitionParent(path string) string {
	index := strings.LastIndex(path, "/")
	if index < 0 {
		return ""
	}
	return strings.TrimSuffix(path[:index], "/")
}

func (f *strictPrivateEventsTransitionFake) uidConflict(path string, body []byte) bool {
	uid := strictPrivateEventsPublicUID(body)
	parent := strictPrivateEventsTransitionParent(path)
	if existing, ok := f.objects[path]; ok && strictPrivateEventsPublicUID(existing) != uid {
		return true
	}
	for candidate, existing := range f.objects {
		if candidate != path && strictPrivateEventsTransitionParent(candidate) == parent && strictPrivateEventsPublicUID(existing) == uid {
			return true
		}
	}
	return false
}

func (f *strictPrivateEventsTransitionFake) servePut(w http.ResponseWriter, path string, body []byte, user string) {
	f.counters.puts++
	if user != "alice" || !f.dynamic(path) || !strings.HasSuffix(path, ".ics") {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.fault == "transition-store-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil || len(occurrences) != 1 || occurrences[0].path != "VCALENDAR" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.uidConflict(path, body) {
		w.WriteHeader(http.StatusConflict)
		return
	}
	_, exists := f.objects[path]
	previous := f.access[path]
	f.objects[path] = append([]byte(nil), body...)
	f.access[path] = occurrences[0].value
	if f.fault == "transition-public-stale-private" && exists && previous != "PUBLIC" && occurrences[0].value == "PUBLIC" && strings.HasSuffix(path, "/transition.ics") {
		f.access[path] = "PRIVATE"
	}
	if f.fault == "transition-alternate" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if exists {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictPrivateEventsTransitionFake) filtered(path string) []byte {
	body := f.objects[path]
	var filtered []byte
	var err error
	switch f.access[path] {
	case "CONFIDENTIAL":
		filtered, err = strictPrivateEventsConfidentialFiltered(body)
	case "RESTRICTED":
		filtered, err = strictPrivateEventsRestrictedFiltered(body)
	default:
		return body
	}
	if err != nil {
		return body
	}
	if f.fault == "transition-reordered" {
		root, parseErr := strictPrivateEventsParse(filtered)
		if parseErr == nil {
			strictPrivateEventsConfidentialFakeReordered(root)
			return []byte(strictPrivateEventsConfidentialRenderComponent(root))
		}
	}
	return filtered
}

func (f *strictPrivateEventsTransitionFake) serveGet(w http.ResponseWriter, path, user string) {
	f.counters.gets++
	if body, ok := f.message(path); ok {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	body, ok := f.objects[path]
	if !ok {
		if f.calendars[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if user == "alice" {
		if f.fault == "transition-owner-filtered" && f.access[path] != "PUBLIC" {
			body = f.filtered(path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	access := f.access[path]
	if access == "PRIVATE" && f.fault != "transition-private-get-allowed" {
		if f.fault == "transition-hidden-private" || f.fault == "transition-alternate" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(path, davNamespace, "read") + `</D:error>`))
		return
	}
	if f.fault == "transition-restricted-unfiltered" && access == "RESTRICTED" || f.fault == "transition-confidential-unfiltered" && access == "CONFIDENTIAL" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	if access == "CONFIDENTIAL" || access == "RESTRICTED" {
		body = f.filtered(path)
	}
	if f.fault == "transition-reordered" {
		root, err := strictPrivateEventsParse(body)
		if err == nil {
			strictPrivateEventsConfidentialFakeReordered(root)
			body = []byte(strictPrivateEventsConfidentialRenderComponent(root))
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (f *strictPrivateEventsTransitionFake) serveTransfer(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == "COPY" {
		f.counters.copies++
	} else {
		f.counters.moves++
	}
	body, ok := f.objects[path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destinationURL, err := url.Parse(r.Header.Get("Destination"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	destination := destinationURL.Path
	destinationBody, exists := f.objects[destination]
	if r.Header.Get("Overwrite") != "T" || !exists {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if strictPrivateEventsPublicUID(body) != strictPrivateEventsPublicUID(destinationBody) || f.uidConflict(destination, body) {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.fault == "transition-transfer-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	previousAccess := f.access[destination]
	f.objects[destination] = append([]byte(nil), body...)
	f.access[destination] = f.access[path]
	if f.fault == "transition-stale-destination-acl" {
		f.access[destination] = previousAccess
	}
	if r.Method == "MOVE" && f.fault != "transition-move-source-remains" || r.Method == "COPY" && f.fault == "transition-copy-source-removed" {
		delete(f.objects, path)
		delete(f.access, path)
	}
	if f.fault == "transition-transfer-201" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictPrivateEventsTransitionFake) serveProppatch(w http.ResponseWriter, path string, body []byte, user string) {
	f.counters.proppatches++
	if user != "bob" || !f.calendars[path] {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.fault == "transition-alternate" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status := 403
	if f.fault == "transition-owner-set-allowed" || f.fault == "transition-owner-remove-allowed" || f.fault == "transition-owner-refused-mutation" {
		for _, instruction := range root.Children {
			if instruction.Name.Space != davNamespace {
				continue
			}
			if f.fault == "transition-owner-set-allowed" && instruction.Name.Local == "set" {
				f.owners[path] = "/principals/bob/"
				status = 200
			}
			if f.fault == "transition-owner-refused-mutation" && instruction.Name.Local == "set" {
				f.owners[path] = "/principals/bob/"
			}
			if f.fault == "transition-owner-remove-allowed" && instruction.Name.Local == "remove" {
				f.owners[path] = ""
				status = 200
			}
		}
	}
	f.multistatus(w, f.response(path, strictPrivateEventsPublicPropstat(`<D:owner xmlns:D="DAV:"/>`, status)))
}

func (f *strictPrivateEventsTransitionFake) addSchedulingMessage(body []byte) {
	uid := strictPrivateEventsPublicUID(body)
	path := strictPrivateEventsTransitionSecondInbox + uid + ".ics"
	f.messages[strictPrivateEventsTransitionSecondInbox][path] = append([]byte(nil), body...)
}

func (f *strictPrivateEventsTransitionFake) servePost(w http.ResponseWriter, path string, body []byte) {
	f.counters.posts++
	if path != strictPrivateEventsTransitionOutbox {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "transition-post-accepted-message" || f.fault == "transition-post-message-only" {
		f.addSchedulingMessage(body)
	}
	if f.fault == "transition-post-accepted" || f.fault == "transition-post-accepted-message" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	status := http.StatusForbidden
	if f.fault == "transition-alternate" {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	switch f.fault {
	case "transition-post-wrong-root":
		_, _ = w.Write([]byte(`<D:not-error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><CS:no-access-restrictions/></D:not-error>`))
	case "transition-post-wrong-precondition":
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><CS:valid-access-restriction/></D:error>`))
	case "transition-post-nested-precondition":
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><D:wrapper><CS:no-access-restrictions/></D:wrapper></D:error>`))
	default:
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><CS:no-access-restrictions/></D:error>`))
	}
}

func (f *strictPrivateEventsTransitionFake) serveDelete(w http.ResponseWriter, path string) {
	f.counters.deletes++
	for collection, messages := range f.messages {
		if _, ok := messages[path]; ok {
			delete(messages, path)
			if len(messages) == 0 {
				f.messages[collection] = map[string][]byte{}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if strings.HasSuffix(path, ".ics") {
		if f.objects[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault != "transition-cleanup-hidden-residual" || !strings.HasSuffix(path, "/transition.ics") {
			delete(f.objects, path)
			delete(f.access, path)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if f.calendars[path] {
		if f.fault == "transition-cleanup-refused" && strings.Contains(path, "destination") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		delete(f.calendars, path)
		delete(f.acls, path)
		delete(f.granted, path)
		delete(f.owners, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsTransitionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	user, _, _ := r.BasicAuth()
	path := r.URL.Path
	switch r.Method {
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "transition-calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		f.acls[path] = append([]*strictXMLNode(nil), f.baselineACL...)
		f.owners[path] = "/principals/alice/"
		w.WriteHeader(http.StatusCreated)
	case "ACL":
		f.serveACL(w, path, body)
	case http.MethodPut:
		f.servePut(w, path, body, user)
	case http.MethodGet:
		f.serveGet(w, path, user)
	case "PROPFIND":
		f.servePropfind(w, r, path, body, user)
	case "PROPPATCH":
		f.serveProppatch(w, path, body, user)
	case "COPY", "MOVE":
		f.serveTransfer(w, r, path)
	case http.MethodPost:
		f.servePost(w, path, body)
	case http.MethodDelete:
		f.serveDelete(w, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrivateEventsTransitionFake) snapshot() (strictPrivateEventsTransitionCounters, int, int, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	calendars := 0
	objects := 0
	for path := range f.calendars {
		if f.dynamic(path) {
			calendars++
		}
	}
	for path := range f.objects {
		if f.dynamic(path) {
			objects++
		}
	}
	residualMessages := 0
	messagesBaseline := true
	for collection, baseline := range f.baselineMessages {
		current := f.messages[collection]
		for href := range current {
			if _, ok := baseline[href]; !ok {
				residualMessages++
			}
		}
		if !reflect.DeepEqual(current, baseline) {
			messagesBaseline = false
		}
	}
	baseline := f.calendars["/calendars/alice/unrelated/"] && string(f.objects["/calendars/alice/unrelated/keep.ics"]) == "baseline" && messagesBaseline
	return f.counters, calendars, objects, residualMessages, baseline
}
