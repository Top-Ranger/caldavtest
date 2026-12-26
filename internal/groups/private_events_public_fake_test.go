package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"

	"caldavtest/internal/ical"
)

type strictPrivateEventsPublicCounters struct {
	total       int
	mkcalendars int
	acl         int
	puts        int
	gets        int
	propfinds   int
	deletes     int
	options     int
	reports     int
	proppatches int
}

type strictPrivateEventsPublicFake struct {
	mu                 sync.Mutex
	fault              string
	calendar           string
	calendars          map[string]bool
	objects            map[string][]byte
	baselineACL        []*strictXMLNode
	aclNodes           []*strictXMLNode
	granted            bool
	publicStored       bool
	nonPublicAttempted bool
	aclModified        bool
	refusedMutations   int
	access             map[string]string
	marker             string
	privateCollection  bool
	privatePath        string
	controlUID         string
	ownerUpdated       bool
	methodAttempted    bool
	methodACLModified  bool
	methodACLProperty  string
	counters           strictPrivateEventsPublicCounters
}

const strictPrivateEventsPublicBaselineACL = `<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:property><D:owner/></D:property></D:principal><D:grant><D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege></D:grant><D:protected/></D:ace><D:ace><D:principal><D:href>/principals/carol/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace><D:ace><D:principal><D:href>/principals/group/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant><D:inherited><D:href>/calendars/alice/</D:href></D:inherited></D:ace></D:acl>`

func newStrictPrivateEventsPublicFake(fault string) *strictPrivateEventsPublicFake {
	root, err := strictParseXML([]byte(strictPrivateEventsPublicBaselineACL))
	if err != nil {
		panic(err)
	}
	baseline := append([]*strictXMLNode(nil), root.Children...)
	return &strictPrivateEventsPublicFake{
		fault:       fault,
		calendars:   map[string]bool{"/calendars/alice/unrelated/": true},
		objects:     map[string][]byte{"/calendars/alice/unrelated/keep.ics": []byte("baseline")},
		access:      map[string]string{},
		baselineACL: baseline,
		aclNodes:    append([]*strictXMLNode(nil), baseline...),
	}
}

func strictPrivateEventsPublicPropstat(property string, status int) string {
	return fmt.Sprintf(`<D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 %d %s</D:status></D:propstat>`, property, status, http.StatusText(status))
}

func strictPrivateEventsPublicResponse(path string, propstats ...string) string {
	return `<D:response><D:href>` + xmlEsc(path) + `</D:href>` + strings.Join(propstats, "") + `</D:response>`
}

func strictPrivateEventsPublicAccessValue(body []byte) string {
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil || len(occurrences) != 1 {
		return ""
	}
	return occurrences[0].value
}

func strictPrivateEventsPublicUID(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		name, _, value, ok := strictPrivateEventsProperty(line)
		if ok && name == "UID" {
			return value
		}
	}
	return ""
}

func strictPrivateEventsPublicNeed(target, space, local string) string {
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	}
	return `<D:need-privileges xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:resource><D:href>` + xmlEsc(target) + `</D:href><D:privilege><` + prefix + `:` + local + `/></D:privilege></D:resource></D:need-privileges>`
}

func strictPrivateEventsPublicMarkerXML(value string) string {
	return `<X:private-marker xmlns:X="urn:caldavtest:test">` + xmlEsc(value) + `</X:private-marker>`
}

func strictPrivateEventsPublicPrivilegesProperty(read, write bool) string {
	var builder strings.Builder
	builder.WriteString(`<D:current-user-privilege-set>`)
	if read {
		builder.WriteString(`<D:privilege><D:read/></D:privilege>`)
	}
	if write {
		builder.WriteString(`<D:privilege><D:write><D:bind/><D:unbind/><D:write-content/><D:write-properties/></D:write></D:privilege>`)
	}
	builder.WriteString(`</D:current-user-privilege-set>`)
	return builder.String()
}

func (f *strictPrivateEventsPublicFake) dynamic(path string) bool {
	return f.calendar != "" && (path == f.calendar || strings.HasPrefix(path, f.calendar+"/"))
}

func (f *strictPrivateEventsPublicFake) aclProperty() string {
	var builder strings.Builder
	builder.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range f.aclNodes {
		if f.aclModified {
			continue
		}
		rendered, err := strictPrivateEventsPublicRenderXML(ace)
		if err != nil {
			panic(err)
		}
		builder.WriteString(rendered)
	}
	builder.WriteString(`</D:acl>`)
	return builder.String()
}

func (f *strictPrivateEventsPublicFake) writeMultistatus(w http.ResponseWriter, responses ...string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrivateEventsMultistatus(responses...))
}

func (f *strictPrivateEventsPublicFake) servePrincipal(w http.ResponseWriter, path string) {
	if f.fault == "public-principal-unavailable" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	property := `<D:current-user-principal><D:href>/principals/bob/</D:href></D:current-user-principal>`
	f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
}

func (f *strictPrivateEventsPublicFake) serveOwnerProperties(w http.ResponseWriter, path string, body []byte) {
	if strings.Contains(string(body), "current-user-privilege-set") {
		f.servePrivileges(w, path)
		return
	}
	if strings.Contains(string(body), "private-marker") {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path,
			strictPrivateEventsPublicPropstat(`<D:resourcetype/>`, 200),
			strictPrivateEventsPublicPropstat(strictPrivateEventsPublicMarkerXML(f.marker), 200)))
		return
	}
	if strings.Contains(string(body), "owner") {
		owner := `<D:owner><D:href>/principals/alice/</D:href></D:owner>`
		ownerStatus := 200
		if f.fault == "public-owner-hidden" {
			ownerStatus = 404
		}
		if f.fault == "public-owner-mismatch" {
			owner = `<D:owner><D:href>/principals/mallory/</D:href></D:owner>`
		}
		aclStatus := 200
		if f.fault == "public-acl-hidden" {
			aclStatus = 404
		}
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path,
			strictPrivateEventsPublicPropstat(owner, ownerStatus),
			strictPrivateEventsPublicPropstat(f.aclProperty(), aclStatus)))
		return
	}
	if strings.Contains(string(body), "acl") {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(f.aclProperty(), 200)))
		return
	}
	if f.objects[path] != nil {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(`<D:resourcetype/>`, 200)))
		return
	}
	if f.calendars[path] {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(`<D:resourcetype><D:collection/><C:calendar/></D:resourcetype>`, 200)))
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsPublicFake) servePrivileges(w http.ResponseWriter, path string) {
	if f.fault == "public-privileges-malformed" {
		property := `<D:current-user-privilege-set><D:read/></D:current-user-privilege-set>`
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
		return
	}
	if f.fault == "public-privileges-hidden" || f.fault == "confidential-privileges-hidden" || f.fault == "restricted-privileges-hidden" || f.fault == "method-collection-privileges-hidden" || f.fault == "public-privileges-hidden-after-create" && f.publicStored {
		property := `<D:current-user-privilege-set/>`
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 404)))
		return
	}
	read := true
	write := f.granted
	if f.fault == "confidential-write-granted" || f.fault == "restricted-write-granted" {
		write = true
	}
	if f.fault == "confidential-privileges-lost" && f.confidentialCollection() || f.fault == "restricted-privileges-lost" && f.restrictedCollection() {
		read = false
	}
	if f.fault == "public-acl-ineffective" || f.fault == "public-create-changes-privileges" && f.publicStored || f.fault == "public-object-write-missing" && strings.HasSuffix(path, "public-read.ics") || f.fault == "nonpublic-privilege-change" && f.nonPublicAttempted {
		write = false
	}
	property := strictPrivateEventsPublicPrivilegesProperty(read, write)
	f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
}

func (f *strictPrivateEventsPublicFake) serveMembership(w http.ResponseWriter, path string) {
	responses := []string{strictPrivateEventsResponse(path, true)}
	paths := []string{}
	prefix := strings.TrimSuffix(path, "/") + "/"
	for candidate := range f.objects {
		if f.dynamic(candidate) && strings.HasPrefix(candidate, prefix) {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	if f.fault != "public-membership-omitted" && f.fault != "nonpublic-membership-omitted" && f.fault != "private-membership-omitted" && f.fault != "confidential-membership-omitted" && f.fault != "restricted-membership-omitted" && f.fault != "method-membership-omitted" {
		for _, candidate := range paths {
			responses = append(responses, strictPrivateEventsResponse(candidate, false))
		}
	}
	f.writeMultistatus(w, responses...)
}

func (f *strictPrivateEventsPublicFake) servePropfind(w http.ResponseWriter, r *http.Request, path string, body []byte, user string) {
	f.counters.propfinds++
	if user == "bob" && f.privateFault() && f.access[path] == "PRIVATE" {
		f.servePrivateOperation(w, "PROPFIND", path, body)
		return
	}
	if path == "/" {
		f.servePrincipal(w, path)
		return
	}
	if f.methodMode() && f.methodObject(path) {
		f.serveMethodPropfind(w, path, body, user)
		return
	}
	if (f.confidentialMode() || f.restrictedMode()) && strings.Contains(string(body), "supported-calendar-component-set") {
		if f.restrictedMode() {
			f.serveRestrictedComponents(w, path)
		} else {
			f.serveConfidentialComponents(w, path)
		}
		return
	}
	if r.Header.Get("Depth") == "1" && path == f.calendar {
		f.serveMembership(w, path)
		return
	}
	f.serveOwnerProperties(w, path, body)
}

func (f *strictPrivateEventsPublicFake) serveACL(w http.ResponseWriter, path string, body []byte) {
	f.counters.acl++
	if f.fault == "private-freebusy-acl-refused" && f.counters.acl > 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if path != f.calendar {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "public-acl-refused" || f.fault == "confidential-acl-refused" || f.fault == "restricted-acl-refused" || f.fault == "method-acl-refused" {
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
	submitted := append([]*strictXMLNode(nil), root.Children...)
	if f.fault == "public-acl-drop-unrelated" {
		filtered := submitted[:0]
		for _, ace := range submitted {
			if !strings.Contains(strictPrivateEventsPublicCanonical(ace), "/principals/carol/") {
				filtered = append(filtered, ace)
			}
		}
		submitted = filtered
	}
	f.aclNodes = append(preserved, submitted...)
	f.granted = true
	if f.confidentialMode() || f.restrictedMode() {
		f.granted = strictPrivateEventsConfidentialFakeWriteGranted(root)
	}
	if f.fault == "public-alternate-status" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictPrivateEventsPublicFake) serveNonPublicPut(w http.ResponseWriter, path string, body []byte, mode string) {
	if mode == "create" || f.fault != "nonpublic-privilege-change" {
		f.nonPublicAttempted = true
	}
	if f.fault == "nonpublic-accept-"+mode {
		f.objects[path] = body
		if mode == "create" {
			w.WriteHeader(http.StatusCreated)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		return
	}
	if f.fault == "nonpublic-mutate-"+mode {
		f.objects[path] = body
		f.refusedMutations++
	}
	if f.fault == "nonpublic-acl-change" {
		f.aclModified = true
	}
	status := http.StatusForbidden
	alternate := f.fault == "nonpublic-alternate"
	if alternate {
		status = http.StatusBadRequest
	}
	w.WriteHeader(status)
	switch f.fault {
	case "nonpublic-malformed-error":
		_, _ = w.Write([]byte(`<D:error`))
	case "nonpublic-wrong-root":
		_, _ = w.Write([]byte(`<D:not-error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><CS:valid-access-restriction-change/></D:not-error>`))
	case "nonpublic-nested-precondition":
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:" xmlns:CS="http://calendarserver.org/ns/"><D:wrapper><CS:valid-access-restriction-change/></D:wrapper></D:error>`))
	default:
		space := calendarserverNS
		local := "valid-access-restriction-change"
		if f.fault == "nonpublic-wrong-precondition" {
			space = caldavNamespace
			local = "valid-calendar-data"
		}
		_, _ = w.Write(strictPrivateEventsInvalidError(space, local, alternate))
	}
}

func (f *strictPrivateEventsPublicFake) servePut(w http.ResponseWriter, r *http.Request, path string, body []byte, user string) {
	f.counters.puts++
	if !f.dynamic(path) || !strings.HasSuffix(path, ".ics") {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if f.serveMethodPut(w, path, body, user) {
		return
	}
	if user == "alice" {
		access := strictPrivateEventsPublicAccessValue(body)
		if f.fault == "confidential-control-refused" && strings.HasSuffix(path, "public-control.ics") || f.fault == "confidential-all-refused" && access == "CONFIDENTIAL" || f.fault == "confidential-vtodo-refused" && strings.HasSuffix(path, "/vtodo.ics") || f.fault == "restricted-control-refused" && strings.HasSuffix(path, "public-control.ics") || f.fault == "restricted-all-refused" && access == "RESTRICTED" || f.fault == "restricted-vtodo-refused" && strings.HasSuffix(path, "/vtodo.ics") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "public-owner-create-refused" || f.fault == "nonpublic-baseline-refused" || f.fault == "private-control-refused" && strings.HasSuffix(path, "public-control.ics") || f.fault == "private-baseline-refused" && access == "PRIVATE" || f.fault == "private-owner-update-refused" && strings.Contains(string(body), "X-OWNER-FULL-ACCESS") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		stored := body
		if f.fault == "nonpublic-baseline-filtered" || f.fault == "private-baseline-filtered" && access == "PRIVATE" || f.fault == "confidential-owner-baseline-filtered" && access == "CONFIDENTIAL" || f.fault == "restricted-owner-baseline-filtered" && access == "RESTRICTED" {
			stored = strictPrivateEventsFiltered(body)
		}
		f.objects[path] = stored
		f.access[path] = access
		if access == "PRIVATE" {
			f.privateCollection = true
			f.privatePath = path
		}
		if strings.HasSuffix(path, "public-control.ics") {
			f.controlUID = strictPrivateEventsPublicUID(body)
		}
		if strings.Contains(string(body), "X-OWNER-FULL-ACCESS") {
			f.ownerUpdated = true
		}
		f.publicStored = true
		if f.fault == "public-create-changes-acl" || f.fault == "confidential-acl-change" && access == "CONFIDENTIAL" || f.fault == "restricted-acl-change" && access == "RESTRICTED" {
			f.aclModified = true
		}
		if f.fault == "public-alternate-status" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	_, exists := f.objects[path]
	if f.privateFault() && f.access[path] == "PRIVATE" {
		f.servePrivateOperation(w, "PUT", path, body)
		return
	}
	occurrences, _ := strictPrivateEventsAccessOccurrences(body)
	if len(occurrences) == 1 {
		switch occurrences[0].value {
		case "PRIVATE", "CONFIDENTIAL", "RESTRICTED":
			mode := "create"
			if exists {
				mode = "overwrite"
			}
			f.serveNonPublicPut(w, path, body, mode)
			return
		}
	}
	if strings.HasSuffix(path, "public-control.ics") && (f.fault == "nonpublic-public-create-refused" && !exists || f.fault == "nonpublic-public-overwrite-refused" && exists) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !exists {
		if f.fault == "public-second-create-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		stored := body
		if f.fault == "public-second-create-filtered" {
			stored = strictPrivateEventsFiltered(body)
		}
		f.objects[path] = stored
		f.access[path] = strictPrivateEventsPublicAccessValue(body)
		if f.fault == "public-alternate-status" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	if f.fault == "public-second-overwrite-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "public-second-overwrite-stale" {
		if f.fault == "public-alternate-status" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	f.objects[path] = body
	f.access[path] = strictPrivateEventsPublicAccessValue(body)
	if f.fault == "public-second-overwrite-mutation" {
		f.refusedMutations++
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "public-alternate-status" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictPrivateEventsPublicFake) privateBody(path string) []byte {
	if f.privatePath != "" {
		return f.objects[f.privatePath]
	}
	return f.objects[path]
}

func (f *strictPrivateEventsPublicFake) writePrivateMarker(w http.ResponseWriter, path, value string, status int, need string) {
	if need == "" {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(strictPrivateEventsPublicMarkerXML(value), status)))
		return
	}
	propstat := `<D:propstat><D:prop>` + strictPrivateEventsPublicMarkerXML(value) + `</D:prop><D:status>HTTP/1.1 403 Forbidden</D:status>` + need + `</D:propstat>`
	f.writeMultistatus(w, `<D:response><D:href>`+xmlEsc(path)+`</D:href>`+propstat+`</D:response>`)
}

func (f *strictPrivateEventsPublicFake) privateFault() bool {
	return f.fault == "" || strings.HasPrefix(f.fault, "private-")
}

func (f *strictPrivateEventsPublicFake) servePrivateOperation(w http.ResponseWriter, method, path string, body []byte) {
	faultMethod := method
	if method == "MULTIGET" || method == "QUERY" || method == "FREEBUSY" {
		faultMethod = strings.ToLower(method)
	}
	accepted := f.fault == "private-accept-"+faultMethod || method == "GET" && f.fault == "private-accept-repeat-GET" && f.ownerUpdated
	if accepted {
		switch method {
		case "GET":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(f.privateBody(path))
		case "OPTIONS":
			w.Header().Set("DAV", "1, 2, calendar-access")
			w.WriteHeader(http.StatusOK)
		case "PROPFIND":
			data := xmlEsc(string(f.privateBody(path)))
			property := `<D:resourcetype/><C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + data + `</C:calendar-data>`
			f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
		case "MULTIGET", "QUERY", "FREEBUSY":
			data := xmlEsc(string(f.privateBody(path)))
			property := `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + data + `</C:calendar-data>`
			f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
		case "PUT":
			f.objects[path] = body
			f.access[path] = strictPrivateEventsPublicAccessValue(body)
			w.WriteHeader(http.StatusOK)
		case "PROPPATCH":
			f.marker = "attacker"
			f.writePrivateMarker(w, path, f.marker, 200, "")
		case "DELETE":
			delete(f.objects, path)
			delete(f.access, path)
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	if f.fault == "private-leak-404" {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(f.privateBody(path))
		return
	}
	if f.fault == "private-alternate" {
		if method == "PROPPATCH" {
			f.writePrivateMarker(w, path, f.marker, 403, strictPrivateEventsPublicNeed(path, davNamespace, "write"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "private-partial-proppatch" && method == "PROPPATCH" {
		f.marker = "attacker"
		f.writePrivateMarker(w, path, f.marker, 200, "")
		return
	}
	if f.fault == "private-unrequested-proppatch" && method == "PROPPATCH" {
		propstat := `<D:propstat><D:prop>` + strictPrivateEventsPublicMarkerXML(f.marker) + `<D:resourcetype/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status>` + strictPrivateEventsPublicNeed(path, davNamespace, "write") + `</D:propstat>`
		f.writeMultistatus(w, `<D:response><D:href>`+xmlEsc(path)+`</D:href>`+propstat+`</D:response>`)
		return
	}
	if f.fault == "private-malformed-error" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error`))
		return
	}
	target := path
	space := davNamespace
	local := "read"
	switch method {
	case "FREEBUSY":
		space = caldavNamespace
		local = "read-free-busy"
	case "PUT", "PROPPATCH", "DELETE":
		local = "write"
	}
	if f.fault == "private-wrong-need" {
		target = "/wrong"
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(target, space, local) + `</D:error>`))
}

func (f *strictPrivateEventsPublicFake) serveReport(w http.ResponseWriter, path string, body []byte, user string) {
	method := "MULTIGET"
	if strings.Contains(string(body), "calendar-query") {
		method = "QUERY"
	}
	if strings.Contains(string(body), "free-busy-query") {
		method = "FREEBUSY"
	}
	if f.methodMode() && method == "FREEBUSY" && f.methodCollection() {
		f.serveMethodFreeBusy(w)
		return
	}
	if f.restrictedMode() && f.restrictedCollection() || f.restrictedMode() && user == "bob" && method == "QUERY" && f.objects[f.calendar+"/public-control.ics"] != nil {
		f.serveRestrictedReport(w, path, body, user, method)
		return
	}
	if f.confidentialMode() && f.confidentialCollection() || f.confidentialMode() && user == "bob" && method == "QUERY" && f.objects[f.calendar+"/public-control.ics"] != nil {
		f.serveConfidentialReport(w, path, body, user, method)
		return
	}
	if user == "bob" && f.privateCollection {
		f.servePrivateOperation(w, method, path, body)
		return
	}
	if user == "bob" && method == "FREEBUSY" {
		if f.fault == "private-control-freebusy-denied" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(path, caldavNamespace, "read-free-busy") + `</D:error>`))
			return
		}
		data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VFREEBUSY\r\nUID:" + f.controlUID + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260102T090000\r\nDTEND:20260102T100000\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n"
		property := `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(data) + `</C:calendar-data>`
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(property, 200)))
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (f *strictPrivateEventsPublicFake) serveGet(w http.ResponseWriter, path, user string) {
	f.counters.gets++
	body, ok := f.objects[path]
	if ok {
		if f.methodMode() && f.methodObject(path) {
			f.serveMethodGet(w, path, user)
			return
		}
		if f.restrictedMode() && (f.access[path] == "RESTRICTED" || strings.HasSuffix(path, "public-control.ics")) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(f.restrictedData(path, "GET", user))
			return
		}
		if user == "bob" && f.privateFault() && f.access[path] == "PRIVATE" {
			f.servePrivateOperation(w, "GET", path, nil)
			return
		}
		if f.confidentialMode() && f.access[path] == "CONFIDENTIAL" || f.confidentialMode() && user == "bob" && strings.HasSuffix(path, "public-control.ics") {
			body = f.confidentialData(path, "GET", user)
		}
		if user == "bob" && f.fault == "private-control-get-filtered" && strings.HasSuffix(path, "public-control.ics") {
			body = strictPrivateEventsFiltered(body)
		}
		if user == "bob" {
			switch f.fault {
			case "public-filtered-get":
				body = strictPrivateEventsFiltered(body)
			case "public-reordered-get":
				body = strictPrivateEventsReordered(body)
			case "public-misplaced-alarm":
				body = strictPrivateEventsMisplacedAlarm(body)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	if f.calendars[path] {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsPublicFake) serveDelete(w http.ResponseWriter, path, user string) {
	f.counters.deletes++
	if f.methodMode() && user == "bob" && f.methodObject(path) && strings.HasSuffix(path, "-disposable.ics") {
		f.serveMethodDelete(w, path)
		return
	}
	if user == "bob" && f.privateFault() && f.access[path] == "PRIVATE" {
		f.servePrivateOperation(w, "DELETE", path, nil)
		return
	}
	if strings.HasSuffix(path, ".ics") {
		_, exists := f.objects[path]
		if user == "bob" {
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if f.fault == "public-second-delete-refused" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if f.fault != "public-second-delete-residual" {
				delete(f.objects, path)
			}
			if f.fault == "public-alternate-status" {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		hideResidual := f.fault == "public-cleanup-hidden-residual" && strings.HasSuffix(path, "public-read.ics") ||
			(f.fault == "nonpublic-cleanup-hidden-residual" || f.fault == "private-cleanup-hidden-residual") && strings.HasSuffix(path, "access-baseline.ics") ||
			f.fault == "confidential-cleanup-hidden-residual" && strings.HasSuffix(path, "/vevent.ics") ||
			f.fault == "restricted-cleanup-hidden-residual" && strings.HasSuffix(path, "/vevent.ics") ||
			f.fault == "method-cleanup-hidden-residual" && strings.HasSuffix(path, "confidential-main.ics")
		if !hideResidual {
			delete(f.objects, path)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if path == f.calendar && f.calendars[path] {
		if f.fault == "public-cleanup-refused" || f.fault == "nonpublic-cleanup-refused" || f.fault == "private-cleanup-refused" || f.fault == "confidential-cleanup-refused" || f.fault == "restricted-cleanup-refused" || f.fault == "method-cleanup-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		delete(f.calendars, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsPublicFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	user, _, _ := r.BasicAuth()
	path := r.URL.Path
	switch r.Method {
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "nonpublic-calendar-refused" || f.fault == "private-calendar-refused" || f.fault == "confidential-calendar-refused" || f.fault == "restricted-calendar-refused" || f.fault == "method-calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendar = path
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case "ACL":
		f.serveACL(w, path, body)
	case http.MethodPut:
		f.servePut(w, r, path, body, user)
	case http.MethodGet:
		f.serveGet(w, path, user)
	case http.MethodOptions:
		f.counters.options++
		if f.privateFault() && f.access[path] == "PRIVATE" {
			f.servePrivateOperation(w, "OPTIONS", path, nil)
			return
		}
		w.Header().Set("DAV", "1, 2, calendar-access")
		w.WriteHeader(http.StatusOK)
	case "REPORT":
		f.counters.reports++
		if f.privateFault() || f.confidentialMode() || f.restrictedMode() || f.methodMode() {
			f.serveReport(w, path, body, user)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "PROPPATCH":
		f.counters.proppatches++
		if f.methodMode() && f.methodObject(path) {
			f.serveMethodProppatch(w, path, body, user)
			return
		}
		if f.privateFault() {
			if user == "alice" {
				f.marker = "baseline"
				f.writePrivateMarker(w, path, f.marker, 200, "")
				return
			}
			f.servePrivateOperation(w, "PROPPATCH", path, body)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "PROPFIND":
		f.servePropfind(w, r, path, body, user)
	case http.MethodDelete:
		f.serveDelete(w, path, user)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrivateEventsPublicFake) snapshot() (strictPrivateEventsPublicCounters, int, int, bool, int) {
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
	baseline := f.calendars["/calendars/alice/unrelated/"] && string(f.objects["/calendars/alice/unrelated/keep.ics"]) == "baseline"
	return f.counters, calendars, objects, baseline, f.refusedMutations
}

func (f *strictPrivateEventsPublicFake) resetDynamic() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for path := range f.calendars {
		if f.dynamic(path) {
			delete(f.calendars, path)
		}
	}
	for path := range f.objects {
		if f.dynamic(path) {
			delete(f.objects, path)
		}
	}
}
