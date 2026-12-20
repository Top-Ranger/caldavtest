package groups

import (
	"context"
	"fmt"
	"io"
	"mime"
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

type strictCalendarDataFakeCalendar struct {
	components        map[string]bool
	componentsPresent bool
	media             []strictCalendarMedia
	mediaPresent      bool
}

type strictCalendarDataFake struct {
	mu                 sync.Mutex
	calendars          map[string]*strictCalendarDataFakeCalendar
	objects            map[string][]byte
	puts               int
	componentMode      string
	dataMode           string
	acceptInvalid      bool
	storeInvalid       bool
	errorStatus        int
	errorPrecondition  string
	validate           func([]byte) string
	responseVariations bool
}

func newStrictCalendarDataFake() *strictCalendarDataFake {
	return &strictCalendarDataFake{calendars: map[string]*strictCalendarDataFakeCalendar{}, objects: map[string][]byte{}}
}

func (f *strictCalendarDataFake) writeError(w http.ResponseWriter, precondition string) {
	if f.errorPrecondition != "" {
		precondition = f.errorPrecondition
	}
	status := f.errorStatus
	if status == 0 {
		status = 403
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func strictCalendarDataPrecondition(body []byte, calendar *strictCalendarDataFakeCalendar) string {
	lines := ical.Unfold(string(body))
	depth := 0
	version := ""
	componentTypes := map[string]bool{}
	zones := map[string]bool{}
	var references []string
	inZone := false
	zoneID := ""
	zoneStandard, zoneDTStart, zoneFrom, zoneTo := false, false, false, false
	validStructure := len(lines) > 0 && strings.EqualFold(strings.TrimSpace(lines[0]), "BEGIN:VCALENDAR")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			name := strings.ToUpper(strings.TrimSpace(line[len("BEGIN:"):]))
			if depth == 2 && name != "VTIMEZONE" {
				componentTypes[name] = true
			}
			if name == "VTIMEZONE" {
				inZone = true
				zoneID = ""
				zoneStandard, zoneDTStart, zoneFrom, zoneTo = false, false, false, false
			}
			if inZone && (name == "STANDARD" || name == "DAYLIGHT") {
				zoneStandard = true
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			name := strings.ToUpper(strings.TrimSpace(line[len("END:"):]))
			if name == "VTIMEZONE" {
				if zoneID == "" || !zoneStandard || !zoneDTStart || !zoneFrom || !zoneTo || zones[zoneID] {
					return "valid-calendar-data"
				}
				zones[zoneID] = true
				inZone = false
			}
			depth--
			if depth < 0 {
				validStructure = false
			}
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		name := strings.ToUpper(nameAndParameters[0])
		value := strings.Join(parts[1:], ":")
		if depth == 1 && name == "VERSION" {
			version = strings.TrimSpace(value)
		}
		if depth == 1 && name == "METHOD" {
			return "valid-calendar-object-resource"
		}
		if inZone {
			switch name {
			case "TZID":
				zoneID = strings.TrimSpace(value)
			case "DTSTART":
				zoneDTStart = true
			case "TZOFFSETFROM":
				zoneFrom = true
			case "TZOFFSETTO":
				zoneTo = true
			}
			continue
		}
		for _, parameter := range nameAndParameters[1:] {
			parameterName, parameterValue, ok := strings.Cut(parameter, "=")
			if ok && strings.EqualFold(parameterName, "TZID") {
				references = append(references, strings.Trim(parameterValue, `"`))
			}
		}
	}
	if !validStructure || depth != 0 || version != "2.0" && version != "1.0" && version != "9.9" {
		return "valid-calendar-data"
	}
	if len(componentTypes) > 1 {
		return "valid-calendar-object-resource"
	}
	for component := range componentTypes {
		if calendar.componentsPresent && !calendar.components[component] {
			return "supported-calendar-component"
		}
	}
	for _, reference := range references {
		if !zones[reference] {
			return "valid-calendar-object-resource"
		}
	}
	return ""
}

func (f *strictCalendarDataFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		calendar := &strictCalendarDataFakeCalendar{
			components: map[string]bool{}, componentsPresent: true,
			media: []strictCalendarMedia{{contentType: "text/calendar", version: "2.0"}}, mediaPresent: true,
		}
		for _, component := range strictFakeXMLDescendants(root, caldavNamespace, "comp") {
			calendar.components[strings.ToUpper(strictXMLAttr(component, "", "name"))] = true
		}
		if f.componentMode == "event-only" {
			calendar.components = map[string]bool{"VEVENT": true}
		}
		if f.componentMode == "no-journal" {
			calendar.components = map[string]bool{"VEVENT": true, "VTODO": true}
		}
		if f.componentMode == "absent" {
			calendar.componentsPresent = false
		}
		if f.dataMode == "absent" {
			calendar.mediaPresent = false
		}
		if f.dataMode == "version1" || f.dataMode == "all-versions" {
			calendar.media = append(calendar.media, strictCalendarMedia{contentType: "text/calendar", version: "1.0"})
		}
		if f.dataMode == "all-versions" {
			calendar.media = append(calendar.media, strictCalendarMedia{contentType: "text/calendar", version: "9.9"})
		}
		f.calendars[path] = calendar
		w.WriteHeader(201)
	case "PUT":
		f.puts++
		parent := path[:strings.LastIndex(path, "/")]
		calendar := f.calendars[parent]
		if calendar == nil {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if !f.acceptInvalid {
			contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil {
				f.writeError(w, "supported-calendar-data")
				return
			}
			version := parameters["version"]
			if version == "" {
				version = "2.0"
			}
			if !strictCalendarMediaSupported(calendar.media, contentType, version) {
				f.writeError(w, "supported-calendar-data")
				return
			}
			precondition := ""
			if f.validate != nil {
				precondition = f.validate(payload)
			} else {
				precondition = strictCalendarDataPrecondition(payload, calendar)
			}
			if precondition != "" {
				if f.storeInvalid {
					f.objects[path] = append([]byte(nil), payload...)
				}
				f.writeError(w, precondition)
				return
			}
		}
		_, exists := f.objects[path]
		f.objects[path] = append([]byte(nil), payload...)
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "PROPFIND":
		calendar := f.calendars[path]
		if calendar == nil {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href> %s </D:href>`, path)
		if strings.Contains(string(payload), "supported-calendar-component-set") {
			code := 404
			if calendar.componentsPresent {
				code = 200
			}
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><C:supported-calendar-component-set>`)
			if code == 200 {
				for component := range calendar.components {
					_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, component)
				}
			}
			_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat>`, code)
		}
		if strings.Contains(string(payload), "supported-calendar-data") {
			code := 404
			if calendar.mediaPresent {
				code = 200
			}
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop><C:supported-calendar-data>`)
			if code == 200 {
				for _, media := range calendar.media {
					_, _ = fmt.Fprintf(w, `<C:calendar-data content-type="%s" version="%s"/>`, media.contentType, media.version)
				}
			}
			_, _ = fmt.Fprintf(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat>`, code)
		}
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	case "GET":
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		if f.responseVariations {
			serialized := strictFakeCalendarSerialize(strictFakeCalendarParse(body), true)
			body = []byte(strictFakeCalendarFold(strings.TrimSuffix(serialized, "\r\n")))
		}
		w.WriteHeader(200)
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
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictCalendarDataFakeCase(t *testing.T, setups ...func(*strictCalendarDataFake)) (*strictCalendarDataFake, []harness.Result) {
	t.Helper()
	fake := newStrictCalendarDataFake()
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
		DAVTokens: map[string]bool{"calendar-access": true}, Allow: map[string]bool{"MKCALENDAR": true},
		HasCalendar: true, CalendarHome: "/calendars/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictCalendarData(runner)
	runner.RunSelected(context.Background(), []string{"19d.29-invalid-calendar-object-data"})
	return fake, results.Snapshot()
}

func TestStrictInvalidCalendarObjectDataEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictCalendarDataFake)
		want       harness.Status
		wantPuts   int
		wantDetail string
	}{
		{name: "compliant 403", want: harness.StatusPass, wantPuts: 27},
		{name: "compliant 409", setup: func(fake *strictCalendarDataFake) {
			fake.errorStatus = 409
		}, want: harness.StatusPass, wantPuts: 27},
		{name: "event only support profile", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "event-only"
		}, want: harness.StatusPass, wantPuts: 23, wantDetail: "mixed-component variant skipped"},
		{name: "absent component property", setup: func(fake *strictCalendarDataFake) {
			fake.componentMode = "absent"
		}, want: harness.StatusPass, wantPuts: 24, wantDetail: "unsupported-component variant skipped"},
		{name: "absent media property uses default", setup: func(fake *strictCalendarDataFake) {
			fake.dataMode = "absent"
		}, want: harness.StatusPass, wantPuts: 27},
		{name: "version one advertised uses fallback", setup: func(fake *strictCalendarDataFake) {
			fake.dataMode = "version1"
		}, want: harness.StatusPass, wantPuts: 27},
		{name: "all candidate versions advertised", setup: func(fake *strictCalendarDataFake) {
			fake.dataMode = "all-versions"
		}, want: harness.StatusPass, wantPuts: 24, wantDetail: "unsupported-version variant skipped"},
		{name: "accepted invalid writes fail", setup: func(fake *strictCalendarDataFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 27},
		{name: "wrong precondition fails", setup: func(fake *strictCalendarDataFake) {
			fake.errorPrecondition = "valid-filter"
		}, want: harness.StatusFail, wantPuts: 27},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictCalendarDataFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictCalendarDataFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("calendar data result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != probe.wantPuts {
				t.Fatalf("PUTs = %d, want %d", fake.puts, probe.wantPuts)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("calendar-data fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
