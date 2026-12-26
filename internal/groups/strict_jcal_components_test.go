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

type strictJCalComponentReferenceFixture struct {
	component  string
	organizer  string
	start      string
	properties []string
	components []string
}

var strictJCalComponentReferenceFixtures = map[string]strictJCalComponentReferenceFixture{
	"vjournal-date": {
		component: "vjournal",
		start:     `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{
			`["summary",{},"text","Journal summary"]`,
			`["description",{},"text","Journal, details"]`,
			`["class",{},"text","PRIVATE"]`,
			`["status",{},"text","FINAL"]`,
			`["categories",{},"text","Notes","Work"]`,
			`["contact",{"altrep":"https://example.test/journal.vcf"},"text","Editor"]`,
			`["related-to",{"reltype":"PARENT"},"text","strict-jcal-parent@example.test"]`,
			`["url",{},"uri","https://example.test/journal"]`,
			`["attach",{"fmttype":"text/plain"},"uri","https://example.test/journal.txt"]`,
			`["comment",{},"text","First"]`,
			`["comment",{},"text","Second"]`,
		},
	},
	"vjournal-recurrence": {
		component: "vjournal",
		start:     `["dtstart",{},"date","2026-02-02"]`,
		properties: []string{
			`["rrule",{},"recur",{"freq":"DAILY","count":3.0}]`,
			`["rdate",{},"date","2026-02-04","2026-02-05"]`,
			`["exdate",{},"date","2026-02-03"]`,
			`["sequence",{},"integer",2.0]`,
			`["created",{},"date-time","2026-01-01T00:00:00Z"]`,
			`["last-modified",{},"date-time","2026-01-02T00:00:00Z"]`,
		},
	},
	"vfreebusy-publish": {
		component: "vfreebusy",
		properties: []string{
			`["dtend",{},"date-time","2026-02-02T10:00:00Z"]`,
			`["freebusy",{"fbtype":"BUSY-UNAVAILABLE"},"period",["2026-02-02T09:00:00Z","2026-02-02T09:30:00Z"],["2026-02-02T09:30:00Z","PT15M"]]`,
			`["contact",{"altrep":"https://example.test/helpdesk.vcf"},"text","Helpdesk"]`,
			`["url",{},"uri","https://example.test/freebusy"]`,
			`["comment",{},"text","Published busy time"]`,
		},
	},
	"vfreebusy-repeated": {
		component: "vfreebusy",
		properties: []string{
			`["dtend",{},"date-time","2026-02-02T10:00:00Z"]`,
			`["freebusy",{"fbtype":"BUSY"},"period",["2026-02-02T09:00:00Z","2026-02-02T09:30:00Z"]]`,
			`["freebusy",{"fbtype":"BUSY-TENTATIVE"},"period",["2026-02-02T09:30:00Z","2026-02-02T09:45:00Z"]]`,
			`["url",{},"uri","https://example.test/freebusy/second"]`,
			`["comment",{},"text","Second busy interval"]`,
		},
	},
	"vtimezone-extended": {component: "vevent"},
}

func strictJCalComponentReferenceArray(encoded string) []any {
	decoder := json.NewDecoder(strings.NewReader(encoded))
	decoder.UseNumber()
	var array []any
	if err := decoder.Decode(&array); err != nil {
		panic(err)
	}
	return array
}

func strictJCalComponentReferenceRootProperties() []any {
	return []any{
		[]any{"version", map[string]any{}, "text", "2.0"},
		[]any{"prodid", map[string]any{}, "text", "-//caldavtest//EN"},
	}
}

func strictJCalComponentReferenceTimezoneDocument(uid string) []byte {
	zone := strictJCalComponentReferenceArray(`["vtimezone",[["tzid",{},"text","Caldavtest-JCal-Extended-Zone"],["last-modified",{},"date-time","2026-01-01T00:00:00Z"],["tzurl",{},"uri","https://example.test/timezones/extended.ics"]],[["standard",[["dtstart",{},"date-time","1970-11-01T02:00:00"],["tzoffsetfrom",{},"utc-offset","-04:00"],["tzoffsetto",{},"utc-offset","-05:00"],["tzname",{"language":"en"},"text","Eastern Standard"],["rrule",{},"recur",{"freq":"YEARLY","bymonth":[11],"byday":["1SU"]}]],[]],["daylight",[["dtstart",{},"date-time","1970-03-08T02:00:00"],["tzoffsetfrom",{},"utc-offset","-05:00"],["tzoffsetto",{},"utc-offset","-04:00"],["tzname",{"language":"en"},"text","Eastern Daylight"],["rdate",{},"date-time","2026-03-08T02:00:00","2027-03-14T02:00:00"]],[]]]]`)
	event := []any{"vevent", []any{
		[]any{"uid", map[string]any{}, "text", uid},
		[]any{"dtstamp", map[string]any{}, "date-time", "2026-01-01T00:00:00Z"},
		[]any{"organizer", map[string]any{}, "cal-address", "mailto:organizer@example.test"},
		[]any{"dtstart", map[string]any{"tzid": "Caldavtest-JCal-Extended-Zone"}, "date-time", "2026-02-02T09:00:00"},
		[]any{"dtend", map[string]any{"tzid": "Caldavtest-JCal-Extended-Zone"}, "date-time", "2026-02-02T10:00:00"},
		[]any{"summary", map[string]any{}, "text", "Timezone event"},
	}, []any{}}
	root := []any{"vcalendar", strictJCalComponentReferenceRootProperties(), []any{zone, event}}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalComponentReferenceDocument(uid, name string) []byte {
	if name == "vtimezone-extended" {
		return strictJCalComponentReferenceTimezoneDocument(uid)
	}
	fixture := strictJCalComponentReferenceFixtures[name]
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
		strictJCalComponentReferenceArray(organizer),
		strictJCalComponentReferenceArray(start),
	}
	for _, encoded := range fixture.properties {
		properties = append(properties, strictJCalComponentReferenceArray(encoded))
	}
	components := []any{}
	for _, encoded := range fixture.components {
		components = append(components, strictJCalComponentReferenceArray(encoded))
	}
	component := fixture.component
	if component == "" {
		component = "vevent"
	}
	root := []any{"vcalendar", strictJCalComponentReferenceRootProperties(), []any{[]any{component, properties, components}}}
	body, err := json.Marshal(root)
	if err != nil {
		panic(err)
	}
	return body
}

func strictJCalComponentReferenceMain(root strictJCalStructuredComponent) strictJCalStructuredComponent {
	for _, component := range root.Components {
		if component.Name != "vtimezone" {
			return component
		}
	}
	panic("reference main component is missing")
}

func strictJCalComponentReferenceMainArray(root []any) []any {
	for _, raw := range root[2].([]any) {
		component := raw.([]any)
		if component[0] != "vtimezone" {
			return component
		}
	}
	panic("reference main component is missing")
}

func TestStrictJCalComponentReference(t *testing.T) {
	fixtures := strictJCalComponentFixtures()
	if len(fixtures) != 5 || len(strictJCalComponentReferenceFixtures) != len(fixtures) {
		t.Fatalf("fixture counts = %d/%d, want 5", len(fixtures), len(strictJCalComponentReferenceFixtures))
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			if fixture.label != "19e.19e" {
				t.Errorf("label = %q, want 19e.19e", fixture.label)
			}
			uid := "strict-jcal-component-" + fixture.name + "@example.test"
			source := strictJCalValueSource(uid, fixture)
			plain, err := strictJCalValuePlainComponent(source)
			if err != nil {
				t.Fatalf("invalid source fixture: %v", err)
			}
			referenceBody := strictJCalComponentReferenceDocument(uid, fixture.name)
			reference := strictJCalPropertyReferenceDecode(t, referenceBody)
			equal, err := strictJCalValueEqual(plain, reference)
			if err != nil || !equal {
				t.Fatalf("independent reference differs from source semantics: equal=%t err=%v", equal, err)
			}
			main := strictJCalComponentReferenceMain(reference)
			referenceFixture := strictJCalComponentReferenceFixtures[fixture.name]
			wantComponents := 1
			if fixture.name == "vtimezone-extended" {
				wantComponents = 2
			}
			if len(reference.Components) != wantComponents {
				t.Errorf("root component count = %d, want %d", len(reference.Components), wantComponents)
			}
			if fixture.name != "vtimezone-extended" {
				wantProperties := 4 + len(referenceFixture.properties)
				if main.Name != referenceFixture.component || len(main.Properties) != wantProperties || len(main.Components) != len(referenceFixture.components) {
					t.Errorf("reference main structure = %s/%d/%d, want %s/%d/%d", main.Name, len(main.Properties), len(main.Components), referenceFixture.component, wantProperties, len(referenceFixture.components))
				}
			}
			normalizedBody := strictJCalPropertyReferenceNormalize(referenceBody)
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
			case "vjournal-date":
				if main.Name != "vjournal" || len(strictJCalStructuredProperties(main, "categories")[0].Values) != 2 || len(strictJCalStructuredProperties(main, "comment")) != 2 {
					t.Errorf("VJOURNAL structure = %+v", main)
				}
			case "vjournal-recurrence":
				rule := strictJCalStructuredProperties(main, "rrule")[0].Values[0].(map[string]any)
				if rule["count"].(json.Number).String() != "3.0" || len(strictJCalStructuredProperties(main, "rdate")[0].Values) != 2 {
					t.Errorf("VJOURNAL recurrence = %+v", main.Properties)
				}
			case "vfreebusy-publish":
				freebusy := strictJCalStructuredProperties(main, "freebusy")[0]
				if main.Name != "vfreebusy" || freebusy.Parameters["fbtype"] != "BUSY-UNAVAILABLE" || len(freebusy.Values) != 2 {
					t.Errorf("VFREEBUSY publication = %+v", freebusy)
				}
			case "vfreebusy-repeated":
				properties := strictJCalStructuredProperties(main, "freebusy")
				if len(properties) != 2 || properties[0].Parameters["fbtype"] == properties[1].Parameters["fbtype"] {
					t.Errorf("repeated FREEBUSY = %+v", properties)
				}
			case "vtimezone-extended":
				var zone strictJCalStructuredComponent
				for _, component := range reference.Components {
					if component.Name == "vtimezone" {
						zone = component
					}
				}
				if zone.Name != "vtimezone" || len(zone.Properties) != 3 || len(zone.Components) != 2 || main.Name != "vevent" || len(main.Properties) != 6 {
					t.Errorf("extended timezone structure = %+v / %+v", zone, main)
				}
				daylight := zone.Components[1]
				if daylight.Name != "daylight" || len(strictJCalStructuredProperties(daylight, "rdate")[0].Values) != 2 {
					t.Errorf("DAYLIGHT structure = %+v", daylight)
				}
			}
		})
	}
}

func TestStrictJCalComponentReferenceMutations(t *testing.T) {
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "VJOURNAL STATUS", fixture: "vjournal-date", old: `["status",{},"text","FINAL"]`, new: `["status",{},"text","DRAFT"]`},
		{name: "VJOURNAL CATEGORIES structure", fixture: "vjournal-date", old: `"text","Notes","Work"`, new: `"text",["Notes","Work"]`},
		{name: "VJOURNAL DESCRIPTION", fixture: "vjournal-date", old: "Journal, details", new: "Changed"},
		{name: "VJOURNAL COUNT", fixture: "vjournal-recurrence", old: `"count":3.0`, new: `"count":4.0`},
		{name: "VJOURNAL RDATE", fixture: "vjournal-recurrence", old: "2026-02-05", new: "2026-02-06"},
		{name: "VJOURNAL EXDATE type", fixture: "vjournal-recurrence", old: `["exdate",{},"date","2026-02-03"]`, new: `["exdate",{},"date-time","2026-02-03T00:00:00"]`},
		{name: "FREEBUSY FBTYPE", fixture: "vfreebusy-publish", old: `"fbtype":"BUSY-UNAVAILABLE"`, new: `"fbtype":"BUSY"`},
		{name: "FREEBUSY PERIOD order", fixture: "vfreebusy-publish", old: `["2026-02-02T09:00:00Z","2026-02-02T09:30:00Z"]`, new: `["2026-02-02T09:30:00Z","2026-02-02T09:00:00Z"]`},
		{name: "FREEBUSY ALTREP", fixture: "vfreebusy-publish", old: "https://example.test/helpdesk.vcf", new: "https://example.test/changed.vcf"},
		{name: "repeated FREEBUSY loss", fixture: "vfreebusy-repeated", old: `["freebusy",{"fbtype":"BUSY-TENTATIVE"},"period",["2026-02-02T09:30:00Z","2026-02-02T09:45:00Z"]],`, new: ""},
		{name: "repeated FBTYPE", fixture: "vfreebusy-repeated", old: `"fbtype":"BUSY-TENTATIVE"`, new: `"fbtype":"FREE"`},
		{name: "TZURL", fixture: "vtimezone-extended", old: "https://example.test/timezones/extended.ics", new: "https://example.test/timezones/changed.ics"},
		{name: "timezone offset", fixture: "vtimezone-extended", old: `["tzoffsetto",{},"utc-offset","-05:00"]`, new: `["tzoffsetto",{},"utc-offset","-06:00"]`},
		{name: "timezone RDATE", fixture: "vtimezone-extended", old: "2027-03-14T02:00:00", new: "2027-03-15T02:00:00"},
		{name: "event TZID", fixture: "vtimezone-extended", old: `"tzid":"Caldavtest-JCal-Extended-Zone"`, new: `"tzid":"Other-Zone"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			uid := "strict-jcal-component-mutation@example.test"
			reference := strictJCalPropertyReferenceDecode(t, strictJCalComponentReferenceDocument(uid, test.fixture))
			body := string(strictJCalComponentReferenceDocument(uid, test.fixture))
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

func TestStrictJCalComponentPlainMutations(t *testing.T) {
	uid := "strict-jcal-component-plain-mutation@example.test"
	for _, test := range []struct {
		name    string
		fixture string
		old     string
		new     string
	}{
		{name: "VJOURNAL escaped comma", fixture: "vjournal-date", old: `Journal\, details`, new: "Journal, details"},
		{name: "VJOURNAL CATEGORIES", fixture: "vjournal-date", old: "CATEGORIES:Notes,Work", new: "CATEGORIES:Notes"},
		{name: "VJOURNAL RDATE type", fixture: "vjournal-recurrence", old: "RDATE;VALUE=DATE:", new: "RDATE:"},
		{name: "VJOURNAL COUNT", fixture: "vjournal-recurrence", old: "COUNT=3", new: "COUNT=0"},
		{name: "FREEBUSY FBTYPE", fixture: "vfreebusy-publish", old: ";FBTYPE=BUSY-UNAVAILABLE", new: ""},
		{name: "FREEBUSY zero duration", fixture: "vfreebusy-publish", old: "PT15M", new: "PT0S"},
		{name: "repeated FREEBUSY loss", fixture: "vfreebusy-repeated", old: "FREEBUSY;FBTYPE=BUSY-TENTATIVE:20260202T093000Z/20260202T094500Z\r\n", new: ""},
		{name: "TZURL loss", fixture: "vtimezone-extended", old: "TZURL:https://example.test/timezones/extended.ics\r\n", new: ""},
		{name: "event DTEND TZID", fixture: "vtimezone-extended", old: "DTEND;TZID=Caldavtest-JCal-Extended-Zone:", new: "DTEND:"},
		{name: "timezone RDATE", fixture: "vtimezone-extended", old: "20270314T020000", new: "20270315T020000"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fixture strictJCalValueFixture
			for _, candidate := range strictJCalComponentFixtures() {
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

type strictJCalComponentFakeObject struct {
	body    []byte
	uid     string
	fixture string
}

type strictJCalComponentFake struct {
	mu                sync.Mutex
	calendars         map[string]string
	objects           map[string]strictJCalComponentFakeObject
	unsupported       map[string]bool
	hidden            map[string]bool
	componentsPresent bool
	fault             string
	faultFixture      string
	normalize         bool
	textAdvertised    bool
	jcalAdvertised    bool
	puts              int
	gets              int
}

func newStrictJCalComponentFake() *strictJCalComponentFake {
	return &strictJCalComponentFake{
		calendars: map[string]string{}, objects: map[string]strictJCalComponentFakeObject{},
		unsupported: map[string]bool{}, hidden: map[string]bool{}, componentsPresent: true,
		textAdvertised: true, jcalAdvertised: true,
	}
}

func strictJCalComponentReferenceUID(body []byte) string {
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

func strictJCalComponentFakeComponent(path string) string {
	if strings.Contains(path, "vjournal") {
		return "VJOURNAL"
	}
	if strings.Contains(path, "vfreebusy") {
		return "VFREEBUSY"
	}
	return "VEVENT"
}

func (f *strictJCalComponentFake) writeSupportedCalendarComponents(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	status := 404
	if f.componentsPresent {
		status = 200
	}
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if f.componentsPresent {
		component := f.calendars[path]
		if f.hidden[component] {
			component = "VEVENT"
			if f.calendars[path] == "VEVENT" {
				component = "VJOURNAL"
			}
		}
		_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, component)
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, status)
}

func (f *strictJCalComponentFake) writeSupportedCalendarData(w http.ResponseWriter, path string) {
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

func strictJCalComponentReferenceMutate(body []byte, fault string) []byte {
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
	main := strictJCalComponentReferenceMainArray(root)
	switch fault {
	case "journal-mutation":
		strictJCalPropertyReferenceProperty(main, "status")[3] = "DRAFT"
	case "recurrence-mutation":
		strictJCalPropertyReferenceProperty(main, "rrule")[3].(map[string]any)["count"] = json.Number("4")
	case "freebusy-mutation":
		strictJCalPropertyReferenceProperty(main, "freebusy")[1].(map[string]any)["fbtype"] = "BUSY"
	case "repeated-loss":
		properties := main[1].([]any)
		filtered := properties[:0]
		seen := 0
		for _, rawProperty := range properties {
			property := rawProperty.([]any)
			if property[0] == "freebusy" {
				seen++
				if seen == 2 {
					continue
				}
			}
			filtered = append(filtered, rawProperty)
		}
		main[1] = filtered
	case "timezone-loss":
		components := root[2].([]any)
		filtered := components[:0]
		for _, rawComponent := range components {
			if rawComponent.([]any)[0] != "vtimezone" {
				filtered = append(filtered, rawComponent)
			}
		}
		root[2] = filtered
	case "value-leak":
		strictJCalPropertyReferenceProperty(main, "url")[1].(map[string]any)["value"] = "URI"
	}
	mutated, err := json.Marshal(root)
	if err != nil {
		return []byte(`["vcalendar",`)
	}
	return mutated
}

func (f *strictJCalComponentFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		component := strictJCalComponentFakeComponent(path)
		if f.unsupported[component] {
			w.WriteHeader(403)
			return
		}
		f.calendars[path] = component
		w.WriteHeader(201)
	case "PUT":
		body, _ := io.ReadAll(r.Body)
		f.puts++
		name := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".ics")
		if f.fault == "reject-source" && name == f.faultFixture {
			w.WriteHeader(403)
			return
		}
		f.objects[path] = strictJCalComponentFakeObject{body: append([]byte(nil), body...), uid: strictJCalComponentReferenceUID(body), fixture: name}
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
			payload := strictJCalComponentReferenceDocument(object.uid, object.fixture)
			if object.fixture == f.faultFixture {
				payload = strictJCalComponentReferenceMutate(payload, f.fault)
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
		if object.fixture == f.faultFixture {
			switch f.fault {
			case "source-mutation":
				body = []byte(strings.Replace(string(body), "Journal summary", "Changed", 1))
			case "source-type":
				body = []byte(strings.Replace(string(body), "RDATE;VALUE=DATE:", "RDATE;VALUE=DATE-TIME:", 1))
			}
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write(body)
	case "PROPFIND":
		body, _ := io.ReadAll(r.Body)
		_, exists := f.calendars[path]
		if exists && strings.Contains(string(body), "supported-calendar-component-set") {
			f.writeSupportedCalendarComponents(w, path)
			return
		}
		if exists && strings.Contains(string(body), "supported-calendar-data") {
			f.writeSupportedCalendarData(w, path)
			return
		}
		w.WriteHeader(404)
	case "DELETE":
		if _, exists := f.calendars[path]; exists {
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

func runStrictJCalComponentFakeCase(t *testing.T, setup func(*strictJCalComponentFake)) (*strictJCalComponentFake, []harness.Result) {
	t.Helper()
	fake := newStrictJCalComponentFake()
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
	registerStrictJCalComponents(runner)
	runner.RunSelected(context.Background(), []string{"19e.19e-jcal-remaining-components"})
	return fake, results.Snapshot()
}

func TestStrictJCalComponentEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictJCalComponentFake)
		want       harness.Status
		wantDetail string
		wantPuts   int
		wantGets   int
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 5, wantGets: 10},
		{name: "normalized", setup: func(fake *strictJCalComponentFake) {
			fake.normalize = true
		}, want: harness.StatusPass, wantPuts: 5, wantGets: 10},
		{name: "component set absent", setup: func(fake *strictJCalComponentFake) {
			fake.componentsPresent = false
		}, want: harness.StatusPass, wantPuts: 5, wantGets: 10},
		{name: "VJOURNAL unavailable", setup: func(fake *strictJCalComponentFake) {
			fake.unsupported["VJOURNAL"] = true
		}, want: harness.StatusPass, wantDetail: "VJOURNAL variants skipped", wantPuts: 3, wantGets: 6},
		{name: "VJOURNAL hidden", setup: func(fake *strictJCalComponentFake) {
			fake.hidden["VJOURNAL"] = true
		}, want: harness.StatusPass, wantDetail: "VJOURNAL variants skipped", wantPuts: 3, wantGets: 6},
		{name: "VFREEBUSY unavailable", setup: func(fake *strictJCalComponentFake) {
			fake.unsupported["VFREEBUSY"] = true
		}, want: harness.StatusPass, wantDetail: "VFREEBUSY variants skipped", wantPuts: 3, wantGets: 6},
		{name: "VEVENT unavailable", setup: func(fake *strictJCalComponentFake) {
			fake.unsupported["VEVENT"] = true
		}, want: harness.StatusPass, wantDetail: "VEVENT variants skipped", wantPuts: 4, wantGets: 8},
		{name: "all components unavailable", setup: func(fake *strictJCalComponentFake) {
			fake.unsupported["VJOURNAL"] = true
			fake.unsupported["VFREEBUSY"] = true
			fake.unsupported["VEVENT"] = true
		}, want: harness.StatusSkip, wantDetail: "no jCal component fixtures supported"},
		{name: "text calendar not advertised", setup: func(fake *strictJCalComponentFake) {
			fake.textAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "no jCal component fixtures supported"},
		{name: "jCal not advertised", setup: func(fake *strictJCalComponentFake) {
			fake.jcalAdvertised = false
		}, want: harness.StatusSkip, wantDetail: "no jCal component fixtures supported"},
		{name: "source rejected", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "reject-source"
			fake.faultFixture = "vjournal-date"
		}, want: harness.StatusFail, wantDetail: "source PUT", wantPuts: 1},
		{name: "GET status", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "get-status"
			fake.faultFixture = "vjournal-recurrence"
		}, want: harness.StatusFail, wantDetail: "HTTP 400", wantPuts: 2, wantGets: 3},
		{name: "GET media", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "get-media"
			fake.faultFixture = "vfreebusy-publish"
		}, want: harness.StatusFail, wantDetail: "media type", wantPuts: 3, wantGets: 5},
		{name: "malformed JSON", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "malformed"
			fake.faultFixture = "vfreebusy-repeated"
		}, want: harness.StatusFail, wantDetail: "invalid jCal", wantPuts: 4, wantGets: 7},
		{name: "VJOURNAL mutation", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "journal-mutation"
			fake.faultFixture = "vjournal-date"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 1, wantGets: 1},
		{name: "recurrence mutation", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "recurrence-mutation"
			fake.faultFixture = "vjournal-recurrence"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 2, wantGets: 3},
		{name: "FREEBUSY mutation", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "freebusy-mutation"
			fake.faultFixture = "vfreebusy-publish"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 3, wantGets: 5},
		{name: "VALUE leak", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "value-leak"
			fake.faultFixture = "vfreebusy-publish"
		}, want: harness.StatusFail, wantDetail: "VALUE", wantPuts: 3, wantGets: 5},
		{name: "repeated FREEBUSY loss", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "repeated-loss"
			fake.faultFixture = "vfreebusy-repeated"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 4, wantGets: 7},
		{name: "timezone loss", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "timezone-loss"
			fake.faultFixture = "vtimezone-extended"
		}, want: harness.StatusFail, wantDetail: "differs from the source", wantPuts: 5, wantGets: 9},
		{name: "source mutation", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "source-mutation"
			fake.faultFixture = "vjournal-date"
		}, want: harness.StatusFail, wantDetail: "source iCalendar changed semantically", wantPuts: 1, wantGets: 2},
		{name: "source type mutation", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "source-type"
			fake.faultFixture = "vjournal-recurrence"
		}, want: harness.StatusFail, wantDetail: "invalid returned iCalendar", wantPuts: 2, wantGets: 4},
		{name: "source GET status", setup: func(fake *strictJCalComponentFake) {
			fake.fault = "source-status"
			fake.faultFixture = "vtimezone-extended"
		}, want: harness.StatusFail, wantDetail: "source preservation", wantPuts: 5, wantGets: 10},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake, items := runStrictJCalComponentFakeCase(t, profile.setup)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("jCal component result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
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
