package groups

import (
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/ical"
)

func (f *strictPrivateEventsPublicFake) restrictedMode() bool {
	return strings.HasPrefix(f.fault, "restricted-")
}

func (f *strictPrivateEventsPublicFake) restrictedCollection() bool {
	for path, access := range f.access {
		if access == "RESTRICTED" && f.dynamic(path) && f.objects[path] != nil {
			return true
		}
	}
	return false
}

func strictPrivateEventsRestrictedFakeOverfilteredAllowed(body []byte) []byte {
	lines := []string{}
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(line, "SUMMARY") || strings.HasPrefix(line, "LOCATION") {
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func (f *strictPrivateEventsPublicFake) restrictedData(path, method, user string) []byte {
	body := f.objects[path]
	access := f.access[path]
	if user == "alice" {
		if f.fault == "restricted-owner-report-filtered" && method == "MULTIGET" && access == "RESTRICTED" {
			filtered, err := strictPrivateEventsRestrictedFiltered(body)
			if err == nil {
				return filtered
			}
		}
		return body
	}
	if access == "PUBLIC" {
		if f.fault == "restricted-control-get-filtered" && method == "GET" {
			return strictPrivateEventsFiltered(body)
		}
		return body
	}
	if access != "RESTRICTED" {
		return body
	}
	if f.fault == "restricted-unfiltered-"+method || f.fault == "restricted-unfiltered-all" {
		return body
	}
	filtered, err := strictPrivateEventsRestrictedFiltered(body)
	if err != nil {
		return body
	}
	if f.fault == "restricted-overfiltered-"+method || f.fault == "restricted-overfiltered-all" {
		return strictPrivateEventsConfidentialFakeOverfiltered(filtered)
	}
	if f.fault == "restricted-overfiltered-allowed-"+method || f.fault == "restricted-overfiltered-allowed-all" {
		return strictPrivateEventsRestrictedFakeOverfilteredAllowed(filtered)
	}
	if f.fault == "restricted-reordered" {
		root, parseErr := strictPrivateEventsParse(filtered)
		if parseErr == nil {
			strictPrivateEventsConfidentialFakeReordered(root)
			return []byte(strictPrivateEventsConfidentialRenderComponent(root))
		}
	}
	return filtered
}

func strictPrivateEventsRestrictedComponents(root *strictPrivateEventsComponent, name string) []*strictPrivateEventsComponent {
	components := []*strictPrivateEventsComponent{}
	var walk func(*strictPrivateEventsComponent)
	walk = func(component *strictPrivateEventsComponent) {
		if component.name == name {
			components = append(components, component)
		}
		for _, child := range component.children {
			walk(child)
		}
	}
	walk(root)
	return components
}

func strictPrivateEventsRestrictedParameterMatch(left, name, value string) bool {
	parts := strings.Split(left, ";")
	for _, part := range parts[1:] {
		pair := strings.SplitN(part, "=", 2)
		if len(pair) == 2 && strings.ToUpper(pair[0]) == strings.ToUpper(name) && pair[1] == value {
			return true
		}
	}
	return false
}

func (f *strictPrivateEventsPublicFake) restrictedQueryMatch(path string, body []byte, user string) bool {
	if user == "alice" {
		return true
	}
	access := f.access[path]
	if access == "PUBLIC" && f.fault == "restricted-control-query-omitted" {
		return false
	}
	query, err := strictParseXML(body)
	if err != nil {
		return false
	}
	filter := strictXMLFirst(query, caldavNamespace, "filter")
	targetNode := strictXMLFirst(filter, caldavNamespace, "comp-filter")
	if targetNode == nil || strictXMLAttr(targetNode, "", "name") != "VCALENDAR" {
		return false
	}
	for {
		child := strictXMLFirst(targetNode, caldavNamespace, "comp-filter")
		if child == nil {
			break
		}
		targetNode = child
	}
	target := strings.ToUpper(strictXMLAttr(targetNode, "", "name"))
	stored, err := strictPrivateEventsParse(f.objects[path])
	if err != nil {
		return false
	}
	components := strictPrivateEventsRestrictedComponents(stored, target)
	if len(components) == 0 {
		return false
	}
	if access == "PUBLIC" {
		targetNode = strictXMLFirst(filter, caldavNamespace, "comp-filter")
		for {
			child := strictXMLFirst(targetNode, caldavNamespace, "comp-filter")
			if child == nil {
				break
			}
			targetNode = child
		}
	} else if access == "RESTRICTED" {
		if f.fault == "restricted-query-missing-object" {
			return false
		}
		if !strictPrivateEventsRestrictedComponentAllowed(target) {
			return f.fault == "restricted-query-forbidden-component-match"
		}
	} else {
		return false
	}
	propertyNode := strictXMLFirst(targetNode, caldavNamespace, "prop-filter")
	if propertyNode == nil {
		if access == "RESTRICTED" && target != "VCALENDAR" && f.fault == "restricted-query-allowed-component-omitted" {
			return false
		}
		return true
	}
	property := strings.ToUpper(strictXMLAttr(propertyNode, "", "name"))
	parameterNode := strictXMLFirst(propertyNode, caldavNamespace, "param-filter")
	if access == "RESTRICTED" && !strictPrivateEventsRestrictedPropertyAllowed(target, property) {
		if f.fault == "restricted-query-forbidden-vfreebusy-summary-match" && target == "VFREEBUSY" && property == "SUMMARY" {
			return true
		}
		if f.fault == "restricted-query-forbidden-vjournal-location-match" && target == "VJOURNAL" && property == "LOCATION" {
			return true
		}
		if parameterNode != nil && f.fault == "restricted-query-forbidden-vfreebusy-location-parameter-match" && target == "VFREEBUSY" && property == "LOCATION" {
			return true
		}
		if f.fault == "restricted-query-forbidden-property-match" {
			return true
		}
		if parameterNode != nil && f.fault == "restricted-query-forbidden-parameter-match" {
			return true
		}
		return false
	}
	if access == "RESTRICTED" {
		if f.fault == "restricted-query-allowed-property-omitted" && property == "UID" {
			return false
		}
		if f.fault == "restricted-query-allowed-summary-omitted" && property == "SUMMARY" {
			return false
		}
		if f.fault == "restricted-query-allowed-location-omitted" && property == "LOCATION" {
			return false
		}
		if parameterNode != nil && f.fault == "restricted-query-allowed-parameter-omitted" {
			return false
		}
	}
	textNode := strictXMLFirst(propertyNode, caldavNamespace, "text-match")
	text := ""
	if textNode != nil {
		text = strings.TrimSpace(strictXMLText(textNode))
	}
	parameterName := ""
	parameterValue := ""
	if parameterNode != nil {
		parameterName = strictXMLAttr(parameterNode, "", "name")
		parameterValue = strings.TrimSpace(strictXMLText(strictXMLFirst(parameterNode, caldavNamespace, "text-match")))
	}
	for _, component := range components {
		for _, line := range component.properties {
			name, left, value, ok := strictPrivateEventsProperty(line)
			if !ok || name != property {
				continue
			}
			if textNode != nil && value != text {
				continue
			}
			if parameterNode != nil && !strictPrivateEventsRestrictedParameterMatch(left, parameterName, parameterValue) {
				continue
			}
			return true
		}
	}
	return false
}

func (f *strictPrivateEventsPublicFake) restrictedReportPaths(method string, body []byte, user string) []string {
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
		if f.fault == "restricted-multiget-missing-object" && len(paths) > 0 {
			paths = paths[1:]
		}
		return paths
	}
	paths := []string{}
	prefix := strings.TrimSuffix(f.calendar, "/") + "/"
	for path := range f.objects {
		if f.dynamic(path) && strings.HasPrefix(path, prefix) && f.restrictedQueryMatch(path, body, user) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func (f *strictPrivateEventsPublicFake) serveRestrictedFreeBusy(w http.ResponseWriter) {
	paths := []string{}
	for candidate, access := range f.access {
		if access == "RESTRICTED" && f.objects[candidate] != nil && f.dynamic(candidate) {
			paths = append(paths, candidate)
		}
	}
	sort.Strings(paths)
	uid := "restricted-derived@caldavtest.local"
	secret := ""
	if len(paths) > 0 {
		uid = strictPrivateEventsPublicUID(f.objects[paths[0]])
		secret = strictPrivateEventsConfidentialFakeSecret(f.objects[paths[0]])
	}
	freeBusy := "FREEBUSY;FBTYPE=BUSY:20260102T090000Z/20260102T100000Z\r\n"
	if f.fault == "restricted-freebusy-empty" {
		freeBusy = ""
	}
	private := ""
	if f.fault == "restricted-unfiltered-FREEBUSY" || f.fault == "restricted-unfiltered-all" {
		private = "SUMMARY;LANGUAGE=en:" + secret + "\r\nLOCATION;LANGUAGE=en:" + secret + "\r\nCOMMENT;LANGUAGE=en:" + secret + "\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:" + secret + "\r\nEND:VALARM\r\n"
	}
	data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//restricted derived//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260102T090000Z\r\nDTEND:20260102T100000Z\r\n" + freeBusy + private + "END:VFREEBUSY\r\nEND:VCALENDAR\r\n"
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(data))
}

func (f *strictPrivateEventsPublicFake) serveRestrictedReport(w http.ResponseWriter, path string, body []byte, user, method string) {
	if method == "FREEBUSY" {
		f.serveRestrictedFreeBusy(w)
		return
	}
	if f.fault == "restricted-malformed-QUERY" && method == "QUERY" && f.restrictedCollection() {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus`))
		return
	}
	paths := f.restrictedReportPaths(method, body, user)
	responses := []string{}
	for index, candidate := range paths {
		data := f.restrictedData(candidate, method, user)
		property := `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(string(data)) + `</C:calendar-data>`
		if f.fault == "restricted-missing-data-"+method && f.access[candidate] == "RESTRICTED" {
			property = `<D:resourcetype/>`
		}
		response := strictPrivateEventsPublicResponse(candidate, strictPrivateEventsPublicPropstat(property, 200))
		responses = append(responses, response)
		if index == 0 && f.fault == "restricted-duplicate-QUERY" && method == "QUERY" && f.restrictedCollection() {
			responses = append(responses, response)
		}
	}
	f.writeMultistatus(w, responses...)
}

func (f *strictPrivateEventsPublicFake) serveRestrictedComponents(w http.ResponseWriter, path string) {
	if f.fault == "restricted-components-hidden" {
		f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, strictPrivateEventsPublicPropstat(`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, 404)))
		return
	}
	components := []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"}
	if f.fault == "restricted-components-restricted" {
		components = []string{"VEVENT"}
	}
	if f.fault == "restricted-components-malformed" {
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
