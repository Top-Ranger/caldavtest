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

type strictJCalEnumerationFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalEnumerationFake struct {
	mu             sync.Mutex
	calendars      map[string]string
	calendarBodies map[string][]byte
	objects        map[string]strictJCalEnumerationFakeObject
	components     map[string]bool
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

func newStrictJCalEnumerationFake() *strictJCalEnumerationFake {
	return &strictJCalEnumerationFake{
		calendars: map[string]string{}, calendarBodies: map[string][]byte{}, objects: map[string]strictJCalEnumerationFakeObject{},
		components:     map[string]bool{"VTODO": true, "VJOURNAL": true, "VFREEBUSY": true},
		textAdvertised: true, jcalAdvertised: true, supportsJCal: true,
	}
}

func strictJCalEnumerationFakeComponent(path string) string {
	if strings.Contains(path, "vtodo") {
		return "VTODO"
	}
	if strings.Contains(path, "vjournal") {
		return "VJOURNAL"
	}
	if strings.Contains(path, "vfreebusy") {
		return "VFREEBUSY"
	}
	return ""
}

func (f *strictJCalEnumerationFake) writeSupportedCalendarComponents(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	component := f.calendars[path]
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if f.components[component] {
		_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, component)
	} else {
		_, _ = fmt.Fprint(w, `<C:comp name="VEVENT"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictJCalEnumerationFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalEnumerationFakeMutate(body []byte, fault string) []byte {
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
	switch fault {
	case "enum-mutation":
		strictJCalPropertyReferenceProperty(main, "attendee")[1].(map[string]any)["partstat"] = "DECLINED"
	case "status-mutation":
		strictJCalPropertyReferenceProperty(main, "status")[3] = "FINAL"
	case "fbtype-mutation":
		strictJCalPropertyReferenceProperty(main, "freebusy")[1].(map[string]any)["fbtype"] = "BUSY"
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "dtstart")[1].(map[string]any)["value"] = "DATE-TIME"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalEnumerationFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.mkcalendars++
		component := strictJCalEnumerationFakeComponent(path)
		f.calendars[path] = component
		f.calendarBodies[path], _ = io.ReadAll(r.Body)
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
		if f.fault == "reject-source" && name == f.faultFixture {
			strictJCalVariantWriteError(w, 403, "valid-calendar-data")
			return
		}
		f.objects[path] = strictJCalEnumerationFakeObject{body: append([]byte(nil), body...), uid: strictJCalPropertyReferenceUID(body), fixture: name}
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
			payload := strictJCalEnumerationReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalEnumerationFakeMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalPropertyReferenceNormalize(payload)
			}
			w.Header().Set("Content-Type", strictJCalStructuredMediaType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		body := object.body
		if f.normalize {
			body = strictJCalPropertyReferenceNormalizePlain(body, object.fixture)
		}
		if f.fault == "source-mutation" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "PRIORITY:9", "PRIORITY:0", 1))
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		f.propfinds++
		body, _ := io.ReadAll(r.Body)
		if f.calendars[path] != "" && strings.Contains(string(body), "supported-calendar-component-set") {
			f.writeSupportedCalendarComponents(w, path)
			return
		}
		if f.calendars[path] != "" && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
		f.deletes++
		if f.calendars[path] != "" {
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

func runStrictJCalEnumerationFakeCase(t *testing.T, setup func(*strictJCalEnumerationFake)) (*strictJCalEnumerationFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalEnumerationFake()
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
	registerStrictJCalEnumeration(runner)
	runner.RunSelected(context.Background(), []string{"19e.19i-jcal-component-enumerations"})
	return fake, results.Snapshot()
}

func TestStrictJCalEnumerationEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalEnumerationFake)
		want       harness.Status
		wantDetail string
		mkcal      int
		puts       int
		gets       int
		propfinds  int
		deletes    int
		total      int
	}{
		{name: "compliant", want: harness.StatusPass, mkcal: 3, puts: 8, gets: 27, propfinds: 6, deletes: 11, total: 55},
		{name: "normalized", setup: func(fake *strictJCalEnumerationFake) {
			fake.normalize = true
		}, want: harness.StatusPass, mkcal: 3, puts: 8, gets: 27, propfinds: 6, deletes: 11, total: 55},
		{name: "VTODO unavailable", setup: func(fake *strictJCalEnumerationFake) {
			fake.components["VTODO"] = false
		}, want: harness.StatusPass, wantDetail: "VTODO variants skipped", mkcal: 3, puts: 3, gets: 12, propfinds: 5, deletes: 6, total: 29},
		{name: "VJOURNAL unavailable", setup: func(fake *strictJCalEnumerationFake) {
			fake.components["VJOURNAL"] = false
		}, want: harness.StatusPass, wantDetail: "VJOURNAL variants skipped", mkcal: 3, puts: 6, gets: 21, propfinds: 5, deletes: 9, total: 44},
		{name: "VFREEBUSY unavailable", setup: func(fake *strictJCalEnumerationFake) {
			fake.components["VFREEBUSY"] = false
		}, want: harness.StatusPass, wantDetail: "VFREEBUSY variants skipped", mkcal: 3, puts: 7, gets: 24, propfinds: 5, deletes: 10, total: 49},
		{name: "all components unavailable", setup: func(fake *strictJCalEnumerationFake) {
			fake.components["VTODO"] = false
			fake.components["VJOURNAL"] = false
			fake.components["VFREEBUSY"] = false
		}, want: harness.StatusSkip, wantDetail: "no jCal enumeration fixtures supported", mkcal: 3, gets: 3, propfinds: 3, deletes: 3, total: 12},
		{name: "text calendar not advertised", setup: func(fake *strictJCalEnumerationFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0", mkcal: 3, gets: 3, propfinds: 6, deletes: 3, total: 15},
		{name: "jCal not advertised", setup: func(fake *strictJCalEnumerationFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0", mkcal: 3, gets: 3, propfinds: 6, deletes: 3, total: 15},
		{name: "registration gate", setup: func(fake *strictJCalEnumerationFake) {
			fake.supportsJCal = false
		}, want: harness.StatusSkip, wantDetail: "not advertised"},
		{name: "mandatory source rejected", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "vtodo-status-needs-action"
		}, want: harness.StatusFail, wantDetail: "source PUT", mkcal: 1, puts: 1, gets: 2, propfinds: 2, deletes: 2, total: 8},
		{name: "GET status", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "get-status"
			fake.faultFixture = "vtodo-status-needs-action"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", mkcal: 1, puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "malformed JSON", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "malformed"
			fake.faultFixture = "vtodo-status-needs-action"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", mkcal: 1, puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "enum mutation", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "enum-mutation"
			fake.faultFixture = "vtodo-attendee-common"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 1, puts: 5, gets: 15, propfinds: 2, deletes: 6, total: 29},
		{name: "status mutation", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "status-mutation"
			fake.faultFixture = "vjournal-status-draft"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 2, puts: 6, gets: 19, propfinds: 4, deletes: 8, total: 39},
		{name: "FBTYPE mutation", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "fbtype-mutation"
			fake.faultFixture = "vfreebusy-free"
		}, want: harness.StatusFail, wantDetail: "differs from the source", mkcal: 3, puts: 8, gets: 26, propfinds: 6, deletes: 11, total: 54},
		{name: "source mutation", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "vtodo-status-needs-action"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", mkcal: 1, puts: 1, gets: 4, propfinds: 2, deletes: 2, total: 10},
		{name: "VALUE leak", setup: func(fake *strictJCalEnumerationFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "vtodo-status-needs-action"
		}, want: harness.StatusFail, wantDetail: "VALUE", mkcal: 1, puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalEnumerationFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal enumeration result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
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
			if profile.name == "compliant" {
				for path, body := range fake.calendarBodies {
					component := strictJCalEnumerationFakeComponent(path)
					if !strings.Contains(string(body), `name="`+component+`"`) {
						t.Errorf("MKCALENDAR %s body = %s", component, body)
					}
				}
			}
		})
	}
}
