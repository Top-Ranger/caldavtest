package groups

import (
	"net/http"
	"sort"
	"strings"
)

func (f *strictPrivateEventsPublicFake) methodMode() bool {
	return f.fault == "" || strings.HasPrefix(f.fault, "method-")
}

func (f *strictPrivateEventsPublicFake) methodObject(path string) bool {
	if f.objects[path] == nil || f.access[path] != "CONFIDENTIAL" && f.access[path] != "RESTRICTED" {
		return false
	}
	return strings.HasSuffix(path, "-main.ics") || strings.HasSuffix(path, "-disposable.ics")
}

func (f *strictPrivateEventsPublicFake) methodCollection() bool {
	for path := range f.objects {
		if f.dynamic(path) && f.methodObject(path) {
			return true
		}
	}
	return false
}

func (f *strictPrivateEventsPublicFake) methodPaths() []string {
	paths := []string{}
	for path := range f.objects {
		if f.dynamic(path) && f.methodObject(path) && strings.HasSuffix(path, "-main.ics") {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func strictPrivateEventsMethodFakeRestrictedOverfiltered(body []byte) []byte {
	lines := []string{}
	for _, line := range strings.Split(string(body), "\r\n") {
		if strings.HasPrefix(line, "SUMMARY") || strings.HasPrefix(line, "LOCATION") {
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func (f *strictPrivateEventsPublicFake) methodData(path, user string) []byte {
	body := f.objects[path]
	if user == "alice" {
		return body
	}
	access := f.access[path]
	if f.fault == "method-get-unfiltered" || f.fault == "method-restricted-get-unfiltered" && access == "RESTRICTED" {
		return body
	}
	filtered, err := strictPrivateEventsMethodFiltered(body, access)
	if err != nil {
		return body
	}
	if f.fault == "method-overfiltered-get" {
		return strictPrivateEventsConfidentialFakeOverfiltered(filtered)
	}
	if f.fault == "method-restricted-overfiltered-get" && access == "RESTRICTED" {
		return strictPrivateEventsMethodFakeRestrictedOverfiltered(filtered)
	}
	if f.fault == "method-alternate" {
		root, parseErr := strictPrivateEventsParse(filtered)
		if parseErr == nil {
			strictPrivateEventsConfidentialFakeReordered(root)
			return []byte(strictPrivateEventsConfidentialRenderComponent(root))
		}
	}
	return filtered
}

func (f *strictPrivateEventsPublicFake) serveMethodGet(w http.ResponseWriter, path, user string) {
	if user == "bob" && f.fault == "method-read-denied" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.methodData(path, user))
}

func (f *strictPrivateEventsPublicFake) serveMethodPropfind(w http.ResponseWriter, path string, body []byte, user string) {
	if user == "bob" && f.fault == "method-propfind-denied" && strings.Contains(string(body), "private-marker") {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(path, davNamespace, "write") + `</D:error>`))
		return
	}
	request := string(body)
	propstats := []string{}
	if strings.Contains(request, "current-user-privilege-set") {
		status := 200
		if f.fault == "method-object-privileges-hidden" {
			status = 404
		}
		write := f.fault == "method-write-not-denied" || f.fault == "method-privileges-changed" && f.methodAttempted
		property := strictPrivateEventsPublicPrivilegesProperty(true, write)
		if f.fault == "method-write-content-granted" {
			property = `<D:current-user-privilege-set><D:privilege><D:read/></D:privilege><D:privilege><D:write-content/></D:privilege></D:current-user-privilege-set>`
		}
		propstats = append(propstats, strictPrivateEventsPublicPropstat(property, status))
	}
	if strings.Contains(request, "resourcetype") {
		propstats = append(propstats, strictPrivateEventsPublicPropstat(`<D:resourcetype/>`, 200))
	}
	if strings.Contains(request, "private-marker") {
		value := f.marker
		if f.fault == "method-propfind-marker-changed" && user == "bob" {
			value = "attacker"
		}
		propstats = append(propstats, strictPrivateEventsPublicPropstat(strictPrivateEventsPublicMarkerXML(value), 200))
	}
	if strings.Contains(request, "acl") {
		status := 200
		if f.fault == "method-object-acl-hidden" {
			status = 404
		}
		if f.methodACLProperty == "" && status == 200 {
			f.methodACLProperty = f.aclProperty()
		}
		acl := f.methodACLProperty
		if acl == "" {
			acl = `<D:acl xmlns:D="DAV:"/>`
		}
		if f.methodACLModified {
			acl = `<D:acl xmlns:D="DAV:"/>`
		}
		propstats = append(propstats, strictPrivateEventsPublicPropstat(acl, status))
	}
	if f.fault == "method-propfind-calendar-data" && user == "bob" {
		data := `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(string(f.objects[path])) + `</C:calendar-data>`
		propstats = append(propstats, strictPrivateEventsPublicPropstat(data, 200))
	}
	f.writeMultistatus(w, strictPrivateEventsPublicResponse(path, propstats...))
}

func (f *strictPrivateEventsPublicFake) serveMethodPut(w http.ResponseWriter, path string, body []byte, user string) bool {
	if !f.methodMode() || !strings.HasSuffix(path, "-main.ics") && !strings.HasSuffix(path, "-disposable.ics") {
		return false
	}
	access := strictPrivateEventsPublicAccessValue(body)
	if user == "alice" {
		if f.fault == "method-main-refused" && strings.HasSuffix(path, "-main.ics") || f.fault == "method-restricted-main-refused" && access == "RESTRICTED" || f.fault == "method-disposable-refused" && strings.HasSuffix(path, "-disposable.ics") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		if f.fault == "method-owner-baseline-filtered" && strings.HasSuffix(path, "-main.ics") {
			f.objects[path] = strictPrivateEventsFiltered(body)
			f.access[path] = access
			w.WriteHeader(http.StatusCreated)
			return true
		}
		return false
	}
	if !f.methodObject(path) || !strings.HasSuffix(path, "-main.ics") {
		return false
	}
	f.methodAttempted = true
	if f.fault == "method-put-accepted" || f.fault == "method-restricted-put-accepted" && f.access[path] == "RESTRICTED" {
		f.objects[path] = body
		f.access[path] = strictPrivateEventsPublicAccessValue(body)
		w.WriteHeader(http.StatusOK)
		return true
	}
	if f.fault == "method-leak-404" {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(f.objects[path])
		return true
	}
	if f.fault == "method-alternate" {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if f.fault == "method-acl-changed" {
		f.methodACLModified = true
	}
	if f.fault == "method-collection-acl-changed" {
		f.aclModified = true
	}
	if f.fault == "method-malformed-error" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error`))
		return true
	}
	target := path
	if f.fault == "method-wrong-need" {
		target = "/wrong"
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(target, davNamespace, "write-content") + `</D:error>`))
	return true
}

func (f *strictPrivateEventsPublicFake) serveMethodProppatch(w http.ResponseWriter, path string, body []byte, user string) {
	if user == "alice" {
		if f.fault == "method-marker-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.marker = "baseline"
		f.writePrivateMarker(w, path, f.marker, 200, "")
		return
	}
	f.methodAttempted = true
	if f.fault == "method-proppatch-accepted" {
		f.marker = "attacker"
		f.writePrivateMarker(w, path, f.marker, 200, "")
		return
	}
	if f.fault == "method-unrequested-proppatch" {
		propstat := `<D:propstat><D:prop>` + strictPrivateEventsPublicMarkerXML(f.marker) + `<D:resourcetype/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status>` + strictPrivateEventsPublicNeed(path, davNamespace, "write-properties") + `</D:propstat>`
		f.writeMultistatus(w, `<D:response><D:href>`+xmlEsc(path)+`</D:href>`+propstat+`</D:response>`)
		return
	}
	if f.fault == "method-alternate" {
		f.writePrivateMarker(w, path, f.marker, 403, strictPrivateEventsPublicNeed(path, davNamespace, "write"))
		return
	}
	if f.fault == "method-proppatch-malformed" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error`))
		return
	}
	target := path
	if f.fault == "method-proppatch-wrong-need" {
		target = "/wrong"
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(target, davNamespace, "write-properties") + `</D:error>`))
}

func (f *strictPrivateEventsPublicFake) serveMethodFreeBusy(w http.ResponseWriter) {
	if f.fault == "method-freebusy-denied" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	paths := f.methodPaths()
	uid := "method-derived@caldavtest.local"
	secret := ""
	if len(paths) > 0 {
		uid = strictPrivateEventsPublicUID(f.objects[paths[0]])
		secret = strictPrivateEventsConfidentialFakeSecret(f.objects[paths[0]])
	}
	if f.fault == "method-cross-object-mutation" && len(paths) > 1 {
		for _, path := range paths {
			if strings.HasSuffix(path, "confidential-main.ics") {
				f.objects[path] = []byte(strings.Replace(string(f.objects[path]), "END:VCALENDAR", "X-CROSS-OBJECT-MUTATION:true\r\nEND:VCALENDAR", 1))
			}
		}
	}
	freeBusy := "FREEBUSY;FBTYPE=BUSY:20260102T090000Z/20260102T100000Z\r\n"
	if f.fault == "method-freebusy-empty" {
		freeBusy = ""
	}
	private := ""
	if f.fault == "method-freebusy-unfiltered" {
		private = "COMMENT;LANGUAGE=en:" + secret + "\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:" + secret + "\r\nEND:VALARM\r\n"
	}
	data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//method derived//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260102T090000Z\r\nDTEND:20260102T100000Z\r\n" + freeBusy + private + "END:VFREEBUSY\r\nEND:VCALENDAR\r\n"
	if f.fault == "method-freebusy-multiple" {
		data = strings.Replace(data, "END:VCALENDAR\r\n", "BEGIN:VFREEBUSY\r\nUID:second@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n", 1)
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(data))
}

func (f *strictPrivateEventsPublicFake) serveMethodDelete(w http.ResponseWriter, path string) {
	if f.fault == "method-delete-denied" || f.fault == "method-restricted-delete-denied" && f.access[path] == "RESTRICTED" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:">` + strictPrivateEventsPublicNeed(path, davNamespace, "write") + `</D:error>`))
		return
	}
	if f.fault == "method-delete-leak" {
		body := f.objects[path]
		delete(f.objects, path)
		delete(f.access, path)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	if f.fault != "method-delete-residual" {
		delete(f.objects, path)
		delete(f.access, path)
	}
	if f.fault == "method-alternate" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
