package groups

import (
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/ical"
)

func strictPrivateEventsConfidentialFakeWriteGranted(node *strictXMLNode) bool {
	if node == nil {
		return false
	}
	if node.Name.Space == davNamespace && node.Name.Local == "write" {
		return true
	}
	for _, child := range node.Children {
		if strictPrivateEventsConfidentialFakeWriteGranted(child) {
			return true
		}
	}
	return false
}

func (f *strictPrivateEventsPublicFake) confidentialMode() bool {
	return f.fault == "" || strings.HasPrefix(f.fault, "confidential-")
}

func (f *strictPrivateEventsPublicFake) confidentialCollection() bool {
	for path, access := range f.access {
		if access == "CONFIDENTIAL" && f.dynamic(path) && f.objects[path] != nil {
			return true
		}
	}
	return false
}

func strictPrivateEventsConfidentialFakeSecret(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(line, "X-OWNER-MARKER:") {
			return strings.TrimPrefix(line, "X-OWNER-MARKER:")
		}
	}
	return ""
}

func strictPrivateEventsConfidentialFakeOverfiltered(body []byte) []byte {
	lines := []string{}
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(line, "DTSTART") {
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsConfidentialFakeReordered(component *strictPrivateEventsComponent) {
	for left, right := 0, len(component.properties)-1; left < right; left, right = left+1, right-1 {
		component.properties[left], component.properties[right] = component.properties[right], component.properties[left]
	}
	for left, right := 0, len(component.children)-1; left < right; left, right = left+1, right-1 {
		component.children[left], component.children[right] = component.children[right], component.children[left]
	}
	for _, child := range component.children {
		strictPrivateEventsConfidentialFakeReordered(child)
	}
}

func (f *strictPrivateEventsPublicFake) confidentialData(path, method, user string) []byte {
	body := f.objects[path]
	access := f.access[path]
	if user == "alice" {
		if f.fault == "confidential-owner-report-filtered" && method == "MULTIGET" && access == "CONFIDENTIAL" {
			filtered, err := strictPrivateEventsConfidentialFiltered(body)
			if err == nil {
				return filtered
			}
		}
		return body
	}
	if access == "PUBLIC" {
		if f.fault == "confidential-control-get-filtered" && method == "GET" {
			return strictPrivateEventsFiltered(body)
		}
		return body
	}
	if access != "CONFIDENTIAL" {
		return body
	}
	if f.fault == "confidential-unfiltered-"+method || f.fault == "confidential-unfiltered-all" {
		return body
	}
	filtered, err := strictPrivateEventsConfidentialFiltered(body)
	if err != nil {
		return body
	}
	if f.fault == "confidential-overfiltered-"+method || f.fault == "confidential-overfiltered-all" {
		return strictPrivateEventsConfidentialFakeOverfiltered(filtered)
	}
	if f.fault == "confidential-reordered" {
		root, parseErr := strictPrivateEventsParse(filtered)
		if parseErr == nil {
			strictPrivateEventsConfidentialFakeReordered(root)
			return []byte(strictPrivateEventsConfidentialRenderComponent(root))
		}
	}
	return filtered
}

func (f *strictPrivateEventsPublicFake) confidentialQueryMatch(path string, body []byte, user string) bool {
	if user == "alice" {
		return true
	}
	target := ""
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if strings.Contains(string(body), `comp-filter name="`+component+`"`) {
			target = component
		}
	}
	stored := f.objects[path]
	if target != "" && !strings.Contains(string(stored), "BEGIN:"+target) {
		return false
	}
	access := f.access[path]
	if access == "PUBLIC" {
		return f.fault != "confidential-control-query-omitted"
	}
	if access != "CONFIDENTIAL" {
		return false
	}
	if strings.Contains(string(body), `comp-filter name="VALARM"`) {
		return f.fault == "confidential-query-forbidden-component-match"
	}
	forbiddenProperty := false
	for _, property := range []string{"SUMMARY", "COMMENT", "CONTACT", "DESCRIPTION", "ATTENDEE", "METHOD", "X-ROOT-MARKER", "X-OWNER-MARKER"} {
		if strings.Contains(string(body), `prop-filter name="`+property+`"`) {
			forbiddenProperty = true
		}
	}
	if forbiddenProperty && strings.Contains(string(body), "param-filter") && f.fault == "confidential-query-forbidden-parameter-match" {
		return true
	}
	if forbiddenProperty {
		return f.fault == "confidential-query-forbidden-property-match"
	}
	if f.fault == "confidential-query-allowed-component-omitted" && target != "" && !strings.Contains(string(body), "prop-filter") {
		return false
	}
	if f.fault == "confidential-query-allowed-property-omitted" && strings.Contains(string(body), `prop-filter name="UID"`) {
		return false
	}
	if f.fault == "confidential-query-allowed-parameter-omitted" && strings.Contains(string(body), "param-filter") {
		return false
	}
	return f.fault != "confidential-query-missing-object"
}

func (f *strictPrivateEventsPublicFake) confidentialReportPaths(method string, body []byte, user string) []string {
	if method == "MULTIGET" {
		root, err := strictParseXML(body)
		if err != nil {
			return nil
		}
		paths := []string{}
		for _, href := range strictXMLChildren(root, davNamespace, "href") {
			path := strictHrefPath(strictXMLText(href))
			if f.objects[path] != nil && f.dynamic(path) {
				paths = append(paths, path)
			}
		}
		if f.fault == "confidential-multiget-missing-object" && len(paths) > 0 {
			paths = paths[1:]
		}
		return paths
	}
	paths := []string{}
	prefix := strings.TrimSuffix(f.calendar, "/") + "/"
	for path := range f.objects {
		if f.dynamic(path) && strings.HasPrefix(path, prefix) && f.confidentialQueryMatch(path, body, user) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func (f *strictPrivateEventsPublicFake) serveConfidentialFreeBusy(w http.ResponseWriter, path string) {
	paths := []string{}
	for candidate, access := range f.access {
		if access == "CONFIDENTIAL" && f.objects[candidate] != nil && f.dynamic(candidate) {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	uid := "confidential-derived@caldavtest.local"
	secret := ""
	if len(paths) > 0 {
		uid = strictPrivateEventsPublicUID(f.objects[paths[0]])
		secret = strictPrivateEventsConfidentialFakeSecret(f.objects[paths[0]])
	}
	freeBusy := "FREEBUSY;FBTYPE=BUSY:20260102T090000Z/20260102T100000Z\r\n"
	if f.fault == "confidential-freebusy-empty" {
		freeBusy = ""
	}
	private := ""
	if f.fault == "confidential-unfiltered-FREEBUSY" || f.fault == "confidential-unfiltered-all" {
		private = "COMMENT;LANGUAGE=en:" + secret + "\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:" + secret + "\r\nEND:VALARM\r\n"
	}
	data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//confidential derived//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260102T090000Z\r\nDTEND:20260102T100000Z\r\n" + freeBusy + private + "END:VFREEBUSY\r\nEND:VCALENDAR\r\n"
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(data))
}

func (f *strictPrivateEventsPublicFake) serveConfidentialReport(w http.ResponseWriter, path string, body []byte, user, method string) {
	if method == "FREEBUSY" {
		f.serveConfidentialFreeBusy(w, path)
		return
	}
	if f.fault == "confidential-malformed-QUERY" && method == "QUERY" && f.confidentialCollection() {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus`))
		return
	}
	paths := f.confidentialReportPaths(method, body, user)
	responses := []string{}
	for index, candidate := range paths {
		data := f.confidentialData(candidate, method, user)
		property := `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(string(data)) + `</C:calendar-data>`
		if f.fault == "confidential-missing-data-"+method && f.access[candidate] == "CONFIDENTIAL" {
			property = `<D:resourcetype/>`
		}
		response := strictPrivateEventsPublicResponse(candidate, strictPrivateEventsPublicPropstat(property, 200))
		responses = append(responses, response)
		if index == 0 && f.fault == "confidential-duplicate-QUERY" && method == "QUERY" && f.confidentialCollection() {
			responses = append(responses, response)
		}
	}
	f.writeMultistatus(w, responses...)
}

func (f *strictPrivateEventsPublicFake) serveConfidentialComponents(w http.ResponseWriter, path string) {
	if f.fault == "confidential-components-hidden" {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, 404)))
		return
	}
	components := []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"}
	if f.fault == "confidential-components-restricted" {
		components = []string{"VEVENT"}
	}
	if f.fault == "confidential-components-malformed" {
		components = nil
	}
	var builder strings.Builder
	builder.WriteString(`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, component := range components {
		builder.WriteString(`<C:comp name="` + component + `"/>`)
	}
	builder.WriteString(`</C:supported-calendar-component-set>`)
	f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(builder.String(), 200)))
}
