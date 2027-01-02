package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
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

type strictVTimezoneFake struct {
	mu        sync.Mutex
	calendars map[string]bool
	objects   map[string][]byte
	fault     string
}

func newStrictVTimezoneFake(fault string) *strictVTimezoneFake {
	return &strictVTimezoneFake{
		calendars: map[string]bool{},
		objects:   map[string][]byte{},
		fault:     fault,
	}
}

var validRecurrenceFreqs = map[string]bool{
	"SECONDLY": true, "MINUTELY": true, "HOURLY": true,
	"DAILY": true, "WEEKLY": true, "MONTHLY": true, "YEARLY": true,
}

func strictVTimezoneValidDateTime(value string) bool {
	for _, layout := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}

func (f *strictVTimezoneFake) validateVTimezone(body []byte) bool {
	if f.fault == "accept-invalid" {
		return true
	}
	if ical.CountComponents(body, "VTIMEZONE") == 0 {
		return true
	}
	if ical.ExtractTZID(body) == "" {
		return false
	}
	if ical.CountComponents(body, "STANDARD")+ical.CountComponents(body, "DAYLIGHT") == 0 {
		return false
	}
	lines := ical.Unfold(string(body))
	inObservance := false
	hasDTStart, hasOffsetFrom, hasOffsetTo := false, false, false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch upper {
		case "BEGIN:STANDARD", "BEGIN:DAYLIGHT":
			if inObservance && (!hasDTStart || !hasOffsetFrom || !hasOffsetTo) {
				return false
			}
			inObservance = true
			hasDTStart, hasOffsetFrom, hasOffsetTo = false, false, false
			continue
		case "END:STANDARD", "END:DAYLIGHT":
			if !hasDTStart || !hasOffsetFrom || !hasOffsetTo {
				return false
			}
			inObservance = false
			continue
		}
		if !inObservance {
			continue
		}
		if val, ok := strings.CutPrefix(trimmed, "DTSTART:"); ok {
			hasDTStart = true
			if !strictVTimezoneValidDateTime(strings.TrimSpace(val)) {
				return false
			}
		}
		if val, ok := strings.CutPrefix(trimmed, "TZOFFSETFROM:"); ok {
			hasOffsetFrom = true
			if err := ical.ValidateUTCOffset(strings.TrimSpace(val)); err != nil {
				return false
			}
		}
		if val, ok := strings.CutPrefix(trimmed, "TZOFFSETTO:"); ok {
			hasOffsetTo = true
			if err := ical.ValidateUTCOffset(strings.TrimSpace(val)); err != nil {
				return false
			}
		}
		if val, ok := strings.CutPrefix(trimmed, "RRULE:"); ok {
			for _, part := range strings.Split(strings.TrimSpace(val), ";") {
				name, value, ok := strings.Cut(part, "=")
				if ok && strings.EqualFold(name, "FREQ") && !validRecurrenceFreqs[strings.ToUpper(value)] {
					return false
				}
			}
		}
		if val, ok := strings.CutPrefix(trimmed, "RDATE:"); ok {
			for _, dateStr := range strings.Split(strings.TrimSpace(val), ",") {
				if !strictVTimezoneValidDateTime(strings.TrimSpace(dateStr)) {
					return false
				}
			}
		}
	}
	if inObservance && (!hasDTStart || !hasOffsetFrom || !hasOffsetTo) {
		return false
	}
	return true
}

func (f *strictVTimezoneFake) resolveOffset(body []byte, tzid string) int {
	if f.fault == "name-cache" && strings.Contains(strings.ToUpper(tzid), "SAMENAME") {
		return 0
	}
	if f.fault == "name-assumption" && strings.EqualFold(tzid, "America/New_York") {
		return -5 * 3600
	}
	lines := ical.Unfold(string(body))
	inObs := false
	offsetTo := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch upper {
		case "BEGIN:STANDARD", "BEGIN:DAYLIGHT":
			inObs = true
		case "END:STANDARD", "END:DAYLIGHT":
			inObs = false
		}
		if inObs && strings.HasPrefix(upper, "TZOFFSETTO:") {
			offsetStr := strings.TrimSpace(trimmed[len("TZOFFSETTO:"):])
			if secs, err := ical.ParseUTCOffsetSeconds(offsetStr); err == nil {
				offsetTo = secs
			}
		}
	}
	return offsetTo
}

func strictVTimezoneEventProperty(body []byte, name string) *strictICalProperty {
	for _, property := range strictICalProperties(body, name) {
		if property.Component == "VEVENT" {
			copy := property
			return &copy
		}
	}
	return nil
}

func (f *strictVTimezoneFake) serveReport(w http.ResponseWriter, path string, payload []byte) {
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

	var matched []string
	for objectPath, body := range f.objects {
		parent := objectPath[:strings.LastIndex(objectPath, "/")]
		if parent != path {
			continue
		}
		dtstart := strictVTimezoneEventProperty(body, "DTSTART")
		dtend := strictVTimezoneEventProperty(body, "DTEND")
		if dtstart == nil {
			continue
		}
		wall, err := time.Parse("20060102T150405", dtstart.Value)
		if err != nil {
			wall, err = time.Parse("20060102T150405Z", dtstart.Value)
			if err != nil {
				continue
			}
			if !start.Before(wall) || !end.After(wall) {
				continue
			}
			matched = append(matched, objectPath)
			continue
		}
		offset := f.resolveOffset(body, dtstart.Parameters["TZID"])
		eventStart := wall.Add(-time.Duration(offset) * time.Second)
		eventEnd := eventStart
		if dtend != nil {
			endWall, err := time.Parse("20060102T150405", dtend.Value)
			if err == nil {
				endOffset := f.resolveOffset(body, dtend.Parameters["TZID"])
				eventEnd = endWall.Add(-time.Duration(endOffset) * time.Second)
			}
		}
		if !start.Before(eventEnd) || !end.After(eventStart) {
			continue
		}
		matched = append(matched, objectPath)
	}
	sort.Strings(matched)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, objectPath := range matched {
		_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"vtz"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(objectPath))
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictVTimezoneFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		if !f.validateVTimezone(payload) {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:valid-calendar-data/></D:error>`)
			return
		}
		f.objects[path] = append([]byte(nil), payload...)
		w.WriteHeader(http.StatusCreated)
	case "REPORT":
		if !f.calendars[path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		f.serveReport(w, path, payload)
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

func runStrictVTimezoneFakeCase(t *testing.T, id, fault string) (*strictVTimezoneFake, []harness.Result) {
	t.Helper()
	fake := newStrictVTimezoneFake(fault)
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
		Client: cl, Features: features, Results: results, Seed: 42,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictVTimezone(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictVTimezoneStructureRoundtripEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.1-vtimezone-structure-roundtrip", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneRequiredPropertiesEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.2-vtimezone-required-properties", probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictVTimezoneOffsetFormatsEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.3-vtimezone-offset-formats", probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictVTimezoneObservanceRulesEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.4-vtimezone-observance-rules", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneTZIDResolutionEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.5-vtimezone-tzid-resolution", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneNoNameCachingEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "name-cache", fault: "name-cache", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.6-vtimezone-no-name-caching", probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictVTimezoneNoNameAssumptionsEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "name-assumption", fault: "name-assumption", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.7-vtimezone-no-name-assumptions", probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictVTimezoneInvalidObservanceEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.8-vtimezone-invalid-observance", probe.fault)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
