package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictLimitFake struct {
	mu               sync.Mutex
	calendars        map[string]bool
	objects          map[string][]byte
	limits           map[string]string
	sourceLimits     map[string]map[string]string
	fault            string
	acceptInvalid    bool
	acceptTransfers  bool
	normalizeSource  bool
	maxExactReject   bool
	highLevelProtect bool
	includeAllprop   bool
	whitespace       bool
	fold             bool
	omitExpanded     bool
	puts             int
	rejections       int
	reports          int
	transfers        int
}

func newStrictLimitFake() *strictLimitFake {
	return &strictLimitFake{
		calendars: map[string]bool{}, objects: map[string][]byte{},
		limits: map[string]string{
			"max-resource-size":          "4096",
			"min-date-time":              "20260101T000000Z",
			"max-date-time":              "20260102T000000Z",
			"max-instances":              "4",
			"max-attendees-per-instance": "2",
		},
	}
}

func strictLimitFakeParent(path string) string {
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func (f *strictLimitFake) limitsFor(path string) map[string]string {
	for _, target := range strictLimitPropertyNames {
		if limits, present := f.sourceLimits[target]; present && strings.Contains(path, "limit-rejection-source-"+target) {
			return limits
		}
	}
	return f.limits
}

func strictLimitFakePath(path string) string {
	path = strings.TrimSuffix(strings.TrimSpace(path), "/")
	if path == "" {
		return "/"
	}
	return path
}

func strictLimitFakeError(w http.ResponseWriter, status int, name string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if name == "cannot-modify-protected-property" {
		_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><D:%s/></D:error>`, name)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, name)
}

func strictLimitFakeNumber(limits map[string]string, name string) int {
	value, _ := strconv.Atoi(limits[name])
	return value
}

func strictLimitFakeDate(limits map[string]string, name string) (time.Time, bool) {
	value, present := limits[name]
	if !present {
		return time.Time{}, false
	}
	parsed, err := strictLimitDateValue(value)
	return parsed, err == nil
}

func strictLimitFakeRecurrenceCount(body []byte) int {
	count := 1
	for _, property := range strictICalProperties(body, "RRULE") {
		for _, part := range strings.Split(property.Value, ";") {
			name, value, found := strings.Cut(part, "=")
			if found && strings.EqualFold(name, "COUNT") {
				if parsed, err := strconv.Atoi(value); err == nil {
					count = parsed
				}
			}
		}
	}
	return count
}

func strictLimitFakeAttendeeCount(body []byte) int {
	counts := map[int]int{}
	maximum := 0
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		counts[property.Instance]++
		if counts[property.Instance] > maximum {
			maximum = counts[property.Instance]
		}
	}
	return maximum
}

func strictLimitFakeDateProperties(body []byte) []time.Time {
	var values []time.Time
	for _, line := range ical.Unfold(string(body)) {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		name := strictICalSplitUnquoted(parts[0], ';')[0]
		switch strings.ToUpper(name) {
		case "DTSTAMP", "DTSTART", "DTEND", "DUE", "RECURRENCE-ID", "CREATED", "LAST-MODIFIED", "COMPLETED":
		default:
			continue
		}
		value := strings.Join(parts[1:], ":")
		parsed, err := time.Parse(strictLimitDateLayout, value)
		if err != nil {
			parsed, err = time.Parse("20060102", value)
		}
		if err == nil {
			values = append(values, parsed)
		}
	}
	return values
}

func (f *strictLimitFake) reject(w http.ResponseWriter, status int, name string) {
	f.rejections++
	if f.fault == "wrong-precondition" {
		name = "valid-calendar-data"
	}
	if f.fault == "wrong-status" {
		status = 400
	}
	strictLimitFakeError(w, status, name)
}

func (f *strictLimitFake) rejectPut(w http.ResponseWriter, path string, body []byte) bool {
	if f.acceptInvalid {
		return false
	}
	limits := f.limitsFor(strictLimitFakeParent(path))
	if limit := strictLimitFakeNumber(limits, "max-resource-size"); limit > 0 {
		if len(body) > limit || f.fault == "reject-exact-size" && len(body) == limit {
			f.reject(w, 403, "max-resource-size")
			return true
		}
	}
	count := strictLimitFakeRecurrenceCount(body)
	if limit := strictLimitFakeNumber(limits, "max-instances"); limit > 0 {
		if count > limit || f.fault == "reject-exact-instances" && count == limit {
			f.reject(w, 403, "max-instances")
			return true
		}
	}
	attendees := strictLimitFakeAttendeeCount(body)
	if limit := strictLimitFakeNumber(limits, "max-attendees-per-instance"); limit > 0 {
		if attendees > limit || f.fault == "reject-exact-attendees" && attendees == limit {
			f.reject(w, 403, "max-attendees-per-instance")
			return true
		}
	}
	recurringException := len(strictICalProperties(body, "RRULE")) != 0 && len(strictICalProperties(body, "RECURRENCE-ID")) == 0
	if f.fault == "reject-recurring-exception" {
		recurringException = false
	}
	for _, value := range strictLimitFakeDateProperties(body) {
		if min, present := strictLimitFakeDate(limits, "min-date-time"); present && !recurringException {
			if value.Before(min) || f.fault == "reject-min-inclusive" && value.Equal(min) && !strings.Contains(string(body), strictLimitPaddingPropertyName) {
				f.reject(w, 403, "min-date-time")
				return true
			}
		}
		if max, present := strictLimitFakeDate(limits, "max-date-time"); present && !recurringException {
			if value.After(max) {
				f.reject(w, 403, "max-date-time")
				return true
			}
			if value.Equal(max) && f.maxExactReject {
				f.reject(w, 403, "max-date-time")
				return true
			}
			if value.Equal(max) && f.fault == "wrong-max-exact-status" {
				f.reject(w, 400, "max-date-time")
				return true
			}
		}
	}
	return false
}

func strictLimitFakeFold(body []byte) []byte {
	var result strings.Builder
	for _, line := range ical.Unfold(string(body)) {
		for len(line) > 60 {
			result.WriteString(line[:60])
			result.WriteString("\r\n ")
			line = line[60:]
		}
		result.WriteString(line)
		result.WriteString("\r\n")
	}
	return []byte(result.String())
}

func strictLimitFakeResource(w http.ResponseWriter, path string, collection, calendar, whitespace bool) {
	href := path
	if whitespace {
		href = "  " + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype>`, href)
	if collection {
		_, _ = fmt.Fprint(w, `<D:collection/>`)
	}
	if calendar {
		_, _ = fmt.Fprint(w, `<C:calendar/>`)
	}
	_, _ = fmt.Fprint(w, `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
}

func (f *strictLimitFake) propfindResources(w http.ResponseWriter, r *http.Request, path string) {
	home := path == "/calendars"
	if !home && !f.calendars[path] && f.objects[path] == nil {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	if home {
		strictLimitFakeResource(w, path, true, false, f.whitespace)
		for candidate := range f.calendars {
			if strictLimitFakeParent(candidate) == path {
				strictLimitFakeResource(w, candidate, true, true, f.whitespace)
			}
		}
	} else if f.calendars[path] {
		strictLimitFakeResource(w, path, true, true, f.whitespace)
		if r.Header.Get("Depth") == "1" {
			for candidate := range f.objects {
				if strictLimitFakeParent(candidate) == path {
					strictLimitFakeResource(w, candidate, false, false, f.whitespace)
				}
			}
		}
	} else {
		strictLimitFakeResource(w, path, false, false, f.whitespace)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictLimitFake) propfind(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	if strings.Contains(string(payload), "resourcetype") {
		f.propfindResources(w, r, path)
		return
	}
	if !f.calendars[path] {
		w.WriteHeader(404)
		return
	}
	limits := f.limitsFor(path)
	allprop := strings.Contains(string(payload), "allprop")
	type property struct {
		name  string
		value string
		code  int
	}
	var properties []property
	for _, name := range strictLimitPropertyNames {
		if !allprop && !strings.Contains(string(payload), name) {
			continue
		}
		value, present := limits[name]
		if allprop && (!present || !f.includeAllprop) {
			continue
		}
		code := 404
		if present {
			code = 200
		}
		properties = append(properties, property{name: name, value: value, code: code})
	}
	if allprop && len(properties) == 0 {
		properties = append(properties, property{code: 200})
	}
	href := path
	if f.whitespace {
		href = "  " + path + "/  "
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href>`, href)
	for _, property := range properties {
		_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`)
		if property.name != "" {
			if f.whitespace && property.code == 200 {
				_, _ = fmt.Fprintf(w, `<C:%s>
  %s
</C:%s>`, property.name, property.value, property.name)
			} else {
				_, _ = fmt.Fprintf(w, `<C:%s>%s</C:%s>`, property.name, property.value, property.name)
			}
		}
		_, _ = fmt.Fprintf(w, `</D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat>`, property.code)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictLimitFake) proppatch(w http.ResponseWriter, path string, payload []byte) {
	name := ""
	for _, candidate := range strictLimitPropertyNames {
		if strings.Contains(string(payload), candidate) {
			name = candidate
			break
		}
	}
	if name == "" {
		w.WriteHeader(400)
		return
	}
	if f.fault == "mutable-limit" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:%s>%s</C:%s></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, name, f.limitsFor(path)[name], name)
		return
	}
	if f.highLevelProtect {
		strictLimitFakeError(w, 403, "cannot-modify-protected-property")
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:%s/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:cannot-modify-protected-property/></D:error></D:propstat></D:response></D:multistatus>`, path, name)
}

func (f *strictLimitFake) report(w http.ResponseWriter, path string, payload []byte) {
	f.reports++
	if !f.calendars[path] {
		w.WriteHeader(404)
		return
	}
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	match := strictXMLDescendant(root, caldavNamespace, "text-match")
	uid := strictXMLText(match)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	prefix := strings.TrimSuffix(path, "/") + "/"
	for candidate, body := range f.objects {
		remainder := strings.TrimPrefix(candidate, prefix)
		if candidate == path || remainder == candidate || remainder == "" || strings.Contains(remainder, "/") || !strictLimitHasUID(body, uid) {
			continue
		}
		href := candidate
		if f.whitespace {
			href = "  " + candidate + "  "
		}
		data := body
		if f.omitExpanded && len(strictICalProperties(body, "RRULE")) != 0 {
			data = nil
		}
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:calendar-data>%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, xmlEsc(string(data)))
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictLimitFake) remove(path string) {
	prefix := strings.TrimSuffix(path, "/") + "/"
	delete(f.calendars, path)
	delete(f.objects, path)
	for candidate := range f.calendars {
		if strings.HasPrefix(candidate, prefix) {
			delete(f.calendars, candidate)
		}
	}
	for candidate := range f.objects {
		if strings.HasPrefix(candidate, prefix) {
			delete(f.objects, candidate)
		}
	}
}

func (f *strictLimitFake) transfer(w http.ResponseWriter, r *http.Request, path string) {
	f.transfers++
	body := f.objects[path]
	if body == nil {
		w.WriteHeader(404)
		return
	}
	destinationHeader := strings.TrimSpace(r.Header.Get("Destination"))
	if destinationHeader == "" {
		w.WriteHeader(400)
		return
	}
	destination := strictLimitFakePath(strictHrefPath(destinationHeader))
	if !f.calendars[strictLimitFakeParent(destination)] {
		w.WriteHeader(409)
		return
	}
	_, exists := f.objects[destination]
	if exists && r.Header.Get("Overwrite") == "F" {
		w.WriteHeader(412)
		return
	}
	if !f.acceptTransfers && f.rejectPut(w, destination, body) {
		if f.fault == "move-on-reject" && r.Method == "MOVE" {
			f.remove(path)
		}
		return
	}
	f.objects[destination] = body
	if r.Method == "MOVE" {
		f.remove(path)
	}
	if exists {
		w.WriteHeader(204)
		return
	}
	w.WriteHeader(201)
}

func (f *strictLimitFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictLimitFakePath(r.URL.Path)
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		f.propfind(w, r, path, payload)
	case "PROPPATCH":
		payload, _ := io.ReadAll(r.Body)
		f.proppatch(w, path, payload)
	case "PUT":
		payload, _ := io.ReadAll(r.Body)
		f.puts++
		_, exists := f.objects[path]
		if f.fault == "corrupt-on-reject" && exists {
			f.objects[path] = []byte(strings.Replace(string(f.objects[path]), "SUMMARY:", "SUMMARY:CORRUPT ", 1))
		}
		if f.rejectPut(w, path, payload) {
			return
		}
		stored := payload
		if f.normalizeSource && strings.Contains(path, "limit-rejection-source-max-resource-size") {
			var lines []string
			for _, line := range ical.Unfold(string(payload)) {
				if !strings.HasPrefix(line, strictLimitPaddingPropertyName) {
					lines = append(lines, line)
				}
			}
			stored = []byte(strings.Join(lines, "\r\n") + "\r\n")
		}
		f.objects[path] = stored
		if exists {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(201)
	case "COPY", "MOVE":
		f.transfer(w, r, path)
	case "REPORT":
		payload, _ := io.ReadAll(r.Body)
		f.report(w, path, payload)
	case "GET":
		body := f.objects[path]
		if body == nil {
			w.WriteHeader(404)
			return
		}
		if f.fault == "drop-uid" {
			body = []byte(strings.Replace(string(body), "UID:", "UID:wrong-", 1))
		}
		if f.fold {
			body = strictLimitFakeFold(body)
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "DELETE":
		f.remove(path)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictLimitFakeCase(t *testing.T, setup func(*strictLimitFake)) (*strictLimitFake, []harness.Result) {
	t.Helper()
	fake := newStrictLimitFake()
	if setup != nil {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictLimitBoundaries(runner)
	runner.RunSelected(context.Background(), []string{"19d.28-collection-limit-boundaries"})
	return fake, results.Snapshot()
}

func TestStrictLimitPadDocument(t *testing.T) {
	base := strictLimitDocument("uid", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil, "", 0)
	for _, extra := range []int{0, 1, 18, 19, 20, 21, 75, 76, 77, 78, 150, 1000, 4096 - len(base)} {
		target := len(base) + extra
		body, err := strictLimitPadDocument(base, target)
		if extra > 0 && extra < len(strictLimitPaddingPropertyName)+3 {
			if err == nil {
				t.Errorf("padding extra %d unexpectedly succeeded", extra)
			}
			continue
		}
		if err != nil {
			t.Errorf("padding extra %d: %v", extra, err)
			continue
		}
		if len(body) != target {
			t.Errorf("padding extra %d produced %d bytes, want %d", extra, len(body), target)
		}
		for _, line := range ical.Unfold(string(body)) {
			if len(line) > 75 {
				t.Errorf("padding extra %d produced an unfolded line of %d octets", extra, len(line))
			}
		}
	}
	if _, err := strictLimitPadDocument(base, len(base)-1); err == nil {
		t.Errorf("shrinking a document unexpectedly succeeded")
	}
}

func TestStrictLimitBoundariesEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictLimitFake)
		want        harness.Status
		wantDetail  string
		wantPuts    int
		wantReports int
	}{
		{name: "compliant inclusive maximum", want: harness.StatusPass, wantPuts: 7, wantReports: 2},
		{name: "compliant rejected maximum contradiction", setup: func(fake *strictLimitFake) { fake.maxExactReject = true }, want: harness.StatusPass, wantPuts: 7, wantReports: 2},
		{name: "whitespace folding allprop and high-level protection", setup: func(fake *strictLimitFake) {
			fake.whitespace = true
			fake.fold = true
			fake.includeAllprop = true
			fake.highLevelProtect = true
		}, want: harness.StatusPass, wantDetail: "SHOULD NOT", wantPuts: 7, wantReports: 2},
		{name: "expansion omission allowed", setup: func(fake *strictLimitFake) { fake.omitExpanded = true }, want: harness.StatusPass, wantDetail: "omitted", wantPuts: 7, wantReports: 2},
		{name: "no advertised limits skips", setup: func(fake *strictLimitFake) { fake.limits = map[string]string{} }, want: harness.StatusSkip, wantDetail: "does not advertise"},
		{name: "invalid limit fails", setup: func(fake *strictLimitFake) { fake.limits["max-instances"] = "0" }, want: harness.StatusFail, wantDetail: "positive integer"},
		{name: "mutable limit fails", setup: func(fake *strictLimitFake) { fake.fault = "mutable-limit" }, want: harness.StatusFail, wantPuts: 7},
		{name: "exact size rejection fails", setup: func(fake *strictLimitFake) { fake.fault = "reject-exact-size" }, want: harness.StatusFail, wantPuts: 1},
		{name: "inclusive minimum rejection fails", setup: func(fake *strictLimitFake) { fake.fault = "reject-min-inclusive" }, want: harness.StatusFail, wantPuts: 2},
		{name: "wrong maximum contradiction status fails", setup: func(fake *strictLimitFake) { fake.fault = "wrong-max-exact-status" }, want: harness.StatusFail, wantPuts: 7},
		{name: "exact instance rejection fails", setup: func(fake *strictLimitFake) { fake.fault = "reject-exact-instances" }, want: harness.StatusFail, wantPuts: 4},
		{name: "exact attendee rejection fails", setup: func(fake *strictLimitFake) { fake.fault = "reject-exact-attendees" }, want: harness.StatusFail, wantPuts: 5},
		{name: "recurring exception rejection fails", setup: func(fake *strictLimitFake) { fake.fault = "reject-recurring-exception" }, want: harness.StatusFail, wantPuts: 6},
		{name: "stored UID corruption fails", setup: func(fake *strictLimitFake) { fake.fault = "drop-uid" }, want: harness.StatusFail, wantPuts: 7},
		{name: "excessive size limit skips variant", setup: func(fake *strictLimitFake) {
			fake.limits = map[string]string{"max-resource-size": strconv.Itoa(strictLimitSizeFixtureCap + 1)}
		}, want: harness.StatusPass, wantDetail: "safe fixture cap"},
		{name: "single instance limit skips recurrence controls", setup: func(fake *strictLimitFake) { fake.limits["max-instances"] = "1" }, want: harness.StatusPass, wantPuts: 5},
		{name: "conflict only date range records maximum", setup: func(fake *strictLimitFake) {
			fake.limits["max-date-time"] = fake.limits["min-date-time"]
		}, want: harness.StatusPass, wantDetail: "section 5.2.7", wantPuts: 1},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictLimitFakeCase(t, probe.setup)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("limit boundary result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != probe.wantPuts {
				t.Errorf("PUT count = %d, want %d", fake.puts, probe.wantPuts)
			}
			if probe.wantReports != 0 && fake.reports != probe.wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("limit fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
