package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type strictResourceSharingCounters struct {
	total       int
	options     int
	mkcalendars int
	puts        int
	gets        int
	propfinds   int
	acls        int
	deletes     int
}

type strictResourceSharingFake struct {
	mu               sync.Mutex
	fault            string
	token            bool
	calendarHome     bool
	secondUser       bool
	client2          bool
	currentPrincipal bool
	secondPrincipal  bool
	secondHome       bool
	aclFeature       bool
	calendars        map[string]bool
	objects          map[string][]byte
	acl              *strictXMLNode
	counters         strictResourceSharingCounters
}

func newStrictResourceSharingFake(fault string) *strictResourceSharingFake {
	acl, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/alice/</D:href></D:principal><D:grant><D:privilege><D:all/></D:privilege></D:grant></D:ace></D:acl>`))
	if err != nil {
		panic(err)
	}
	return &strictResourceSharingFake{
		fault: fault, token: true, calendarHome: true, secondUser: true, client2: true, currentPrincipal: true, secondPrincipal: true, secondHome: true, aclFeature: true,
		calendars: map[string]bool{"/calendars/alice/original": true, "/calendars/bob/original": true},
		objects:   map[string][]byte{"/calendars/alice/original/keep.ics": []byte("alice-baseline"), "/calendars/bob/original/keep.ics": []byte("bob-baseline")},
		acl:       acl,
	}
}

func strictResourceSharingWriteResource(w http.ResponseWriter, path string, collection, calendar bool) {
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype>`, path)
	if collection {
		_, _ = fmt.Fprint(w, `<D:collection/>`)
	}
	if calendar {
		_, _ = fmt.Fprint(w, `<C:calendar/>`)
	}
	_, _ = fmt.Fprint(w, `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func strictResourceSharingPropstat(w http.ResponseWriter, code int, property string) {
	_, _ = fmt.Fprintf(w, `<D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat>`, property, code)
}

func (f *strictResourceSharingFake) servePrincipal(w http.ResponseWriter, path, user string, body []byte) {
	principal := "/principals/" + user + "/"
	href := principal
	if path == "" {
		href = "/"
	}
	property := `<D:current-user-principal xmlns:D="DAV:"><D:href>` + principal + `</D:href></D:current-user-principal>`
	if user == "bob" && !f.secondPrincipal {
		property = `<D:current-user-principal xmlns:D="DAV:"/>`
	}
	if strings.Contains(string(body), "calendar-home-set") {
		property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/calendars/` + user + `/</D:href></C:calendar-home-set>`
		if user == "bob" && !f.secondHome {
			property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href>`, href)
	strictResourceSharingPropstat(w, http.StatusOK, property)
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictResourceSharingFake) serveHome(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	strictResourceSharingWriteResource(w, path, true, false)
	members := map[string]bool{}
	for candidate := range f.calendars {
		if strictSchedulingImmediate(path, candidate) {
			members[candidate] = true
		}
	}
	for candidate := range f.objects {
		if strictSchedulingImmediate(path, candidate) {
			members[candidate] = true
		}
	}
	paths := make([]string, 0, len(members))
	for candidate := range members {
		paths = append(paths, candidate)
	}
	sort.Strings(paths)
	for _, candidate := range paths {
		collection := f.calendars[candidate]
		strictResourceSharingWriteResource(w, candidate, collection, collection)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictResourceSharingFake) supportedProperty(user, path string) string {
	if f.fault == "supported-missing" || f.fault == "nonowner-supported-missing" && user == "bob" || f.fault == "object-supported-missing" && strings.HasSuffix(path, ".ics") || f.fault == "nonowner-object-supported-missing" && user == "bob" && strings.HasSuffix(path, ".ics") {
		return ""
	}
	markers := ""
	if f.fault == "abstract-protected" {
		markers = `<D:abstract/><D:protected/>`
	}
	share := `<D:supported-privilege><D:privilege><D:share/></D:privilege>` + markers + `<D:description xml:lang="en">Share</D:description></D:supported-privilege>`
	if f.fault == "supported-duplicate" {
		share += share
	}
	return `<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:all/></D:privilege><D:description xml:lang="en">All</D:description>` + share + `</D:supported-privilege></D:supported-privilege-set>`
}

func (f *strictResourceSharingFake) currentProperty(user, path string) string {
	privileges := `<D:privilege><D:read/></D:privilege>`
	if user == "alice" {
		privileges = `<D:privilege><D:all/></D:privilege><D:privilege><D:share/></D:privilege>`
		if f.fault == "owner-share-missing" {
			privileges = `<D:privilege><D:all/></D:privilege>`
		}
		if f.fault == "current-duplicate" || f.fault == "object-current-duplicate" && strings.HasSuffix(path, ".ics") {
			privileges += `<D:privilege><D:share/></D:privilege>`
		}
	} else if f.fault == "nonowner-share-capable" {
		privileges += `<D:privilege><D:share/></D:privilege>`
	}
	if f.fault == "nonowner-current-duplicate" && user == "bob" {
		privileges += `<D:privilege><D:share/></D:privilege><D:privilege><D:share/></D:privilege>`
	}
	return `<D:current-user-privilege-set xmlns:D="DAV:">` + privileges + `</D:current-user-privilege-set>`
}

func (f *strictResourceSharingFake) shareAccessProperty(path string) (string, bool) {
	if f.fault == "object-share-access-wrong" && strings.HasSuffix(path, ".ics") {
		return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, true
	}
	switch f.fault {
	case "explicit-not-shared":
		return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, true
	case "share-access-shared-owner":
		return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, true
	case "share-access-multiple":
		return `<D:share-access xmlns:D="DAV:"><D:not-shared/><D:read/></D:share-access>`, true
	default:
		return "", false
	}
}

func (f *strictResourceSharingFake) serveResourcePropfind(w http.ResponseWriter, path, user string, body []byte) {
	if user == "bob" && f.fault == "nonowner-inaccessible" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "malformed-xml" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	text := string(body)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href>`, path)
	if strings.Contains(text, "supported-privilege-set") {
		property := f.supportedProperty(user, path)
		switch {
		case f.fault == "supported-shape":
			strictResourceSharingPropstat(w, http.StatusOK, property)
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:supported-privilege-set xmlns:D="DAV:"/>`)
		case property == "":
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:supported-privilege-set xmlns:D="DAV:"/>`)
		default:
			strictResourceSharingPropstat(w, http.StatusOK, property)
		}
	}
	if strings.Contains(text, "current-user-privilege-set") {
		property := f.currentProperty(user, path)
		if f.fault == "current-shape" {
			strictResourceSharingPropstat(w, http.StatusOK, property)
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:current-user-privilege-set xmlns:D="DAV:"/>`)
		} else if f.fault == "current-missing" {
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:current-user-privilege-set xmlns:D="DAV:"/>`)
		} else {
			strictResourceSharingPropstat(w, http.StatusOK, property)
		}
	}
	if strings.Contains(text, "share-access") {
		property, present := f.shareAccessProperty(path)
		switch {
		case f.fault == "share-access-shape":
			strictResourceSharingPropstat(w, http.StatusOK, `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`)
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:share-access xmlns:D="DAV:"/>`)
		case present:
			strictResourceSharingPropstat(w, http.StatusOK, property)
		default:
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:share-access xmlns:D="DAV:"/>`)
		}
	}
	if strings.Contains(text, "<D:owner") {
		if f.calendars[path] && f.aclFeature {
			strictResourceSharingPropstat(w, http.StatusOK, `<D:owner xmlns:D="DAV:"><D:href>/principals/alice/</D:href></D:owner>`)
		} else {
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:owner xmlns:D="DAV:"/>`)
		}
	}
	if strings.Contains(text, "<D:acl") {
		if f.calendars[path] && f.aclFeature {
			acl := f.acl
			if f.fault == "acl-readback-mismatch" && len(acl.Children) > 0 {
				copyACL := *acl
				copyACL.Children = append([]*strictXMLNode(nil), acl.Children[:len(acl.Children)-1]...)
				acl = &copyACL
			}
			rendered, _ := strictPrivateEventsPublicRenderXML(acl)
			strictResourceSharingPropstat(w, http.StatusOK, rendered)
		} else {
			strictResourceSharingPropstat(w, http.StatusNotFound, `<D:acl xmlns:D="DAV:"/>`)
		}
	}
	if strings.Contains(text, "resourcetype") {
		collection := f.calendars[path]
		property := `<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`
		if collection {
			property += `<D:collection/><C:calendar/>`
		}
		property += `</D:resourcetype>`
		strictResourceSharingPropstat(w, http.StatusOK, property)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictResourceSharingFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	path := strings.TrimSuffix(r.URL.Path, "/")
	user, _, _ := r.BasicAuth()
	body, _ := io.ReadAll(r.Body)
	switch r.Method {
	case "OPTIONS":
		f.counters.options++
		supported := true
		if f.fault == "home-token-missing" && path == "/calendars/alice" || f.fault == "collection-token-missing" && f.calendars[path] || f.fault == "object-token-missing" && strings.HasSuffix(path, ".ics") || f.fault == "all-tokens-missing" && path != "/calendars/alice" {
			supported = false
		}
		dav := "1, 2, calendar-access"
		if f.aclFeature {
			dav += ", acl"
		}
		if supported && f.token {
			dav += ", resource-sharing"
		}
		w.Header().Set("DAV", dav)
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		f.counters.propfinds++
		if path == "" || path == "/principals/alice" || path == "/principals/bob" {
			f.servePrincipal(w, path, user, body)
			return
		}
		if path == "/calendars/alice" || path == "/calendars/bob" {
			f.serveHome(w, path)
			return
		}
		if !f.calendars[path] && f.objects[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.serveResourcePropfind(w, path, user, body)
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		f.counters.puts++
		if f.fault == "baseline-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(http.StatusCreated)
	case "GET":
		f.counters.gets++
		body, ok := f.objects[path]
		if user == "bob" && !f.aclFeature {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !ok || user == "bob" && f.fault == "nonowner-inaccessible" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if user == "bob" && f.fault == "nonowner-inaccessible" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "baseline-mismatch" {
			body = []byte(strings.Replace(string(body), "Resource sharing discovery", "Changed baseline", 1))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	case "ACL":
		f.counters.acls++
		if !f.aclFeature {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.fault == "acl-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		acl, err := strictParseXML(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.acl = acl
		if f.fault == "alternate-acl-status" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	case "DELETE":
		f.counters.deletes++
		if f.fault == "cleanup-refused" && f.calendars[path] && strings.Contains(path, "strict-resource-sharing-discovery") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.objects[path] != nil {
			if f.fault != "cleanup-hidden-residual" || !strings.HasSuffix(path, ".ics") {
				delete(f.objects, path)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.calendars[path] {
			delete(f.calendars, path)
			prefix := path + "/"
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, prefix) {
					delete(f.objects, candidate)
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictResourceSharingFake) snapshot() (strictResourceSharingCounters, int, int, bool) {
	calendars := 0
	objects := 0
	for path := range f.calendars {
		if strings.Contains(path, "strict-resource-sharing-discovery") {
			calendars++
		}
	}
	for path := range f.objects {
		if strings.Contains(path, "strict-resource-sharing-discovery") {
			objects++
		}
	}
	baseline := f.calendars["/calendars/alice/original"] && f.calendars["/calendars/bob/original"] && string(f.objects["/calendars/alice/original/keep.ics"]) == "alice-baseline" && string(f.objects["/calendars/bob/original/keep.ics"]) == "bob-baseline"
	return f.counters, calendars, objects, baseline
}
