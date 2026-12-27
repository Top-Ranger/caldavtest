package groups

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictPrincipalMatchFakeResource struct {
	href        string
	canonical   string
	displayname string
	principal   bool
	collection  bool
	memberships []string
}

type strictPrincipalMatchFakeRequest struct {
	method string
	path   string
	depth  string
	body   string
}

type strictPrincipalMatchFakeCounters struct {
	total    int
	propfind int
	report   int
	other    int
}

type strictPrincipalMatchFake struct {
	mu        sync.Mutex
	fault     string
	resources map[string]strictPrincipalMatchFakeResource
	baseline  map[string]strictPrincipalMatchFakeResource
	requests  []strictPrincipalMatchFakeRequest
	counters  strictPrincipalMatchFakeCounters
	reports   int
}

func strictPrincipalMatchFakeClone(resources map[string]strictPrincipalMatchFakeResource) map[string]strictPrincipalMatchFakeResource {
	clone := make(map[string]strictPrincipalMatchFakeResource, len(resources))
	for key, resource := range resources {
		resource.memberships = append([]string(nil), resource.memberships...)
		clone[key] = resource
	}
	return clone
}

func newStrictPrincipalMatchFake(fault string) *strictPrincipalMatchFake {
	resources := []strictPrincipalMatchFakeResource{
		{href: "/principals/", displayname: "Principals", collection: true},
		{href: "/principals/alice/", canonical: "/principals/alice/", displayname: "Alice", principal: true, memberships: []string{"/principals/groups/staff/"}},
		{href: "/principals/bob/", canonical: "/principals/bob/", displayname: "Bob", principal: true},
		{href: "/principals/groups/", displayname: "Groups", collection: true},
		{href: "/principals/groups/staff/", canonical: "/principals/groups/staff/", displayname: "Staff", principal: true, memberships: []string{"/principals/nested/engineering/"}},
		{href: "/principals/groups/other/", canonical: "/principals/groups/other/", displayname: "Other", principal: true},
		{href: "/principals/nested/", displayname: "Nested", collection: true},
		{href: "/principals/nested/engineering/", canonical: "/principals/nested/engineering/", displayname: "Engineering", principal: true},
		{href: "/principals/nested/carol/", canonical: "/principals/nested/carol/", displayname: "Carol", principal: true},
		{href: "/principals/nested/deeper/", displayname: "Deeper", collection: true},
		{href: "/principals/nested/deeper/alice-alias/", canonical: "/principals/alice/", displayname: "Alice Alias", principal: true, memberships: []string{"/principals/groups/staff/"}},
		{href: "/principals/readme.txt", displayname: "Readme"},
	}
	if fault == "bound-member" {
		resources = append(resources, strictPrincipalMatchFakeResource{href: "/directory/bound-alice/", canonical: "/principals/alice/", displayname: "Bound Alice", principal: true, memberships: []string{"/principals/groups/staff/"}})
	}
	fake := &strictPrincipalMatchFake{fault: fault, resources: map[string]strictPrincipalMatchFakeResource{}}
	for _, resource := range resources {
		fake.resources[strictPrincipalMatchPath(resource.href)] = resource
	}
	for _, key := range []string{"/principals/groups", "/principals/nested", "/principals/nested/deeper"} {
		if fault == "flat" {
			resource := fake.resources[key]
			resource.collection = false
			fake.resources[key] = resource
		}
	}
	if fault == "no-indirect" {
		resource := fake.resources["/principals/groups/staff"]
		resource.memberships = nil
		fake.resources["/principals/groups/staff"] = resource
	}
	if fault == "no-groups" {
		resource := fake.resources["/principals/alice"]
		resource.memberships = nil
		fake.resources["/principals/alice"] = resource
	}
	fake.baseline = strictPrincipalMatchFakeClone(fake.resources)
	return fake
}

func strictPrincipalMatchFakeParent(path string) string {
	path = strictPrincipalMatchPath(path)
	if path == "/" {
		return ""
	}
	index := strings.LastIndex(path, "/")
	if index == 0 {
		return "/"
	}
	return path[:index]
}

func strictPrincipalMatchFakeStatus(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

func (f *strictPrincipalMatchFake) href(r *http.Request, href string, report bool) string {
	if f.fault == "cross-origin" && report && strictPrincipalMatchPath(href) == "/principals/alice" {
		return "https://evil.invalid/principals/alice/"
	}
	if f.fault == "absolute-hrefs" {
		return "http://" + r.Host + href
	}
	if f.fault == "relative-report-hrefs" && report {
		base := r.URL.Path
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		if strings.HasPrefix(href, base) {
			return strings.TrimPrefix(href, base)
		}
	}
	return href
}

func (f *strictPrincipalMatchFake) property(r *http.Request, resource strictPrincipalMatchFakeResource, local string, report bool) (int, string, bool) {
	key := strictPrincipalMatchPath(resource.href)
	if report && key == "/principals/alice" {
		switch f.fault {
		case "missing-return-prop":
			if local == "displayname" {
				return 0, "", false
			}
		case "wrong-return-value":
			if local == "displayname" {
				return http.StatusOK, `<D:displayname xmlns:D="DAV:">Changed</D:displayname>`, true
			}
		case "wrong-return-status":
			if local == "displayname" {
				return http.StatusNotFound, `<D:displayname xmlns:D="DAV:"/>`, true
			}
		case "wrong-principal-url":
			if local == "principal-URL" {
				return http.StatusOK, `<D:principal-URL xmlns:D="DAV:"><D:href>/principals/bob/</D:href></D:principal-URL>`, true
			}
		case "malformed-propstat":
			if local == "displayname" {
				return -1, "", true
			}
		}
	}
	switch local {
	case "resourcetype":
		var value strings.Builder
		value.WriteString(`<D:resourcetype xmlns:D="DAV:">`)
		if resource.collection {
			value.WriteString(`<D:collection/>`)
		}
		if resource.principal {
			value.WriteString(`<D:principal/>`)
		}
		value.WriteString(`</D:resourcetype>`)
		return http.StatusOK, value.String(), true
	case "principal-URL":
		if resource.canonical == "" {
			return http.StatusNotFound, `<D:principal-URL xmlns:D="DAV:"/>`, true
		}
		return http.StatusOK, `<D:principal-URL xmlns:D="DAV:"><D:href>` + xmlEsc(f.href(r, resource.canonical, false)) + `</D:href></D:principal-URL>`, true
	case "displayname":
		if resource.displayname == "" {
			return http.StatusNotFound, `<D:displayname xmlns:D="DAV:"/>`, true
		}
		return http.StatusOK, `<D:displayname xmlns:D="DAV:">` + xmlEsc(resource.displayname) + `</D:displayname>`, true
	case "group-membership":
		if !resource.principal {
			return http.StatusNotFound, `<D:group-membership xmlns:D="DAV:"/>`, true
		}
		var value strings.Builder
		value.WriteString(`<D:group-membership xmlns:D="DAV:">`)
		for _, membership := range resource.memberships {
			value.WriteString(`<D:href>` + xmlEsc(f.href(r, membership, false)) + `</D:href>`)
		}
		value.WriteString(`</D:group-membership>`)
		return http.StatusOK, value.String(), true
	}
	return 0, "", false
}

func (f *strictPrincipalMatchFake) writeResponse(w http.ResponseWriter, r *http.Request, resource strictPrincipalMatchFakeResource, report bool, body *strings.Builder) {
	body.WriteString(`<D:response><D:href>` + xmlEsc(f.href(r, resource.href, report)) + `</D:href>`)
	for _, property := range strictPrincipalMatchProperties {
		code, value, ok := f.property(r, resource, property.local, report)
		if !ok {
			continue
		}
		body.WriteString(`<D:propstat>`)
		if code >= 0 {
			body.WriteString(`<D:prop>` + value + `</D:prop>`)
		}
		if code == -1 {
			body.WriteString(`<D:status>` + strictPrincipalMatchFakeStatus(http.StatusOK) + `</D:status>`)
		} else {
			body.WriteString(`<D:status>` + strictPrincipalMatchFakeStatus(code) + `</D:status>`)
		}
		body.WriteString(`</D:propstat>`)
	}
	body.WriteString(`</D:response>`)
}

func (f *strictPrincipalMatchFake) filtered(key string, depth string) bool {
	if depth != "1" {
		return false
	}
	if f.fault == "no-nonmatch" {
		switch key {
		case "/principals/bob", "/principals/groups/other", "/principals/nested/carol":
			return true
		}
	}
	if f.fault == "no-match" {
		switch key {
		case "/principals/alice", "/principals/groups/staff", "/principals/nested/engineering", "/principals/nested/deeper/alice-alias":
			return true
		}
	}
	return false
}

func (f *strictPrincipalMatchFake) servePropfind(w http.ResponseWriter, r *http.Request, key, depth string) {
	if f.fault == "identity-refused" && key == "/principals/alice" && depth == "0" || f.fault == "identity-baseline-refused" && key == "/principals/alice" && depth == "0" && f.reports > 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "group-refused" && key == "/principals/groups/staff" && depth == "0" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "propfind-refused" && key == "/principals" && depth == "1" || f.fault == "post-enumeration-refused" && key == "/principals" && depth == "1" && f.reports > 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource, ok := f.resources[key]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	selected := []strictPrincipalMatchFakeResource{resource}
	if depth == "1" {
		keys := make([]string, 0, len(f.resources))
		for candidate := range f.resources {
			if candidate != key && strictPrincipalMatchFakeParent(candidate) == key && !f.filtered(candidate, depth) {
				keys = append(keys, candidate)
			}
		}
		sort.Strings(keys)
		for _, candidate := range keys {
			selected = append(selected, f.resources[candidate])
		}
		if key == "/principals" && f.fault == "bound-member" {
			selected = append(selected, f.resources["/directory/bound-alice"])
		}
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
	for _, item := range selected {
		f.writeResponse(w, r, item, false, &body)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictPrincipalMatchFake) matched() []string {
	matched := []string{"/principals/alice", "/principals/groups/staff", "/principals/nested/engineering", "/principals/nested/deeper/alice-alias"}
	switch f.fault {
	case "no-groups":
		matched = []string{"/principals/alice", "/principals/nested/deeper/alice-alias"}
	case "no-indirect", "group-ignored":
		matched = []string{"/principals/alice", "/principals/groups/staff", "/principals/nested/deeper/alice-alias"}
	case "depth-limited":
		matched = []string{"/principals/alice"}
	case "missing-match":
		matched = []string{"/principals/groups/staff", "/principals/nested/engineering", "/principals/nested/deeper/alice-alias"}
	case "extra-nonmatch":
		matched = append(matched, "/principals/bob")
	case "nonmatching-group-returned":
		matched = append(matched, "/principals/groups/other")
	case "root-returned":
		matched = append(matched, "/principals")
	case "nonprincipal-returned":
		matched = append(matched, "/principals/readme.txt")
	case "bound-member":
		matched = append(matched, "/directory/bound-alice")
	}
	if f.fault == "group-ignored" {
		matched = []string{"/principals/alice", "/principals/nested/deeper/alice-alias"}
	}
	sort.Strings(matched)
	return matched
}

func (f *strictPrincipalMatchFake) serveReport(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	f.reports++
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "principal-match" || strictXMLFirst(root, davNamespace, "self") == nil || r.Header.Get("Depth") != "0" || key != "/principals" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch f.fault {
	case "status-500":
		w.WriteHeader(http.StatusInternalServerError)
		return
	case "malformed":
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	case "wrong-root":
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:response xmlns:D="DAV:"/>`))
		return
	case "report-mutation":
		resource := f.resources["/principals/bob"]
		resource.displayname = "Mutated"
		f.resources["/principals/bob"] = resource
	}
	var responseBody strings.Builder
	responseBody.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
	for _, matched := range f.matched() {
		f.writeResponse(w, r, f.resources[matched], true, &responseBody)
		if f.fault == "duplicate-response" && matched == "/principals/alice" {
			f.writeResponse(w, r, f.resources[matched], true, &responseBody)
		}
	}
	responseBody.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(responseBody.String()))
}

func (f *strictPrincipalMatchFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	key := strictPrincipalMatchPath(r.URL.Path)
	depth := r.Header.Get("Depth")
	f.requests = append(f.requests, strictPrincipalMatchFakeRequest{method: r.Method, path: r.URL.Path, depth: depth, body: string(body)})
	f.counters.total++
	switch r.Method {
	case "PROPFIND":
		f.counters.propfind++
		f.servePropfind(w, r, key, depth)
	case "REPORT":
		f.counters.report++
		f.serveReport(w, r, key, body)
	default:
		f.counters.other++
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrincipalMatchFake) snapshot() strictPrincipalMatchFakeCounters {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counters
}

func (f *strictPrincipalMatchFake) checkBaseline(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !reflect.DeepEqual(f.resources, f.baseline) {
		t.Errorf("principal baseline changed")
	}
}

func (f *strictPrincipalMatchFake) restore() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resources = strictPrincipalMatchFakeClone(f.baseline)
}
