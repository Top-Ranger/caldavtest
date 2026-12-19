package groups

import (
	"context"
	"encoding/xml"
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

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictFiltersFakeCalendar struct {
	timezone string
}

type strictFiltersFake struct {
	mu                   sync.Mutex
	calendars            map[string]strictFiltersFakeCalendar
	objects              map[string][]byte
	reports              int
	rejectCalendar       bool
	ignoreRequestZone    bool
	utcFloating          bool
	overrideExplicitZone bool
	extraHref            bool
	duplicateHref        bool
	absoluteHrefs        bool
	cdata                bool
}

func newStrictFiltersFake() *strictFiltersFake {
	return &strictFiltersFake{calendars: map[string]strictFiltersFakeCalendar{}, objects: map[string][]byte{}}
}

func strictFakeOffset(value string) int {
	value = strings.TrimSpace(value)
	if len(value) != 5 || value[0] != '+' && value[0] != '-' {
		return 0
	}
	hours, hourErr := strconv.Atoi(value[1:3])
	minutes, minuteErr := strconv.Atoi(value[3:5])
	if hourErr != nil || minuteErr != nil {
		return 0
	}
	offset := hours*3600 + minutes*60
	if value[0] == '-' {
		offset = -offset
	}
	return offset
}

func strictFakeZoneOffsets(document string) map[string]int {
	offsets := map[string]int{}
	inZone := false
	tzid := ""
	offset := ""
	for _, line := range ical.Unfold(document) {
		line = strings.TrimSpace(line)
		switch line {
		case "BEGIN:VTIMEZONE":
			inZone = true
			tzid = ""
			offset = ""
			continue
		case "END:VTIMEZONE":
			if tzid != "" && offset != "" {
				offsets[strings.ToUpper(tzid)] = strictFakeOffset(offset)
			}
			inZone = false
			continue
		}
		if !inZone {
			continue
		}
		if value, ok := strings.CutPrefix(line, "TZID:"); ok {
			tzid = strings.TrimSpace(value)
		}
		if value, ok := strings.CutPrefix(line, "TZOFFSETTO:"); ok {
			offset = strings.TrimSpace(value)
		}
	}
	return offsets
}

func strictFakeFirstOffset(document string) int {
	for _, offset := range strictFakeZoneOffsets(document) {
		return offset
	}
	return 0
}

func strictFakeEventTime(property strictICalProperty, floatingOffset int, zoneOffsets map[string]int, overrideExplicit bool) (time.Time, error) {
	value := strings.TrimSpace(property.Value)
	utc := strings.HasSuffix(value, "Z")
	value = strings.TrimSuffix(value, "Z")
	parsed, err := time.Parse("20060102T150405", value)
	if err != nil {
		return time.Time{}, err
	}
	if utc {
		return parsed, nil
	}
	offset := floatingOffset
	if zone := property.Parameters["TZID"]; zone != "" && !overrideExplicit {
		offset = zoneOffsets[strings.ToUpper(zone)]
	}
	return parsed.Add(-time.Duration(offset) * time.Second), nil
}

func strictFakeEventMatches(body []byte, calendarTimezone, requestTimezone string, start, end time.Time, fake *strictFiltersFake) (bool, error) {
	floatingOffset := strictFakeFirstOffset(calendarTimezone)
	if fake.utcFloating {
		floatingOffset = 0
	}
	if requestTimezone != "" && !fake.ignoreRequestZone {
		floatingOffset = strictFakeFirstOffset(requestTimezone)
	}
	zoneOffsets := strictFakeZoneOffsets(string(body))
	var startProperty, endProperty *strictICalProperty
	for _, property := range strictICalProperties(body, "DTSTART") {
		if property.Component == "VEVENT" {
			propertyCopy := property
			startProperty = &propertyCopy
			break
		}
	}
	for _, property := range strictICalProperties(body, "DTEND") {
		if property.Component == "VEVENT" {
			propertyCopy := property
			endProperty = &propertyCopy
			break
		}
	}
	if startProperty == nil || endProperty == nil {
		return false, fmt.Errorf("VEVENT lacks DTSTART or DTEND")
	}
	eventStart, err := strictFakeEventTime(*startProperty, floatingOffset, zoneOffsets, fake.overrideExplicitZone)
	if err != nil {
		return false, err
	}
	eventEnd, err := strictFakeEventTime(*endProperty, floatingOffset, zoneOffsets, fake.overrideExplicitZone)
	if err != nil {
		return false, err
	}
	return start.Before(eventEnd) && end.After(eventStart), nil
}

func (f *strictFiltersFake) writeReportResponse(w http.ResponseWriter, r *http.Request, path string) {
	href := path
	if f.absoluteHrefs {
		href = "  http://" + r.Host + path + "  "
	}
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"strict-filter"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href))
}

func (f *strictFiltersFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		if f.rejectCalendar {
			w.WriteHeader(403)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		var request struct {
			Set struct {
				Prop struct {
					Timezone string `xml:"calendar-timezone"`
				} `xml:"prop"`
			} `xml:"set"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		f.calendars[path] = strictFiltersFakeCalendar{timezone: request.Set.Prop.Timezone}
		w.WriteHeader(201)
	case "PUT":
		parent := path[:strings.LastIndex(path, "/")]
		if _, ok := f.calendars[parent]; !ok {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		f.objects[path] = append([]byte(nil), payload...)
		w.WriteHeader(201)
	case "PROPFIND":
		calendar, ok := f.calendars[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href><D:propstat><D:prop><C:calendar-timezone>`, path)
		if f.cdata {
			_, _ = fmt.Fprintf(w, `<![CDATA[%s]]>`, calendar.timezone)
		} else {
			_, _ = fmt.Fprint(w, xmlEsc(calendar.timezone))
		}
		_, _ = fmt.Fprint(w, `</C:calendar-timezone></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "REPORT":
		f.reports++
		calendar, ok := f.calendars[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		var request struct {
			Timezone string `xml:"timezone"`
			Filter   struct {
				Outer struct {
					Inner struct {
						TimeRange struct {
							Start string `xml:"start,attr"`
							End   string `xml:"end,attr"`
						} `xml:"time-range"`
					} `xml:"comp-filter"`
				} `xml:"comp-filter"`
			} `xml:"filter"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		start, startErr := time.Parse("20060102T150405Z", request.Filter.Outer.Inner.TimeRange.Start)
		end, endErr := time.Parse("20060102T150405Z", request.Filter.Outer.Inner.TimeRange.End)
		if startErr != nil || endErr != nil {
			w.WriteHeader(400)
			return
		}
		var matched []string
		for objectPath, body := range f.objects {
			parent := objectPath[:strings.LastIndex(objectPath, "/")]
			if parent != path {
				continue
			}
			matches, err := strictFakeEventMatches(body, calendar.timezone, request.Timezone, start, end, f)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			if matches {
				matched = append(matched, objectPath)
			}
		}
		sort.Strings(matched)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		for _, objectPath := range matched {
			f.writeReportResponse(w, r, objectPath)
		}
		if len(matched) > 0 && f.duplicateHref {
			f.writeReportResponse(w, r, matched[0])
		}
		if f.extraHref {
			f.writeReportResponse(w, r, "/calendars/extra.ics")
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "DELETE":
		delete(f.calendars, path)
		prefix := path + "/"
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, prefix) {
				delete(f.objects, objectPath)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictFiltersFakeCase(t *testing.T, id string, setups ...func(*strictFiltersFake)) (*strictFiltersFake, []harness.Result) {
	t.Helper()
	fake := newStrictFiltersFake()
	for _, setup := range setups {
		setup(fake)
	}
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
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictFilters(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictFloatingTimeFilteringEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		setup       func(*strictFiltersFake)
		want        harness.Status
		wantReports int
	}{
		{name: "compliant escaped and CDATA requests", want: harness.StatusPass, wantReports: 5},
		{name: "absolute href whitespace and CDATA property", setup: func(fake *strictFiltersFake) {
			fake.absoluteHrefs = true
			fake.cdata = true
		}, want: harness.StatusPass, wantReports: 5},
		{name: "request timezone ignored", setup: func(fake *strictFiltersFake) {
			fake.ignoreRequestZone = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "calendar fallback ignored", setup: func(fake *strictFiltersFake) {
			fake.utcFloating = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "explicit zones incorrectly overridden", setup: func(fake *strictFiltersFake) {
			fake.overrideExplicitZone = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "extra response href", setup: func(fake *strictFiltersFake) {
			fake.extraHref = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "duplicate response href", setup: func(fake *strictFiltersFake) {
			fake.duplicateHref = true
		}, want: harness.StatusFail, wantReports: 5},
		{name: "timezone fixture unavailable", setup: func(fake *strictFiltersFake) {
			fake.rejectCalendar = true
		}, want: harness.StatusSkip},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictFiltersFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictFiltersFakeCase(t, "19d.8-floating-time-filter-timezone", setups...)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("floating-time result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("floating-filter fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictFakeEventTimeZones(t *testing.T) {
	body := strictFloatingEvent("uid", strictFallbackZone, "20260601T120000", "20260601T130000")
	property := strictICalProperty{}
	for _, candidate := range strictICalProperties(body, "DTSTART") {
		if candidate.Component == "VEVENT" {
			property = candidate
		}
	}
	for _, probe := range []struct {
		name             string
		floatingOffset   int
		overrideExplicit bool
		wantHour         int
	}{
		{name: "explicit zone remains plus two", floatingOffset: -5 * 3600, wantHour: 10},
		{name: "noncompliant explicit zone override", floatingOffset: -5 * 3600, overrideExplicit: true, wantHour: 17},
	} {
		t.Run(probe.name, func(t *testing.T) {
			got, err := strictFakeEventTime(property, probe.floatingOffset, strictFakeZoneOffsets(string(body)), probe.overrideExplicit)
			if err != nil {
				t.Fatal(err)
			}
			if got.Hour() != probe.wantHour || got.Location() != time.UTC {
				t.Fatalf("event time = %s, want hour %d in UTC", got, probe.wantHour)
			}
		})
	}
}
