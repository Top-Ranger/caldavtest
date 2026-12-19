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
)

type strictSchedulingFakeProperty struct {
	Hrefs []string `xml:"href"`
}

type strictSchedulingFakeInstruction struct {
	Prop struct {
		Default *strictSchedulingFakeProperty `xml:"schedule-default-calendar-URL"`
	} `xml:"prop"`
}

type strictSchedulingFakePatch struct {
	Set    *strictSchedulingFakeInstruction `xml:"set"`
	Remove *strictSchedulingFakeInstruction `xml:"remove"`
}

type strictSchedulingFake struct {
	mu                    sync.Mutex
	mutable               bool
	state                 strictDefaultCalendarState
	calendars             map[string]bool
	objects               map[string][]byte
	patches               int
	defaultDeleteRefusals int
	acceptInvalid         bool
}

func newStrictSchedulingFake() *strictSchedulingFake {
	return &strictSchedulingFake{
		mutable:   true,
		state:     strictDefaultCalendarState{Present: true, Href: "https://example.test/calendars/original/"},
		calendars: map[string]bool{"/calendars/original": true},
		objects:   map[string][]byte{},
	}
}

func (f *strictSchedulingFake) writeDefaultProperty(w http.ResponseWriter, code int, precondition strictDefaultCalendarPrecondition) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := fmt.Sprintf("HTTP/1.1 %d Status", code)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> /inbox/ </D:href><D:propstat><D:prop><C:schedule-default-calendar-URL/></D:prop><D:status>%s</D:status>`, status)
	if precondition.local != "" {
		if precondition.space == caldavNamespace {
			_, _ = fmt.Fprintf(w, `<D:error><C:%s/></D:error>`, precondition.local)
		} else {
			_, _ = fmt.Fprintf(w, `<D:error><D:%s/></D:error>`, precondition.local)
		}
	}
	_, _ = fmt.Fprint(w, `</D:propstat></D:response></D:multistatus>`)
}

func (f *strictSchedulingFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		payload, _ := io.ReadAll(r.Body)
		_, exists := f.objects[path]
		f.objects[path] = payload
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "PROPFIND":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if path == "/inbox" {
			code := 404
			if f.state.Present {
				code = 200
			}
			w.WriteHeader(207)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> /inbox/ </D:href><D:propstat><D:prop><C:schedule-default-calendar-URL>`)
			if f.state.Present && f.state.Href != "" {
				_, _ = fmt.Fprintf(w, `<D:href> %s </D:href>`, f.state.Href)
			}
			_, _ = fmt.Fprintf(w, `</C:schedule-default-calendar-URL></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
			return
		}
		if !f.calendars[path] && f.objects[path] == nil {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href><D:propstat><D:prop><D:resourcetype>`, path)
		if f.calendars[path] {
			_, _ = fmt.Fprint(w, `<D:collection/><C:calendar/>`)
		}
		_, _ = fmt.Fprint(w, `</D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "PROPPATCH":
		f.patches++
		payload, _ := io.ReadAll(r.Body)
		var patch strictSchedulingFakePatch
		if err := xml.Unmarshal(payload, &patch); err != nil {
			w.WriteHeader(400)
			return
		}
		if !f.mutable {
			f.writeDefaultProperty(w, 403, strictDefaultCalendarProtected)
			return
		}
		if patch.Remove != nil {
			f.state = strictDefaultCalendarState{}
			f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
			return
		}
		if patch.Set == nil || patch.Set.Prop.Default == nil {
			w.WriteHeader(400)
			return
		}
		hrefs := patch.Set.Prop.Default.Hrefs
		if len(hrefs) == 0 {
			f.state = strictDefaultCalendarState{Present: true}
			f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
			return
		}
		href := strings.TrimSpace(hrefs[0])
		if len(hrefs) != 1 || !f.calendars[strictDefaultCalendarHref(href)] && !f.acceptInvalid {
			f.writeDefaultProperty(w, 403, strictDefaultCalendarValidURL)
			return
		}
		f.state = strictDefaultCalendarState{Present: true, Href: href}
		f.writeDefaultProperty(w, 200, strictDefaultCalendarPrecondition{})
	case "DELETE":
		if f.calendars[path] && f.state.Present && strictDefaultCalendarHref(f.state.Href) == strictDefaultCalendarHref(path) {
			f.defaultDeleteRefusals++
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(403)
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:default-calendar-needed/></D:error>`)
			return
		}
		delete(f.calendars, path)
		delete(f.objects, path)
		prefix := path + "/"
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
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictSchedulingFakeCase(t *testing.T, id string, setups ...func(*strictSchedulingFake)) (*strictSchedulingFake, []harness.Result) {
	t.Helper()
	fake := newStrictSchedulingFake()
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
		DAVTokens:             map[string]bool{"calendar-access": true},
		HasCalendar:           true,
		CalendarHome:          "/calendars/",
		CalendarHomeSet:       []string{"/calendars/"},
		ScheduleInboxURL:      "/inbox/",
		ScheduleOutboxURL:     "/outbox/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/inbox/"},
	})
	registerStrictScheduling(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictDefaultCalendarInvalidAndDeleteEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		setup        func(*strictSchedulingFake)
		wantPatches  int
		wantRefusals int
		wantState    strictDefaultCalendarState
		wantNote     string
	}{
		{
			name:         "mutable",
			wantPatches:  5,
			wantRefusals: 1,
			wantState:    strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "protected with default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
			},
			wantPatches:  4,
			wantRefusals: 1,
			wantState:    strictDefaultCalendarState{Present: true, Href: "/calendars/original/"},
		},
		{
			name: "protected without default",
			setup: func(fake *strictSchedulingFake) {
				fake.mutable = false
				fake.state = strictDefaultCalendarState{}
			},
			wantPatches: 4,
			wantState:   strictDefaultCalendarState{},
			wantNote:    "DELETE variant skipped",
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictSchedulingFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictSchedulingFakeCase(t, "19d.17-default-calendar-invalid-and-delete", setups...)
			if len(items) != 1 || items[0].Status != harness.StatusPass || probe.wantNote != "" && !strings.Contains(items[0].Detail, probe.wantNote) {
				t.Fatalf("default calendar result = %+v", items)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.patches != probe.wantPatches || fake.defaultDeleteRefusals != probe.wantRefusals || !strictDefaultCalendarSameState(fake.state, probe.wantState) {
				t.Fatalf("patches=%d refusals=%d state=%+v; want %d, %d, %+v", fake.patches, fake.defaultDeleteRefusals, fake.state, probe.wantPatches, probe.wantRefusals, probe.wantState)
			}
			for path := range fake.calendars {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("calendar fixture leaked: %s", path)
				}
			}
			for path := range fake.objects {
				if strings.Contains(path, "caldavtest-run-") {
					t.Errorf("object fixture leaked: %s", path)
				}
			}
		})
	}
}

func TestStrictDefaultCalendarRejectsAcceptedInvalidTarget(t *testing.T) {
	fake, items := runStrictSchedulingFakeCase(t, "19d.17-default-calendar-invalid-and-delete", func(fake *strictSchedulingFake) {
		fake.acceptInvalid = true
	})
	if len(items) != 1 || items[0].Status != harness.StatusFail || !strings.Contains(items[0].Detail, "was accepted") {
		t.Fatalf("accepted invalid target result = %+v", items)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.patches != 8 || fake.defaultDeleteRefusals != 1 || !strictDefaultCalendarSameState(fake.state, strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}) {
		t.Fatalf("patches=%d refusals=%d state=%+v; want rollback with 8 patches, one refusal, and the original state", fake.patches, fake.defaultDeleteRefusals, fake.state)
	}
}
