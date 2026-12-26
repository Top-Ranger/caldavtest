package groups

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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

type strictJCalStructuredFake struct {
	mu               sync.Mutex
	calendars        map[string]bool
	objects          map[string][]byte
	fault            string
	reorder          bool
	reportAdvertised bool
	supportsJCal     bool
	puts             int
	gets             int
	reports          int
	conversions      int
}

func newStrictJCalStructuredFake() *strictJCalStructuredFake {
	return &strictJCalStructuredFake{
		calendars: map[string]bool{}, objects: map[string][]byte{},
		reportAdvertised: true, supportsJCal: true,
	}
}

func strictJCalReferenceSplit(text string, delimiter byte) []string {
	var parts []string
	start := 0
	quoted := false
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			quoted = !quoted
		case delimiter:
			if !quoted {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, text[start:])
	return parts
}

func strictJCalReferenceParameterValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		return value[1 : len(value)-1]
	}
	return value
}

func strictJCalReferenceDateTime(value string) string {
	parsed, err := time.Parse("20060102T150405Z", value)
	if err != nil {
		return value
	}
	return parsed.Format("2006-01-02T15:04:05Z")
}

func strictJCalReferenceConvertProperty(line string) ([]any, error) {
	parts := strictJCalReferenceSplit(line, ':')
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid content line %q", line)
	}
	left := parts[0]
	value := strings.Join(parts[1:], ":")
	nameAndParameters := strictJCalReferenceSplit(left, ';')
	name := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
	parameters := map[string]string{}
	for _, parameter := range nameAndParameters[1:] {
		nameValue := strictJCalReferenceSplit(parameter, '=')
		if len(nameValue) != 2 {
			return nil, fmt.Errorf("invalid parameter %q", parameter)
		}
		parameters[strings.ToUpper(strings.TrimSpace(nameValue[0]))] = nameValue[1]
	}
	valueType := "unknown"
	if explicit := parameters["VALUE"]; explicit != "" {
		valueType = strings.ToLower(explicit)
	} else {
		switch name {
		case "DTSTAMP", "DTSTART", "DTEND":
			valueType = "date-time"
		case "ATTENDEE":
			valueType = "cal-address"
		case "GEO":
			valueType = "float"
		case "UID", "SUMMARY", "VERSION", "PRODID", "REQUEST-STATUS", "CATEGORIES":
			valueType = "text"
		}
	}
	jcalParameters := map[string]any{}
	for parameter, rawValue := range parameters {
		if parameter == "VALUE" {
			continue
		}
		if parameter == "DELEGATED-TO" {
			var values []any
			for _, element := range strictJCalReferenceSplit(rawValue, ',') {
				values = append(values, strictJCalReferenceParameterValue(element))
			}
			jcalParameters[strings.ToLower(parameter)] = values
			continue
		}
		jcalParameters[strings.ToLower(parameter)] = strictJCalReferenceParameterValue(rawValue)
	}
	property := []any{strings.ToLower(name), jcalParameters, valueType}
	switch name {
	case "GEO":
		coordinates := strictJCalReferenceSplit(value, ';')
		if len(coordinates) != 2 {
			return nil, fmt.Errorf("invalid GEO %q", value)
		}
		property = append(property, []any{json.Number(coordinates[0]), json.Number(coordinates[1])})
	case "REQUEST-STATUS":
		var values []any
		for _, element := range strictJCalReferenceSplit(value, ';') {
			values = append(values, element)
		}
		property = append(property, values)
	case "CATEGORIES":
		for _, element := range strictJCalReferenceSplit(value, ',') {
			property = append(property, element)
		}
	default:
		if valueType == "date-time" {
			value = strictJCalReferenceDateTime(value)
		}
		property = append(property, value)
	}
	return property, nil
}

func strictJCalReferenceComponent(lines []string, index *int) ([]any, error) {
	if *index >= len(lines) {
		return nil, fmt.Errorf("missing component")
	}
	begin := strings.ToUpper(strings.TrimSpace(lines[*index]))
	if !strings.HasPrefix(begin, "BEGIN:") {
		return nil, fmt.Errorf("expected BEGIN, got %q", lines[*index])
	}
	name := strings.TrimSpace(lines[*index][len("BEGIN:"):])
	*index++
	properties := []any{}
	components := []any{}
	for *index < len(lines) {
		line := strings.TrimSpace(lines[*index])
		if line == "" {
			*index++
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "END:") {
			endName := strings.TrimSpace(lines[*index][len("END:"):])
			*index++
			if !strings.EqualFold(name, endName) {
				return nil, fmt.Errorf("component %s ends with %s", name, endName)
			}
			return []any{strings.ToLower(name), properties, components}, nil
		}
		if strings.HasPrefix(upper, "BEGIN:") {
			child, err := strictJCalReferenceComponent(lines, index)
			if err != nil {
				return nil, err
			}
			components = append(components, child)
			continue
		}
		property, err := strictJCalReferenceConvertProperty(lines[*index])
		if err != nil {
			return nil, err
		}
		properties = append(properties, property)
		*index++
	}
	return nil, fmt.Errorf("unterminated component %s", name)
}

func strictJCalReferenceConvert(source []byte) ([]byte, error) {
	lines := ical.Unfold(string(source))
	index := 0
	root, err := strictJCalReferenceComponent(lines, &index)
	if err != nil {
		return nil, err
	}
	for index < len(lines) {
		if strings.TrimSpace(lines[index]) != "" {
			return nil, fmt.Errorf("trailing content %q", lines[index])
		}
		index++
	}
	return json.Marshal(root)
}

func strictJCalReferenceEvent(root []any) []any {
	components, _ := root[2].([]any)
	for _, raw := range components {
		component, _ := raw.([]any)
		if len(component) == 3 && component[0] == "vevent" {
			return component
		}
	}
	return nil
}

func strictJCalReferenceProperty(component []any, name string) []any {
	properties, _ := component[1].([]any)
	for _, raw := range properties {
		property, _ := raw.([]any)
		if len(property) >= 4 && property[0] == name {
			return property
		}
	}
	return nil
}

func strictJCalReferenceReverse(array []any) {
	for left, right := 0, len(array)-1; left < right; left, right = left+1, right-1 {
		array[left], array[right] = array[right], array[left]
	}
}

func strictJCalReferenceReorderComponent(raw any) {
	component, ok := raw.([]any)
	if !ok || len(component) != 3 {
		return
	}
	properties, _ := component[1].([]any)
	strictJCalReferenceReverse(properties)
	components, _ := component[2].([]any)
	strictJCalReferenceReverse(components)
	for _, child := range components {
		strictJCalReferenceReorderComponent(child)
	}
}

func strictJCalReferenceTransform(body []byte, fault string, reorder bool) []byte {
	if fault == "malformed" {
		return []byte(`["vcalendar",`)
	}
	if fault == "trailing-json" {
		return append(body, " {}"...)
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return []byte(`["vcalendar",`)
	}
	root, ok := raw.([]any)
	if !ok || len(root) != 3 {
		return []byte(`["vcalendar",`)
	}
	if reorder {
		components, _ := root[2].([]any)
		strictJCalReferenceReverse(components)
		for _, component := range components {
			strictJCalReferenceReorderComponent(component)
		}
		if event := strictJCalReferenceEvent(root); event != nil {
			if categories := strictJCalReferenceProperty(event, "categories"); categories != nil {
				strictJCalReferenceReverse(categories[3:])
			}
			if attendee := strictJCalReferenceProperty(event, "attendee"); attendee != nil {
				parameters := attendee[1].(map[string]any)
				delegated := parameters["delegated-to"].([]any)
				strictJCalReferenceReverse(delegated)
				parameters["partstat"] = []any{"ACCEPTED"}
			}
		}
	}
	event := strictJCalReferenceEvent(root)
	switch fault {
	case "geo-strings":
		if property := strictJCalReferenceProperty(event, "geo"); property != nil {
			property[3] = []any{"37.386013", "-122.082932"}
		}
	case "request-status-flat":
		if property := strictJCalReferenceProperty(event, "request-status"); property != nil {
			property[3] = "2.0;Success"
		}
	case "delegated-flat":
		if property := strictJCalReferenceProperty(event, "attendee"); property != nil {
			property[1].(map[string]any)["delegated-to"] = "mailto:jdoe@example.org"
		}
	case "drop-unknown":
		properties := event[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			property := rawProperty.([]any)
			if property[0] != "x-caldavtest-coffee-data" {
				filtered = append(filtered, rawProperty)
			}
		}
		event[1] = filtered
	case "drop-component":
		components := root[2].([]any)
		filtered := components[:0]
		for _, rawComponent := range components {
			component := rawComponent.([]any)
			if component[0] != "x-caldavtest-component" {
				filtered = append(filtered, rawComponent)
			}
		}
		root[2] = filtered
	case "unknown-text":
		if property := strictJCalReferenceProperty(event, "x-caldavtest-coffee-data"); property != nil {
			property[2] = "text"
		}
	case "value-leak":
		if property := strictJCalReferenceProperty(event, "dtstart"); property != nil {
			property[1].(map[string]any)["value"] = "DATE-TIME"
		}
	case "uppercase":
		if property := strictJCalReferenceProperty(event, "uid"); property != nil {
			property[0] = "UID"
		}
	case "component-length":
		root = append(root, "unexpected")
	}
	var transformed []byte
	var err error
	if reorder {
		transformed, err = json.MarshalIndent(root, "", "  ")
	} else {
		transformed, err = json.Marshal(root)
	}
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return transformed
}

func (f *strictJCalStructuredFake) converted(source []byte) []byte {
	f.conversions++
	body, err := strictJCalReferenceConvert(source)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return strictJCalReferenceTransform(body, f.fault, f.reorder)
}

func (f *strictJCalStructuredFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-data><C:calendar-data content-type="text/calendar" version="2.0"/>`, path)
	if f.reportAdvertised {
		_, _ = fmt.Fprint(w, `<C:calendar-data content-type="application/calendar+json" version="2.0"/>`)
	}
	_, _ = fmt.Fprint(w, `</C:supported-calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
}

func (f *strictJCalStructuredFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		payload, _ := io.ReadAll(r.Body)
		if f.fault == "put-reject" {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = payload
		f.puts++
		w.WriteHeader(201)
	case "GET":
		source, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			w.Header().Set("Content-Type", strictJCalStructuredMediaType)
			if f.fault == "get-media" {
				w.Header().Set("Content-Type", "text/calendar")
			}
			w.WriteHeader(200)
			_, _ = w.Write(f.converted(source))
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		if f.fault == "source-mutation" {
			source = []byte(strings.Replace(string(source), "Structured values", "Changed values", 1))
		}
		w.WriteHeader(200)
		_, _ = w.Write(source)
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		if f.calendars[path] && strings.Contains(string(payload), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "REPORT":
		_, _ = io.ReadAll(r.Body)
		f.reports++
		var source []byte
		var objectPath string
		for candidate, body := range f.objects {
			if strings.HasPrefix(candidate, path+"/") {
				source = body
				objectPath = candidate
				break
			}
		}
		if source == nil {
			w.WriteHeader(404)
			return
		}
		converted := f.converted(source)
		contentType := strictJCalStructuredMediaType
		if f.fault == "report-media" {
			contentType = "text/calendar"
		}
		href := objectPath
		if f.fault == "report-href" {
			href = "/wrong.ics"
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:calendar-data content-type="%s">%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, contentType, xmlEsc(string(converted)))
		if f.fault == "extra-response" {
			_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href><D:status>HTTP/1.1 200 OK</D:status></D:response>`, objectPath)
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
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

func runStrictJCalStructuredFakeCase(t *testing.T, setup func(*strictJCalStructuredFake)) (*strictJCalStructuredFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalStructuredFake()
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
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"}, SupportsJCal: fake.supportsJCal,
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictJCalStructured(runner)
	runner.RunSelected(context.Background(), []string{"19e.19a-jcal-structured-values"})
	return fake, results.Snapshot()
}

func strictJCalReferenceDecode(t *testing.T, body []byte) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestStrictJCalStructuredReference(t *testing.T) {
	uid := "reference@example.test"
	converted, err := strictJCalReferenceConvert(strictJCalStructuredBody(uid))
	if err != nil {
		t.Fatal(err)
	}
	expected := `["vcalendar",[["version",{},"text","2.0"],["prodid",{},"text","-//caldavtest//EN"]],[["vevent",[["uid",{},"text","reference@example.test"],["dtstamp",{},"date-time","2026-01-01T00:00:00Z"],["dtstart",{},"date-time","2026-02-02T09:00:00Z"],["dtend",{},"date-time","2026-02-02T10:00:00Z"],["summary",{},"text","Structured values"],["geo",{},"float",[37.386013,-122.082932]],["request-status",{},"text",["2.0","Success"]],["request-status",{},"text",["3.7","Invalid calendar user","ATTENDEE:mailto:jsmith@example.org"]],["attendee",{"delegated-to":["mailto:jdoe@example.org","mailto:jqpublic@example.org"],"partstat":"ACCEPTED","x-caldavtest-meta":"Metadata"},"cal-address","mailto:jsmith@example.org"],["categories",{},"text","Meetings","Work"],["x-caldavtest-coffee-data",{"x-caldavtest-meta":"Metadata"},"unknown","Stenophylla;Guinea\\,Africa"],["x-caldavtest-deadline",{},"date-time","2011-05-12T12:00:00Z"]],[]],["x-caldavtest-component",[["x-caldavtest-inner",{},"unknown","inner-value"]],[]]]]`
	if got, want := strictJCalReferenceDecode(t, converted), strictJCalReferenceDecode(t, []byte(expected)); !reflect.DeepEqual(got, want) {
		t.Fatalf("converted jCal = %#v, want %#v", got, want)
	}
	changed := strings.Replace(string(strictJCalStructuredBody(uid)), uid, "changed@example.test", 1)
	changedJSON, err := strictJCalReferenceConvert([]byte(changed))
	if err != nil {
		t.Fatal(err)
	}
	root := strictJCalReferenceDecode(t, changedJSON).([]any)
	property := strictJCalReferenceProperty(strictJCalReferenceEvent(root), "uid")
	if property == nil || property[3] != "changed@example.test" {
		t.Fatalf("changed UID was not converted: %v", property)
	}
	reordered := strictJCalReferenceTransform(converted, "", true)
	root = strictJCalReferenceDecode(t, reordered).([]any)
	if strictJCalReferenceEvent(root) == nil {
		t.Fatal("reordering lost the VEVENT")
	}
}

func TestStrictJCalStructuredEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		setup        func(*strictJCalStructuredFake)
		want         harness.Status
		wantDetail   string
		wantPuts     int
		wantGets     int
		wantReports  int
		wantConverts int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "reordered and singleton parameter", setup: func(fake *strictJCalStructuredFake) {
			fake.reorder = true
		}, want: harness.StatusPass, wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "REPORT not advertised", setup: func(fake *strictJCalStructuredFake) {
			fake.reportAdvertised = false
		}, want: harness.StatusPass, wantDetail: "REPORT variants skipped", wantPuts: 1, wantGets: 2, wantConverts: 1},
		{name: "jCal not advertised", setup: func(fake *strictJCalStructuredFake) {
			fake.supportsJCal = false
		}, want: harness.StatusSkip, wantDetail: "not advertised"},
		{name: "source PUT rejected", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "put-reject"
		}, want: harness.StatusFail, wantDetail: "source PUT"},
		{name: "malformed JSON", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "malformed"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "trailing JSON value", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "trailing-json"
		}, want: harness.StatusFail, wantDetail: "multiple JSON values", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "wrong GET media type", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "get-media"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "wrong REPORT media type", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "report-media"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "wrong REPORT href", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "report-href"
		}, want: harness.StatusFail, wantDetail: "response href", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "extra REPORT response", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "extra-response"
		}, want: harness.StatusFail, wantDetail: "response count", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "GEO strings", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "geo-strings"
		}, want: harness.StatusFail, wantDetail: "geo", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "flattened REQUEST-STATUS", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "request-status-flat"
		}, want: harness.StatusFail, wantDetail: "request-status", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "flattened delegated-to", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "delegated-flat"
		}, want: harness.StatusFail, wantDetail: "delegated-to", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "dropped unknown property", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "drop-unknown"
		}, want: harness.StatusFail, wantDetail: "x-caldavtest-coffee-data", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "dropped extension component", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "drop-component"
		}, want: harness.StatusFail, wantDetail: "extension component", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "unknown property typed as text", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "unknown-text"
		}, want: harness.StatusFail, wantDetail: "x-caldavtest-coffee-data", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "VALUE parameter leak", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "value-leak"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "uppercase property", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "uppercase"
		}, want: harness.StatusFail, wantDetail: "lowercase", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "four-element component", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "component-length"
		}, want: harness.StatusFail, wantDetail: "three-element", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
		{name: "source mutation", setup: func(fake *strictJCalStructuredFake) {
			fake.fault = "source-mutation"
		}, want: harness.StatusFail, wantDetail: "source iCalendar", wantPuts: 1, wantGets: 2, wantReports: 2, wantConverts: 3},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalStructuredFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal structured result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets || fake.reports != profile.wantReports || fake.conversions != profile.wantConverts {
				t.Errorf("PUT/GET/REPORT/conversions = %d/%d/%d/%d, want %d/%d/%d/%d", fake.puts, fake.gets, fake.reports, fake.conversions, profile.wantPuts, profile.wantGets, profile.wantReports, profile.wantConverts)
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
