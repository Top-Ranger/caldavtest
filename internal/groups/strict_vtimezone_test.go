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
		if strings.HasPrefix(upper, "DTSTART;") {
			hasDTStart = true
			if f.fault != "accept-invalid" {
				return false
			}
			continue
		}
		if val, ok := strings.CutPrefix(trimmed, "DTSTART:"); ok {
			hasDTStart = true
			value := strings.TrimSpace(val)
			if strings.HasSuffix(value, "Z") && f.fault != "accept-invalid" {
				return false
			}
			if !strictVTimezoneValidDateTime(value) {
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
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "DTSTAMP;") {
			if f.fault != "accept-invalid" {
				return false
			}
		}
		if val, ok := strings.CutPrefix(trimmed, "DTSTAMP:"); ok {
			value := strings.TrimSpace(val)
			if !strings.HasSuffix(value, "Z") && f.fault != "accept-invalid" {
				return false
			}
		}
		if strings.HasPrefix(upper, "TZID:") {
			value := strings.TrimSpace(trimmed[len("TZID:"):])
			if value == "" && f.fault != "accept-invalid" {
				return false
			}
		}
		if strings.Contains(upper, "TZID=") {
			parts := strictICalSplitUnquoted(trimmed, ':')
			if len(parts) >= 1 {
				nameAndParams := strictICalSplitUnquoted(parts[0], ';')
				for _, param := range nameAndParams[1:] {
					name, value, ok := strings.Cut(param, "=")
					if ok && strings.EqualFold(name, "TZID") {
						trimmedValue := strings.Trim(strings.TrimSpace(value), `"`)
						if trimmedValue == "" && f.fault != "accept-invalid" {
							return false
						}
					}
				}
			}
		}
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
	lookupTZID := tzid
	lines := ical.Unfold(string(body))
	inTZ := false
	inObs := false
	currentTZID := ""
	currentOffset := 0
	result := 0
	matched := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch upper {
		case "BEGIN:VTIMEZONE":
			inTZ = true
			currentTZID = ""
			currentOffset = 0
		case "END:VTIMEZONE":
			if currentTZID == lookupTZID {
				result = currentOffset
				matched = true
			}
			inTZ = false
			inObs = false
		case "BEGIN:STANDARD", "BEGIN:DAYLIGHT":
			if inTZ {
				inObs = true
			}
		case "END:STANDARD", "END:DAYLIGHT":
			inObs = false
		}
		if inTZ && !inObs && strings.HasPrefix(upper, "TZID:") {
			currentTZID = strings.TrimSpace(trimmed[len("TZID:"):])
		}
		if inTZ && inObs && strings.HasPrefix(upper, "TZOFFSETTO:") {
			offsetStr := strings.TrimSpace(trimmed[len("TZOFFSETTO:"):])
			if secs, err := ical.ParseUTCOffsetSeconds(offsetStr); err == nil {
				if f.fault == "truncate-seconds" {
					secs = (secs / 60) * 60
				}
				currentOffset = secs
			}
		}
	}
	if matched {
		return result
	}
	return 0
}

func strictVTimezoneEventProperties(body []byte, name string) []strictICalProperty {
	var result []strictICalProperty
	for _, property := range strictICalProperties(body, name) {
		if property.Component == "VEVENT" {
			result = append(result, property)
		}
	}
	return result
}

func strictVTimezoneRawTZIDForInstance(body []byte, propName string, instance int) string {
	component := ""
	currentInstance := -1
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			component = strings.TrimSpace(trimmed[len("BEGIN:"):])
			if component == "VEVENT" {
				currentInstance++
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			component = ""
			continue
		}
		if component != "VEVENT" || currentInstance != instance {
			continue
		}
		parts := strictICalSplitUnquoted(trimmed, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParams := strictICalSplitUnquoted(parts[0], ';')
		if !strings.EqualFold(nameAndParams[0], propName) {
			continue
		}
		for _, param := range nameAndParams[1:] {
			name, value, ok := strings.Cut(param, "=")
			if ok && strings.EqualFold(name, "TZID") {
				return strings.Trim(value, `"`)
			}
		}
	}
	return ""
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

	matched := map[string]bool{}
	for objectPath, body := range f.objects {
		parent := objectPath[:strings.LastIndex(objectPath, "/")]
		if parent != path {
			continue
		}
		dtstarts := strictVTimezoneEventProperties(body, "DTSTART")
		dtends := strictVTimezoneEventProperties(body, "DTEND")
		for i, dtstart := range dtstarts {
			wall, err := time.Parse("20060102T150405", dtstart.Value)
			if err != nil {
				wall, err = time.Parse("20060102T150405Z", dtstart.Value)
				if err != nil {
					continue
				}
				if start.Before(wall) && end.After(wall) {
					matched[objectPath] = true
				}
				continue
			}
			startTZID := strictVTimezoneRawTZIDForInstance(body, "DTSTART", i)
			offset := f.resolveOffset(body, startTZID)
			eventStart := wall.Add(-time.Duration(offset) * time.Second)
			eventEnd := eventStart
			if i < len(dtends) {
				endWall, err := time.Parse("20060102T150405", dtends[i].Value)
				if err == nil {
					endTZID := strictVTimezoneRawTZIDForInstance(body, "DTEND", i)
					endOffset := f.resolveOffset(body, endTZID)
					eventEnd = endWall.Add(-time.Duration(endOffset) * time.Second)
				}
			}
			if start.Before(eventEnd) && end.After(eventStart) {
				matched[objectPath] = true
			}
		}
	}
	var matchedList []string
	for objectPath := range matched {
		matchedList = append(matchedList, objectPath)
	}
	sort.Strings(matchedList)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, objectPath := range matchedList {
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

func TestStrictVTimezoneMultipleTimezonesEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.9-vtimezone-multiple-timezones", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneRecurrenceIDEXDATETEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.10-vtimezone-recurrence-id-exdate", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneSubMinuteOffsetEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "truncate-seconds", fault: "truncate-seconds", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.11-vtimezone-subminute-offset", probe.fault)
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

func TestStrictVTimezoneCaseSensitivityEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.12-vtimezone-case-sensitivity", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneNegativeDSTEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.13-vtimezone-negative-dst", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneObservanceDTSTARTFormatEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.14-vtimezone-observance-dtstart-format", probe.fault)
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

func TestStrictVTimezoneSpecialCharTZIDEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.15-vtimezone-special-char-tzid", "")
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("result = %+v, want PASS", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}

func TestStrictVTimezoneEmptyTZIDEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.16-vtimezone-empty-tzid", probe.fault)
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

func TestStrictVTimezoneDTSTAMPTZIDEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		fault string
		want  harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "accept-invalid", fault: "accept-invalid", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictVTimezoneFakeCase(t, "20.17-vtimezone-dtstamp-tzid", probe.fault)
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

func TestStrictVTimezoneCalendarTZPrecedenceEndToEnd(t *testing.T) {
	fake, items := runStrictVTimezoneFakeCase(t, "20.18-vtimezone-calendar-tz-precedence", "")
	if len(items) != 1 {
		t.Fatalf("result count = %d, want 1", len(items))
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.calendars) != 0 || len(fake.objects) != 0 {
		t.Errorf("fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
	}
}
