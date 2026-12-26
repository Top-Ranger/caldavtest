package groups

import (
	"bytes"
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

type strictJCalParameterReferenceFixture struct {
	organizer  string
	start      string
	properties []string
	components []string
}

var strictJCalParameterReferenceFixtures = map[string]strictJCalParameterReferenceFixture{
	"attendee-parameters":  {properties: []string{`["attendee",{"cn":"Doe, John","cutype":"INDIVIDUAL","delegated-from":["mailto:manager@example.test","mailto:boss@example.test"],"delegated-to":["mailto:team@example.test","mailto:assistant@example.test"],"dir":"https://example.test/directory/john.vcf","language":"en","member":["mailto:project@example.test","mailto:team@example.test"],"partstat":"ACCEPTED","role":"REQ-PARTICIPANT","rsvp":"TRUE","sent-by":"mailto:assistant@example.test"},"cal-address","mailto:john@example.test"]`}},
	"organizer-parameters": {organizer: `["organizer",{"cn":"Org Anizer","dir":"https://example.test/organizer.vcf","language":"fr","sent-by":"mailto:assistant@example.test"},"cal-address","mailto:organizer@example.test"]`},
	"altrep-contact-location": {properties: []string{
		`["contact",{"altrep":"https://example.test/contact.vcf"},"text","Helpdesk, Floor 2"]`,
		`["location",{"altrep":"https://example.test/room"},"text","Room, Hall"]`,
	}},
	"class-transparency": {properties: []string{`["class",{},"text","CONFIDENTIAL"]`, `["transp",{},"text","TRANSPARENT"]`}},
	"related-to":         {properties: []string{`["related-to",{"reltype":"SIBLING"},"text","strict-jcal-parent@example.test"]`}},
	"recurrence-range": {
		start:      `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{`["recurrence-id",{"range":"THISANDFUTURE"},"date","2026-02-02"]`},
	},
	"alarm-audio-repeat": {components: []string{`["valarm",[["action",{},"text","AUDIO"],["trigger",{},"duration","-PT15M"],["attach",{"fmttype":"audio/basic"},"uri","https://example.test/alarm.au"],["duration",{},"duration","PT5M"],["repeat",{},"integer",2.0]],[]]`}},
	"alarm-email":        {components: []string{`["valarm",[["action",{},"text","EMAIL"],["trigger",{},"duration","-PT10M"],["summary",{},"text","Alarm summary"],["description",{},"text","Alarm body"],["attendee",{},"cal-address","mailto:alice@example.test"]],[]]`}},
	"trigger-related-end": {
		properties: []string{`["dtend",{},"date-time","2026-02-02T10:00:00Z"]`},
		components: []string{`["valarm",[["action",{},"text","DISPLAY"],["trigger",{"related":"END"},"duration","-PT15M"],["description",{},"text","Reminder"]],[]]`},
	},
}

func strictJCalParameterReferenceArray(encoded string) []any {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()
	var array []any
	if err := decoder.Decode(&array); err != nil {
		panic(err)
	}
	return array
}

func strictJCalParameterReferenceDocument(uid, name string) []byte {
	fixture := strictJCalParameterReferenceFixtures[name]
	organizer := fixture.organizer
	if organizer == "" {
		organizer = `["organizer",{},"cal-address","mailto:organizer@example.test"]`
	}
	start := fixture.start
	if start == "" {
		start = `["dtstart",{},"date-time","2026-02-02T09:00:00Z"]`
	}
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		strictJCalParameterReferenceArray(organizer),
		strictJCalParameterReferenceArray(start),
	}
	for _, encoded := range fixture.properties {
		properties = append(properties, strictJCalParameterReferenceArray(encoded))
	}
	components := []any{}
	for _, encoded := range fixture.components {
		components = append(components, strictJCalParameterReferenceArray(encoded))
	}
	root := []any{
		"vcalendar",
		[]any{
			[]any{"version", map[string]any{}, "text", "2.0"},
			[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
		},
		[]any{[]any{"vevent", properties, components}},
	}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalParameterReferenceNormalize(body []byte) []byte {
	normalized := strictJCalPropertyReferenceNormalize(body)
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	if attendee := strictJCalPropertyReferenceProperty(main, "attendee"); attendee != nil {
		parameters := attendee[1].(map[string]any)
		for _, name := range []string{"delegated-from", "delegated-to", "member"} {
			values, ok := parameters[name].([]any)
			if !ok {
				continue
			}
			for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
				values[left], values[right] = values[right], values[left]
			}
		}
		if partstat, exists := parameters["partstat"]; exists {
			parameters["partstat"] = []any{partstat}
		}
	}
	if organizer := strictJCalPropertyReferenceProperty(main, "organizer"); organizer != nil {
		parameters := organizer[1].(map[string]any)
		if language, exists := parameters["language"]; exists {
			parameters["language"] = []any{language}
		}
	}
	result, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic(err)
	}
	return result
}

func strictJCalParameterReferenceMain(t *testing.T, root strictJCalStructuredComponent) strictJCalStructuredComponent {
	t.Helper()
	if len(root.Components) != 1 || root.Components[0].Name != "vevent" {
		t.Fatalf("reference root components = %+v", root.Components)
	}
	return root.Components[0]
}

func TestStrictJCalParameterReference(t *testing.T) {
	fixtures := strictJCalParameterFixtures()
	if len(fixtures) != 9 || len(strictJCalParameterReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 9", len(fixtures), len(strictJCalParameterReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19d" {
				t.Errorf("label = %q, want 19e.19d", fixture.label)
			}
			uid := "strict-jcal-parameter-" + fixture.name + "@example.test"
			source := strictJCalValueSource(uid, fixture)
			plain, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			referenceBody := strictJCalParameterReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalParameterReferenceMain(t, reference)
			referenceFixture := strictJCalParameterReferenceFixtures[fixture.name]
			wantProperties := 4 + len(referenceFixture.properties)
			if len(main.Properties) != wantProperties || len(main.Components) != len(referenceFixture.components) {
				t.Errorf("reference main structure = %d/%d, want %d/%d", len(main.Properties), len(main.Components), wantProperties, len(referenceFixture.components))
			}
			normalizedBody := strictJCalParameterReferenceNormalize(referenceBody)
			if bytes.Equal(referenceBody, normalizedBody) {
				t.Error("jCal normalization was a no-op")
			}
			normalized := strictJCalPropertyReferenceDecode(t, normalizedBody)
			equal, err = strictJCalValueEqual(reference, normalized)
			if err != nil || !equal {
				t.Errorf("normalized jCal changed semantics: equal=%t err=%v", equal, err)
			}
			normalizedPlainBody := strictJCalPropertyReferenceNormalizePlain(source, fixture.name)
			strictJCalPropertyReferenceCheckPlainOrder(t, normalizedPlainBody)
			if bytes.Equal(source, normalizedPlainBody) {
				t.Error("plain normalization was a no-op")
			}
			normalizedPlain, err := strictJCalValuePlainComponent(normalizedPlainBody)
			if err != nil {
				t.Fatalf("normalized plain source is invalid: %v", err)
			}
			equal, err = strictJCalValueEqual(reference, normalizedPlain)
			if err != nil || !equal {
				t.Errorf("normalized plain source changed semantics: equal=%t err=%v", equal, err)
			}
			switch fixture.name {
			case "attendee-parameters":
				property := strictJCalStructuredProperties(main, "attendee")[0]
				if len(property.Parameters) != 11 {
					t.Errorf("ATTENDEE parameter count = %d, want 11", len(property.Parameters))
				}
				if _, exists := property.Parameters["value"]; exists {
					t.Error("ATTENDEE leaked VALUE")
				}
				for _, name := range []string{"delegated-from", "delegated-to", "member"} {
					if values, ok := property.Parameters[name].([]any); !ok || len(values) != 2 {
						t.Errorf("%s = %v, want two values", name, property.Parameters[name])
					}
				}
			case "organizer-parameters":
				property := strictJCalStructuredProperties(main, "organizer")[0]
				if len(property.Parameters) != 4 || property.Parameters["sent-by"] != "mailto:assistant@example.test" {
					t.Errorf("ORGANIZER parameters = %v", property.Parameters)
				}
			case "alarm-audio-repeat":
				alarm := main.Components[0]
				repeat := strictJCalStructuredProperties(alarm, "repeat")[0]
				if repeat.Type != "integer" || repeat.Values[0].(json.Number).String() != "2.0" {
					t.Errorf("REPEAT = %+v", repeat)
				}
				attach := strictJCalStructuredProperties(alarm, "attach")[0]
				if attach.Type != "uri" || attach.Parameters["fmttype"] != "audio/basic" {
					t.Errorf("AUDIO ATTACH = %+v", attach)
				}
			case "alarm-email":
				if len(main.Components) != 1 || len(main.Components[0].Properties) != 5 {
					t.Errorf("EMAIL VALARM = %+v", main.Components)
				}
			case "trigger-related-end":
				trigger := strictJCalStructuredProperties(main.Components[0], "trigger")[0]
				if trigger.Parameters["related"] != "END" {
					t.Errorf("TRIGGER parameters = %v", trigger.Parameters)
				}
			}
		})
	}
}

func TestStrictJCalParameterReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "ATTENDEE CN", fixture: "attendee-parameters", old: `"cn":"Doe, John"`, new: `"cn":"Changed"`},
		{name: "ATTENDEE delegated list", fixture: "attendee-parameters", old: `["mailto:manager@example.test","mailto:boss@example.test"]`, new: `["mailto:manager@example.test"]`},
		{name: "ATTENDEE RSVP type", fixture: "attendee-parameters", old: `"rsvp":"TRUE"`, new: `"rsvp":true`},
		{name: "ORGANIZER sent by", fixture: "organizer-parameters", old: `"sent-by":"mailto:assistant@example.test"`, new: `"sent-by":"mailto:changed@example.test"`},
		{name: "ALTREP URI", fixture: "altrep-contact-location", old: "https://example.test/contact.vcf", new: "https://example.test/changed.vcf"},
		{name: "CONTACT value", fixture: "altrep-contact-location", old: "Helpdesk, Floor 2", new: "Changed"},
		{name: "CLASS value", fixture: "class-transparency", old: `"text","CONFIDENTIAL"`, new: `"text","PUBLIC"`},
		{name: "TRANSP value", fixture: "class-transparency", old: `"text","TRANSPARENT"`, new: `"text","OPAQUE"`},
		{name: "RELTYPE value", fixture: "related-to", old: `"reltype":"SIBLING"`, new: `"reltype":"CHILD"`},
		{name: "RANGE value", fixture: "recurrence-range", old: `"range":"THISANDFUTURE"`, new: `"range":"THISANDPRIOR"`},
		{name: "REPEAT value", fixture: "alarm-audio-repeat", old: `["repeat",{},"integer",2.0]`, new: `["repeat",{},"integer",3.0]`},
		{name: "FMTTYPE value", fixture: "alarm-audio-repeat", old: `"fmttype":"audio/basic"`, new: `"fmttype":"audio/ogg"`},
		{name: "EMAIL ATTENDEE", fixture: "alarm-email", old: "mailto:alice@example.test", new: "mailto:bob@example.test"},
		{name: "EMAIL SUMMARY loss", fixture: "alarm-email", old: `["summary",{},"text","Alarm summary"],`, new: ""},
		{name: "TRIGGER RELATED", fixture: "trigger-related-end", old: `"related":"END"`, new: `"related":"START"`},
		{name: "TRIGGER zero", fixture: "trigger-related-end", old: "-PT15M", new: "PT0S"},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-parameter-mutation@example.test"
			reference := strictJCalPropertyReferenceDecode(t, strictJCalParameterReferenceDocument(uid, test.fixture))
			body := string(strictJCalParameterReferenceDocument(uid, test.fixture))
			mutated := strings.Replace(body, test.old, test.new, 1)
			if mutated == body {
				t.Fatal("mutation vector was a no-op")
			}
			actual, err := strictJCalStructuredDecode([]byte(mutated))
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(reference, actual)
				if semanticErr == nil && equal {
					t.Fatal("semantic mutation was accepted")
				}
			}
		})
	}
}

func TestStrictJCalParameterPlainMutations(t *testing.T) {
	uid := "strict-jcal-parameter-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "ATTENDEE CN quotes", fixture: "attendee-parameters", old: `CN="Doe, John"`, new: "CN=Doe, John"},
		{name: "ORGANIZER SENT-BY", fixture: "organizer-parameters", old: `;SENT-BY="mailto:assistant@example.test"`, new: ""},
		{name: "CONTACT escaped comma", fixture: "altrep-contact-location", old: `Helpdesk\, Floor`, new: "Helpdesk, Floor"},
		{name: "CLASS type", fixture: "class-transparency", old: "CLASS:CONFIDENTIAL", new: "CLASS;VALUE=URI:CONFIDENTIAL"},
		{name: "RELATED-TO value", fixture: "related-to", old: "strict-jcal-parent@example.test", new: "strict-jcal-changed@example.test"},
		{name: "RECURRENCE RANGE", fixture: "recurrence-range", old: ";RANGE=THISANDFUTURE", new: ""},
		{name: "AUDIO REPEAT", fixture: "alarm-audio-repeat", old: "REPEAT:2\r\n", new: ""},
		{name: "EMAIL DESCRIPTION", fixture: "alarm-email", old: "DESCRIPTION:Alarm body\r\n", new: ""},
		{name: "TRIGGER RELATED", fixture: "trigger-related-end", old: ";RELATED=END", new: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalValueFixture
			for _, candidate := range strictJCalParameterFixtures() {
				if candidate.name == test.fixture {
					fixture = candidate
				}
			}
			source := strictJCalValueSource(uid, fixture)
			expected, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatal(err)
			}
			lines, err := strictPayloadLogicalLines(source)
			if err != nil {
				t.Fatal(err)
			}
			logical := make([]string, 0, len(lines))
			for _, line := range lines {
				logical = append(logical, string(line))
			}
			body := strings.Join(logical, "\r\n") + "\r\n"
			mutated := strings.Replace(body, test.old, test.new, 1)
			if mutated == body {
				t.Fatal("plain mutation vector was a no-op")
			}
			actual, err := strictJCalValuePlainComponent([]byte(mutated))
			if err == nil {
				equal, semanticErr := strictJCalValueEqual(expected, actual)
				if semanticErr == nil && equal {
					t.Fatal("plain semantic mutation was accepted")
				}
			}
		})
	}
}

type strictJCalParameterFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalParameterFake struct {
	mu             sync.Mutex
	calendars      map[string]bool
	objects        map[string]strictJCalParameterFakeObject
	fault          string
	faultFixture   string
	normalize      bool
	textAdvertised bool
	jcalAdvertised bool
	puts           int
	gets           int
}

func newStrictJCalParameterFake() *strictJCalParameterFake {
	return &strictJCalParameterFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalParameterFakeObject{},
		textAdvertised: true, jcalAdvertised: true,
	}
}

func strictJCalParameterReferenceUID(body []byte) string {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		panic(err)
	}
	for _, raw := range lines {
		line := string(raw)
		if strings.HasPrefix(strings.ToUpper(line), "UID:") {
			return line[len("UID:"):]
		}
	}
	return ""
}

func (f *strictJCalParameterFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalParameterReferenceMutate(body []byte, fault string) []byte {
	if fault == "malformed" {
		return []byte(`["vcalendar",`)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return []byte(`["vcalendar",`)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	switch fault {
	case "attendee-mutation":
		strictJCalPropertyReferenceProperty(main, "attendee")[1].(map[string]any)["cn"] = "Changed"
	case "organizer-mutation":
		strictJCalPropertyReferenceProperty(main, "organizer")[1].(map[string]any)["sent-by"] = "mailto:changed@example.test"
	case "altrep-mutation":
		strictJCalPropertyReferenceProperty(main, "contact")[1].(map[string]any)["altrep"] = "https://example.test/changed.vcf"
	case "property-loss":
		properties := main[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			if rawProperty.([]any)[0] != "class" {
				filtered = append(filtered, rawProperty)
			}
		}
		main[1] = filtered
	case "recurrence-mutation":
		strictJCalPropertyReferenceProperty(main, "recurrence-id")[1].(map[string]any)["range"] = "THISANDPRIOR"
	case "audio-mutation":
		strictJCalPropertyReferenceProperty(main, "repeat")[3] = json.Number("3")
	case "email-loss":
		alarm := main[2].([]any)[0].([]any)
		properties := alarm[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			if rawProperty.([]any)[0] != "description" {
				filtered = append(filtered, rawProperty)
			}
		}
		alarm[1] = filtered
	case "trigger-mutation":
		strictJCalPropertyReferenceProperty(main, "trigger")[1].(map[string]any)["related"] = "START"
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "related-to")[1].(map[string]any)["value"] = "TEXT"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalParameterFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
		if f.fault == "reject-source" && name == f.faultFixture {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = strictJCalParameterFakeObject{body: append([]byte(nil), body...), uid: strictJCalParameterReferenceUID(body), fixture: name}
		w.WriteHeader(201)
	case "GET":
		object, exists := f.objects[path]
		if !exists {
			w.WriteHeader(404)
			return
		}
		f.gets++
		if strings.Contains(r.Header.Get("Accept"), strictJCalStructuredMediaType) {
			if f.fault == "get-status" && object.fixture == f.faultFixture {
				w.WriteHeader(400)
				return
			}
			payload := strictJCalParameterReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalParameterReferenceMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalParameterReferenceNormalize(payload)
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
		if object.fixture == f.faultFixture {
			switch f.fault {
			case "source-mutation":
				body = []byte(strings.Replace(string(body), "Helpdesk", "Changed", 1))
			case "source-type":
				body = []byte(strings.Replace(string(body), "RECURRENCE-ID;RANGE=THISANDFUTURE;VALUE=DATE:", "RECURRENCE-ID;RANGE=THISANDFUTURE;VALUE=DATE-TIME:", 1))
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

func runStrictJCalParameterFakeCase(t *testing.T, setup func(*strictJCalParameterFake)) (*strictJCalParameterFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalParameterFake()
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
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true, SupportsJCal: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictJCalParameters(runner)
	runner.RunSelected(context.Background(), []string{"19e.19d-jcal-standard-parameters"})
	return fake, results.Snapshot()
}

func TestStrictJCalParameterEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalParameterFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 9, wantGets: 18},
		{name: "normalized", setup: func(fake *strictJCalParameterFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 9, wantGets: 18},
		{name: "text calendar not advertised", setup: func(fake *strictJCalParameterFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0"},
		{name: "jCal not advertised", setup: func(fake *strictJCalParameterFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0"},
		{name: "source rejected", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "altrep-contact-location"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 3, wantGets: 4},
		{name: "GET status", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "get-status"
			fake.faultFixture = "class-transparency"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 4, wantGets: 7},
		{name: "GET media", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "get-media"
			fake.faultFixture = "related-to"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 5, wantGets: 9},
		{name: "malformed JSON", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "malformed"
			fake.faultFixture = "recurrence-range"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 6, wantGets: 11},
		{name: "ATTENDEE parameter mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "attendee-mutation"
			fake.faultFixture = "attendee-parameters"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 1, wantGets: 1},
		{name: "ORGANIZER parameter mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "organizer-mutation"
			fake.faultFixture = "organizer-parameters"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 2, wantGets: 3},
		{name: "ALTREP mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "altrep-mutation"
			fake.faultFixture = "altrep-contact-location"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 3, wantGets: 5},
		{name: "property loss", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "property-loss"
			fake.faultFixture = "class-transparency"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 4, wantGets: 7},
		{name: "VALUE leak", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "related-to"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 5, wantGets: 9},
		{name: "recurrence RANGE mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "recurrence-mutation"
			fake.faultFixture = "recurrence-range"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 6, wantGets: 11},
		{name: "AUDIO REPEAT mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "audio-mutation"
			fake.faultFixture = "alarm-audio-repeat"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 7, wantGets: 13},
		{name: "EMAIL property loss", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "email-loss"
			fake.faultFixture = "alarm-email"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 8, wantGets: 15},
		{name: "TRIGGER RELATED mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "trigger-mutation"
			fake.faultFixture = "trigger-related-end"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 9, wantGets: 17},
		{name: "source mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "altrep-contact-location"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 3, wantGets: 6},
		{name: "source type mutation", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "source-type"
			fake.faultFixture = "recurrence-range"
		}, want: harness.StatusFail, wantDetail: "invalid returned iCalendar", wantPuts: 6, wantGets: 12},
		{name: "source GET status", setup: func(fake *strictJCalParameterFake) {
			fake.fault = "source-status"
			fake.faultFixture = "trigger-related-end"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 9, wantGets: 18},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalParameterFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal parameter result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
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
