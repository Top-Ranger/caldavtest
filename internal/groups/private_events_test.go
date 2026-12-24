package groups

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateEventsCounters struct {
	total       int
	options     int
	mkcalendars int
	puts        int
	gets        int
	propfinds   int
	deletes     int
}

type strictPrivateEventsFake struct {
	mu               sync.Mutex
	fault            string
	calendars        map[string]bool
	objects          map[string][]byte
	counters         strictPrivateEventsCounters
	optionPaths      []string
	accessValues     []string
	refusedMutations int
}

func newStrictPrivateEventsFake(fault string) *strictPrivateEventsFake {
	return &strictPrivateEventsFake{fault: fault, calendars: map[string]bool{}, objects: map[string][]byte{}}
}

func strictPrivateEventsResponse(href string, calendar bool) string {
	resourcetype := "<D:resourcetype/>"
	if calendar {
		resourcetype = "<D:resourcetype><D:collection/><C:calendar/></D:resourcetype>"
	}
	return "<D:response><D:href>" + xmlEsc(href) + "</D:href><D:propstat><D:prop>" + resourcetype + "</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>"
}

func strictPrivateEventsMultistatus(responses ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + strings.Join(responses, "") + `</D:multistatus>`)
}

func strictPrivateEventsFiltered(body []byte) []byte {
	lines := []string{}
	alarm := false
	for _, line := range ical.Unfold(string(body)) {
		if line == "BEGIN:VALARM" {
			alarm = true
			continue
		}
		if alarm {
			if line == "END:VALARM" {
				alarm = false
			}
			continue
		}
		if strings.HasPrefix(line, "DESCRIPTION:") || strings.HasPrefix(line, "X-OWNER-MARKER:") || strings.HasPrefix(line, "X-ALARM-MARKER:") || strings.HasPrefix(line, "X-OVERRIDE-MARKER:") {
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsReordered(body []byte) []byte {
	text := string(body)
	version := "VERSION:2.0\r\n"
	prodid := "PRODID:-//caldavtest//strict private events//EN\r\n"
	text = strings.Replace(text, version+prodid, prodid+version, 1)
	firstStart := strings.Index(text, "BEGIN:VEVENT")
	firstEnd := strings.Index(text[firstStart:], "END:VEVENT")
	if firstStart < 0 || firstEnd < 0 {
		return body
	}
	firstEnd += firstStart + len("END:VEVENT")
	secondStart := strings.Index(text[firstEnd:], "BEGIN:VEVENT")
	if secondStart < 0 {
		return body
	}
	secondStart += firstEnd
	secondEnd := strings.Index(text[secondStart:], "END:VEVENT")
	if secondEnd < 0 {
		return body
	}
	secondEnd += secondStart + len("END:VEVENT")
	first := text[firstStart:firstEnd]
	second := text[secondStart:secondEnd]
	text = text[:firstStart] + second + "\r\n" + first + text[secondEnd:]
	lines := ical.Unfold(text)
	for index, line := range lines {
		lines[index] = ical.Fold(line)
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictPrivateEventsMisplacedAccess(body []byte) []byte {
	lines := ical.Unfold(string(body))
	access := ""
	kept := []string{}
	for _, line := range lines {
		if strings.HasPrefix(line, "X-CALENDARSERVER-ACCESS") {
			access = line
			continue
		}
		if line != "" {
			kept = append(kept, line)
		}
	}
	result := []string{}
	inserted := false
	for _, line := range kept {
		result = append(result, line)
		if line == "BEGIN:VEVENT" && !inserted {
			result = append(result, access)
			inserted = true
		}
	}
	return []byte(strings.Join(result, "\r\n") + "\r\n")
}

func strictPrivateEventsDuplicateAccess(body []byte) []byte {
	lines := ical.Unfold(string(body))
	result := []string{}
	for _, line := range lines {
		if line == "" {
			continue
		}
		result = append(result, line)
		if strings.HasPrefix(line, "X-CALENDARSERVER-ACCESS") {
			result = append(result, line)
		}
	}
	return []byte(strings.Join(result, "\r\n") + "\r\n")
}

func strictPrivateEventsMisplacedAlarm(body []byte) []byte {
	text := string(body)
	start := strings.Index(text, "BEGIN:VALARM")
	end := strings.Index(text[start:], "END:VALARM")
	if start < 0 || end < 0 {
		return body
	}
	end += start + len("END:VALARM")
	alarm := text[start:end]
	text = text[:start] + text[end:]
	text = strings.Replace(text, "\r\n\r\n", "\r\n", -1)
	firstEvent := strings.Index(text, "BEGIN:VEVENT")
	secondEvent := strings.Index(text[firstEvent+1:], "BEGIN:VEVENT")
	if firstEvent < 0 || secondEvent < 0 {
		return body
	}
	secondEvent += firstEvent + 1
	secondEnd := strings.Index(text[secondEvent:], "END:VEVENT")
	if secondEnd < 0 {
		return body
	}
	secondEnd += secondEvent
	text = text[:secondEnd] + alarm + "\r\n" + text[secondEnd:]
	return []byte(text)
}

func (f *strictPrivateEventsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	path := r.URL.Path
	switch r.Method {
	case http.MethodOptions:
		f.counters.options++
		f.optionPaths = append(f.optionPaths, path)
		status := http.StatusOK
		if f.fault == "private-options-status" && path == "/calendars/alice/" {
			status = http.StatusInternalServerError
		}
		token := "calendarserver-private-events"
		if f.fault == "private-case-token" {
			token = "CalendarServer-Private-Events"
		}
		omit := f.fault == "private-missing-home-token" && path == "/calendars/alice/" ||
			f.fault == "private-missing-collection-token" && f.calendars[path] ||
			f.fault == "private-missing-object-token" && strings.HasSuffix(path, ".ics")
		if f.fault == "private-repeated-dav" && !omit {
			w.Header().Set("DAV", "1, 2, calendar-access")
			w.Header().Add("DAV", token)
		} else if omit {
			w.Header().Set("DAV", "1, 2, calendar-access")
		} else {
			w.Header().Set("DAV", "1, 2, calendar-access, "+token)
		}
		w.WriteHeader(status)
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "private-calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.calendars[path] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		f.counters.puts++
		if !strings.HasSuffix(path, ".ics") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		for _, line := range ical.Unfold(string(body)) {
			if strings.HasPrefix(line, "X-CALENDARSERVER-ACCESS") {
				_, _, value, _ := strictPrivateEventsProperty(line)
				f.accessValues = append(f.accessValues, value)
			}
		}
		if f.fault == "private-put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		stored := body
		switch f.fault {
		case "private-misplaced-access":
			stored = strictPrivateEventsMisplacedAccess(body)
		case "private-duplicate-access":
			stored = strictPrivateEventsDuplicateAccess(body)
		case "private-misplaced-alarm":
			stored = strictPrivateEventsMisplacedAlarm(body)
		}
		f.objects[path] = stored
		if f.fault == "private-put-mutation" {
			f.refusedMutations++
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		f.counters.gets++
		stored, ok := f.objects[path]
		if ok {
			if f.fault == "private-get-status" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if f.fault == "private-filtered-get" {
				stored = strictPrivateEventsFiltered(stored)
			}
			if f.fault == "private-reordered-get" {
				stored = strictPrivateEventsReordered(stored)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(stored)
			return
		}
		if f.calendars[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "PROPFIND":
		f.counters.propfinds++
		if r.Header.Get("Depth") == "1" && f.calendars[path] {
			responses := []string{strictPrivateEventsResponse(path, true)}
			paths := []string{}
			prefix := strings.TrimSuffix(path, "/") + "/"
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, prefix) {
					paths = append(paths, candidate)
				}
			}
			sort.Strings(paths)
			if f.fault == "private-membership-omitted" && len(paths) > 0 {
				paths = paths[1:]
			}
			for _, candidate := range paths {
				responses = append(responses, strictPrivateEventsResponse(candidate, false))
			}
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(strictPrivateEventsMultistatus(responses...))
			return
		}
		if _, ok := f.objects[path]; ok {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(strictPrivateEventsMultistatus(strictPrivateEventsResponse(path, false)))
			return
		}
		if f.calendars[path] {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(strictPrivateEventsMultistatus(strictPrivateEventsResponse(path, true)))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case http.MethodDelete:
		f.counters.deletes++
		if strings.HasSuffix(path, ".ics") {
			_, ok := f.objects[path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if f.fault != "private-cleanup-hidden-residual" {
				delete(f.objects, path)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.calendars[path] {
			if f.fault == "private-cleanup-refused" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			delete(f.calendars, path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrivateEventsFake) snapshot() (strictPrivateEventsCounters, []string, []string, int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counters, append([]string(nil), f.optionPaths...), append([]string(nil), f.accessValues...), f.refusedMutations, len(f.calendars), len(f.objects)
}

func (f *strictPrivateEventsFake) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calendars = map[string]bool{}
	f.objects = map[string][]byte{}
}

func runStrictPrivateEventsCase(t *testing.T, fake *strictPrivateEventsFake, advertised bool) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]bool{"calendar-access": true}
	if advertised {
		tokens["calendarserver-private-events"] = true
	}
	features := &discovery.Features{DAVTokens: tokens, HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: "/principals/alice/"}
	runner := harness.New(harness.Options{Client: cl, Features: features, Seed: 101, FixturePrefixes: []string{"/calendars/alice/"}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.1-private-events-owner-access"}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictPrivateEventsCheckResult(t *testing.T, result harness.Result, fake *strictPrivateEventsFake, status harness.Status, detail string, want strictPrivateEventsCounters) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %s, want %s; detail = %s", result.Status, status, result.Detail)
	}
	if detail != "" && !strings.Contains(result.Detail, detail) {
		t.Errorf("detail = %q, want substring %q", result.Detail, detail)
	}
	got, _, _, _, calendars, objects := fake.snapshot()
	if got != want {
		t.Errorf("counters = %+v, want %+v", got, want)
	}
	if status != harness.StatusError && (calendars != 0 || objects != 0) {
		t.Errorf("residual fixtures = %d calendars and %d objects", calendars, objects)
	}
}

func TestStrictPrivateEventsCanonicalHierarchy(t *testing.T) {
	original := strictPrivateEventsDocument("private-events@example.invalid", "PRIVATE")
	reordered := strictPrivateEventsReordered(original)
	want, err := strictPrivateEventsCanonical(original)
	if err != nil {
		t.Fatal(err)
	}
	got, err := strictPrivateEventsCanonical(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("reordered and folded document changed canonical hierarchy")
	}
	misplaced := strictPrivateEventsMisplacedAlarm(original)
	if !ical.EqualUnordered(original, misplaced) {
		t.Errorf("misplaced VALARM fixture does not preserve the flat line multiset")
	}
	misplacedCanonical, err := strictPrivateEventsCanonical(misplaced)
	if err != nil {
		t.Fatal(err)
	}
	if misplacedCanonical == want {
		t.Errorf("hierarchical canonicalization accepted a VALARM moved between VEVENTs")
	}
	if err := strictPrivateEventsCheckAccess(original, "PRIVATE"); err != nil {
		t.Errorf("valid access property: %v", err)
	}
	if err := strictPrivateEventsCheckAccess(strictPrivateEventsDuplicateAccess(original), "PRIVATE"); err == nil {
		t.Errorf("duplicate access property was accepted")
	}
	if err := strictPrivateEventsCheckAccess(strictPrivateEventsMisplacedAccess(original), "PRIVATE"); err == nil {
		t.Errorf("misplaced access property was accepted")
	}
}

func TestStrictPrivateEventsCompliant(t *testing.T) {
	want := strictPrivateEventsCounters{total: 30, options: 6, mkcalendars: 1, puts: 4, gets: 13, propfinds: 1, deletes: 5}
	for _, test := range []struct {
		name  string
		fault string
	}{
		{name: "default"},
		{name: "repeated DAV headers", fault: "private-repeated-dav"},
		{name: "case insensitive token", fault: "private-case-token"},
		{name: "reordered and folded owner data", fault: "private-reordered-get"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsFake(test.fault)
			result := runStrictPrivateEventsCase(t, fake, true)
			strictPrivateEventsCheckResult(t, result, fake, harness.StatusPass, "four full owner round-trips", want)
			if !strings.Contains(result.Detail, "draft-desruisseaux-caldav-sched-08") {
				t.Errorf("detail omitted the frozen scheduling profile: %s", result.Detail)
			}
			_, paths, values, mutations, _, _ := fake.snapshot()
			if !reflect.DeepEqual(values, []string{"PUBLIC", "PRIVATE", "CONFIDENTIAL", "RESTRICTED"}) {
				t.Errorf("access values = %v", values)
			}
			if len(paths) != 6 || paths[0] != "/calendars/alice/" || !strings.Contains(paths[1], "strict-private-events-owner") {
				t.Errorf("OPTIONS paths = %v", paths)
			} else {
				for index, access := range []string{"public", "private", "confidential", "restricted"} {
					if !strings.HasSuffix(paths[index+2], "/"+access+".ics") {
						t.Errorf("OPTIONS path %d = %q, want %s object", index+2, paths[index+2], access)
					}
				}
			}
			if mutations != 0 {
				t.Errorf("refused mutations = %d", mutations)
			}
		})
	}
}

func TestStrictPrivateEventsSkip(t *testing.T) {
	for _, test := range []struct {
		name       string
		fault      string
		advertised bool
		detail     string
		want       strictPrivateEventsCounters
	}{
		{name: "token not advertised", advertised: false, detail: "not advertised"},
		{name: "calendar fixture refused", fault: "private-calendar-refused", advertised: true, detail: "server refuses fixture", want: strictPrivateEventsCounters{total: 2, options: 1, mkcalendars: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsFake(test.fault)
			result := runStrictPrivateEventsCase(t, fake, test.advertised)
			strictPrivateEventsCheckResult(t, result, fake, harness.StatusSkip, test.detail, test.want)
		})
	}
}

func TestStrictPrivateEventsFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
		want   strictPrivateEventsCounters
	}{
		{name: "OPTIONS status", fault: "private-options-status", detail: "calendar home OPTIONS returned HTTP 500", want: strictPrivateEventsCounters{total: 1, options: 1}},
		{name: "home token missing", fault: "private-missing-home-token", detail: "calendar home OPTIONS omitted DAV token", want: strictPrivateEventsCounters{total: 1, options: 1}},
		{name: "collection token missing", fault: "private-missing-collection-token", detail: "owned collection OPTIONS omitted DAV token", want: strictPrivateEventsCounters{total: 5, options: 2, mkcalendars: 1, gets: 1, deletes: 1}},
		{name: "object token missing", fault: "private-missing-object-token", detail: "PUBLIC object OPTIONS omitted DAV token", want: strictPrivateEventsCounters{total: 10, options: 3, mkcalendars: 1, puts: 1, gets: 3, deletes: 2}},
		{name: "owner PUT refused", fault: "private-put-refused", detail: "PUBLIC owner PUT returned HTTP 403", want: strictPrivateEventsCounters{total: 9, options: 2, mkcalendars: 1, puts: 1, gets: 3, deletes: 2}},
		{name: "refused PUT mutates", fault: "private-put-mutation", detail: "PUBLIC owner PUT returned HTTP 403", want: strictPrivateEventsCounters{total: 9, options: 2, mkcalendars: 1, puts: 1, gets: 3, deletes: 2}},
		{name: "owner GET status", fault: "private-get-status", detail: "PUBLIC owner GET returned HTTP 500", want: strictPrivateEventsCounters{total: 11, options: 3, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "owner GET filtered", fault: "private-filtered-get", detail: "PUBLIC owner GET changed hierarchical iCalendar data", want: strictPrivateEventsCounters{total: 11, options: 3, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "access property misplaced", fault: "private-misplaced-access", detail: "top-level X-CALENDARSERVER-ACCESS count = 0", want: strictPrivateEventsCounters{total: 11, options: 3, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "access property duplicated", fault: "private-duplicate-access", detail: "top-level X-CALENDARSERVER-ACCESS count = 2", want: strictPrivateEventsCounters{total: 11, options: 3, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "VALARM moved between events", fault: "private-misplaced-alarm", detail: "PUBLIC owner GET changed hierarchical iCalendar data", want: strictPrivateEventsCounters{total: 11, options: 3, mkcalendars: 1, puts: 1, gets: 4, deletes: 2}},
		{name: "collection membership omitted", fault: "private-membership-omitted", detail: "collection membership", want: strictPrivateEventsCounters{total: 30, options: 6, mkcalendars: 1, puts: 4, gets: 13, propfinds: 1, deletes: 5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsFake(test.fault)
			result := runStrictPrivateEventsCase(t, fake, true)
			strictPrivateEventsCheckResult(t, result, fake, harness.StatusFail, test.detail, test.want)
			_, _, _, mutations, _, _ := fake.snapshot()
			wantMutations := 0
			if test.fault == "private-put-mutation" {
				wantMutations = 1
			}
			if mutations != wantMutations {
				t.Errorf("refused mutations = %d, want %d", mutations, wantMutations)
			}
		})
	}
}

func TestStrictPrivateEventsCleanupFailures(t *testing.T) {
	for _, test := range []struct {
		name           string
		fault          string
		want           strictPrivateEventsCounters
		wantCalendars  int
		wantObjects    int
		wantDetailPart string
	}{
		{name: "calendar DELETE refused", fault: "private-cleanup-refused", want: strictPrivateEventsCounters{total: 29, options: 6, mkcalendars: 1, puts: 4, gets: 12, propfinds: 1, deletes: 5}, wantCalendars: 1, wantDetailPart: "status 403"},
		{name: "DELETE hides residual object", fault: "private-cleanup-hidden-residual", want: strictPrivateEventsCounters{total: 34, options: 6, mkcalendars: 1, puts: 4, gets: 13, propfinds: 5, deletes: 5}, wantObjects: 4, wantDetailPart: "cleanup verify"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrivateEventsFake(test.fault)
			result := runStrictPrivateEventsCase(t, fake, true)
			if result.Status != harness.StatusError {
				t.Errorf("status = %s, want ERROR; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "teardown") || !strings.Contains(result.Detail, test.wantDetailPart) {
				t.Errorf("detail = %q, want teardown and %q", result.Detail, test.wantDetailPart)
			}
			got, _, _, _, calendars, objects := fake.snapshot()
			if got != test.want {
				t.Errorf("counters = %+v, want %+v", got, test.want)
			}
			if calendars != test.wantCalendars || objects != test.wantObjects {
				t.Errorf("residual fixtures = %d calendars and %d objects, want %d and %d", calendars, objects, test.wantCalendars, test.wantObjects)
			}
			fake.reset()
		})
	}
}

func TestStrictPrivateEventsRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerPrivateEvents(runner)
	results := runner.RunSelected(context.Background(), []string{"19j.1-private-events-owner-access"}).Snapshot()
	if len(results) != 1 || results[0].Status != harness.StatusSkip {
		t.Fatalf("registration results = %+v", results)
	}
	if results[0].Case.Kind != harness.Positive {
		t.Errorf("case kind = %v, want positive", results[0].Case.Kind)
	}
}
