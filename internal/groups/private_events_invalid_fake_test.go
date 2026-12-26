package groups

import (
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type strictPrivateEventsInvalidCounters struct {
	total       int
	mkcalendars int
	puts        int
	gets        int
	propfinds   int
	deletes     int
}

type strictPrivateEventsInvalidFake struct {
	mu             sync.Mutex
	fault          string
	calendar       string
	baselinePath   string
	baselineStored bool
	calendars      map[string]bool
	objects        map[string][]byte
	counters       strictPrivateEventsInvalidCounters
}

func newStrictPrivateEventsInvalidFake(fault string) *strictPrivateEventsInvalidFake {
	return &strictPrivateEventsInvalidFake{
		fault:     fault,
		calendars: map[string]bool{"/calendars/alice/unrelated/": true},
		objects:   map[string][]byte{"/calendars/alice/unrelated/keep.ics": []byte("baseline")},
	}
}

func strictPrivateEventsInvalidError(space, local string, alternate bool) []byte {
	if alternate {
		return []byte(`<E:error xmlns:E="DAV:" xmlns:P="` + space + `"><P:` + local + `/></E:error>`)
	}
	return []byte(`<D:error xmlns:D="DAV:" xmlns:P="` + space + `"><P:` + local + `/></D:error>`)
}

func (f *strictPrivateEventsInvalidFake) dynamic(path string) bool {
	return f.calendar != "" && (path == f.calendar || strings.HasPrefix(path, f.calendar+"/"))
}

func (f *strictPrivateEventsInvalidFake) writeMultistatus(w http.ResponseWriter, responses ...string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write(strictPrivateEventsMultistatus(responses...))
}

func (f *strictPrivateEventsInvalidFake) probe(name string) strictPrivateEventsInvalidProbe {
	for _, probe := range strictPrivateEventsInvalidProbes() {
		if probe.name == name {
			return probe
		}
	}
	return strictPrivateEventsInvalidProbe{name: name, space: caldavNamespace, local: "valid-calendar-data"}
}

func (f *strictPrivateEventsInvalidFake) servePut(w http.ResponseWriter, path string, body []byte) {
	f.counters.puts++
	if !f.dynamic(path) || !strings.HasSuffix(path, ".ics") {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if path == f.baselinePath && !f.baselineStored {
		if f.fault == "invalid-baseline-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		stored := body
		if f.fault == "invalid-baseline-filtered" {
			stored = strictPrivateEventsFiltered(body)
		}
		f.objects[path] = stored
		f.baselineStored = true
		w.WriteHeader(http.StatusCreated)
		return
	}
	name, err := strictPrivateEventsProbeName(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(strictPrivateEventsInvalidError(caldavNamespace, "valid-calendar-data", false))
		return
	}
	probe := f.probe(name)
	mode := "create"
	if path == f.baselinePath {
		mode = "overwrite"
	}
	if f.fault == "invalid-accept-"+mode {
		f.objects[path] = body
		if mode == "create" {
			w.WriteHeader(http.StatusCreated)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		return
	}
	if f.fault == "invalid-mutate-"+mode {
		f.objects[path] = body
	}
	space := probe.space
	local := probe.local
	if f.fault == "invalid-wrong-duplicate-precondition" && name == "duplicate-same" {
		space = calendarserverNS
		local = "valid-access-restriction"
	}
	if f.fault == "invalid-wrong-unrecognized-precondition" && name == "unrecognized-token" {
		space = caldavNamespace
		local = "valid-calendar-data"
	}
	status := http.StatusForbidden
	if probe.space == calendarserverNS {
		status = http.StatusConflict
	}
	alternate := f.fault == "invalid-alternate"
	if alternate {
		status = http.StatusBadRequest
	}
	w.WriteHeader(status)
	switch f.fault {
	case "invalid-malformed-error":
		_, _ = w.Write([]byte(`<D:error`))
	case "invalid-wrong-root":
		_, _ = w.Write([]byte(`<D:not-error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:valid-calendar-data/></D:not-error>`))
	case "invalid-nested-precondition":
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:wrapper><C:valid-calendar-data/></D:wrapper></D:error>`))
	default:
		_, _ = w.Write(strictPrivateEventsInvalidError(space, local, alternate))
	}
}

func (f *strictPrivateEventsInvalidFake) serveGet(w http.ResponseWriter, path string) {
	f.counters.gets++
	if body, ok := f.objects[path]; ok {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	if f.calendars[path] {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsInvalidFake) servePropfind(w http.ResponseWriter, r *http.Request, path string) {
	f.counters.propfinds++
	if r.Header.Get("Depth") == "1" && path == f.calendar {
		responses := []string{strictPrivateEventsResponse(path, true)}
		paths := []string{}
		prefix := strings.TrimSuffix(path, "/") + "/"
		for candidate := range f.objects {
			if f.dynamic(candidate) && strings.HasPrefix(candidate, prefix) {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		if f.fault != "invalid-membership-omitted" {
			for _, candidate := range paths {
				responses = append(responses, strictPrivateEventsResponse(candidate, false))
			}
		}
		f.writeMultistatus(w, responses...)
		return
	}
	if f.objects[path] != nil {
		f.writeMultistatus(w, strictPrivateEventsResponse(path, false))
		return
	}
	if f.calendars[path] {
		f.writeMultistatus(w, strictPrivateEventsResponse(path, true))
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsInvalidFake) serveDelete(w http.ResponseWriter, path string) {
	f.counters.deletes++
	if strings.HasSuffix(path, ".ics") {
		if f.objects[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.fault != "invalid-cleanup-hidden-residual" || path != f.baselinePath {
			delete(f.objects, path)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if path == f.calendar && f.calendars[path] {
		if f.fault == "invalid-cleanup-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		delete(f.calendars, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *strictPrivateEventsInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	path := r.URL.Path
	switch r.Method {
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "invalid-calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendar = path
		f.baselinePath = path + "/access-baseline.ics"
		f.calendars[path] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		f.servePut(w, path, body)
	case http.MethodGet:
		f.serveGet(w, path)
	case "PROPFIND":
		f.servePropfind(w, r, path)
	case http.MethodDelete:
		f.serveDelete(w, path)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *strictPrivateEventsInvalidFake) snapshot() (strictPrivateEventsInvalidCounters, int, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	calendars := 0
	objects := 0
	for path := range f.calendars {
		if f.dynamic(path) {
			calendars++
		}
	}
	for path := range f.objects {
		if f.dynamic(path) {
			objects++
		}
	}
	baseline := f.calendars["/calendars/alice/unrelated/"] && string(f.objects["/calendars/alice/unrelated/keep.ics"]) == "baseline"
	return f.counters, calendars, objects, baseline
}

func (f *strictPrivateEventsInvalidFake) resetDynamic() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for path := range f.calendars {
		if f.dynamic(path) {
			delete(f.calendars, path)
		}
	}
	for path := range f.objects {
		if f.dynamic(path) {
			delete(f.objects, path)
		}
	}
}
