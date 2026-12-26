package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictCollationCalendarFakeObject struct {
	uid     string
	summary string
}

type strictCollationCalendarFake struct {
	mu              sync.Mutex
	calendars       map[string]bool
	objects         map[string]strictCollationCalendarFakeObject
	optionalUnicode bool
	fault           string
	whitespace      bool
	puts            int
	reports         int
	depthErrors     int
}

func newStrictCollationCalendarFake() *strictCollationCalendarFake {
	return &strictCollationCalendarFake{calendars: map[string]bool{}, objects: map[string]strictCollationCalendarFakeObject{}}
}

func strictCollationCalendarFakeMatch(fault, collation, query, target string) bool {
	resolved := collation
	if resolved == "" || resolved == strictCollationDefault {
		resolved = strictCollationASCII
		if fault == "default-unicode" {
			resolved = strictCollationUnicode
		}
	}
	if fault == "ascii-unicode-fold" && resolved == strictCollationASCII {
		resolved = strictCollationUnicode
	}
	if fault == "octet-case-fold" && resolved == strictCollationOctet {
		resolved = strictCollationASCII
	}
	if fault == "unicode-no-decomposition" && resolved == strictCollationUnicode {
		return strings.Contains(strictTestTitleOnlyPrepare(target), strictTestTitleOnlyPrepare(query))
	}
	if fault == "unicode-retilecase" && resolved == strictCollationUnicode {
		return strings.Contains(strings.ToUpper(strictTestUnicodePrepare(target)), strings.ToUpper(strictTestUnicodePrepare(query)))
	}
	return strictTestMatch(resolved, strictCollationASCII, "contains", query, target)
}

func (f *strictCollationCalendarFake) writeCollations(w http.ResponseWriter, path string) {
	code := 200
	if f.fault == "missing-property" {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-collation-set>`, path)
	if code == 200 {
		if f.fault != "missing-ascii" {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationASCII)
		}
		if f.fault != "missing-octet" {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationOctet)
		}
		if f.optionalUnicode {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationUnicode)
		}
		if f.fault == "wildcard" {
			_, _ = fmt.Fprint(w, `<C:supported-collation>i;*</C:supported-collation>`)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-collation-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictCollationCalendarFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.calendars[path] = true
		w.WriteHeader(201)
	case "PUT":
		f.puts++
		if !f.calendars[path[:strings.LastIndex(path, "/")]] {
			w.WriteHeader(404)
			return
		}
		body, _ := io.ReadAll(r.Body)
		uids := strictExtensionProperties(body, "VEVENT", "UID")
		summaries := strictExtensionProperties(body, "VEVENT", "SUMMARY")
		if len(uids) != 1 || len(summaries) != 1 {
			w.WriteHeader(400)
			return
		}
		f.objects[path] = strictCollationCalendarFakeObject{uid: uids[0].Value, summary: summaries[0].Value}
		w.WriteHeader(201)
	case "GET":
		object, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(strictCollationCalendarBody(object.uid, object.summary))
	case "PROPFIND":
		if !f.calendars[path] {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "supported-collation-set") {
			f.writeCollations(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "REPORT":
		if !f.calendars[path] {
			w.WriteHeader(404)
			return
		}
		f.reports++
		if r.Header.Get("Depth") != "1" {
			f.depthErrors++
		}
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		match := strictXMLDescendant(root, caldavNamespace, "text-match")
		if match == nil {
			w.WriteHeader(400)
			return
		}
		collation := strictXMLAttr(match, "", "collation")
		query := strictXMLText(match)
		var matched []string
		for objectPath, object := range f.objects {
			if !strings.HasPrefix(objectPath, path+"/") {
				continue
			}
			include := strictCollationCalendarFakeMatch(f.fault, collation, query, object.summary)
			if f.fault == "over-return" {
				include = true
			}
			if f.fault == "under-return" {
				include = false
			}
			if include {
				matched = append(matched, objectPath)
			}
		}
		sort.Strings(matched)
		if f.whitespace {
			for left, right := 0, len(matched)-1; left < right; left, right = left+1, right-1 {
				matched[left], matched[right] = matched[right], matched[left]
			}
		}
		if f.fault == "duplicate-response" && len(matched) > 0 {
			matched = append(matched, matched[0])
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
		for _, objectPath := range matched {
			object := f.objects[objectPath]
			_, _ = fmt.Fprintf(w, `<D:response><D:href>  http://%s%s  </D:href><D:propstat><D:prop><C:calendar-data>%s</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, r.Host, objectPath, xmlEsc(string(strictCollationCalendarBody(object.uid, object.summary))))
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "DELETE":
		delete(f.objects, path)
		delete(f.calendars, path)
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

func strictCollationCalendarExpectedCounts(includeUnicode bool) (int, int) {
	probes := strictCollationCalendarProbes(includeUnicode)
	puts := 0
	reports := len(probes)
	for _, probe := range probes {
		puts += len(probe.values)
		if !probe.wantMatch {
			reports += len(probe.values)
		}
	}
	return puts, reports
}

func runStrictCollationCalendarFakeCase(t *testing.T, optionalUnicode bool, fault string, whitespace bool) (*strictCollationCalendarFake, []harness.Result) {
	t.Helper()
	fake := newStrictCollationCalendarFake()
	fake.optionalUnicode = optionalUnicode
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true,
		CalendarHome: "/calendars/", CalendarHomeSet: []string{"/calendars/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/calendars/"}})
	registerStrictCollationCalendar(runner)
	runner.RunSelected(context.Background(), []string{"19d.32a-caldav-mandatory-collations"})
	return fake, results.Snapshot()
}

func TestStrictCollationCalendarProbeVectors(t *testing.T) {
	for _, includeUnicode := range []bool{false, true} {
		probes := strictCollationCalendarProbes(includeUnicode)
		strictTestCollationProbes(t, "cc", strictCollationASCII, probes)
		for i, probe := range probes {
			if probe.wantMatch {
				continue
			}
			marker := strictCollationMarker("cc", i)
			for _, value := range probe.values {
				summary := strictCollationValue(marker, value)
				if !strictTestMatch(strictCollationOctet, strictCollationASCII, "contains", summary, summary) {
					t.Errorf("%s exact-octet control does not match itself", probe.name)
				}
			}
		}
	}
}

func TestStrictCollationCalendarEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name            string
		optionalUnicode bool
		fault           string
		whitespace      bool
		want            harness.Status
		wantDetail      string
	}{
		{name: "compliant mandatory", want: harness.StatusPass, wantDetail: "optional CalDAV"},
		{name: "optional unicode folded absolute href responses", optionalUnicode: true, whitespace: true, want: harness.StatusPass},
		{name: "missing ascii advertisement", fault: "missing-ascii", want: harness.StatusFail},
		{name: "missing octet advertisement", fault: "missing-octet", want: harness.StatusFail},
		{name: "wildcard advertisement", fault: "wildcard", want: harness.StatusFail},
		{name: "missing advertisement property", fault: "missing-property", want: harness.StatusFail},
		{name: "ascii incorrectly unicode folds", fault: "ascii-unicode-fold", want: harness.StatusFail},
		{name: "octet incorrectly case folds", fault: "octet-case-fold", want: harness.StatusFail},
		{name: "default incorrectly unicode", fault: "default-unicode", want: harness.StatusFail},
		{name: "over-return", fault: "over-return", want: harness.StatusFail},
		{name: "under-return", fault: "under-return", want: harness.StatusFail},
		{name: "duplicate response", fault: "duplicate-response", want: harness.StatusFail},
		{name: "unicode missing decomposition", optionalUnicode: true, fault: "unicode-no-decomposition", want: harness.StatusFail},
		{name: "unicode retilecases decomposition", optionalUnicode: true, fault: "unicode-retilecase", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCollationCalendarFakeCase(t, probe.optionalUnicode, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CalDAV collation result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			wantPuts, wantReports := strictCollationCalendarExpectedCounts(probe.optionalUnicode)
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != wantPuts {
				t.Errorf("PUT count = %d, want %d", fake.puts, wantPuts)
			}
			if fake.reports != wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Errorf("CalDAV collation fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
