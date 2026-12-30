package groups

import (
	"context"
	"encoding/json"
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
)

type strictJCalWeekdayFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalWeekdayFake struct {
	mu             sync.Mutex
	calendars      map[string]bool
	calendarBody   []byte
	objects        map[string]strictJCalWeekdayFakeObject
	textAdvertised bool
	jcalAdvertised bool
	supportsJCal   bool
	normalize      bool
	fault          string
	faultFixture   string
	mkcalendars    int
	puts           int
	gets           int
	propfinds      int
	deletes        int
}

func newStrictJCalWeekdayFake() *strictJCalWeekdayFake {
	return &strictJCalWeekdayFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalWeekdayFakeObject{},
		textAdvertised: true, jcalAdvertised: true, supportsJCal: true,
	}
}

func (f *strictJCalWeekdayFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="text/calendar" version="2.0"/>`)
	}
	if f.jcalAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="2.0"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func strictJCalWeekdayFakeMutate(body []byte, fault string) []byte {
	if fault == "malformed" {
		return []byte(`["vcalendar",`)
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return []byte(`["vcalendar",`)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	rrule := strictJCalPropertyReferenceProperty(main, "rrule")
	rule := rrule[3].(map[string]any)
	switch fault {
	case "wkst-mutation":
		rule["wkst"] = "TU"
	case "ordinal-mutation":
		values := rule["byday"].([]any)
		for index, value := range values {
			if value == "+53SU" {
				values[index] = "+52SU"
			}
		}
	case "count-mutation":
		rule["count"] = json.Number("3")
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "dtstart")[1].(map[string]any)["value"] = "DATE-TIME"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalWeekdayFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.mkcalendars++
		f.calendarBody, _ = io.ReadAll(r.Body)
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
		if f.fault == "reject-source" && name == f.faultFixture {
			strictJCalVariantWriteError(w, 403, "valid-calendar-data")
			return
		}
		f.objects[path] = strictJCalWeekdayFakeObject{body: append([]byte(nil), body...), uid: strictJCalPropertyReferenceUID(body), fixture: name}
		w.WriteHeader(201)
	case "GET":
		f.gets++
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			if f.fault == "get-status" && object.fixture == f.faultFixture {
				w.WriteHeader(400)
				return
			}
			payload := strictJCalWeekdayReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalWeekdayFakeMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalWeekdayReferenceNormalize(payload)
			}
			w.Header().Set("Content-Type", strictJCalStructuredMediaType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		body := object.body
		if f.normalize {
			body = strictJCalWeekdayReferenceNormalizePlain(body)
		}
		if f.fault == "source-mutation" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "INTERVAL=2", "INTERVAL=3", 1))
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		f.propfinds++
		body, _ := io.ReadAll(r.Body)
		if f.calendars[path] && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
		f.deletes++
		if f.calendars[path] {
			delete(f.calendars, path)
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, path+"/") {
					delete(f.objects, candidate)
				}
			}
			w.WriteHeader(204)
			return
		}
		if _, exists := f.objects[path]; exists {
			delete(f.objects, path)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
	default:
		w.WriteHeader(405)
	}
}

func runStrictJCalWeekdayFakeCase(t *testing.T, setup func(*strictJCalWeekdayFake)) (*strictJCalWeekdayFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalWeekdayFake()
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
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true, SupportsJCal: fake.supportsJCal,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictJCalWeekdays(runner)
	runner.RunSelected(context.Background(), []string{"19e.19j-jcal-recurrence-weekdays"})
	return fake, results.Snapshot()
}

func TestStrictJCalWeekdayEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalWeekdayFake)
		want       harness.Status
		wantDetail string
		mkcal      int
		puts       int
		gets       int
		propfinds  int
		deletes    int
		total      int
	}{
		{name: "compliant", want: harness.StatusPass, mkcal: 1, puts: 15, gets: 46, propfinds: 1, deletes: 16, total: 79},
		{name: "normalized", setup: func(fake *strictJCalWeekdayFake) {
			fake.normalize = true
		}, want: harness.StatusPass, mkcal: 1, puts: 15, gets: 46, propfinds: 1, deletes: 16, total: 79},
		{name: "text calendar not advertised", setup: func(fake *strictJCalWeekdayFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0", mkcal: 1, gets: 1, propfinds: 1, deletes: 1, total: 4},
		{name: "jCal not advertised", setup: func(fake *strictJCalWeekdayFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0", mkcal: 1, gets: 1, propfinds: 1, deletes: 1, total: 4},
		{name: "registration gate", setup: func(fake *strictJCalWeekdayFake) {
			fake.supportsJCal = false
		}, want: harness.StatusSkip, wantDetail: "not advertised"},
		{name: "mandatory source rejected", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "source PUT", mkcal: 1, puts: 1, gets: 2, propfinds: 1, deletes: 2, total: 7},
		{name: "GET status", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "get-status"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", mkcal: 1, puts: 1, gets: 3, propfinds: 1, deletes: 2, total: 8},
		{name: "malformed JSON", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "malformed"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", mkcal: 1, puts: 1, gets: 3, propfinds: 1, deletes: 2, total: 8},
		{name: "WKST mutation", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "wkst-mutation"
			fake.faultFixture = "weekly-wkst-mo"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 1, puts: 3, gets: 9, propfinds: 1, deletes: 4, total: 18},
		{name: "ordinal mutation", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "ordinal-mutation"
			fake.faultFixture = "yearly-byday-ordinal-boundaries"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 1, puts: 15, gets: 45, propfinds: 1, deletes: 16, total: 78},
		{name: "source mutation", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", mkcal: 1, puts: 1, gets: 4, propfinds: 1, deletes: 2, total: 9},
		{name: "VALUE leak", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "VALUE", mkcal: 1, puts: 1, gets: 3, propfinds: 1, deletes: 2, total: 8},
		{name: "COUNT mutation", setup: func(fake *strictJCalWeekdayFake) {
			fake.fault = "count-mutation"
			fake.faultFixture = "weekly-wkst-su"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 1, puts: 1, gets: 3, propfinds: 1, deletes: 2, total: 8},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalWeekdayFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal weekday result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.mkcalendars != profile.mkcal || fake.puts != profile.puts || fake.gets != profile.gets || fake.propfinds != profile.propfinds || fake.deletes != profile.deletes {
				t.Errorf("MKCALENDAR/PUT/GET/PROPFIND/DELETE = %d/%d/%d/%d/%d, want %d/%d/%d/%d/%d", fake.mkcalendars, fake.puts, fake.gets, fake.propfinds, fake.deletes, profile.mkcal, profile.puts, profile.gets, profile.propfinds, profile.deletes)
			}
			total := fake.mkcalendars + fake.puts + fake.gets + fake.propfinds + fake.deletes
			if total != profile.total {
				t.Errorf("total requests = %d, want %d", total, profile.total)
			}
			for path := range fake.calendars {
				t.Errorf("calendar fixture leaked: %s", path)
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
			if profile.name == "compliant" && !strings.Contains(string(fake.calendarBody), `name="VEVENT"`) {
				t.Errorf("MKCALENDAR body = %s", fake.calendarBody)
			}
		})
	}
}
