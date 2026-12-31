package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictLegacyFakeCollection struct {
	calendar    bool
	addressbook bool
	displayname string
	components  []string
}

type strictLegacyFake struct {
	mu          sync.Mutex
	fault       string
	collections map[string]strictLegacyFakeCollection
	objects     map[string][]byte
	requests    int
}

type strictLegacyPropertyName struct {
	space string
	local string
}

func strictLegacyFakePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "/" {
		return "/"
	}
	return "/" + strings.Trim(value, "/")
}

func strictLegacyFakeParent(value string) string {
	value = strictLegacyFakePath(value)
	if value == "/" {
		return "/"
	}
	return strictLegacyFakePath(path.Dir(value))
}

func newStrictLegacyFake(fault string) *strictLegacyFake {
	return &strictLegacyFake{
		fault: fault,
		collections: map[string]strictLegacyFakeCollection{
			"/calendars":    {displayname: "calendars", components: []string{"VEVENT"}},
			"/addressbooks": {addressbook: true, displayname: "addressbooks"},
			"/plain":        {displayname: "plain"},
		},
		objects: map[string][]byte{},
	}
}

func strictLegacyFakePrefix(space string) string {
	switch space {
	case davNamespace:
		return "D"
	case carddavNamespace:
		return "K"
	default:
		return "C"
	}
}

func strictLegacyFakeProperty(space, local, value string, raw bool) string {
	prefix := strictLegacyFakePrefix(space)
	if !raw {
		value = xmlEsc(value)
	}
	return "<" + prefix + ":" + local + ">" + value + "</" + prefix + ":" + local + ">"
}

func strictLegacyFakeError(w http.ResponseWriter, status int, space, local string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	prefix := strictLegacyFakePrefix(space)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:K="urn:ietf:params:xml:ns:carddav"><%s:%s/></D:error>`, prefix, local)
}

func strictLegacyFakeMultistatus(w http.ResponseWriter, responses string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:K="urn:ietf:params:xml:ns:carddav">`+responses+`</D:multistatus>`)
}

func strictLegacyFakePropstatResponse(path, property string, status int, errorXML string) string {
	return `<D:response><D:href>` + xmlEsc(path) + `</D:href><D:propstat><D:prop>` + property + `</D:prop><D:status>` + fmt.Sprintf("HTTP/1.1 %d Status", status) + `</D:status>` + errorXML + `</D:propstat></D:response>`
}

func strictLegacyFakeRequestedProperties(body []byte) []strictLegacyPropertyName {
	root, err := strictParseXML(body)
	if err != nil || root == nil {
		return nil
	}
	prop := strictXMLDescendant(root, davNamespace, "prop")
	if prop == nil {
		return nil
	}
	var properties []strictLegacyPropertyName
	for _, child := range prop.Children {
		properties = append(properties, strictLegacyPropertyName{space: child.Name.Space, local: child.Name.Local})
	}
	return properties
}

func (f *strictLegacyFake) propfindResponse(requestPath string, requested []strictLegacyPropertyName) string {
	collection, isCollection := f.collections[requestPath]
	_, isObject := f.objects[requestPath]
	if !isCollection && !isObject {
		return ""
	}
	var ok, missing []string
	for _, property := range requested {
		value := ""
		raw := false
		found := true
		switch property.local {
		case "resourcetype":
			if isCollection {
				value = "<D:collection/>"
				if collection.calendar {
					value += "<C:calendar/>"
				}
				if collection.addressbook {
					value += "<K:addressbook/>"
				}
				raw = true
			}
		case "getetag":
			value = `"legacy-etag"`
		case "displayname":
			value = collection.displayname
			if value == "" {
				value = path.Base(requestPath)
			}
		case "supported-report-set":
			if isCollection {
				var reports []string
				if collection.calendar || !collection.addressbook && f.fault != "ordinary-unadvertised-success" {
					reports = []string{"calendar-query", "calendar-multiget", "free-busy-query"}
				}
				for _, report := range reports {
					value += "<D:supported-report><D:report><C:" + report + "/></D:report></D:supported-report>"
				}
				raw = true
			} else {
				found = false
			}
		case "supported-calendar-component-set":
			if isCollection && collection.calendar {
				components := collection.components
				if len(components) == 0 {
					components = []string{"VEVENT"}
				}
				for _, component := range components {
					value += `<C:comp name="` + xmlEsc(component) + `"/>`
				}
				raw = true
			} else {
				found = false
			}
		case "calendar-data":
			if f.fault == "propfind-calendar-data-200" {
				value = "BEGIN:VCALENDAR"
			} else {
				found = false
			}
		default:
			found = false
		}
		encoded := strictLegacyFakeProperty(property.space, property.local, value, raw)
		if found {
			ok = append(ok, encoded)
		} else {
			missing = append(missing, encoded)
		}
	}
	response := `<D:response><D:href>` + xmlEsc(requestPath) + `</D:href>`
	if len(ok) > 0 {
		response += `<D:propstat><D:prop>` + strings.Join(ok, "") + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	}
	if len(missing) > 0 {
		response += `<D:propstat><D:prop>` + strings.Join(missing, "") + `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
	}
	return response + `</D:response>`
}

func (f *strictLegacyFake) servePropfind(w http.ResponseWriter, r *http.Request, requestPath string, body []byte) {
	if _, ok := f.collections[requestPath]; !ok {
		if _, ok := f.objects[requestPath]; !ok {
			w.WriteHeader(404)
			return
		}
	}
	requested := strictLegacyFakeRequestedProperties(body)
	paths := []string{requestPath}
	if r.Header.Get("Depth") == "1" {
		if _, ok := f.collections[requestPath]; ok {
			var children []string
			for candidate := range f.collections {
				if candidate != requestPath && strictLegacyFakeParent(candidate) == requestPath {
					children = append(children, candidate)
				}
			}
			for candidate := range f.objects {
				if strictLegacyFakeParent(candidate) == requestPath {
					children = append(children, candidate)
				}
			}
			sort.Strings(children)
			paths = append(paths, children...)
		}
	}
	var responses strings.Builder
	for _, candidate := range paths {
		responses.WriteString(f.propfindResponse(candidate, requested))
	}
	strictLegacyFakeMultistatus(w, responses.String())
}

func strictLegacyFakeUID(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(strings.ToUpper(line), "UID:") {
			return strings.TrimSpace(line[len("UID:"):])
		}
	}
	return ""
}

func (f *strictLegacyFake) servePut(w http.ResponseWriter, r *http.Request, requestPath string, body []byte) {
	contentType := r.Header.Get("Content-Type")
	parent := f.collections[strictLegacyFakeParent(requestPath)]
	precondition := ""
	status := 403
	switch {
	case strings.HasPrefix(contentType, "text/plain") && parent.calendar:
		precondition = "supported-calendar-data"
	case strings.Contains(contentType, "bogus-charset") && parent.calendar:
		status = 415
	case strings.Contains(string(body), "DTSTART:not-a-date") && parent.calendar, strings.Contains(string(body), "BAD PROP!") && parent.calendar:
		precondition = "valid-calendar-data"
	case strings.Contains(string(body), `TYPE="unterminated`) && parent.addressbook:
		precondition = "valid-address-data"
	case strings.Count(strings.ToUpper(string(body)), "BEGIN:VEVENT") > 1 && parent.calendar:
		precondition = "valid-calendar-object-resource"
	}
	uid := strictLegacyFakeUID(body)
	if precondition == "" && status == 403 && uid != "" && (parent.calendar || parent.addressbook) {
		if previous, ok := f.objects[requestPath]; ok && strictLegacyFakeUID(previous) != uid {
			precondition = "no-uid-conflict"
		} else {
			for candidate, existing := range f.objects {
				if candidate != requestPath && strictLegacyFakeParent(candidate) == strictLegacyFakeParent(requestPath) && strictLegacyFakeUID(existing) == uid {
					precondition = "no-uid-conflict"
					break
				}
			}
		}
	}
	if strings.Contains(string(body), "intentionally made very long") {
		if f.fault == "long-line-reject" || f.fault == "long-line-mutation" {
			if f.fault == "long-line-mutation" {
				f.objects[requestPath] = append([]byte(nil), body...)
			}
			w.WriteHeader(400)
			return
		}
	}
	if precondition != "" || status == 415 {
		if f.fault == "put-accept-invalid" || f.fault == "card-accept-invalid" {
			f.objects[requestPath] = append([]byte(nil), body...)
			w.WriteHeader(201)
			return
		}
		if f.fault == "put-refusal-mutation" {
			f.objects[requestPath] = append([]byte(nil), body...)
		}
		if f.fault == "wrong-precondition" {
			precondition = "valid-filter"
		}
		if f.fault == "wrong-status" {
			status = 400
		}
		if f.fault == "charset-status-500" && status == 415 {
			w.WriteHeader(500)
			return
		}
		if status == 415 {
			w.WriteHeader(status)
			return
		}
		space := caldavNamespace
		if precondition == "valid-address-data" {
			space = carddavNamespace
		}
		strictLegacyFakeError(w, status, space, precondition)
		return
	}
	_, exists := f.objects[requestPath]
	f.objects[requestPath] = append([]byte(nil), body...)
	if exists {
		w.WriteHeader(204)
	} else {
		w.WriteHeader(201)
	}
}

func (f *strictLegacyFake) serveMKCALENDAR(w http.ResponseWriter, r *http.Request, requestPath string, body []byte) {
	if _, exists := f.collections[requestPath]; exists {
		if f.fault == "mkcalendar-existing-405" {
			w.WriteHeader(405)
			return
		}
		strictLegacyFakeError(w, 403, davNamespace, "resource-must-be-null")
		return
	}
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Local != "mkcalendar" {
		if f.fault == "mkcalendar-accept-invalid" {
			f.collections[requestPath] = strictLegacyFakeCollection{calendar: true, components: []string{"VEVENT"}}
			w.WriteHeader(201)
			return
		}
		w.WriteHeader(400)
		return
	}
	text := string(body)
	if strings.Contains(requestPath, "plain-5-4") {
		if f.fault == "mkcalendar-location-refuse" || f.fault == "mkcalendar-refusal-mutation" {
			if f.fault == "mkcalendar-refusal-mutation" {
				f.collections[requestPath] = strictLegacyFakeCollection{calendar: true, components: []string{"VEVENT"}}
			}
			strictLegacyFakeError(w, 403, caldavNamespace, "calendar-collection-location-ok")
			return
		}
	}
	if strings.Contains(requestPath, "cal-5-7c") && f.fault != "mkcalendar-component-accept" {
		status := 403
		if f.fault == "mkcalendar-component-200" {
			status = 200
		}
		property := `<C:supported-calendar-component-set><C:comp name="VEVENT"/></C:supported-calendar-component-set>`
		strictLegacyFakeMultistatus(w, strictLegacyFakePropstatResponse(requestPath, property, status, ""))
		return
	}
	if strings.Contains(requestPath, "nocaltype-5-45") && !strings.Contains(text, "calendar</") && f.fault != "mkcalendar-accept-no-type" {
		if f.fault == "mkcalendar-top-level" {
			strictLegacyFakeError(w, 403, caldavNamespace, "initialize-calendar-collection")
			return
		}
		property := `<D:resourcetype><D:collection/></D:resourcetype>`
		strictLegacyFakeMultistatus(w, strictLegacyFakePropstatResponse(requestPath, property, 403, ""))
		return
	}
	collection := strictLegacyFakeCollection{calendar: true, displayname: path.Base(requestPath), components: []string{"VEVENT"}}
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if strings.Contains(text, `name="`+component+`"`) {
			collection.components = append(collection.components, component)
		}
	}
	f.collections[requestPath] = collection
	w.WriteHeader(201)
}

func (f *strictLegacyFake) serveReport(w http.ResponseWriter, r *http.Request, requestPath string, body []byte) {
	if f.fault == "report-mutation" {
		f.objects[strictLegacyFakePath(requestPath)+"/mutated.ics"] = []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n")
	}
	root, err := strictParseXML(body)
	if err != nil || root == nil {
		if f.fault == "malformed-report-207" {
			strictLegacyFakeMultistatus(w, "")
			return
		}
		w.WriteHeader(400)
		return
	}
	if f.fault == "unfiltered-report" {
		response := `<D:response><D:href>` + xmlEsc(requestPath+"/unfiltered.ics") + `</D:href><D:propstat><D:prop><D:getetag>"unfiltered"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
		strictLegacyFakeMultistatus(w, response)
		return
	}
	switch root.Name.Local {
	case "bogus-report":
		if f.fault == "wrong-status" {
			w.WriteHeader(400)
			return
		}
		local := "supported-report"
		if f.fault == "wrong-precondition" {
			local = "valid-filter"
		}
		space := davNamespace
		if local == "valid-filter" {
			space = caldavNamespace
		}
		strictLegacyFakeError(w, 403, space, local)
	case "calendar-multiget":
		hrefs := strictXMLChildren(root, davNamespace, "href")
		if len(hrefs) == 0 {
			if f.fault == "multiget-unfiltered" {
				response := strictLegacyFakePropstatResponse(requestPath+"/unfiltered.ics", `<C:calendar-data>BEGIN:VCALENDAR</C:calendar-data>`, 200, "")
				strictLegacyFakeMultistatus(w, response)
				return
			}
			strictLegacyFakeMultistatus(w, "")
			return
		}
		href := strictLegacyFakePath(strictXMLText(hrefs[0]))
		if f.fault == "multiget-unfiltered" {
			property := `<C:calendar-data>BEGIN:VCALENDAR</C:calendar-data>`
			strictLegacyFakeMultistatus(w, strictLegacyFakePropstatResponse(href, property, 200, ""))
			return
		}
		if f.fault == "multiget-propstat-error" {
			strictLegacyFakeMultistatus(w, strictLegacyFakePropstatResponse(href, `<C:calendar-data/>`, 404, ""))
			return
		}
		response := `<D:response><D:href>` + xmlEsc(href) + `</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response>`
		strictLegacyFakeMultistatus(w, response)
	case "free-busy-query":
		if _, ok := f.objects[requestPath]; ok && f.fault != "freebusy-object-200" {
			w.WriteHeader(403)
			return
		}
		ranges := strictXMLChildren(root, caldavNamespace, "time-range")
		invalid := len(ranges) != 1
		if len(ranges) == 1 {
			start := strictXMLAttr(ranges[0], "", "start")
			end := strictXMLAttr(ranges[0], "", "end")
			invalid = start != "" && end != "" && end <= start
		}
		if invalid && f.fault != "freebusy-200-invalid-range" {
			w.WriteHeader(400)
			return
		}
		collection := f.collections[requestPath]
		if !collection.calendar && f.fault == "ordinary-unsupported" {
			strictLegacyFakeError(w, 403, davNamespace, "supported-report")
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = fmt.Fprint(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nUID:freebusy@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	case "calendar-query":
		collection := f.collections[requestPath]
		if !collection.calendar && f.fault == "ordinary-unsupported" {
			strictLegacyFakeError(w, 403, davNamespace, "supported-report")
			return
		}
		if strings.Contains(string(body), "i;unadvertised-bogus") {
			local := "supported-collation"
			if f.fault == "wrong-precondition" {
				local = "valid-filter"
			}
			strictLegacyFakeError(w, 403, caldavNamespace, local)
			return
		}
		if data := strictXMLDescendant(root, caldavNamespace, "calendar-data"); data != nil && strictXMLDescendant(data, caldavNamespace, "prop") != nil {
			w.WriteHeader(400)
			return
		}
		filter := strictXMLDescendant(root, caldavNamespace, "filter")
		if filter == nil || len(filter.Children) != 1 {
			local := "valid-filter"
			if f.fault == "wrong-precondition" {
				local = "supported-filter"
			}
			strictLegacyFakeError(w, 403, caldavNamespace, local)
			return
		}
		strictLegacyFakeMultistatus(w, "")
	default:
		strictLegacyFakeError(w, 403, davNamespace, "supported-report")
	}
}

func (f *strictLegacyFake) servePost(w http.ResponseWriter, r *http.Request, requestPath string, body []byte) {
	if f.fault == "post-refusal-mutation" {
		f.objects[requestPath+"/posted.ics"] = append([]byte(nil), body...)
		w.WriteHeader(405)
		return
	}
	if f.fault == "post-accept" || f.fault == "post-cross-origin" {
		path := requestPath + "/posted.ics"
		f.objects[path] = append([]byte(nil), body...)
		location := "http://" + r.Host + path
		if f.fault == "post-cross-origin" {
			location = "http://example.invalid/posted.ics"
		}
		w.Header().Set("Location", location)
		w.WriteHeader(201)
		return
	}
	w.WriteHeader(405)
}

func (f *strictLegacyFake) serveMove(w http.ResponseWriter, r *http.Request, requestPath string) {
	destination, _ := url.Parse(r.Header.Get("Destination"))
	destinationPath := strictLegacyFakePath(destination.Path)
	move := func() {
		f.objects[destinationPath] = f.objects[requestPath]
		delete(f.objects, requestPath)
	}
	if f.fault == "move-accept" {
		move()
		w.WriteHeader(201)
		return
	}
	if f.fault == "move-refusal-mutation" {
		move()
	}
	w.WriteHeader(403)
}

func (f *strictLegacyFake) serveProppatch(w http.ResponseWriter, requestPath string) {
	if f.fault == "proppatch-high-level" {
		strictLegacyFakeError(w, 403, davNamespace, "cannot-modify-protected-property")
		return
	}
	collection := f.collections[requestPath]
	status := 403
	if f.fault == "proppatch-200" {
		status = 200
	}
	if f.fault == "proppatch-mutation" {
		collection.components = append(collection.components, "VTODO")
		f.collections[requestPath] = collection
	}
	property := `<C:supported-calendar-component-set><C:comp name="VEVENT"/></C:supported-calendar-component-set>`
	errorXML := `<D:error><D:cannot-modify-protected-property/></D:error>`
	strictLegacyFakeMultistatus(w, strictLegacyFakePropstatResponse(requestPath, property, status, errorXML))
}

func (f *strictLegacyFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	body, _ := io.ReadAll(r.Body)
	requestPath := strictLegacyFakePath(r.URL.Path)
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2, calendar-access, addressbook")
		w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCOL, MKCALENDAR, PROPFIND, PROPPATCH, REPORT, POST, MOVE")
		w.WriteHeader(200)
	case "PROPFIND":
		f.servePropfind(w, r, requestPath, body)
	case "MKCOL":
		if _, exists := f.collections[requestPath]; exists {
			w.WriteHeader(405)
			return
		}
		f.collections[requestPath] = strictLegacyFakeCollection{addressbook: strings.Contains(string(body), "addressbook"), displayname: path.Base(requestPath)}
		w.WriteHeader(201)
	case "MKCALENDAR":
		f.serveMKCALENDAR(w, r, requestPath, body)
	case "PUT":
		f.servePut(w, r, requestPath, body)
	case "GET":
		if body, ok := f.objects[requestPath]; ok {
			_, _ = w.Write(body)
			return
		}
		if _, ok := f.collections[requestPath]; ok {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
		if f.fault == "cleanup-refused" {
			w.WriteHeader(403)
			return
		}
		if _, ok := f.objects[requestPath]; ok {
			delete(f.objects, requestPath)
			w.WriteHeader(204)
			return
		}
		if _, ok := f.collections[requestPath]; ok {
			for candidate := range f.objects {
				if candidate == requestPath || strings.HasPrefix(candidate, strings.TrimSuffix(requestPath, "/")+"/") {
					delete(f.objects, candidate)
				}
			}
			for candidate := range f.collections {
				if candidate == requestPath || strings.HasPrefix(candidate, strings.TrimSuffix(requestPath, "/")+"/") {
					delete(f.collections, candidate)
				}
			}
			w.WriteHeader(204)
			return
		}
		if f.fault == "delete-200" {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
	case "REPORT":
		f.serveReport(w, r, requestPath, body)
	case "POST":
		f.servePost(w, r, requestPath, body)
	case "MOVE":
		f.serveMove(w, r, requestPath)
	case "PROPPATCH":
		f.serveProppatch(w, requestPath)
	default:
		w.WriteHeader(405)
	}
}

var strictLegacyRetainedCases = []string{
	"5.3-mkcalendar-invalid-xml-400",
	"5.4-mkcalendar-wrong-parent",
	"5.5-mkcalendar-existing-405",
	"5.7c-mkcalendar-unsupported-comp",
	"5.10-put-text-plain-415",
	"5.16-propfind-calendar-data-bad-timerange",
	"5.24-multiget-non-calendar-href",
	"5.25-multiget-empty-hrefs-400",
	"5.27-free-busy-on-plain-collection",
	"5.28-unknown-report-400",
	"5.29-report-malformed-xml-400",
	"5.30d-comp-and-prop-filter-same-level-400",
	"5.30f-post-not-allowed-405",
	"5.33-delete-nonexistent-object-404",
	"5.35-move-event-to-addressbook",
	"5.37-put-wrong-charset-415",
	"5.38-duplicate-uid",
	"5.39-calendar-query-on-plain-collection",
	"5.40-free-busy-start-gt-end-400",
	"5.43-empty-filter-400",
	"5.45-mkcalendar-no-calendar-resourcetype-400",
	"5.47-proppatch-protected-component-set",
	"5.53-text-match-unsupported-collation",
	"5.58-prop-directly-under-calendar-data-400",
	"5.66-free-busy-query-no-time-range-400",
	"10.3-invalid-datetime",
	"10.9-vcard-invalid-email",
	"10.12-long-line-unfolded",
	"10.14-duplicate-uid-in-resource",
	"10.19-invalid-prop-name",
}

var strictLegacyRetiredCases = []string{
	"5.7d-put-event-outside-date-range",
	"5.7e-recurring-exceeds-max-instances",
	"5.12-put-invalid-ical",
	"5.13-put-vtodo-vevent-only-403",
	"5.19-time-range-start-gt-end-400",
	"5.20-prop-filter-unsupported",
	"5.21-comp-filter-unsupported",
	"5.36-multi-component-resource",
	"5.42-put-version-1-0-415",
	"5.46-calendar-timezone-proppatch",
	"5.60-expand-invalid-range-400",
	"5.61-limit-recurrence-set-invalid-range-400",
	"10.2-missing-required-props",
	"10.4-valarm-top-level",
	"10.8-vcard-missing-version-fn",
	"10.10-oversized-resource",
	"10.11-bare-lf-rejected",
	"10.18-malformed-duration",
}

func runStrictLegacyFakeCase(t *testing.T, fault string, ids []string) (*strictLegacyFake, []harness.Result) {
	t.Helper()
	fake := newStrictLegacyFake(fault)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens:   map[string]bool{"calendar-access": true, "addressbook": true},
		Allow:       map[string]bool{"MKCALENDAR": true, "MKCOL": true, "REPORT": true},
		HasCalendar: true, HasAddressbook: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
		PlainHome: "/plain/", CurrentPrincipal: "/principals/alice/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Parallel: 1, Results: results, Seed: 73,
		FixturePrefixes: []string{"/calendars/", "/addressbooks/", "/plain/"},
	})
	registerCalDAV(runner)
	registerPayload(runner)
	runner.RunSelected(context.Background(), ids)
	return fake, results.Snapshot()
}

func strictLegacyFakeResidual(fake *strictLegacyFake) (int, int) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return len(fake.collections), len(fake.objects)
}

func TestStrictLegacyAlignmentCompliantEndToEnd(t *testing.T) {
	fake, items := runStrictLegacyFakeCase(t, "", strictLegacyRetainedCases)
	if len(items) != len(strictLegacyRetainedCases) {
		t.Fatalf("results = %d, want %d", len(items), len(strictLegacyRetainedCases))
	}
	for _, item := range items {
		if item.Status != harness.StatusPass {
			t.Errorf("%s = %s: %s", item.Case.ID, item.Status, item.Detail)
		}
	}
	if collections, objects := strictLegacyFakeResidual(fake); collections != 3 || objects != 0 {
		t.Errorf("fixtures leaked: collections=%d objects=%d", collections, objects)
	}
}

func TestStrictLegacyAlignmentRetirements(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerCalDAV(runner)
	registerPayload(runner)
	registered := map[string]bool{}
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			registered[testCase.ID] = true
		}
	}
	for _, id := range strictLegacyRetiredCases {
		if registered[id] {
			t.Errorf("retired case %s remains registered", id)
		}
	}
	for _, id := range strictLegacyRetainedCases {
		if !registered[id] {
			t.Errorf("retained case %s is not registered", id)
		}
	}
}

func TestStrictLegacyAlignmentFaultsEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		fault      string
		ids        []string
		want       harness.Status
		wantDetail string
	}{
		{name: "wrong PUT status", fault: "wrong-status", ids: []string{"5.10-put-text-plain-415"}, want: harness.StatusFail, wantDetail: "status 400"},
		{name: "wrong charset PUT status", fault: "charset-status-500", ids: []string{"5.37-put-wrong-charset-415"}, want: harness.StatusFail, wantDetail: "status: got 500"},
		{name: "wrong REPORT precondition", fault: "wrong-precondition", ids: []string{"5.28-unknown-report-400"}, want: harness.StatusFail, wantDetail: "supported-report"},
		{name: "unfiltered report", fault: "unfiltered-report", ids: []string{"5.30d-comp-and-prop-filter-same-level-400", "5.43-empty-filter-400", "5.53-text-match-unsupported-collation", "5.58-prop-directly-under-calendar-data-400", "5.66-free-busy-query-no-time-range-400"}, want: harness.StatusFail},
		{name: "malformed REPORT accepted", fault: "malformed-report-207", ids: []string{"5.29-report-malformed-xml-400"}, want: harness.StatusFail},
		{name: "PROPFIND calendar-data returned", fault: "propfind-calendar-data-200", ids: []string{"5.16-propfind-calendar-data-bad-timerange"}, want: harness.StatusFail},
		{name: "multiget propstat error", fault: "multiget-propstat-error", ids: []string{"5.24-multiget-non-calendar-href"}, want: harness.StatusFail, wantDetail: "response-level"},
		{name: "multiget unfiltered", fault: "multiget-unfiltered", ids: []string{"5.25-multiget-empty-hrefs-400"}, want: harness.StatusFail},
		{name: "accepted malformed MKCALENDAR", fault: "mkcalendar-accept-invalid", ids: []string{"5.3-mkcalendar-invalid-xml-400"}, want: harness.StatusFail},
		{name: "existing MKCALENDAR 405", fault: "mkcalendar-existing-405", ids: []string{"5.5-mkcalendar-existing-405"}, want: harness.StatusFail, wantDetail: "status 405"},
		{name: "MKCALENDAR successful propstat", fault: "mkcalendar-component-200", ids: []string{"5.7c-mkcalendar-unsupported-comp"}, want: harness.StatusFail},
		{name: "MKCALENDAR location refusal", fault: "mkcalendar-location-refuse", ids: []string{"5.4-mkcalendar-wrong-parent"}, want: harness.StatusPass},
		{name: "MKCALENDAR refusal mutation", fault: "mkcalendar-refusal-mutation", ids: []string{"5.4-mkcalendar-wrong-parent"}, want: harness.StatusFail},
		{name: "MKCALENDAR component acceptance", fault: "mkcalendar-component-accept", ids: []string{"5.7c-mkcalendar-unsupported-comp"}, want: harness.StatusPass},
		{name: "MKCALENDAR top-level postcondition", fault: "mkcalendar-top-level", ids: []string{"5.45-mkcalendar-no-calendar-resourcetype-400"}, want: harness.StatusPass},
		{name: "MKCALENDAR calendar type acceptance", fault: "mkcalendar-accept-no-type", ids: []string{"5.45-mkcalendar-no-calendar-resourcetype-400"}, want: harness.StatusPass},
		{name: "POST acceptance", fault: "post-accept", ids: []string{"5.30f-post-not-allowed-405"}, want: harness.StatusPass},
		{name: "POST refusal mutation", fault: "post-refusal-mutation", ids: []string{"5.30f-post-not-allowed-405"}, want: harness.StatusFail, wantDetail: "state changed"},
		{name: "POST cross-origin location", fault: "post-cross-origin", ids: []string{"5.30f-post-not-allowed-405"}, want: harness.StatusSkip, wantDetail: "same-origin"},
		{name: "DELETE nonexistent accepted", fault: "delete-200", ids: []string{"5.33-delete-nonexistent-object-404"}, want: harness.StatusFail},
		{name: "MOVE acceptance", fault: "move-accept", ids: []string{"5.35-move-event-to-addressbook"}, want: harness.StatusFail},
		{name: "MOVE refusal mutation", fault: "move-refusal-mutation", ids: []string{"5.35-move-event-to-addressbook"}, want: harness.StatusFail},
		{name: "REPORT mutation", fault: "report-mutation", ids: []string{"5.40-free-busy-start-gt-end-400"}, want: harness.StatusFail, wantDetail: "state changed"},
		{name: "PROPPATCH high-level error", fault: "proppatch-high-level", ids: []string{"5.47-proppatch-protected-component-set"}, want: harness.StatusFail},
		{name: "PROPPATCH successful propstat", fault: "proppatch-200", ids: []string{"5.47-proppatch-protected-component-set"}, want: harness.StatusFail},
		{name: "PROPPATCH refusal mutation", fault: "proppatch-mutation", ids: []string{"5.47-proppatch-protected-component-set"}, want: harness.StatusFail, wantDetail: "state changed"},
		{name: "ordinary collection unsupported", fault: "ordinary-unsupported", ids: []string{"5.27-free-busy-on-plain-collection", "5.39-calendar-query-on-plain-collection"}, want: harness.StatusPass},
		{name: "ordinary collection unadvertised success", fault: "ordinary-unadvertised-success", ids: []string{"5.39-calendar-query-on-plain-collection"}, want: harness.StatusFail, wantDetail: "supported-report-set"},
		{name: "free-busy object target accepted", fault: "freebusy-object-200", ids: []string{"5.27-free-busy-on-plain-collection"}, want: harness.StatusFail},
		{name: "free-busy invalid request accepted", fault: "freebusy-200-invalid-range", ids: []string{"5.40-free-busy-start-gt-end-400", "5.66-free-busy-query-no-time-range-400"}, want: harness.StatusFail},
		{name: "duplicate UID accepted", fault: "put-accept-invalid", ids: []string{"5.38-duplicate-uid", "10.14-duplicate-uid-in-resource"}, want: harness.StatusFail},
		{name: "invalid calendar PUT accepted", fault: "put-accept-invalid", ids: []string{"10.3-invalid-datetime", "10.19-invalid-prop-name"}, want: harness.StatusFail, wantDetail: "status 201"},
		{name: "invalid calendar PUT refusal mutation", fault: "put-refusal-mutation", ids: []string{"10.3-invalid-datetime"}, want: harness.StatusFail},
		{name: "invalid vCard PUT accepted", fault: "card-accept-invalid", ids: []string{"10.9-vcard-invalid-email"}, want: harness.StatusFail, wantDetail: "HTTP 201"},
		{name: "long-line rejection", fault: "long-line-reject", ids: []string{"10.12-long-line-unfolded"}, want: harness.StatusPass},
		{name: "long-line refusal mutation", fault: "long-line-mutation", ids: []string{"10.12-long-line-unfolded"}, want: harness.StatusFail},
		{name: "cleanup refusal", fault: "cleanup-refused", ids: []string{"5.10-put-text-plain-415"}, want: harness.StatusError, wantDetail: "teardown"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictLegacyFakeCase(t, probe.fault, probe.ids)
			if len(items) != len(probe.ids) {
				t.Fatalf("results = %d, want %d", len(items), len(probe.ids))
			}
			for _, item := range items {
				if item.Status != probe.want || probe.wantDetail != "" && !strings.Contains(item.Detail, probe.wantDetail) {
					t.Errorf("%s = %s: %s, want %s containing %q", item.Case.ID, item.Status, item.Detail, probe.want, probe.wantDetail)
				}
			}
			if probe.fault != "cleanup-refused" {
				if collections, objects := strictLegacyFakeResidual(fake); collections != 3 || objects != 0 {
					t.Errorf("fixtures leaked: collections=%d objects=%d", collections, objects)
				}
			}
		})
	}
}
