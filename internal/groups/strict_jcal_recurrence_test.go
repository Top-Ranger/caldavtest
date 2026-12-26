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

type strictJCalRecurrenceReferenceFixture struct {
	calendarProperties []string
	start              string
	properties         []string
	frequency          string
}

var strictJCalRecurrenceReferenceFixtures = map[string]strictJCalRecurrenceReferenceFixture{
	"calscale-gregorian":    {calendarProperties: []string{`["calscale",{},"text","GREGORIAN"]`}},
	"recur-secondly":        {properties: []string{`["rrule",{},"recur",{"freq":"SECONDLY","interval":2.0,"bysecond":[60,30,0],"count":3.0}]`}, frequency: "SECONDLY"},
	"recur-minutely":        {properties: []string{`["rrule",{},"recur",{"freq":"MINUTELY","interval":5.0,"byminute":[59,15,0],"bysecond":[30,0],"byhour":[17,9],"count":4.0}]`}, frequency: "MINUTELY"},
	"recur-hourly":          {properties: []string{`["rrule",{},"recur",{"freq":"HOURLY","interval":2.0,"byhour":[23,9],"byminute":[30,0],"bysecond":[0],"count":2.0}]`}, frequency: "HOURLY"},
	"recur-weekly-interval": {properties: []string{`["rrule",{},"recur",{"freq":"WEEKLY","interval":2.0,"wkst":"SU","byday":["FR","WE","MO"],"bysetpos":[-1,1],"count":4.0}]`}, frequency: "WEEKLY"},
	"recur-monthly-byday":   {properties: []string{`["rrule",{},"recur",{"freq":"MONTHLY","byday":["-1FR","+1MO"],"bysetpos":[-1,1],"count":2.0}]`}, frequency: "MONTHLY"},
	"recur-yearly-byday": {
		start:      `["dtstart",{},"date-time","2026-01-05T09:00:00Z"]`,
		properties: []string{`["rrule",{},"recur",{"freq":"YEARLY","bymonth":[1],"byday":["-1FR","+1MO"],"bysetpos":[-1,1],"count":2.0}]`},
		frequency:  "YEARLY",
	},
	"recur-yearly-week": {
		start:      `["dtstart",{},"date-time","2026-01-05T09:00:00Z"]`,
		properties: []string{`["rrule",{},"recur",{"freq":"YEARLY","wkst":"SU","byweekno":[-1,2,1],"byday":["FR","MO"],"bysetpos":[-1,1],"count":2.0}]`},
		frequency:  "YEARLY",
	},
	"recur-yearly-days": {
		start:      `["dtstart",{},"date-time","2026-01-01T09:00:00Z"]`,
		properties: []string{`["rrule",{},"recur",{"freq":"YEARLY","byyearday":[-100,100,1],"bymonth":[12,1],"bymonthday":[-1,1],"bysetpos":[-1,1],"count":2.0}]`},
		frequency:  "YEARLY",
	},
}

func strictJCalRecurrenceReferenceArray(encoded string) []any {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()
	var array []any
	if err := decoder.Decode(&array); err != nil {
		panic(err)
	}
	return array
}

func strictJCalRecurrenceReferenceDocument(uid, name string) []byte {
	fixture := strictJCalRecurrenceReferenceFixtures[name]
	rootProperties := []any{
		[]any{"version", map[string]any{}, "text", "2.0"},
		[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
	}
	for _, encoded := range fixture.calendarProperties {
		rootProperties = append(rootProperties, strictJCalRecurrenceReferenceArray(encoded))
	}
	start := fixture.start
	if start == "" {
		start = `["dtstart",{},"date-time","2026-02-02T09:00:00Z"]`
	}
	properties := []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		strictJCalRecurrenceReferenceArray(start),
	}
	for _, encoded := range fixture.properties {
		properties = append(properties, strictJCalRecurrenceReferenceArray(encoded))
	}
	root := []any{"vcalendar", rootProperties, []any{[]any{"vevent", properties, []any{}}}}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalRecurrenceReferenceNormalize(body []byte) []byte {
	normalized := strictJCalPropertyReferenceNormalize(body)
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		panic(err)
	}
	root := raw.([]any)
	main := strictJCalPropertyReferenceMainArray(root)
	property := strictJCalPropertyReferenceProperty(main, "rrule")
	if property != nil {
		rule := property[3].(map[string]any)
		for _, name := range []string{"bysecond", "byminute", "byhour", "bymonthday", "byyearday", "byweekno", "bymonth", "bysetpos", "byday"} {
			value, exists := rule[name]
			if !exists {
				continue
			}
			if values, ok := value.([]any); ok {
				for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
					values[left], values[right] = values[right], values[left]
				}
			} else {
				rule[name] = []any{value}
			}
		}
	}
	result, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic(err)
	}
	return result
}

func TestStrictJCalRecurrenceReference(t *testing.T) {
	fixtures := strictJCalRecurrenceFixtures()
	if len(fixtures) != 9 || len(strictJCalRecurrenceReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 9", len(fixtures), len(strictJCalRecurrenceReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19f" {
				t.Errorf("label = %q, want 19e.19f", fixture.label)
			}
			uid := "strict-jcal-recurrence-" + fixture.name + "@example.test"
			source := strictJCalValueSource(uid, fixture)
			plain, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			referenceBody := strictJCalRecurrenceReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			referenceFixture := strictJCalRecurrenceReferenceFixtures[fixture.name]
			if len(reference.Properties) != 2+len(referenceFixture.calendarProperties) || len(reference.Components) != 1 {
				t.Errorf("reference root structure = %+v", reference)
			}
			main := reference.Components[0]
			if main.Name != "vevent" || len(main.Properties) != 4+len(referenceFixture.properties) || len(main.Components) != 0 {
				t.Errorf("reference VEVENT structure = %+v", main)
			}
			if fixture.name == "calscale-gregorian" {
				properties := strictJCalStructuredProperties(reference, "calscale")
				if len(properties) != 1 || properties[0].Type != "text" || properties[0].Values[0] != "GREGORIAN" {
					t.Errorf("CALSCALE = %+v", properties)
				}
			} else {
				rule := strictJCalStructuredProperties(main, "rrule")[0].Values[0].(map[string]any)
				if rule["freq"] != referenceFixture.frequency {
					t.Errorf("FREQ = %v, want %s", rule["freq"], referenceFixture.frequency)
				}
			}
			normalizedBody := strictJCalRecurrenceReferenceNormalize(referenceBody)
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
			lines, err := strictPayloadLogicalLines(normalizedPlainBody)
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range lines {
				line := strings.ToUpper(string(raw))
				if strings.HasPrefix(line, "RRULE:") && !strings.HasPrefix(line, "RRULE:FREQ=") {
					t.Errorf("FREQ is not first after normalization: %s", raw)
				}
			}
			normalizedPlain, err := strictJCalValuePlainComponent(normalizedPlainBody)
			if err != nil {
				t.Fatalf("normalized plain source is invalid: %v", err)
			}
			equal, err = strictJCalValueEqual(reference, normalizedPlain)
			if err != nil || !equal {
				t.Errorf("normalized plain source changed semantics: equal=%t err=%v", equal, err)
			}
		})
	}
}

func TestStrictJCalRecurrenceReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "CALSCALE value", fixture: "calscale-gregorian", old: `["calscale",{},"text","GREGORIAN"]`, new: `["calscale",{},"text","JULIAN"]`},
		{name: "CALSCALE loss", fixture: "calscale-gregorian", old: `,["calscale",{},"text","GREGORIAN"]`, new: ""},
		{name: "SECONDLY FREQ", fixture: "recur-secondly", old: `"freq":"SECONDLY"`, new: `"freq":"MINUTELY"`},
		{name: "SECONDLY missing FREQ", fixture: "recur-secondly", old: `"freq":"SECONDLY",`, new: ""},
		{name: "BYSECOND range", fixture: "recur-secondly", old: "60", new: "61"},
		{name: "BYMINUTE list", fixture: "recur-minutely", old: "[59,15,0]", new: "[59,15]"},
		{name: "COUNT zero", fixture: "recur-minutely", old: `"count":4.0`, new: `"count":0.0`},
		{name: "BYHOUR value", fixture: "recur-hourly", old: "[23,9]", new: "[23,8]"},
		{name: "WKST value", fixture: "recur-weekly-interval", old: `"wkst":"SU"`, new: `"wkst":"XX"`},
		{name: "INTERVAL zero", fixture: "recur-weekly-interval", old: `"interval":2.0`, new: `"interval":0.0`},
		{name: "BYDAY ordinal", fixture: "recur-monthly-byday", old: "+1MO", new: "+0MO"},
		{name: "BYMONTH range", fixture: "recur-yearly-byday", old: "[1]", new: "[13]"},
		{name: "BYWEEKNO range", fixture: "recur-yearly-week", old: "-1", new: "-54"},
		{name: "BYYEARDAY range", fixture: "recur-yearly-days", old: "[-100,100,1]", new: "[-100,367,1]"},
		{name: "BYSETPOS zero", fixture: "recur-yearly-days", old: "[-1,1]", new: "[0,1]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-recurrence-mutation@example.test"
			reference := strictJCalPropertyReferenceDecode(t, strictJCalRecurrenceReferenceDocument(uid, test.fixture))
			body := string(strictJCalRecurrenceReferenceDocument(uid, test.fixture))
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

func TestStrictJCalRecurrencePlainMutations(t *testing.T) {
	uid := "strict-jcal-recurrence-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "CALSCALE value", fixture: "calscale-gregorian", old: "CALSCALE:GREGORIAN", new: "CALSCALE:JULIAN"},
		{name: "CALSCALE loss", fixture: "calscale-gregorian", old: "CALSCALE:GREGORIAN\r\n", new: ""},
		{name: "BYSECOND range", fixture: "recur-secondly", old: "BYSECOND=0,30,60", new: "BYSECOND=0,30,61"},
		{name: "missing FREQ", fixture: "recur-secondly", old: "FREQ=SECONDLY;", new: ""},
		{name: "COUNT zero", fixture: "recur-minutely", old: "COUNT=4", new: "COUNT=0"},
		{name: "hourly BYSECOND range", fixture: "recur-hourly", old: "BYSECOND=0", new: "BYSECOND=61"},
		{name: "WKST value", fixture: "recur-weekly-interval", old: "WKST=SU", new: "WKST=XX"},
		{name: "BYDAY ordinal", fixture: "recur-monthly-byday", old: "+1MO", new: "+0MO"},
		{name: "BYMONTH range", fixture: "recur-yearly-byday", old: "BYMONTH=1", new: "BYMONTH=13"},
		{name: "BYWEEKNO range", fixture: "recur-yearly-week", old: "BYWEEKNO=1,2,-1", new: "BYWEEKNO=1,2,-54"},
		{name: "BYSETPOS zero", fixture: "recur-yearly-days", old: "BYSETPOS=1,-1", new: "BYSETPOS=0,-1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalValueFixture
			for _, candidate := range strictJCalRecurrenceFixtures() {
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

type strictJCalRecurrenceFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalRecurrenceFake struct {
	mu             sync.Mutex
	calendars      map[string]bool
	objects        map[string]strictJCalRecurrenceFakeObject
	fault          string
	faultFixture   string
	normalize      bool
	textAdvertised bool
	jcalAdvertised bool
	puts           int
	gets           int
}

func newStrictJCalRecurrenceFake() *strictJCalRecurrenceFake {
	return &strictJCalRecurrenceFake{
		calendars: map[string]bool{}, objects: map[string]strictJCalRecurrenceFakeObject{},
		textAdvertised: true, jcalAdvertised: true,
	}
}

func strictJCalRecurrenceReferenceUID(body []byte) string {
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

func (f *strictJCalRecurrenceFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalRecurrenceReferenceMutate(body []byte, fault string) []byte {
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
	case "calscale-mutation":
		for _, rawProperty := range root[1].([]any) {
			property := rawProperty.([]any)
			if property[0] == "calscale" {
				property[3] = "JULIAN"
			}
		}
	case "secondly-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["freq"] = "MINUTELY"
	case "minutely-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["count"] = json.Number("0")
	case "hourly-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["byhour"] = []any{json.Number("1"), json.Number("23")}
	case "weekly-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["wkst"] = "XX"
	case "monthly-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["byday"] = []any{"+0MO", "-1FR"}
	case "yearly-byday-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["bymonth"] = []any{json.Number("13")}
	case "yearly-week-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["byweekno"] = []any{json.Number("-54")}
	case "yearly-days-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["bysetpos"] = []any{json.Number("0")}
	case "rrule-loss":
		properties := main[1].([]any)
		filtered := properties[:0]
		for _, rawProperty := range properties {
			if rawProperty.([]any)[0] != "rrule" {
				filtered = append(filtered, rawProperty)
			}
		}
		main[1] = filtered
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "rrule")[1].(map[string]any)["value"] = "RECUR"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalRecurrenceFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		f.objects[path] = strictJCalRecurrenceFakeObject{body: append([]byte(nil), body...), uid: strictJCalRecurrenceReferenceUID(body), fixture: name}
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
			payload := strictJCalRecurrenceReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalRecurrenceReferenceMutate(payload, f.fault)
			}
			if f.normalize {
				payload = strictJCalRecurrenceReferenceNormalize(payload)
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
				body = []byte(strings.Replace(string(body), "GREGORIAN", "JULIAN", 1))
			case "source-type":
				body = []byte(strings.Replace(string(body), "BYSECOND=0,30,60", "BYSECOND=0,30,61", 1))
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

func runStrictJCalRecurrenceFakeCase(t *testing.T, setup func(*strictJCalRecurrenceFake)) (*strictJCalRecurrenceFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalRecurrenceFake()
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
	registerStrictJCalRecurrence(runner)
	runner.RunSelected(context.Background(), []string{"19e.19f-jcal-calendar-recurrence"})
	return fake, results.Snapshot()
}

func TestStrictJCalRecurrenceEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalRecurrenceFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 9, wantGets: 18},
		{name: "normalized", setup: func(fake *strictJCalRecurrenceFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 9, wantGets: 18},
		{name: "text calendar not advertised", setup: func(fake *strictJCalRecurrenceFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "text/calendar 2.0"},
		{name: "jCal not advertised", setup: func(fake *strictJCalRecurrenceFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "application/calendar+json 2.0"},
		{name: "source rejected", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "recur-secondly"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 2, wantGets: 2},
		{name: "GET status", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "get-status"
			fake.faultFixture = "recur-minutely"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 3, wantGets: 5},
		{name: "GET media", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "get-media"
			fake.faultFixture = "recur-hourly"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 4, wantGets: 7},
		{name: "malformed JSON", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "malformed"
			fake.faultFixture = "recur-weekly-interval"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 5, wantGets: 9},
		{name: "CALSCALE mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "calscale-mutation"
			fake.faultFixture = "calscale-gregorian"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 1, wantGets: 1},
		{name: "SECONDLY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "secondly-mutation"
			fake.faultFixture = "recur-secondly"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 2, wantGets: 3},
		{name: "MINUTELY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "minutely-mutation"
			fake.faultFixture = "recur-minutely"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 3, wantGets: 5},
		{name: "HOURLY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "hourly-mutation"
			fake.faultFixture = "recur-hourly"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 4, wantGets: 7},
		{name: "WEEKLY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "weekly-mutation"
			fake.faultFixture = "recur-weekly-interval"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 5, wantGets: 9},
		{name: "MONTHLY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "monthly-mutation"
			fake.faultFixture = "recur-monthly-byday"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 6, wantGets: 11},
		{name: "YEARLY BYDAY mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "yearly-byday-mutation"
			fake.faultFixture = "recur-yearly-byday"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 7, wantGets: 13},
		{name: "YEARLY week mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "yearly-week-mutation"
			fake.faultFixture = "recur-yearly-week"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 8, wantGets: 15},
		{name: "YEARLY days mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "yearly-days-mutation"
			fake.faultFixture = "recur-yearly-days"
		}, want: harness.StatusFail, wantDetail: "invalid jCal semantics", wantPuts: 9, wantGets: 17},
		{name: "RRULE loss", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "rrule-loss"
			fake.faultFixture = "recur-monthly-byday"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 6, wantGets: 11},
		{name: "VALUE leak", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "recur-secondly"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 2, wantGets: 3},
		{name: "source mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "calscale-gregorian"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 1, wantGets: 2},
		{name: "source type mutation", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "source-type"
			fake.faultFixture = "recur-secondly"
		}, want: harness.StatusFail, wantDetail: "invalid returned iCalendar", wantPuts: 2, wantGets: 4},
		{name: "source GET status", setup: func(fake *strictJCalRecurrenceFake) {
			fake.fault = "source-status"
			fake.faultFixture = "recur-yearly-days"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 9, wantGets: 18},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalRecurrenceFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal recurrence result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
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
