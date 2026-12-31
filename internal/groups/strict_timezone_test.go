package groups

import (
	"context"
	"encoding/xml"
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

type strictTimezoneFakeCalendar struct {
	timezone    string
	displayname string
	after       string
	order       string
}

type strictTimezoneFake struct {
	mu                  sync.Mutex
	calendars           map[string]*strictTimezoneFakeCalendar
	cdata               bool
	includeAllprop      bool
	highLevelProppatch  bool
	mkcalendarHighLevel bool
	acceptInvalid       bool
	cacheOmit           bool
	responseBody        bool
	patches             int
	mkcalendars         int
	mkcols              int
	extended            bool
	reverseOrder        bool
	invalidResponseBody bool
	extendedStatus      int
	mainStatus          int
	refuseDead          bool
}

func newStrictTimezoneFake() *strictTimezoneFake {
	return &strictTimezoneFake{calendars: map[string]*strictTimezoneFakeCalendar{}, extended: true}
}

func strictFakeTimezoneValid(value string) bool {
	calendarBegin, calendarEnd, timezoneBegin, timezoneEnd := 0, 0, 0, 0
	standardBegin, standardEnd := 0, 0
	tzid, version, prodid, dtstart, offsetFrom, offsetTo := false, false, false, false, false, false
	for _, line := range ical.Unfold(value) {
		line = strings.TrimSpace(line)
		switch line {
		case "BEGIN:VCALENDAR":
			calendarBegin++
		case "END:VCALENDAR":
			calendarEnd++
		case "BEGIN:VTIMEZONE":
			timezoneBegin++
		case "END:VTIMEZONE":
			timezoneEnd++
		case "BEGIN:STANDARD", "BEGIN:DAYLIGHT":
			standardBegin++
		case "END:STANDARD", "END:DAYLIGHT":
			standardEnd++
		case "VERSION:2.0":
			version = true
		}
		if strings.HasPrefix(line, "PRODID:") && strings.TrimSpace(strings.TrimPrefix(line, "PRODID:")) != "" {
			prodid = true
		}
		if strings.HasPrefix(line, "TZID:") && strings.TrimSpace(strings.TrimPrefix(line, "TZID:")) != "" {
			tzid = true
		}
		if strings.HasPrefix(line, "DTSTART:") {
			dtstart = true
		}
		if strings.HasPrefix(line, "TZOFFSETFROM:") {
			offsetFrom = true
		}
		if strings.HasPrefix(line, "TZOFFSETTO:") {
			offsetTo = true
		}
	}
	return calendarBegin == 1 && calendarEnd == 1 && timezoneBegin == 1 && timezoneEnd == 1 && standardBegin > 0 && standardBegin == standardEnd && tzid && version && prodid && dtstart && offsetFrom && offsetTo
}

func strictFakeOrder(values []string, reverse bool) string {
	if len(values) == 0 {
		return ""
	}
	if reverse {
		return values[0]
	}
	return values[len(values)-1]
}

type strictTimezoneFakeProperties struct {
	Displayname *string  `xml:"displayname"`
	Timezone    *string  `xml:"calendar-timezone"`
	After       *string  `xml:"after"`
	Order       []string `xml:"order"`
}

type strictTimezoneFakeSet struct {
	Prop strictTimezoneFakeProperties `xml:"prop"`
}

func strictTimezoneWriteTopLevelError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:valid-calendar-data/></D:error>`)
}

func strictTimezoneWritePropstat(w http.ResponseWriter, path, space, local string, code int, withError bool) {
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	} else if space == testNamespace {
		prefix = "X"
	}
	_, _ = fmt.Fprintf(w, `<D:propstat><D:prop><%s:%s/></D:prop><D:status>HTTP/1.1 %d Status</D:status>`, prefix, local, code)
	if withError {
		_, _ = fmt.Fprint(w, `<D:error><C:valid-calendar-data/></D:error>`)
	}
	_, _ = fmt.Fprint(w, `</D:propstat>`)
}

func (f *strictTimezoneFake) writeMKCALENDARError(w http.ResponseWriter, path string) {
	if f.mkcalendarHighLevel {
		strictTimezoneWriteTopLevelError(w, 403)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:X="urn:caldavtest:test"><D:response><D:href>%s</D:href>`, path)
	strictTimezoneWritePropstat(w, path, davNamespace, "displayname", 424, false)
	strictTimezoneWritePropstat(w, path, caldavNamespace, "calendar-timezone", 403, true)
	strictTimezoneWritePropstat(w, path, testNamespace, "after", 424, false)
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictTimezoneFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.mkcalendars++
		payload, _ := io.ReadAll(r.Body)
		if f.refuseDead && strings.Contains(string(payload), "<X:") {
			w.WriteHeader(403)
			return
		}
		if f.cacheOmit == false {
			w.Header().Set("Cache-Control", "no-cache")
		}
		var request struct {
			Set struct {
				Prop struct {
					Displayname string   `xml:"displayname"`
					Timezone    string   `xml:"calendar-timezone"`
					After       string   `xml:"after"`
					Order       []string `xml:"order"`
				} `xml:"prop"`
			} `xml:"set"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		hasTimezone := strings.Contains(string(payload), "calendar-timezone")
		if hasTimezone && !strictFakeTimezoneValid(request.Set.Prop.Timezone) && !f.acceptInvalid {
			f.writeMKCALENDARError(w, path)
			return
		}
		f.calendars[path] = &strictTimezoneFakeCalendar{timezone: request.Set.Prop.Timezone, displayname: request.Set.Prop.Displayname, after: request.Set.Prop.After, order: strictFakeOrder(request.Set.Prop.Order, f.reverseOrder)}
		status := f.mainStatus
		if status == 0 {
			status = 201
		}
		if f.responseBody {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(status)
			if f.invalidResponseBody {
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			} else {
				_, _ = fmt.Fprint(w, `<C:mkcalendar-response xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
			}
			return
		}
		w.WriteHeader(status)
	case "MKCOL":
		f.mkcols++
		if !f.extended {
			w.WriteHeader(405)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if f.refuseDead && strings.Contains(string(payload), "<X:") {
			w.WriteHeader(403)
			return
		}
		var request struct {
			Sets []strictTimezoneFakeSet `xml:"set"`
		}
		if err := xml.Unmarshal(payload, &request); err != nil {
			w.WriteHeader(400)
			return
		}
		calendar := &strictTimezoneFakeCalendar{}
		for _, set := range request.Sets {
			if set.Prop.Displayname != nil {
				calendar.displayname = *set.Prop.Displayname
			}
			if set.Prop.Timezone != nil {
				calendar.timezone = *set.Prop.Timezone
			}
			if set.Prop.After != nil {
				calendar.after = *set.Prop.After
			}
			if len(set.Prop.Order) > 0 && (!f.reverseOrder || calendar.order == "") {
				calendar.order = strictFakeOrder(set.Prop.Order, f.reverseOrder)
			}
		}
		f.calendars[path] = calendar
		if !f.cacheOmit {
			w.Header().Set("Cache-Control", "no-cache")
		}
		status := f.extendedStatus
		if status == 0 {
			status = 201
		}
		if f.responseBody {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(status)
			if f.invalidResponseBody {
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			} else {
				_, _ = fmt.Fprint(w, `<D:mkcol-response xmlns:D="DAV:"/>`)
			}
			return
		}
		w.WriteHeader(status)
	case "PROPPATCH":
		f.patches++
		payload, _ := io.ReadAll(r.Body)
		calendar := f.calendars[path]
		if calendar == nil {
			w.WriteHeader(404)
			return
		}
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
		if !strictFakeTimezoneValid(request.Set.Prop.Timezone) && !f.acceptInvalid {
			if f.highLevelProppatch {
				strictTimezoneWriteTopLevelError(w, 403)
				return
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href>`, path)
			strictTimezoneWritePropstat(w, path, caldavNamespace, "calendar-timezone", 403, true)
			_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
			return
		}
		calendar.timezone = request.Set.Prop.Timezone
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href>`, path)
		strictTimezoneWritePropstat(w, path, caldavNamespace, "calendar-timezone", 200, false)
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		calendar := f.calendars[path]
		if calendar == nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:X="urn:caldavtest:test"><D:response><D:href> %s </D:href><D:propstat><D:prop>`, path)
		if strings.Contains(string(payload), "resourcetype") {
			_, _ = fmt.Fprint(w, `<D:resourcetype><D:collection/><C:calendar/></D:resourcetype>`)
		}
		if strings.Contains(string(payload), "displayname") {
			_, _ = fmt.Fprintf(w, `<D:displayname>%s</D:displayname>`, calendar.displayname)
		}
		if strings.Contains(string(payload), "after") {
			_, _ = fmt.Fprintf(w, `<X:after>%s</X:after>`, calendar.after)
		}
		if strings.Contains(string(payload), "order") {
			_, _ = fmt.Fprintf(w, `<X:order>%s</X:order>`, calendar.order)
		}
		if strings.Contains(string(payload), "calendar-timezone") || f.includeAllprop && strings.Contains(string(payload), "allprop") {
			_, _ = fmt.Fprint(w, `<C:calendar-timezone>`)
			if f.cdata {
				_, _ = fmt.Fprintf(w, `<![CDATA[%s]]>`, calendar.timezone)
			} else {
				_, _ = fmt.Fprint(w, xmlEsc(calendar.timezone))
			}
			_, _ = fmt.Fprint(w, `</C:calendar-timezone>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "DELETE":
		delete(f.calendars, path)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictTimezoneFakeCase(t *testing.T, id string, setups ...func(*strictTimezoneFake)) (*strictTimezoneFake, []harness.Result) {
	t.Helper()
	fake := newStrictTimezoneFake()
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
		Allow:        map[string]bool{"MKCALENDAR": true, "MKCOL": true},
		HasCalendar:  true,
		CalendarHome: "/calendars/",
	}
	if fake.extended {
		features.DAVTokens["extended-mkcol"] = true
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/"},
	})
	registerStrictTimezone(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictInvalidCalendarTimezoneProppatchEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		setup func(*strictTimezoneFake)
		want  harness.Status
		note  string
	}{
		{name: "escaped response", want: harness.StatusPass},
		{
			name: "CDATA response",
			setup: func(fake *strictTimezoneFake) {
				fake.cdata = true
			},
			want: harness.StatusPass,
		},
		{
			name: "allprop inclusion",
			setup: func(fake *strictTimezoneFake) {
				fake.includeAllprop = true
			},
			want: harness.StatusPass,
			note: "SHOULD NOT",
		},
		{
			name: "high-level property rejection",
			setup: func(fake *strictTimezoneFake) {
				fake.highLevelProppatch = true
			},
			want: harness.StatusFail,
		},
		{
			name: "invalid values accepted",
			setup: func(fake *strictTimezoneFake) {
				fake.acceptInvalid = true
			},
			want: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictTimezoneFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictTimezoneFakeCase(t, "19d.7-invalid-calendar-timezone-proppatch", setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.note != "" && !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("timezone PROPPATCH result = %+v, want %s and note %q", items, probe.want, probe.note)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.patches != 6 || len(fake.calendars) != 0 {
				t.Fatalf("patches=%d calendars=%v; want six patches and complete cleanup", fake.patches, fake.calendars)
			}
		})
	}
}

func TestStrictInvalidCalendarTimezoneMKCALENDAREndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		setup func(*strictTimezoneFake)
		want  harness.Status
	}{
		{name: "property error response", want: harness.StatusPass},
		{
			name: "high-level error response",
			setup: func(fake *strictTimezoneFake) {
				fake.mkcalendarHighLevel = true
			},
			want: harness.StatusPass,
		},
		{
			name: "success response body",
			setup: func(fake *strictTimezoneFake) {
				fake.responseBody = true
			},
			want: harness.StatusPass,
		},
		{
			name: "missing cache header",
			setup: func(fake *strictTimezoneFake) {
				fake.cacheOmit = true
			},
			want: harness.StatusFail,
		},
		{
			name: "invalid values accepted",
			setup: func(fake *strictTimezoneFake) {
				fake.acceptInvalid = true
			},
			want: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictTimezoneFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictTimezoneFakeCase(t, "19d.7a-invalid-calendar-timezone-mkcalendar", setups...)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("timezone MKCALENDAR result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.mkcalendars != 6 || len(fake.calendars) != 0 {
				t.Fatalf("MKCALENDAR requests=%d calendars=%v; want six requests and complete cleanup", fake.mkcalendars, fake.calendars)
			}
		})
	}
}

func TestStrictMKCALENDARExtendedMKCOLCreationEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		id           string
		setup        func(*strictTimezoneFake)
		want         harness.Status
		wantMain     int
		wantExtended int
		note         string
	}{
		{
			name: "optional creation compliant", id: "19d.7c-dead-property-creation-order",
			want: harness.StatusPass, wantMain: 1, wantExtended: 1,
		},
		{
			name: "optional creation refused", id: "19d.7c-dead-property-creation-order",
			setup: func(fake *strictTimezoneFake) {
				fake.refuseDead = true
			},
			want: harness.StatusSkip, wantMain: 1, wantExtended: 1,
		},
		{
			name: "both response bodies",
			setup: func(fake *strictTimezoneFake) {
				fake.responseBody = true
			},
			want: harness.StatusPass, wantMain: 1, wantExtended: 1,
		},
		{
			name: "main only",
			setup: func(fake *strictTimezoneFake) {
				fake.extended = false
			},
			want: harness.StatusPass, wantMain: 1, wantExtended: 0, note: "alternative skipped",
		},
		{
			name: "main 200 status",
			setup: func(fake *strictTimezoneFake) {
				fake.mainStatus = 200
				fake.responseBody = true
			},
			want: harness.StatusPass, wantMain: 1, wantExtended: 1,
		},
		{
			name: "reversed document order", id: "19d.7c-dead-property-creation-order",
			setup: func(fake *strictTimezoneFake) {
				fake.reverseOrder = true
			},
			want: harness.StatusFail, wantMain: 1, wantExtended: 1,
		},
		{
			name: "wrong response roots",
			setup: func(fake *strictTimezoneFake) {
				fake.responseBody = true
				fake.invalidResponseBody = true
			},
			want: harness.StatusFail, wantMain: 1, wantExtended: 1,
		},
		{
			name: "extended wrong status",
			setup: func(fake *strictTimezoneFake) {
				fake.extendedStatus = 200
			},
			want: harness.StatusFail, wantMain: 1, wantExtended: 1,
		},
		{
			name: "missing cache header",
			setup: func(fake *strictTimezoneFake) {
				fake.cacheOmit = true
			},
			want: harness.StatusFail, wantMain: 1, wantExtended: 1,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictTimezoneFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			id := probe.id
			if id == "" {
				id = "19d.7b-mkcalendar-extended-mkcol-creation"
			}
			fake, items := runStrictTimezoneFakeCase(t, id, setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.note != "" && !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("calendar creation result = %+v, want %s and note %q", items, probe.want, probe.note)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.mkcalendars != probe.wantMain || fake.mkcols != probe.wantExtended || len(fake.calendars) != 0 {
				t.Fatalf("MKCALENDAR=%d MKCOL=%d calendars=%v; want %d, %d, and complete cleanup", fake.mkcalendars, fake.mkcols, fake.calendars, probe.wantMain, probe.wantExtended)
			}
		})
	}
}
