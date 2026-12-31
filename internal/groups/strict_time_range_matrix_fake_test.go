package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"caldavtest/internal/ical"
)

type strictTimeRangeFakeResource struct {
	path             string
	body             []byte
	displayname      string
	etag             string
	calendarTimezone string
	collection       bool
	calendar         bool
	spec             string
	variant          string
	suffix           string
	uid              string
}

type strictTimeRangeFakeRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

type strictTimeRangeFakeOptions struct {
	fault            string
	onlySpec         string
	spec             string
	variant          string
	expandedDuration bool
}

type strictTimeRangeFake struct {
	mu        sync.Mutex
	resources map[string]*strictTimeRangeFakeResource
	counters  map[string]int
	requests  []strictTimeRangeFakeRequest
	options   strictTimeRangeFakeOptions
}

type strictTimeRangeFakeSnapshot struct {
	counters map[string]int
	residual int
	baseline bool
	requests int
}

type strictTimeRangeFakeReportResponse struct {
	href string
	data string
	etag string
}

type strictTimeRangeFakeInstance struct {
	start      time.Time
	end        time.Time
	recurrence time.Time
	summary    string
	initial    bool
}

func newStrictTimeRangeFake(options strictTimeRangeFakeOptions) *strictTimeRangeFake {
	return &strictTimeRangeFake{
		resources: map[string]*strictTimeRangeFakeResource{
			"/dav/":             {path: "/dav/", displayname: "home", etag: `"home"`, collection: true},
			"/dav/sentinel.txt": {path: "/dav/sentinel.txt", body: []byte("original-sentinel"), displayname: "sentinel", etag: `"sentinel"`},
		},
		counters: map[string]int{},
		options:  options,
	}
}

func (f *strictTimeRangeFake) snapshot() strictTimeRangeFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	counters := map[string]int{}
	for method, count := range f.counters {
		counters[method] = count
	}
	residual := len(f.resources) - 2
	sentinel := f.resources["/dav/sentinel.txt"]
	home := f.resources["/dav/"]
	baseline := sentinel != nil && string(sentinel.body) == "original-sentinel" && sentinel.displayname == "sentinel" && sentinel.etag == `"sentinel"` && home != nil && home.displayname == "home" && home.etag == `"home"`
	return strictTimeRangeFakeSnapshot{counters: counters, residual: residual, baseline: baseline, requests: len(f.requests)}
}

func strictTimeRangeFakeSpecForPath(path string) *strictTimeRangeSpec {
	const marker = "-strict-time-range-"
	index := strings.Index(path, marker)
	if index < 0 {
		return nil
	}
	rest := path[index+len(marker):]
	var best *strictTimeRangeSpec
	for _, spec := range strictTimeRangeSpecs() {
		if (rest == spec.name || strings.HasPrefix(rest, spec.name+"-")) && (best == nil || len(spec.name) > len(best.name)) {
			best = spec
		}
	}
	return best
}

func strictTimeRangeFakeIdentify(path string, body []byte) (*strictTimeRangeSpec, string, string, string) {
	uid := ""
	for _, line := range ical.Unfold(string(body)) {
		if strings.HasPrefix(line, "UID:") {
			uid = strings.TrimSpace(strings.TrimPrefix(line, "UID:"))
			break
		}
	}
	var best *strictTimeRangeSpec
	for _, spec := range strictTimeRangeSpecs() {
		prefix := "strict-time-range-" + spec.name + "-"
		if strings.HasPrefix(uid, prefix) && (best == nil || len(spec.name) > len(best.name)) {
			best = spec
		}
	}
	if best == nil {
		return nil, "", "", ""
	}
	rest := strings.TrimPrefix(uid, "strict-time-range-"+best.name+"-")
	variant := rest
	if index := strings.Index(rest, "-"); index >= 0 {
		variant = rest[:index]
	}
	base := path
	if index := strings.LastIndex(base, "/"); index >= 0 {
		base = base[index+1:]
	}
	base = strings.TrimSuffix(base, ".ics")
	prefix := best.name + "-" + variant
	suffix := ""
	if strings.HasPrefix(base, prefix) {
		suffix = strings.TrimPrefix(strings.TrimPrefix(base, prefix), "-")
	}
	return best, variant, suffix, uid
}

func (f *strictTimeRangeFake) scopedLocked(spec, variant string) bool {
	if f.options.fault == "" {
		return false
	}
	if f.options.spec != "" && f.options.spec != spec {
		return false
	}
	return f.options.variant == "" || f.options.variant == variant
}

func strictTimeRangeFakeStatus(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
}

func strictTimeRangeFakeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if precondition == "" {
		return
	}
	space := caldavNamespace
	name := precondition
	if precondition == "DAV:valid-calendar-data" {
		space = davNamespace
		name = "valid-calendar-data"
	}
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s xmlns:C="%s"/></D:error>`, name, space)
}

func strictTimeRangeFakeAttribute(node *strictXMLNode, name string) string {
	if node == nil {
		return ""
	}
	for _, attribute := range node.Attr {
		if attribute.Name.Local == name {
			return attribute.Value
		}
	}
	return ""
}

func strictTimeRangeFakeTime(value string) time.Time {
	parsed, err := time.Parse("20060102T150405Z", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func strictTimeRangeFakePropfindResource(resource *strictTimeRangeFakeResource, request []byte) string {
	prop := `<D:resourcetype>`
	if resource.collection {
		prop += `<D:collection/>`
	}
	if resource.calendar {
		prop += `<C:calendar/>`
	}
	prop += `</D:resourcetype><D:displayname>` + xmlEsc(resource.displayname) + `</D:displayname><D:getetag>` + xmlEsc(resource.etag) + `</D:getetag>`
	if resource.calendarTimezone != "" {
		prop += `<C:calendar-timezone>` + xmlEsc(resource.calendarTimezone) + `</C:calendar-timezone>`
	}
	response := `<D:response><D:href>` + xmlEsc(resource.path) + `</D:href><D:propstat><D:prop>` + prop + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	if strings.Contains(string(request), "calendar-timezone") && resource.calendarTimezone == "" {
		response += `<D:propstat><D:prop><C:calendar-timezone/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
	}
	return response + `</D:response>`
}

func (f *strictTimeRangeFake) servePropfind(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.URL.Path == "/dav/" && len(f.resources) == 2 && f.counters["PROPFIND"] > 1 && (f.options.fault == "final-home-refused" || f.options.fault == "refusal-home-refused") {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	resource := f.resources[r.URL.Path]
	if resource == nil {
		strictTimeRangeFakeStatus(w, http.StatusNotFound)
		return
	}
	resources := []*strictTimeRangeFakeResource{resource}
	if resource.collection && r.Header.Get("Depth") == "1" {
		var paths []string
		for path := range f.resources {
			if path != resource.path && strings.HasPrefix(path, strings.TrimRight(resource.path, "/")+"/") && !strings.Contains(strings.TrimPrefix(path, strings.TrimRight(resource.path, "/")+"/"), "/") {
				paths = append(paths, path)
			}
		}
		sort.Strings(paths)
		for _, path := range paths {
			resources = append(resources, f.resources[path])
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, item := range resources {
		_, _ = fmt.Fprint(w, strictTimeRangeFakePropfindResource(item, body))
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictTimeRangeFake) serveMKCalendar(w http.ResponseWriter, r *http.Request, body []byte) {
	spec := strictTimeRangeFakeSpecForPath(r.URL.Path)
	if spec == nil {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	if f.options.onlySpec != "" && f.options.onlySpec != spec.name {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	extended := strings.Contains(string(body), "calendar-timezone")
	if f.scopedLocked(spec.name, "") && f.options.fault == "setup-redirect" {
		w.Header().Set("Location", "http://example.invalid/must-not-be-followed")
		strictTimeRangeFakeStatus(w, http.StatusFound)
		return
	}
	if f.scopedLocked(spec.name, "") && (f.options.fault == "simple-refusal" || f.options.fault == "refusal-home-refused" || f.options.fault == "extended-refusal" && extended) {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	timezone := ""
	if extended {
		root, err := strictParseXML(body)
		if err == nil {
			if node := strictXMLDescendant(root, caldavNamespace, "calendar-timezone"); node != nil {
				timezone = strictXMLText(node)
			}
		}
	}
	if f.scopedLocked(spec.name, "") && f.options.fault == "missing-timezone" {
		timezone = ""
	}
	f.resources[r.URL.Path] = &strictTimeRangeFakeResource{path: r.URL.Path, displayname: spec.name, etag: `"` + spec.name + `"`, collection: true, calendar: true, calendarTimezone: timezone, spec: spec.name}
	if f.scopedLocked(spec.name, "") && f.options.fault == "extended-mutation" && extended {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	strictTimeRangeFakeStatus(w, http.StatusCreated)
}

func (f *strictTimeRangeFake) storeResource(path string, body []byte, spec *strictTimeRangeSpec, variant, suffix, uid string) {
	f.resources[path] = &strictTimeRangeFakeResource{path: path, body: append([]byte(nil), body...), displayname: path, etag: `"` + uid + `"`, spec: spec.name, variant: variant, suffix: suffix, uid: uid}
}

func (f *strictTimeRangeFake) servePUT(w http.ResponseWriter, r *http.Request, body []byte) {
	spec, variant, suffix, uid := strictTimeRangeFakeIdentify(r.URL.Path, body)
	if spec == nil {
		strictTimeRangeFakeError(w, http.StatusForbidden, "valid-calendar-data")
		return
	}
	if f.scopedLocked(spec.name, variant) && (f.options.fault == "put-redirect" || f.options.fault == "put-redirect-mutation") {
		if f.options.fault == "put-redirect-mutation" {
			f.storeResource(r.URL.Path, body, spec, variant, suffix, uid)
		}
		w.Header().Set("Location", "http://example.invalid/must-not-be-followed")
		strictTimeRangeFakeStatus(w, http.StatusFound)
		return
	}
	if f.scopedLocked(spec.name, variant) && f.options.fault == "ordinary-refusal" && !spec.adaptive {
		strictTimeRangeFakeError(w, http.StatusForbidden, "valid-calendar-data")
		return
	}
	if f.scopedLocked(spec.name, variant) && f.options.fault == "wrong-precondition" && spec.adaptive {
		strictTimeRangeFakeError(w, http.StatusForbidden, "DAV:valid-calendar-data")
		return
	}
	if f.scopedLocked(spec.name, variant) && (f.options.fault == "adaptive-refusal" || f.options.fault == "adaptive-mutation") && spec.adaptive {
		if f.options.fault == "adaptive-mutation" {
			f.storeResource(r.URL.Path, body, spec, variant, suffix, uid)
		}
		strictTimeRangeFakeError(w, http.StatusForbidden, "valid-calendar-data")
		return
	}
	f.storeResource(r.URL.Path, body, spec, variant, suffix, uid)
	strictTimeRangeFakeStatus(w, http.StatusCreated)
}

func (f *strictTimeRangeFake) serveDELETE(w http.ResponseWriter, r *http.Request) {
	resource := f.resources[r.URL.Path]
	if resource == nil {
		strictTimeRangeFakeStatus(w, http.StatusNotFound)
		return
	}
	spec := resource.spec
	if spec == "" {
		if pathSpec := strictTimeRangeFakeSpecForPath(r.URL.Path); pathSpec != nil {
			spec = pathSpec.name
		}
	}
	if f.scopedLocked(spec, resource.variant) && resource.calendar && f.options.fault == "cleanup-refused" {
		strictTimeRangeFakeError(w, http.StatusForbidden, "")
		return
	}
	if f.scopedLocked(spec, resource.variant) && resource.calendar && f.options.fault == "cleanup-hidden-residual" {
		strictTimeRangeFakeStatus(w, http.StatusNoContent)
		return
	}
	if f.scopedLocked(spec, resource.variant) && resource.calendar && f.options.fault == "cleanup-mutate-baseline" {
		sentinel := f.resources["/dav/sentinel.txt"]
		sentinel.body = []byte("changed-sentinel")
		sentinel.displayname = "changed"
	}
	if resource.collection {
		for path := range f.resources {
			if strings.HasPrefix(path, strings.TrimRight(resource.path, "/")+"/") {
				delete(f.resources, path)
			}
		}
	}
	delete(f.resources, resource.path)
	strictTimeRangeFakeStatus(w, http.StatusNoContent)
}

func strictTimeRangeFakeMatch(spec *strictTimeRangeSpec, resource *strictTimeRangeFakeResource, start, end time.Time, requestTimezone, ignoreTimezone bool) bool {
	if requestTimezone && !ignoreTimezone && (resource.variant == "floating" || resource.variant == "date") {
		start = start.Add(-strictTimeRangeZoneShift)
		end = end.Add(-strictTimeRangeZoneShift)
	}
	if spec.resources == nil {
		return spec.match(start, end)
	}
	for _, suffix := range spec.oracle(start, end) {
		if suffix == resource.suffix {
			return true
		}
	}
	return false
}

func strictTimeRangeFakeInstances(spec, suffix string) []strictTimeRangeFakeInstance {
	switch spec {
	case "vevent-recurrence", "vevent-recurrence-effective-end":
		if suffix == "override" {
			return []strictTimeRangeFakeInstance{{start: strictTimeRangeAt(5, 12, 0), end: strictTimeRangeAt(5, 13, 0), recurrence: strictTimeRangeAt(2, 9, 0), summary: "Moved override"}}
		}
		return []strictTimeRangeFakeInstance{
			{start: strictTimeRangeAt(1, 9, 0), end: strictTimeRangeAt(1, 10, 0), summary: "Recurrence master", initial: true},
			{start: strictTimeRangeAt(4, 9, 0), end: strictTimeRangeAt(4, 10, 0), recurrence: strictTimeRangeAt(4, 9, 0), summary: "Recurrence master"},
		}
	case "vtodo-recurrence", "vtodo-recurrence-effective-due":
		if suffix == "override" {
			return []strictTimeRangeFakeInstance{{start: strictTimeRangeAt(4, 12, 0), end: strictTimeRangeAt(4, 13, 0), recurrence: strictTimeRangeAt(2, 9, 0), summary: "Todo moved override"}}
		}
		return []strictTimeRangeFakeInstance{
			{start: strictTimeRangeAt(1, 9, 0), end: strictTimeRangeAt(1, 11, 0), summary: "Todo recurrence master", initial: true},
			{start: strictTimeRangeAt(3, 9, 0), end: strictTimeRangeAt(3, 11, 0), recurrence: strictTimeRangeAt(3, 9, 0), summary: "Todo recurrence master"},
		}
	case "vjournal-recurrence":
		if suffix == "override" {
			return []strictTimeRangeFakeInstance{{start: strictTimeRangeAt(4, 12, 0), recurrence: strictTimeRangeAt(2, 9, 0), summary: "Journal moved override"}}
		}
		return []strictTimeRangeFakeInstance{
			{start: strictTimeRangeAt(1, 9, 0), summary: "Journal recurrence master", initial: true},
			{start: strictTimeRangeAt(3, 9, 0), recurrence: strictTimeRangeAt(3, 9, 0), summary: "Journal recurrence master"},
		}
	default:
		return nil
	}
}

func strictTimeRangeFakeInstanceMatches(spec string, instance strictTimeRangeFakeInstance, start, end time.Time) bool {
	switch spec {
	case "vevent-recurrence", "vevent-recurrence-effective-end":
		return strictTimeRangePeriodMatch(instance.start, instance.end, start, end)
	case "vtodo-recurrence", "vtodo-recurrence-effective-due":
		return !start.After(instance.end) && end.After(instance.start)
	case "vjournal-recurrence":
		return !instance.start.Before(start) && instance.start.Before(end)
	default:
		return false
	}
}

func (f *strictTimeRangeFake) expandedData(resource *strictTimeRangeFakeResource, start, end time.Time) string {
	spec := strictTimeRangeSpecByName(resource.spec)
	instances := strictTimeRangeFakeInstances(resource.spec, resource.suffix)
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	added := 0
	for _, instance := range instances {
		if !strictTimeRangeFakeInstanceMatches(resource.spec, instance, start, end) {
			continue
		}
		if f.scopedLocked(resource.spec, resource.variant) && f.options.fault == "expansion-missing-instance" && added == 1 {
			continue
		}
		if f.scopedLocked(resource.spec, resource.variant) && f.options.fault == "expansion-wrong-override" && resource.suffix == "override" {
			instance.start = instance.recurrence
			instance.end = instance.recurrence.Add(time.Hour)
		}
		lines = append(lines, "BEGIN:"+spec.component, "UID:"+resource.uid)
		if !instance.initial {
			lines = append(lines, "RECURRENCE-ID:"+instance.recurrence.Format("20060102T150405Z"))
		}
		startLine := "DTSTART:" + instance.start.Format("20060102T150405Z")
		if f.scopedLocked(resource.spec, resource.variant) && f.options.fault == "expansion-timezone" {
			startLine = "DTSTART;TZID=" + strictTimeRangeZone + ":" + instance.start.Format("20060102T150405Z")
		}
		lines = append(lines, startLine, "DTSTAMP:20260101T000000Z")
		if spec.component == "VEVENT" {
			if f.options.expandedDuration {
				lines = append(lines, fmt.Sprintf("DURATION:PT%dH", int(instance.end.Sub(instance.start)/time.Hour)))
			} else {
				lines = append(lines, "DTEND:"+instance.end.Format("20060102T150405Z"))
			}
		}
		if spec.component == "VTODO" {
			if f.options.expandedDuration {
				lines = append(lines, fmt.Sprintf("DURATION:PT%dH", int(instance.end.Sub(instance.start)/time.Hour)))
			} else {
				lines = append(lines, "DUE:"+instance.end.Format("20060102T150405Z"))
			}
		}
		lines = append(lines, "SUMMARY:"+instance.summary)
		if f.scopedLocked(resource.spec, resource.variant) && f.options.fault == "expansion-leak-rrule" {
			lines = append(lines, "RRULE:FREQ=DAILY;COUNT=4")
		}
		lines = append(lines, "END:"+spec.component)
		added++
		if f.scopedLocked(resource.spec, resource.variant) && f.options.fault == "expansion-extra-component" {
			lines = append(lines, "BEGIN:"+spec.component, "UID:"+resource.uid, "DTSTART:"+instance.start.Format("20060102T150405Z"), "SUMMARY:"+instance.summary, "END:"+spec.component)
		}
	}
	lines = append(lines, "END:VCALENDAR", "")
	return strings.Join(lines, "\r\n")
}

func strictTimeRangeFakeLimitImpact(spec *strictTimeRangeSpec, resource *strictTimeRangeFakeResource, start, end time.Time) bool {
	if resource.suffix != "override" {
		return true
	}
	if spec.name == "vevent-recurrence-thisandfuture" {
		if strictTimeRangePeriodMatch(strictTimeRangeAt(5, 12, 0), strictTimeRangeAt(5, 13, 0), start, end) {
			return true
		}
		for day := 2; day <= 5; day++ {
			original := strictTimeRangeAt(day, 9, 0)
			if strictTimeRangePeriodMatch(original, original.Add(time.Hour), start, end) {
				return true
			}
		}
		return false
	}
	return strictTimeRangePeriodMatch(strictTimeRangeAt(2, 9, 0), strictTimeRangeAt(2, 10, 0), start, end) || strictTimeRangePeriodMatch(strictTimeRangeAt(5, 12, 0), strictTimeRangeAt(5, 13, 0), start, end)
}

func strictTimeRangeFakeReportXML(responses []strictTimeRangeFakeReportResponse, calendarData bool) []byte {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, response := range responses {
		out.WriteString(`<D:response><D:href>` + xmlEsc(response.href) + `</D:href><D:propstat><D:prop>`)
		if calendarData {
			out.WriteString(`<C:calendar-data>` + xmlEsc(response.data) + `</C:calendar-data>`)
		} else {
			out.WriteString(`<D:getetag>` + xmlEsc(response.etag) + `</D:getetag>`)
		}
		out.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	out.WriteString(`</D:multistatus>`)
	return []byte(out.String())
}

func (f *strictTimeRangeFake) serveREPORT(w http.ResponseWriter, r *http.Request, body []byte) {
	calendar := f.resources[r.URL.Path]
	if calendar == nil || !calendar.calendar {
		strictTimeRangeFakeStatus(w, http.StatusNotFound)
		return
	}
	spec := strictTimeRangeSpecByName(calendar.spec)
	if f.scopedLocked(spec.name, "") && f.options.fault == "report-redirect" {
		w.Header().Set("Location", "http://example.invalid/must-not-be-followed")
		strictTimeRangeFakeStatus(w, http.StatusFound)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		strictTimeRangeFakeStatus(w, http.StatusBadRequest)
		return
	}
	var resources []*strictTimeRangeFakeResource
	for _, resource := range f.resources {
		if resource.spec == spec.name && resource.path != calendar.path && strings.HasPrefix(resource.path, strings.TrimRight(calendar.path, "/")+"/") {
			resources = append(resources, resource)
		}
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].path < resources[j].path })
	rangeNode := strictXMLDescendant(root, caldavNamespace, "time-range")
	var start, end time.Time
	if rangeNode != nil {
		start = strictTimeRangeFakeTime(strictTimeRangeFakeAttribute(rangeNode, "start"))
		end = strictTimeRangeFakeTime(strictTimeRangeFakeAttribute(rangeNode, "end"))
	}
	expand := strictXMLDescendant(root, caldavNamespace, "expand")
	limit := strictXMLDescendant(root, caldavNamespace, "limit-recurrence-set")
	dataNode := expand
	dataKind := "expand"
	if limit != nil {
		dataNode = limit
		dataKind = "limit"
	}
	if dataNode != nil {
		start = strictTimeRangeFakeTime(strictTimeRangeFakeAttribute(dataNode, "start"))
		end = strictTimeRangeFakeTime(strictTimeRangeFakeAttribute(dataNode, "end"))
	}
	requestTimezone := strictXMLDescendant(root, caldavNamespace, "timezone") != nil
	ignoreTimezone := f.scopedLocked(spec.name, "") && f.options.fault == "ignored-timezone"
	var responses []strictTimeRangeFakeReportResponse
	if dataNode == nil {
		for _, resource := range resources {
			if strictTimeRangeFakeMatch(spec, resource, start, end, requestTimezone, ignoreTimezone) {
				responses = append(responses, strictTimeRangeFakeReportResponse{href: resource.path, etag: resource.etag})
			}
		}
		if f.scopedLocked(spec.name, "") && f.options.fault == "wrong-boundary" {
			responses = nil
		}
	} else if dataKind == "expand" {
		for _, resource := range resources {
			if rangeNode != nil && !strictTimeRangeFakeMatch(spec, resource, start, end, false, false) {
				continue
			}
			responses = append(responses, strictTimeRangeFakeReportResponse{href: resource.path, data: f.expandedData(resource, start, end)})
		}
	} else {
		for _, resource := range resources {
			include := strictTimeRangeFakeLimitImpact(spec, resource, start, end)
			if f.scopedLocked(spec.name, resource.variant) && f.options.fault == "limit-ignore-original" && start.Equal(strictTimeRangeAt(2, 9, 0)) && resource.suffix == "override" {
				include = false
			}
			if f.scopedLocked(spec.name, resource.variant) && f.options.fault == "limit-ignore-range" && spec.name == "vevent-recurrence-thisandfuture" && start.Equal(strictTimeRangeAt(4, 9, 0)) && resource.suffix == "override" {
				include = false
			}
			if f.scopedLocked(spec.name, resource.variant) && f.options.fault == "limit-extra-override" && start.Equal(strictTimeRangeAt(4, 9, 0)) && resource.suffix == "override" {
				include = true
			}
			if !include {
				continue
			}
			data := string(resource.body)
			if f.scopedLocked(spec.name, resource.variant) && f.options.fault == "limit-expand-master" && resource.suffix == "master" {
				data = f.expandedData(resource, start, end)
			}
			responses = append(responses, strictTimeRangeFakeReportResponse{href: resource.path, data: data})
		}
	}
	if f.scopedLocked(spec.name, "") {
		switch f.options.fault {
		case "missing-href":
			if len(responses) > 0 {
				responses = responses[1:]
			}
		case "extra-href":
			responses = append(responses, strictTimeRangeFakeReportResponse{href: "/dav/sentinel.txt", etag: `"sentinel"`})
		case "duplicate-href":
			if len(responses) > 0 {
				responses = append(responses, responses[0])
			}
		case "cross-origin-href":
			if len(responses) > 0 {
				responses[0].href = "http://example.invalid" + responses[0].href
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictTimeRangeFakeReportXML(responses, dataNode != nil))
}

func (f *strictTimeRangeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters["total"]++
	f.counters[r.Method]++
	f.requests = append(f.requests, strictTimeRangeFakeRequest{method: r.Method, path: r.URL.Path, header: r.Header.Clone(), body: append([]byte(nil), body...)})
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2, calendar-access")
		strictTimeRangeFakeStatus(w, http.StatusOK)
	case "PROPFIND":
		f.servePropfind(w, r, body)
	case "MKCALENDAR":
		f.serveMKCalendar(w, r, body)
	case "PUT":
		f.servePUT(w, r, body)
	case "GET":
		resource := f.resources[r.URL.Path]
		if resource == nil {
			strictTimeRangeFakeStatus(w, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(resource.body)
	case "REPORT":
		f.serveREPORT(w, r, body)
	case "DELETE":
		f.serveDELETE(w, r)
	default:
		strictTimeRangeFakeStatus(w, http.StatusMethodNotAllowed)
	}
}
