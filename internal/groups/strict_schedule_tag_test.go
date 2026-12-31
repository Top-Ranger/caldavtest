package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictScheduleTagFake struct {
	mu         sync.Mutex
	calendars  map[string]bool
	objects    map[string][]byte
	tags       map[string]string
	organizers map[string]string
	attendees  map[string]string
	counter    int
	fault      string
	whitespace bool
	fold       bool
}

func newStrictScheduleTagFake(fault string, whitespace, fold bool) *strictScheduleTagFake {
	return &strictScheduleTagFake{
		calendars: map[string]bool{"/calendars/original": true}, objects: map[string][]byte{},
		tags: map[string]string{}, organizers: map[string]string{}, attendees: map[string]string{},
		fault: fault, whitespace: whitespace, fold: fold,
	}
}

func strictScheduleTagFakePath(path string) string {
	path = strings.TrimSuffix(strings.TrimSpace(path), "/")
	if path == "" {
		return "/"
	}
	return path
}

func strictScheduleTagFakeImmediate(parent, candidate string) bool {
	prefix := strings.TrimSuffix(parent, "/") + "/"
	remainder := strings.TrimPrefix(candidate, prefix)
	return candidate != parent && strings.HasPrefix(candidate, prefix) && remainder != "" && !strings.Contains(remainder, "/")
}

func strictScheduleTagFakeUID(body []byte) string {
	for _, line := range ical.Unfold(string(body)) {
		name, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if found && strings.EqualFold(name, "UID") {
			return value
		}
	}
	return ""
}

func strictScheduleTagFakePartstat(body []byte, address string) string {
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if strings.EqualFold(property.Value, address) {
			if partstat := property.Parameters["PARTSTAT"]; partstat != "" {
				return partstat
			}
			return "NEEDS-ACTION"
		}
	}
	return ""
}

func strictScheduleTagFakeSummary(body []byte) string {
	for _, property := range strictICalProperties(body, "SUMMARY") {
		if strings.EqualFold(property.Component, "VEVENT") {
			return property.Value
		}
	}
	return ""
}

func strictScheduleTagFakeConsequential(before, after []byte) bool {
	return strictScheduleTagFakeSummary(before) != strictScheduleTagFakeSummary(after)
}

func strictScheduleTagFakeAttendeeLine(line, address string) bool {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) < 2 {
		return false
	}
	name := strictICalSplitUnquoted(parts[0], ';')[0]
	return strings.EqualFold(name, "ATTENDEE") && strings.EqualFold(strings.Join(parts[1:], ":"), address)
}

func strictScheduleTagFakePropertyLine(body []byte, address string) (string, bool) {
	for _, line := range ical.Unfold(string(body)) {
		if strictScheduleTagFakeAttendeeLine(line, address) {
			return line, true
		}
	}
	return "", false
}

func strictScheduleTagFakeReplaceAttendee(incoming []byte, current []byte, address string) []byte {
	currentLine, found := strictScheduleTagFakePropertyLine(current, address)
	if !found {
		return incoming
	}
	lines := ical.Unfold(string(incoming))
	replaced := false
	for i, line := range lines {
		if strictScheduleTagFakeAttendeeLine(line, address) {
			lines[i] = currentLine
			replaced = true
		}
	}
	if !replaced {
		for i, line := range lines {
			if strings.EqualFold(strings.TrimSpace(line), "END:VEVENT") {
				lines = append(lines, "")
				copy(lines[i+1:], lines[i:])
				lines[i] = currentLine
				break
			}
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictScheduleTagFakeMerge(current, incoming []byte, owner, drop string) []byte {
	merged := incoming
	for _, property := range strictICalProperties(current, "ATTENDEE") {
		if strings.EqualFold(property.Value, owner) || strings.EqualFold(property.Value, drop) {
			continue
		}
		merged = strictScheduleTagFakeReplaceAttendee(merged, current, property.Value)
	}
	return merged
}

func strictScheduleTagFakeTagMatch(raw, current string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	return raw != "" && raw == current
}

func (f *strictScheduleTagFake) updateTag(path, rule string) {
	current := f.tags[path]
	if current == "" {
		f.counter++
		f.tags[path] = fmt.Sprintf("tag-%04d", f.counter)
		return
	}
	wantChange := rule == "direct" || rule == "attendee-consequential"
	change := wantChange
	if f.fault == rule+"-tag" {
		change = !change
	}
	if change {
		f.counter++
		f.tags[path] = fmt.Sprintf("tag-%04d", f.counter)
	}
}

func (f *strictScheduleTagFake) removePath(path string) {
	prefix := strings.TrimSuffix(path, "/") + "/"
	delete(f.calendars, path)
	delete(f.objects, path)
	delete(f.tags, path)
	for candidate := range f.calendars {
		if strings.HasPrefix(candidate, prefix) {
			delete(f.calendars, candidate)
		}
	}
	for candidate := range f.objects {
		if strings.HasPrefix(candidate, prefix) {
			delete(f.objects, candidate)
			delete(f.tags, candidate)
		}
	}
	for uid, candidate := range f.organizers {
		if candidate == path || strings.HasPrefix(candidate, prefix) {
			delete(f.organizers, uid)
		}
	}
	for uid, candidate := range f.attendees {
		if candidate == path || strings.HasPrefix(candidate, prefix) {
			delete(f.attendees, uid)
		}
	}
}

func (f *strictScheduleTagFake) writePutResponse(w http.ResponseWriter, path string, status int) {
	tag := f.tags[path]
	if f.fault == "header-mismatch" {
		tag = "put-header-tag-mismatch"
	}
	w.Header().Set("Schedule-Tag", ` "`+tag+`" `)
	w.WriteHeader(status)
}

func (f *strictScheduleTagFake) put(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	username, _, _ := r.BasicAuth()
	previous, exists := f.objects[path]
	uid := strictScheduleTagFakeUID(payload)
	if f.fault == "reject-organizer-partstat" && username == "bob" && exists && !strictScheduleTagFakeConsequential(previous, payload) && strictScheduleTagFakePartstat(previous, "mailto:other@example.test") != strictScheduleTagFakePartstat(payload, "mailto:other@example.test") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(403)
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:allowed-organizer-scheduling-object-change/></D:error>`)
		return
	}
	rawTag := r.Header.Get("If-Schedule-Tag-Match")
	if rawTag != "" && !strictScheduleTagFakeTagMatch(rawTag, f.tags[path]) && f.fault != "stale-put" {
		w.WriteHeader(412)
		return
	}
	stored := payload
	if rawTag != "" && exists {
		drop := ""
		owner := ""
		if username == "bob" {
			owner = "mailto:bob@example.test"
			if f.fault == "drop-organizer-merge" {
				drop = "mailto:alice@example.test"
			}
		} else {
			owner = "mailto:alice@example.test"
			if f.fault == "drop-attendee-merge" {
				drop = "mailto:other@example.test"
			}
		}
		stored = strictScheduleTagFakeMerge(previous, stored, owner, drop)
	}
	if username == "bob" && !exists {
		stored, _ = strictForceSendSetParameter(stored, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "1.2")
	}
	if username == "bob" && exists && rawTag != "" {
		stored, _ = strictForceSendSetParameter(stored, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "1.2")
	}
	f.objects[path] = stored
	f.updateTag(path, "direct")
	if username == "bob" {
		f.organizers[uid] = path
		attendeePath := f.attendees[uid]
		if attendeePath == "" {
			attendeePath = strictSchedulingDeliveryPath("/calendars/original", stored)
			f.attendees[uid] = attendeePath
			f.objects[attendeePath] = stored
			f.updateTag(attendeePath, "direct")
			if f.fault == "duplicate-attendee" {
				duplicatePath := attendeePath + ".duplicate"
				f.objects[duplicatePath] = stored
				f.updateTag(duplicatePath, "direct")
			}
			f.writePutResponse(w, path, 201)
			return
		}
		if f.fault == "missing-attendee-update" {
			f.writePutResponse(w, path, 204)
			return
		}
		rule := "attendee-partstat"
		if strictScheduleTagFakeConsequential(previous, stored) {
			rule = "attendee-consequential"
		}
		f.objects[attendeePath] = stored
		f.updateTag(attendeePath, rule)
		f.writePutResponse(w, path, 204)
		return
	}
	f.attendees[uid] = path
	organizerPath := f.organizers[uid]
	oldPartstat := strictScheduleTagFakePartstat(previous, "mailto:alice@example.test")
	newPartstat := strictScheduleTagFakePartstat(stored, "mailto:alice@example.test")
	if exists && organizerPath != "" && oldPartstat != newPartstat && f.fault != "missing-organizer-reply" {
		organizerBody := f.objects[organizerPath]
		organizerBody, _ = strictForceSendSetParameter(organizerBody, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", newPartstat)
		organizerBody, _ = strictForceSendSetParameter(organizerBody, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "2.0")
		f.objects[organizerPath] = organizerBody
		f.updateTag(organizerPath, "organizer-reply")
	}
	if exists {
		f.writePutResponse(w, path, 204)
		return
	}
	f.writePutResponse(w, path, 201)
}

func strictScheduleTagFakeFold(body []byte) []byte {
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

func strictScheduleTagFakeResource(w http.ResponseWriter, path string, collection, calendar, whitespace bool) {
	href := path
	if whitespace {
		href = "  " + path + "/  "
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

func (f *strictScheduleTagFake) propfind(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	username, _, _ := r.BasicAuth()
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if username == "bob" && (path == "/" || path == "/principals/bob") {
		property := `<D:current-user-principal><D:href>/principals/bob/</D:href></D:current-user-principal>`
		if strings.Contains(string(payload), "calendar-user-address-set") {
			property = `<C:calendar-user-address-set><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>`
		} else if strings.Contains(string(payload), "calendar-home-set") {
			property = `<C:calendar-home-set><D:href>/calendars/bob/</D:href></C:calendar-home-set>`
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/principals/bob/</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, property)
		return
	}
	if body, exists := f.objects[path]; exists && strings.Contains(string(payload), "schedule-tag") {
		tag := f.tags[path]
		if f.fault == "header-mismatch" {
			tag = "property-tag-mismatch"
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		if f.whitespace {
			_, _ = fmt.Fprintf(w, `<D:response><D:href> %s </D:href><D:propstat><D:prop><D:displayname/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat><D:propstat><D:prop><C:schedule-tag>
  "%s"
</C:schedule-tag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, path, tag)
		} else {
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><C:schedule-tag>"%s"</C:schedule-tag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, path, tag)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
		_ = body
		return
	}
	home := path == "/calendars" || path == "/calendars/bob"
	if !home && !f.calendars[path] && f.objects[path] == nil {
		w.WriteHeader(404)
		return
	}
	w.WriteHeader(207)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	if home {
		strictScheduleTagFakeResource(w, path, true, false, f.whitespace)
		for candidate := range f.calendars {
			if strictScheduleTagFakeImmediate(path, candidate) {
				strictScheduleTagFakeResource(w, candidate, true, true, f.whitespace)
			}
		}
	} else if f.calendars[path] {
		strictScheduleTagFakeResource(w, path, true, true, f.whitespace)
		if r.Header.Get("Depth") == "1" {
			for candidate := range f.objects {
				if strictScheduleTagFakeImmediate(path, candidate) {
					strictScheduleTagFakeResource(w, candidate, false, false, f.whitespace)
				}
			}
		}
	} else {
		strictScheduleTagFakeResource(w, path, false, false, f.whitespace)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictScheduleTagFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictScheduleTagFakePath(r.URL.Path)
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		payload, _ := io.ReadAll(r.Body)
		f.put(w, r, path, payload)
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		f.propfind(w, r, path, payload)
	case "GET":
		body := f.objects[path]
		if body == nil {
			w.WriteHeader(404)
			return
		}
		tag := f.tags[path]
		if f.fault == "header-mismatch" {
			tag = "header-tag-mismatch"
		}
		w.Header().Set("Schedule-Tag", ` "`+tag+`" `)
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		if f.fold {
			body = strictScheduleTagFakeFold(body)
		}
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "DELETE":
		rawTag := r.Header.Get("If-Schedule-Tag-Match")
		if f.objects[path] != nil && rawTag != "" && !strictScheduleTagFakeTagMatch(rawTag, f.tags[path]) && f.fault != "stale-delete" {
			w.WriteHeader(412)
			return
		}
		f.removePath(path)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictScheduleTagFakeCase(t *testing.T, fault string, whitespace, fold bool) (*strictScheduleTagFake, []harness.Result) {
	t.Helper()
	fake := newStrictScheduleTagFake(fault, whitespace, fold)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	cl2, err := client.New(config.ClientConfig{Server: srv.URL, User: "bob", Password: "secret2"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true, HasSecondUser: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
		ScheduleInboxURL: "/inbox/", ScheduleOutboxURL: "/outbox/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Client2: cl2, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/inbox/"},
	})
	registerStrictScheduleTag(runner)
	runner.RunSelected(context.Background(), []string{"19d.16b-schedule-tag-merge-automatic-update"})
	return fake, results.Snapshot()
}

func TestStrictScheduleTagChangeClassification(t *testing.T) {
	initial := strictScheduleTagBody("uid", "mailto:bob@example.test", "mailto:alice@example.test", "mailto:other@example.test")
	partstat, err := strictForceSendSetParameter(initial, "ATTENDEE", "mailto:other@example.test", "PARTSTAT", "DECLINED")
	if err != nil {
		t.Fatal(err)
	}
	if strictScheduleTagFakeConsequential(initial, partstat) {
		t.Errorf("PARTSTAT-only change classified as consequential")
	}
	summary, err := strictAllowedChangeEditProperty(initial, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "modify", "Changed")
	if err != nil {
		t.Fatal(err)
	}
	if !strictScheduleTagFakeConsequential(initial, summary) {
		t.Errorf("SUMMARY change classified as inconsequential")
	}
}

func TestStrictScheduleTagEndToEnd(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name       string
		fault      string
		whitespace bool
		fold       bool
		want       harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "whitespace and folding", whitespace: true, fold: true, want: harness.StatusPass},
		{name: "optional organizer policy", fault: "reject-organizer-partstat", want: harness.StatusPass},
		{name: "organizer reply changes tag", fault: "organizer-reply-tag", want: harness.StatusFail},
		{name: "attendee consequential update preserves tag", fault: "attendee-consequential-tag", want: harness.StatusFail},
		{name: "attendee partstat update changes tag", fault: "attendee-partstat-tag", want: harness.StatusFail},
		{name: "direct update preserves tag", fault: "direct-tag", want: harness.StatusFail},
		{name: "organizer merge drops server property", fault: "drop-organizer-merge", want: harness.StatusFail},
		{name: "attendee merge drops server property", fault: "drop-attendee-merge", want: harness.StatusFail},
		{name: "stale PUT accepted", fault: "stale-put", want: harness.StatusFail},
		{name: "stale DELETE accepted", fault: "stale-delete", want: harness.StatusFail},
		{name: "missing organizer reply", fault: "missing-organizer-reply", want: harness.StatusFail},
		{name: "missing attendee update", fault: "missing-attendee-update", want: harness.StatusFail},
		{name: "duplicate attendee delivery", fault: "duplicate-attendee", want: harness.StatusFail},
		{name: "header property mismatch", fault: "header-mismatch", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			fake, items := runStrictScheduleTagFakeCase(t, probe.fault, probe.whitespace, probe.fold)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("schedule-tag result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				t.Logf("leaked object: %s", path)
			}
			if len(fake.objects) != 0 {
				t.Errorf("%d calendar objects leaked", len(fake.objects))
			}
		})
	}
}
