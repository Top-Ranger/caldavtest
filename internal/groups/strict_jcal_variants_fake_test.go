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

type strictJCalVariantFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalVariantFake struct {
	mu                sync.Mutex
	calendars         map[string]bool
	calendarBody      []byte
	objects           map[string]strictJCalVariantFakeObject
	componentsPresent bool
	components        map[string]bool
	textAdvertised    bool
	jcalAdvertised    bool
	supportsJCal      bool
	normalize         bool
	fault             string
	faultFixture      string
	procedureMode     string
	mkcalendars       int
	puts              int
	gets              int
	propfinds         int
	deletes           int
}

func newStrictJCalVariantFake() *strictJCalVariantFake {
	return &strictJCalVariantFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalVariantFakeObject{},
		componentsPresent: true, components: map[string]bool{"VEVENT": true},
		textAdvertised: true, jcalAdvertised: true, supportsJCal: true,
	}
}

func strictJCalVariantWriteError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func (f *strictJCalVariantFake) writeSupportedCalendarComponents(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := 404
	if f.componentsPresent {
		status = 200
	}
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if f.componentsPresent {
		for _, name := range []string{"VEVENT", "VTODO"} {
			if f.components[name] {
				_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, name)
			}
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, status)
}

func (f *strictJCalVariantFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalVariantFakeMutate(body []byte, fault string) []byte {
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
		strictJCalPropertyReferenceProperty(main, "attendee")[1].(map[string]any)["cutype"] = "INDIVIDUAL"
	case "scalar-mutation":
		strictJCalPropertyReferenceProperty(main, "x-caldavtest-boolean")[3] = true
	case "action-mutation":
		strictJCalPropertyReferenceProperty(main, "action")[3] = "DISPLAY"
	case "offset-mutation":
		strictJCalPropertyReferenceProperty(main, "x-caldavtest-offset")[3] = "+05:30:15"
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "dtstart")[1].(map[string]any)["value"] = "DATE-TIME"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalVariantFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		object := strictJCalVariantFakeObject{body: append([]byte(nil), body...), uid: strictJCalPropertyReferenceUID(body), fixture: name}
		if name == "procedure-alarm" && f.procedureMode != "" {
			switch f.procedureMode {
			case "reject":
				strictJCalVariantWriteError(w, 403, "valid-calendar-data")
			case "reject-409":
				strictJCalVariantWriteError(w, 409, "valid-calendar-data")
			case "wrong-status":
				strictJCalVariantWriteError(w, 400, "valid-calendar-data")
			case "wrong-precondition":
				strictJCalVariantWriteError(w, 403, "valid-calendar-object-resource")
			case "stored-rejection":
				f.objects[path] = object
				strictJCalVariantWriteError(w, 403, "valid-calendar-data")
			default:
				strictJCalVariantWriteError(w, 500, "valid-calendar-data")
			}
			return
		}
		if f.fault == "reject-source" && name == f.faultFixture {
			strictJCalVariantWriteError(w, 403, "valid-calendar-data")
			return
		}
		f.objects[path] = object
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
			payload := strictJCalVariantReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalVariantFakeMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalPropertyReferenceNormalize(payload)
			}
			contentType := strictJCalStructuredMediaType
			if f.fault == "get-media" && object.fixture == f.faultFixture {
				contentType = "text/calendar"
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(200)
			_, _ = w.Write(payload)
			return
		}
		if f.fault == "source-status" && object.fixture == f.faultFixture {
			w.WriteHeader(400)
			return
		}
		body := object.body
		if f.normalize {
			body = strictJCalPropertyReferenceNormalizePlain(body, object.fixture)
		}
		if f.fault == "source-mutation" && object.fixture == f.faultFixture {
			body = []byte(strings.Replace(string(body), "GROUP", "INDIVIDUAL", 1))
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		f.propfinds++
		body, _ := io.ReadAll(r.Body)
		if f.calendars[path] && strings.Contains(string(body), "supported-calendar-component-set") {
			f.writeSupportedCalendarComponents(w, path)
			return
		}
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

func runStrictJCalVariantFakeCase(t *testing.T, setup func(*strictJCalVariantFake)) (*strictJCalVariantFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalVariantFake()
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
	registerStrictJCalVariants(runner)
	runner.RunSelected(context.Background(), []string{"19e.19h-jcal-enumeration-variants"})
	return fake, results.Snapshot()
}

func TestStrictJCalVariantEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalVariantFake)
		want       harness.Status
		wantDetail string
		wantNote   string
		puts       int
		gets       int
		propfinds  int
		deletes    int
		total      int
	}{
		{name: "compliant PROCEDURE accepted", want: harness.StatusPass, wantNote: "PROCEDURE accepted", puts: 13, gets: 40, propfinds: 2, deletes: 14, total: 70},
		{name: "normalized", setup: func(fake *strictJCalVariantFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantNote: "PROCEDURE accepted", puts: 13, gets: 40, propfinds: 2, deletes: 14, total: 70},
		{name: "PROCEDURE rejected 403", setup: func(fake *strictJCalVariantFake) {
			fake.procedureMode = "reject"
		}, want: harness.StatusPass, wantNote: "PROCEDURE rejected", puts: 13, gets: 39, propfinds: 2, deletes: 14, total: 69},
		{name: "PROCEDURE rejected 409", setup: func(fake *strictJCalVariantFake) {
			fake.procedureMode = "reject-409"
		}, want: harness.StatusPass, wantNote: "PROCEDURE rejected", puts: 13, gets: 39, propfinds: 2, deletes: 14, total: 69},
		{name: "PROCEDURE wrong status", setup: func(fake *strictJCalVariantFake) {
			fake.procedureMode = "wrong-status"
		}, want: harness.StatusFail, wantDetail: "want 200/201/204 or exact 403/409", puts: 13, gets: 38, propfinds: 2, deletes: 14, total: 68},
		{name: "PROCEDURE wrong precondition", setup: func(fake *strictJCalVariantFake) {
			fake.procedureMode = "wrong-precondition"
		}, want: harness.StatusFail, wantDetail: "valid-calendar-data", puts: 13, gets: 38, propfinds: 2, deletes: 14, total: 68},
		{name: "PROCEDURE stored rejection", setup: func(fake *strictJCalVariantFake) {
			fake.procedureMode = "stored-rejection"
		}, want: harness.StatusFail, wantDetail: "rejected GET returned HTTP 200", puts: 13, gets: 39, propfinds: 2, deletes: 14, total: 69},
		{name: "mandatory source rejected", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "source PUT", puts: 1, gets: 2, propfinds: 2, deletes: 2, total: 8},
		{name: "GET status", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "get-status"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "GET media", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "get-media"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "media type", puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "malformed JSON", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "malformed"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "enum mutation", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "enum-mutation"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "differs from the source", puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "scalar mutation", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "scalar-mutation"
			fake.faultFixture = "scalar-boundaries"
		}, want: harness.StatusFail, wantDetail: "differs from the source", puts: 11, gets: 33, propfinds: 2, deletes: 12, total: 59},
		{name: "action mutation", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "action-mutation"
			fake.faultFixture = "action-x-name"
		}, want: harness.StatusFail, wantDetail: "differs from the source", puts: 9, gets: 27, propfinds: 2, deletes: 10, total: 49},
		{name: "offset mutation", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "offset-mutation"
			fake.faultFixture = "utc-offset-seconds"
		}, want: harness.StatusFail, wantDetail: "differs from the source", puts: 12, gets: 36, propfinds: 2, deletes: 13, total: 64},
		{name: "VALUE leak", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "VALUE", puts: 1, gets: 3, propfinds: 2, deletes: 2, total: 9},
		{name: "source mutation", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", puts: 1, gets: 4, propfinds: 2, deletes: 2, total: 10},
		{name: "source GET status", setup: func(fake *strictJCalVariantFake) {
			fake.fault = "source-status"
			fake.faultFixture = "attendee-group"
		}, want: harness.StatusFail, wantDetail: "source preservation", puts: 1, gets: 4, propfinds: 2, deletes: 2, total: 10},
		{name: "text calendar not advertised", setup: func(fake *strictJCalVariantFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0", gets: 1, propfinds: 2, deletes: 1, total: 5},
		{name: "jCal not advertised", setup: func(fake *strictJCalVariantFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0", gets: 1, propfinds: 2, deletes: 1, total: 5},
		{name: "VEVENT not advertised", setup: func(fake *strictJCalVariantFake) {
			fake.components["VEVENT"] = false
			fake.components["VTODO"] = true
		}, want: harness.StatusSkip, wantDetail: "VEVENT", gets: 1, propfinds: 1, deletes: 1, total: 4},
		{name: "registration gate", setup: func(fake *strictJCalVariantFake) {
			fake.supportsJCal = false
		}, want: harness.StatusSkip, wantDetail: "not advertised"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalVariantFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) || profile.wantNote != "" && !strings.Contains(items[0].Detail, profile.wantNote) {
				t.Errorf("jCal variant result = %+v, want %s containing %q and note %q", items, profile.want, profile.wantDetail, profile.wantNote)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.puts || fake.gets != profile.gets || fake.propfinds != profile.propfinds || fake.deletes != profile.deletes {
				t.Errorf("PUT/GET/PROPFIND/DELETE = %d/%d/%d/%d, want %d/%d/%d/%d", fake.puts, fake.gets, fake.propfinds, fake.deletes, profile.puts, profile.gets, profile.propfinds, profile.deletes)
			}
			total := fake.mkcalendars + fake.puts + fake.gets + fake.propfinds + fake.deletes
			if total != profile.total {
				t.Errorf("total requests = %d, want %d (MKCALENDAR %d)", total, profile.total, fake.mkcalendars)
			}
			for path := range fake.calendars {
				t.Errorf("calendar fixture leaked: %s", path)
			}
			for path := range fake.objects {
				t.Errorf("object fixture leaked: %s", path)
			}
		})
	}
}
