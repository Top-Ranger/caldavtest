package groups

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictJCalInvalidReferenceParameter(value any) bool {
	switch typed := value.(type) {
	case string:
		return true
	case []any:
		if len(typed) == 0 {
			return false
		}
		for _, element := range typed {
			if _, ok := element.(string); !ok {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func strictJCalInvalidReferenceWalk(raw any) bool {
	component, ok := raw.([]any)
	if !ok || len(component) != 3 {
		return false
	}
	name, ok := component[0].(string)
	if !ok || name == "" || name != strings.ToLower(name) {
		return false
	}
	properties, ok := component[1].([]any)
	if !ok {
		return false
	}
	components, ok := component[2].([]any)
	if !ok {
		return false
	}
	for _, rawProperty := range properties {
		property, ok := rawProperty.([]any)
		if !ok || len(property) < 4 {
			return false
		}
		propertyName, ok := property[0].(string)
		if !ok || propertyName == "" || propertyName != strings.ToLower(propertyName) {
			return false
		}
		parameters, ok := property[1].(map[string]any)
		if !ok {
			return false
		}
		for parameter, value := range parameters {
			if parameter == "" || parameter != strings.ToLower(parameter) || parameter == "value" || !strictJCalInvalidReferenceParameter(value) {
				return false
			}
		}
		valueType, ok := property[2].(string)
		if !ok || valueType == "" || valueType != strings.ToLower(valueType) {
			return false
		}
	}
	for _, child := range components {
		if !strictJCalInvalidReferenceWalk(child) {
			return false
		}
	}
	return true
}

func strictJCalInvalidReferenceEvent(root []any) []any {
	components, _ := root[2].([]any)
	for _, raw := range components {
		component, _ := raw.([]any)
		if len(component) == 3 && component[0] == "vevent" {
			return component
		}
	}
	return nil
}

func strictJCalInvalidReferenceProperty(component []any, name string, occurrence int) []any {
	properties, _ := component[1].([]any)
	seen := 0
	for _, raw := range properties {
		property, _ := raw.([]any)
		if len(property) >= 4 && property[0] == name {
			if seen == occurrence {
				return property
			}
			seen++
		}
	}
	return nil
}

func strictJCalInvalidReferenceNumber(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	_, err := strconv.ParseFloat(number.String(), 64)
	return err == nil
}

func strictJCalInvalidReferenceStrings(value any, minimum, maximum int) bool {
	array, ok := value.([]any)
	if !ok || len(array) < minimum || len(array) > maximum {
		return false
	}
	for _, element := range array {
		if _, ok := element.(string); !ok {
			return false
		}
	}
	return true
}

func strictJCalInvalidReferenceTypedProperty(property []any) bool {
	name := property[0].(string)
	valueType := property[2].(string)
	values := property[3:]
	if name == "geo" {
		if len(values) != 1 {
			return false
		}
		coordinates, ok := values[0].([]any)
		return ok && len(coordinates) == 2 && strictJCalInvalidReferenceNumber(coordinates[0]) && strictJCalInvalidReferenceNumber(coordinates[1])
	}
	if name == "request-status" {
		return len(values) == 1 && strictJCalInvalidReferenceStrings(values[0], 2, 3)
	}
	for _, value := range values {
		switch valueType {
		case "text", "cal-address", "unknown":
			if _, ok := value.(string); !ok {
				return false
			}
		case "date-time":
			text, ok := value.(string)
			if !ok {
				return false
			}
			if _, err := time.Parse(time.RFC3339, text); err != nil {
				return false
			}
		case "float":
			if !strictJCalInvalidReferenceNumber(value) {
				return false
			}
		}
	}
	return true
}

func strictJCalInvalidReferenceTyped(raw any) bool {
	component, ok := raw.([]any)
	if !ok || len(component) != 3 {
		return false
	}
	properties, _ := component[1].([]any)
	for _, rawProperty := range properties {
		property, _ := rawProperty.([]any)
		if !strictJCalInvalidReferenceTypedProperty(property) {
			return false
		}
	}
	components, _ := component[2].([]any)
	for _, child := range components {
		if !strictJCalInvalidReferenceTyped(child) {
			return false
		}
	}
	return true
}

func strictJCalInvalidReferenceDecode(body []byte) (any, string) {
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, "malformed-json"
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, "malformed-json"
	}
	return raw, ""
}

func strictJCalInvalidReferenceClass(body []byte) string {
	raw, class := strictJCalInvalidReferenceDecode(body)
	if class != "" {
		return class
	}
	root, ok := raw.([]any)
	if !ok || len(root) != 3 || root[0] != "vcalendar" || !strictJCalInvalidReferenceWalk(root) {
		return "structure"
	}
	event := strictJCalInvalidReferenceEvent(root)
	if event == nil {
		return "structure"
	}
	uid := strictJCalInvalidReferenceProperty(event, "uid", 0)
	if uid == nil || len(uid[3:]) != 1 {
		return "structure"
	}
	if value, ok := uid[3].(string); !ok || value == "" {
		return "structure"
	}
	version := strictJCalInvalidReferenceProperty(root, "version", 0)
	if version == nil || len(version[3:]) != 1 {
		return "structure"
	}
	versionValue, ok := version[3].(string)
	if !ok {
		return "structure"
	}
	if versionValue != "2.0" {
		return "unsupported-version"
	}
	if !strictJCalInvalidReferenceTyped(root) {
		return "typed-value"
	}
	return "valid"
}

func strictJCalInvalidReferenceUID(body []byte) string {
	raw, class := strictJCalInvalidReferenceDecode(body)
	if class != "" {
		return ""
	}
	root, ok := raw.([]any)
	if !ok || len(root) != 3 {
		return ""
	}
	event := strictJCalInvalidReferenceEvent(root)
	if event == nil {
		return ""
	}
	uid := strictJCalInvalidReferenceProperty(event, "uid", 0)
	if uid == nil || len(uid[3:]) != 1 {
		return ""
	}
	value, _ := uid[3].(string)
	return value
}

type strictJCalInvalidFakeObject struct {
	body []byte
	uid  string
}

type strictJCalInvalidFake struct {
	mu              sync.Mutex
	calendars       map[string]bool
	objects         map[string]strictJCalInvalidFakeObject
	fault           string
	normalize       bool
	inputAdvertised bool
	textAdvertised  bool
	version99       bool
	puts            int
	gets            int
	rejected        int
}

func newStrictJCalInvalidFake() *strictJCalInvalidFake {
	return &strictJCalInvalidFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalInvalidFakeObject{},
		inputAdvertised: true, textAdvertised: true,
	}
}

func (f *strictJCalInvalidFake) store(path string, body []byte) {
	f.objects[path] = strictJCalInvalidFakeObject{body: body, uid: strictJCalInvalidReferenceUID(body)}
}

func (f *strictJCalInvalidFake) writeError(w http.ResponseWriter, status int, precondition string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	if f.fault == "missing-precondition" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	if f.fault == "wrong-namespace" {
		_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:"><D:%s/></D:error>`, precondition)
		return
	}
	_, _ = fmt.Fprintf(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:%s/></D:error>`, precondition)
}

func (f *strictJCalInvalidFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data>`, path)
	if f.textAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="text/calendar" version="2.0"/>`)
	}
	if f.inputAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="2.0"/>`)
	}
	if f.version99 {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="9.9"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictJCalInvalidFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		class := strictJCalInvalidReferenceClass(body)
		_, exists := f.objects[path]
		if class != "valid" {
			precondition := "valid-calendar-data"
			if class == "unsupported-version" {
				precondition = "supported-calendar-data"
			}
			if f.fault == "accept" {
				f.store(path, body)
				if exists {
					w.WriteHeader(204)
				} else {
					w.WriteHeader(201)
				}
				return
			}
			f.rejected++
			if f.fault == "source" {
				f.store(path, body)
			}
			status := 403
			if strings.Contains(path, "-overwrite.json") {
				status = 409
			}
			if f.fault == "wrong-status" {
				status = 400
			}
			if f.fault == "wrong-precondition" {
				precondition = "valid-scheduling-message"
			}
			f.writeError(w, status, precondition)
			return
		}
		if f.fault == "reject-valid" {
			f.rejected++
			f.writeError(w, 403, "valid-calendar-data")
			return
		}
		f.store(path, body)
		if exists {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			body := object.body
			if f.normalize {
				body = strictJCalReferenceTransform(body, "", true)
			}
			w.Header().Set("Content-Type", strictJCalStructuredMediaType)
			w.WriteHeader(200)
			_, _ = w.Write(body)
			return
		}
		body := object.body
		if object.uid != "" {
			body = strictJCalInvalidExpectedICalendar(object.uid)
			if f.normalize {
				body = strictSchedulingMatrixFakeNormalize(body)
			}
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		if f.calendars[path] && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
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

func runStrictJCalInvalidFakeCase(t *testing.T, setup func(*strictJCalInvalidFake)) (*strictJCalInvalidFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalInvalidFake()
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
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"}, SupportsJCal: true,
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictJCalInvalid(runner)
	runner.RunSelected(context.Background(), []string{"19e.20-jcal-invalid-input"})
	return fake, results.Snapshot()
}

func TestStrictJCalInvalidReferenceClassification(t *testing.T) {
	valid, err := json.Marshal(strictJCalInvalidControl("reference@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	if class := strictJCalInvalidReferenceClass(valid); class != "valid" {
		t.Fatalf("valid control class = %q", class)
	}
	if class := strictJCalInvalidReferenceClass(strictJCalReferenceTransform(valid, "", true)); class != "valid" {
		t.Fatalf("normalized control class = %q", class)
	}
	expected := map[string]string{
		"malformed-json": "malformed-json", "trailing-json": "malformed-json",
		"root-object": "structure", "root-name": "structure", "uppercase-component": "structure",
		"component-length": "structure", "properties-shape": "structure", "components-shape": "structure",
		"property-length": "structure", "uppercase-property": "structure", "parameters-shape": "structure",
		"uppercase-parameter": "structure", "value-parameter": "structure", "parameter-value": "structure",
		"uppercase-type": "structure", "geo-shape": "typed-value", "geo-coordinate-type": "typed-value",
		"request-status-shape": "typed-value", "request-status-arity": "typed-value",
		"date-time-format": "typed-value", "categories-structure": "typed-value",
		"unknown-value-type": "typed-value", "text-number": "typed-value", "cal-address-number": "typed-value",
		"unsupported-version": "unsupported-version",
	}
	probes := append(strictJCalInvalidProbes(), strictJCalInvalidVersionProbe())
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			body, err := strictJCalInvalidBody(strictJCalInvalidControl("reference@example.test"), probe)
			if err != nil {
				t.Fatal(err)
			}
			if class := strictJCalInvalidReferenceClass(body); class != expected[probe.name] {
				t.Fatalf("class = %q, want %q", class, expected[probe.name])
			}
		})
	}
}

func TestStrictJCalInvalidEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		setup        func(*strictJCalInvalidFake)
		want         harness.Status
		wantDetail   string
		wantPuts     int
		wantGets     int
		wantRejected int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "normalized output", setup: func(fake *strictJCalInvalidFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "input not advertised", setup: func(fake *strictJCalInvalidFake) {
			fake.inputAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "jCal input is not advertised"},
		{name: "version 9.9 advertised", setup: func(fake *strictJCalInvalidFake) {
			fake.version99 = true
		}, want: harness.StatusPass, wantDetail: "unsupported-version variants skipped", wantPuts: 73, wantGets: 50, wantRejected: 48},
		{name: "iCalendar not advertised", setup: func(fake *strictJCalInvalidFake) {
			fake.textAdvertised = false
		}, want: harness.StatusPass, wantDetail: "iCalendar retrieval skipped", wantPuts: 76, wantGets: 51, wantRejected: 50},
		{name: "valid control rejected", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "reject-valid"
		}, want: harness.StatusFail, wantDetail: "valid jCal control", wantPuts: 1, wantRejected: 1},
		{name: "wrong status", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "wrong-status"
		}, want: harness.StatusFail, wantDetail: "status", wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "wrong precondition", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "wrong-precondition"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "missing precondition", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "missing-precondition"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "wrong precondition namespace", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "wrong-namespace"
		}, want: harness.StatusFail, wantDetail: "preconditions", wantPuts: 76, wantGets: 52, wantRejected: 50},
		{name: "accepted invalid", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "accept"
		}, want: harness.StatusFail, wantDetail: "rejection", wantPuts: 76, wantGets: 77},
		{name: "stored invalid", setup: func(fake *strictJCalInvalidFake) {
			fake.fault = "source"
		}, want: harness.StatusFail, wantDetail: "rejected create", wantPuts: 76, wantGets: 77, wantRejected: 50},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalInvalidFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal invalid result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.rejected != profile.wantRejected {
				t.Errorf("PUT/GET/rejected = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.rejected, profile.wantPuts, profile.wantGets, profile.wantRejected)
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
