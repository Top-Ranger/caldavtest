package groups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

var errStrictTemporalNonexistent = errors.New("nonexistent local time")

type strictTemporalReferenceValue struct {
	wall     time.Time
	location *time.Location
	utc      bool
	date     bool
}

type strictTemporalReferenceSpan struct {
	start   time.Time
	end     time.Time
	instant bool
}

type strictTemporalReference struct {
	fallback *time.Location
	fault    string
}

type strictTemporalFake struct {
	mu        sync.Mutex
	calendars map[string]bool
	objects   map[string][]byte
	reports   int
	fault     string
}

func strictTemporalReferenceLocation(tzid string) (*time.Location, error) {
	if strings.EqualFold(tzid, "America/New_York") {
		return time.LoadLocation("America/New_York")
	}
	return nil, fmt.Errorf("unsupported reference zone %q", tzid)
}

func strictTemporalReferenceProperty(body []byte, name string) *strictICalProperty {
	for _, property := range strictICalProperties(body, name) {
		if property.Component == "VEVENT" {
			copy := property
			return &copy
		}
	}
	return nil
}

func (r *strictTemporalReference) parse(property *strictICalProperty) (strictTemporalReferenceValue, error) {
	value := strictTemporalReferenceValue{location: r.fallback}
	raw := strings.TrimSpace(property.Value)
	value.date = property.Parameters["VALUE"] == "DATE" || len(raw) == 8
	layout := "20060102T150405"
	if value.date {
		layout = "20060102"
	}
	if strings.HasSuffix(raw, "Z") {
		parsed, err := time.Parse(layout+"Z", raw)
		if err != nil {
			return value, err
		}
		value.wall = parsed
		value.location = time.UTC
		value.utc = true
		return value, nil
	}
	parsed, err := time.Parse(layout, raw)
	if err != nil {
		return value, err
	}
	value.wall = parsed
	if value.location == nil {
		value.location = time.UTC
	}
	if zone := property.Parameters["TZID"]; zone != "" {
		value.location, err = strictTemporalReferenceLocation(zone)
		if err != nil {
			return value, err
		}
	}
	return value, nil
}

func (r *strictTemporalReference) resolve(value strictTemporalReferenceValue, rejectGap bool) (time.Time, error) {
	if value.utc || r.fault == "utc" {
		return value.wall, nil
	}
	layout := "20060102T150405"
	if value.date {
		layout = "20060102"
	}
	wall := value.wall.Format(layout)
	offsets := map[int]bool{}
	for _, delta := range []time.Duration{-48 * time.Hour, 0, 48 * time.Hour} {
		_, offset := value.wall.Add(delta).In(value.location).Zone()
		offsets[offset] = true
	}
	var candidates []time.Time
	for offset := range offsets {
		candidate := value.wall.Add(-time.Duration(offset) * time.Second)
		if candidate.In(value.location).Format(layout) == wall {
			candidates = append(candidates, candidate)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Before(candidates[j]) })
	if len(candidates) > 0 {
		if r.fault == "fold-second" {
			return candidates[len(candidates)-1], nil
		}
		return candidates[0], nil
	}
	if rejectGap {
		return time.Time{}, errStrictTemporalNonexistent
	}
	delta := -6 * time.Hour
	if r.fault == "gap-after" {
		delta = 6 * time.Hour
	}
	_, offset := value.wall.Add(delta).In(value.location).Zone()
	return value.wall.Add(-time.Duration(offset) * time.Second), nil
}

func (r *strictTemporalReference) nominalEnd(startValue strictTemporalReferenceValue, start time.Time, duration string) (time.Time, error) {
	if !strings.HasPrefix(duration, "P") || !strings.HasSuffix(duration, "D") {
		return time.Time{}, fmt.Errorf("unsupported reference duration %q", duration)
	}
	days, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(duration, "P"), "D"))
	if err != nil || days <= 0 {
		return time.Time{}, fmt.Errorf("invalid reference duration %q", duration)
	}
	if r.fault == "fixed24" {
		return start.Add(time.Duration(days) * 24 * time.Hour), nil
	}
	endValue := startValue
	endValue.wall = startValue.wall.AddDate(0, 0, days)
	return r.resolve(endValue, false)
}

func (r *strictTemporalReference) singleSpan(body []byte, startValue strictTemporalReferenceValue) ([]strictTemporalReferenceSpan, error) {
	start, err := r.resolve(startValue, false)
	if err != nil {
		return nil, err
	}
	if property := strictTemporalReferenceProperty(body, "DTEND"); property != nil {
		endValue, err := r.parse(property)
		if err != nil {
			return nil, err
		}
		end, err := r.resolve(endValue, false)
		if err != nil {
			return nil, err
		}
		return []strictTemporalReferenceSpan{{start: start, end: end}}, nil
	}
	if property := strictTemporalReferenceProperty(body, "DURATION"); property != nil {
		end, err := r.nominalEnd(startValue, start, property.Value)
		if err != nil {
			return nil, err
		}
		return []strictTemporalReferenceSpan{{start: start, end: end}}, nil
	}
	if startValue.date {
		end, err := r.nominalEnd(startValue, start, "P1D")
		if err != nil {
			return nil, err
		}
		return []strictTemporalReferenceSpan{{start: start, end: end}}, nil
	}
	return []strictTemporalReferenceSpan{{start: start, end: start, instant: true}}, nil
}

func strictTemporalReferenceCount(rule string) (int, error) {
	parts := map[string]string{}
	for _, part := range strings.Split(rule, ";") {
		name, value, ok := strings.Cut(part, "=")
		if ok {
			parts[strings.ToUpper(name)] = strings.ToUpper(value)
		}
	}
	if parts["FREQ"] != "DAILY" {
		return 0, fmt.Errorf("unsupported reference recurrence %q", rule)
	}
	count, err := strconv.Atoi(parts["COUNT"])
	if err != nil || count <= 0 {
		return 0, fmt.Errorf("invalid reference COUNT %q", parts["COUNT"])
	}
	return count, nil
}

func (r *strictTemporalReference) recurringSpans(body []byte, startValue strictTemporalReferenceValue, rule string) ([]strictTemporalReferenceSpan, error) {
	count, err := strictTemporalReferenceCount(rule)
	if err != nil {
		return nil, err
	}
	first, err := r.resolve(startValue, false)
	if err != nil {
		return nil, err
	}
	type occurrence struct {
		wall  time.Time
		start time.Time
	}
	occurrences := []occurrence{{wall: startValue.wall, start: first}}
	accepted := 1
	for day := 1; accepted < count && day < 100; day++ {
		wall := startValue.wall.AddDate(0, 0, day)
		if r.fault == "instant-recurrence" {
			occurrences = append(occurrences, occurrence{wall: wall, start: occurrences[len(occurrences)-1].start.Add(24 * time.Hour)})
			accepted++
			continue
		}
		candidate := startValue
		candidate.wall = wall
		start, err := r.resolve(candidate, true)
		if errors.Is(err, errStrictTemporalNonexistent) {
			if r.fault == "count-before-gap" {
				accepted++
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		occurrences = append(occurrences, occurrence{wall: wall, start: start})
		accepted++
	}
	if accepted != count {
		return nil, fmt.Errorf("reference recurrence did not reach COUNT %d", count)
	}
	var endValue strictTemporalReferenceValue
	var exactDuration time.Duration
	if property := strictTemporalReferenceProperty(body, "DTEND"); property != nil {
		endValue, err = r.parse(property)
		if err != nil {
			return nil, err
		}
		masterEnd, err := r.resolve(endValue, false)
		if err != nil {
			return nil, err
		}
		exactDuration = masterEnd.Sub(first)
	}
	durationProperty := strictTemporalReferenceProperty(body, "DURATION")
	spans := make([]strictTemporalReferenceSpan, 0, len(occurrences))
	for index, occurrence := range occurrences {
		occurrenceValue := startValue
		occurrenceValue.wall = occurrence.wall
		switch {
		case endValue.location != nil:
			end := occurrence.start.Add(exactDuration)
			if r.fault == "local-end-recurrence" && index > 0 {
				localEnd := endValue
				localEnd.wall = endValue.wall.Add(occurrence.wall.Sub(startValue.wall))
				end, err = r.resolve(localEnd, false)
				if err != nil {
					return nil, err
				}
			}
			spans = append(spans, strictTemporalReferenceSpan{start: occurrence.start, end: end})
		case durationProperty != nil:
			end, err := r.nominalEnd(occurrenceValue, occurrence.start, durationProperty.Value)
			if err != nil {
				return nil, err
			}
			spans = append(spans, strictTemporalReferenceSpan{start: occurrence.start, end: end})
		case startValue.date:
			end, err := r.nominalEnd(occurrenceValue, occurrence.start, "P1D")
			if err != nil {
				return nil, err
			}
			spans = append(spans, strictTemporalReferenceSpan{start: occurrence.start, end: end})
		default:
			spans = append(spans, strictTemporalReferenceSpan{start: occurrence.start, end: occurrence.start, instant: true})
		}
	}
	return spans, nil
}

func (r *strictTemporalReference) spans(body []byte) ([]strictTemporalReferenceSpan, error) {
	property := strictTemporalReferenceProperty(body, "DTSTART")
	if property == nil {
		return nil, fmt.Errorf("VEVENT lacks DTSTART")
	}
	startValue, err := r.parse(property)
	if err != nil {
		return nil, err
	}
	if rule := strictTemporalReferenceProperty(body, "RRULE"); rule != nil {
		return r.recurringSpans(body, startValue, rule.Value)
	}
	return r.singleSpan(body, startValue)
}

func strictTemporalSpanMatches(span strictTemporalReferenceSpan, start, end time.Time) bool {
	if span.instant {
		return !start.After(span.start) && end.After(span.start)
	}
	return start.Before(span.end) && end.After(span.start)
}

func strictTemporalFakeLocation(document string) (*time.Location, error) {
	lines := ical.Unfold(document)
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "BEGIN:VCALENDAR" || strings.TrimSpace(lines[len(lines)-1]) != "END:VCALENDAR" {
		return nil, fmt.Errorf("invalid VCALENDAR")
	}
	begins, ends := 0, 0
	tzid := ""
	for _, line := range lines {
		switch strings.ToUpper(strings.TrimSpace(line)) {
		case "BEGIN:VTIMEZONE":
			begins++
		case "END:VTIMEZONE":
			ends++
		}
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "TZID:"); ok {
			tzid = strings.TrimSpace(value)
		}
	}
	if begins != 1 || ends != 1 || tzid == "" {
		return nil, fmt.Errorf("invalid VTIMEZONE count %d/%d or TZID %q", begins, ends, tzid)
	}
	return strictTemporalReferenceLocation(tzid)
}

func newStrictTemporalFake(fault string) *strictTemporalFake {
	return &strictTemporalFake{calendars: map[string]bool{}, objects: map[string][]byte{}, fault: fault}
}

func (f *strictTemporalFake) writeTimezoneError(w http.ResponseWriter) {
	status := http.StatusForbidden
	precondition := "valid-calendar-data"
	if f.fault == "wrong-precondition" {
		precondition = "valid-filter"
	}
	if f.fault == "invalid-status" {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func (f *strictTemporalFake) serveReport(w http.ResponseWriter, r *http.Request, path string, payload []byte) {
	root, err := strictParseXML(payload)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	rangeNode := strictXMLDescendant(root, caldavNamespace, "time-range")
	if rangeNode == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	start, err := time.Parse("20060102T150405Z", strictXMLAttr(rangeNode, "", "start"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	end, err := time.Parse("20060102T150405Z", strictXMLAttr(rangeNode, "", "end"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fallback := time.UTC
	if node := strictXMLFirst(root, caldavNamespace, "timezone"); node != nil {
		location, err := strictTemporalFakeLocation(strictXMLText(node))
		if err != nil && f.fault != "accept-invalid" {
			f.writeTimezoneError(w)
			return
		}
		if err == nil {
			fallback = location
		}
	}
	if f.fault == "ignore-timezone" {
		fallback = time.UTC
	}
	reference := &strictTemporalReference{fallback: fallback, fault: f.fault}
	var matched []string
	for objectPath, body := range f.objects {
		parent := objectPath[:strings.LastIndex(objectPath, "/")]
		if parent != path {
			continue
		}
		spans, err := reference.spans(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		matches := false
		for _, span := range spans {
			if strictTemporalSpanMatches(span, start, end) {
				matches = true
				break
			}
		}
		if matches {
			matched = append(matched, objectPath)
		}
	}
	sort.Strings(matched)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, objectPath := range matched {
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"temporal"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(objectPath))
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictTemporalFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		parent := path[:strings.LastIndex(path, "/")]
		if !f.calendars[parent] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if err := ical.Validate(payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.objects[path] = append([]byte(nil), payload...)
		w.WriteHeader(http.StatusCreated)
	case "REPORT":
		if !f.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.reports++
		payload, _ := io.ReadAll(r.Body)
		f.serveReport(w, r, path, payload)
	case "GET":
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	case "DELETE":
		delete(f.calendars, path)
		delete(f.objects, path)
		prefix := path + "/"
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, prefix) {
				delete(f.objects, objectPath)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		if !f.calendars[path] && f.objects[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func runStrictTimezoneFilteringFakeCase(t *testing.T, id, fault string) (*strictTemporalFake, []harness.Result) {
	t.Helper()
	fake := newStrictTemporalFake(fault)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens:    map[string]bool{"calendar-access": true},
		Allow:        map[string]bool{"MKCALENDAR": true},
		HasCalendar:  true,
		CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 35,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictTimezoneFiltering(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictTimezoneFilteringEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		id          string
		fault       string
		want        harness.Status
		wantReports int
	}{
		{name: "gap fold compliant", id: "19d.35-timezone-dst-gap-fold", want: harness.StatusPass, wantReports: 4},
		{name: "gap fold second occurrence", id: "19d.35-timezone-dst-gap-fold", fault: "fold-second", want: harness.StatusFail, wantReports: 4},
		{name: "gap uses later offset", id: "19d.35-timezone-dst-gap-fold", fault: "gap-after", want: harness.StatusFail, wantReports: 4},
		{name: "date span compliant", id: "19d.35a-timezone-dst-date-span", want: harness.StatusPass, wantReports: 6},
		{name: "date span ignores query zone", id: "19d.35a-timezone-dst-date-span", fault: "ignore-timezone", want: harness.StatusFail, wantReports: 6},
		{name: "date span fixed 24 hours", id: "19d.35a-timezone-dst-date-span", fault: "fixed24", want: harness.StatusFail, wantReports: 6},
		{name: "recurrence compliant", id: "19d.35b-timezone-dst-recurrence", want: harness.StatusPass, wantReports: 9},
		{name: "recurrence uses instant arithmetic", id: "19d.35b-timezone-dst-recurrence", fault: "instant-recurrence", want: harness.StatusFail, wantReports: 9},
		{name: "recurrence counts nonexistent instance", id: "19d.35b-timezone-dst-recurrence", fault: "count-before-gap", want: harness.StatusFail, wantReports: 9},
		{name: "duration compliant", id: "19d.35c-timezone-dst-duration", want: harness.StatusPass, wantReports: 8},
		{name: "duration fixed 24 hours", id: "19d.35c-timezone-dst-duration", fault: "fixed24", want: harness.StatusFail, wantReports: 8},
		{name: "duration reuses local end", id: "19d.35c-timezone-dst-duration", fault: "local-end-recurrence", want: harness.StatusFail, wantReports: 8},
		{name: "invalid timezone compliant", id: "19d.35d-invalid-query-timezone", want: harness.StatusPass, wantReports: 6},
		{name: "invalid timezone accepted", id: "19d.35d-invalid-query-timezone", fault: "accept-invalid", want: harness.StatusFail, wantReports: 6},
		{name: "invalid timezone wrong precondition", id: "19d.35d-invalid-query-timezone", fault: "wrong-precondition", want: harness.StatusFail, wantReports: 6},
		{name: "invalid timezone wrong status", id: "19d.35d-invalid-query-timezone", fault: "invalid-status", want: harness.StatusFail, wantReports: 6},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictTimezoneFilteringFakeCase(t, probe.id, probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("temporal result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Errorf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("temporal fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
