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

type strictReportsFake struct {
	mu                      sync.Mutex
	collections             map[string]string
	objects                 map[string]string
	links                   map[string][]string
	principalHref           string
	omitReport              string
	skipExpansion           bool
	includePrincipalAllprop bool
	omitPrincipalAddress    bool
	principalAddressStatus  int
	expandReports           int
	expandedHrefCounts      []int
}

func newStrictReportsFake() *strictReportsFake {
	return &strictReportsFake{
		collections:   map[string]string{},
		objects:       map[string]string{},
		links:         map[string][]string{},
		principalHref: "/addressbooks/alice.vcf",
	}
}

func strictReportsWriteReport(w http.ResponseWriter, fake *strictReportsFake, report strictReportName) {
	if fake.omitReport == report.local {
		return
	}
	prefix := "D"
	if report.space == caldavNamespace {
		prefix = "C"
	} else if report.space == carddavNamespace {
		prefix = "A"
	}
	_, _ = fmt.Fprintf(w, `<%s:%s/>`, prefix, report.local)
}

func strictReportsWriteResourcetype(w http.ResponseWriter, kind string) {
	_, _ = fmt.Fprint(w, `<D:resourcetype>`)
	if kind == "calendar" || kind == "addressbook" {
		_, _ = fmt.Fprint(w, `<D:collection/>`)
	}
	if kind == "calendar" {
		_, _ = fmt.Fprint(w, `<C:calendar/>`)
	} else if kind == "addressbook" {
		_, _ = fmt.Fprint(w, `<A:addressbook/>`)
	}
	_, _ = fmt.Fprint(w, `</D:resourcetype>`)
}

func (f *strictReportsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCALENDAR":
		f.collections[path] = "calendar"
		w.WriteHeader(201)
	case "MKCOL":
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "addressbook") {
			f.collections[path] = "addressbook"
		} else {
			f.collections[path] = "collection"
		}
		w.WriteHeader(201)
	case "PUT":
		kind := "object"
		if index := strings.LastIndex(path, "/"); index > 0 {
			parent := f.collections[path[:index]]
			if parent == "addressbook" {
				kind = "addressbook-object"
			} else if parent == "calendar" {
				kind = "calendar-object"
			}
		}
		f.objects[path] = kind
		w.WriteHeader(201)
	case "PROPFIND":
		payload, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		if path == "/principals/alice" {
			w.WriteHeader(207)
			_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:A="urn:ietf:params:xml:ns:carddav"><D:response><D:href> /principals/alice/ </D:href><D:propstat><D:prop>`)
			if !f.omitPrincipalAddress && (strings.Contains(string(payload), "principal-address") || f.includePrincipalAllprop && strings.Contains(string(payload), "allprop")) {
				_, _ = fmt.Fprintf(w, `<A:principal-address><D:href> %s </D:href></A:principal-address>`, f.principalHref)
			} else {
				_, _ = fmt.Fprint(w, `<D:displayname>Alice</D:displayname>`)
			}
			status := f.principalAddressStatus
			if status == 0 {
				status = 200
			}
			_, _ = fmt.Fprintf(w, `</D:prop><D:status>HTTP/1.1 %d %s</D:status></D:propstat></D:response></D:multistatus>`, status, http.StatusText(status))
			return
		}
		kind, collection := f.collections[path]
		if !collection {
			kind = f.objects[path]
		}
		if kind == "" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:A="urn:ietf:params:xml:ns:carddav" xmlns:X="urn:caldavtest:test"><D:response><D:href> %s </D:href><D:propstat><D:prop>`, path)
		if strings.Contains(string(payload), "supported-report-set") {
			_, _ = fmt.Fprint(w, `<D:supported-report-set><D:supported-report><D:report>`)
			reports := strictCalDAVReports
			if kind == "calendar-object" {
				reports = strictCalDAVObjectReports
			}
			if strings.HasPrefix(kind, "addressbook") {
				reports = strictCardDAVReports
			}
			for _, report := range reports {
				strictReportsWriteReport(w, f, report)
			}
			for _, report := range strictExpandPropertyReport {
				strictReportsWriteReport(w, f, report)
			}
			_, _ = fmt.Fprint(w, `</D:report></D:supported-report></D:supported-report-set>`)
		}
		if strings.Contains(string(payload), "resourcetype") {
			strictReportsWriteResourcetype(w, kind)
		}
		if strings.Contains(string(payload), "report-link") {
			_, _ = fmt.Fprint(w, `<X:report-link>`)
			for _, href := range f.links[path] {
				_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, href)
			}
			_, _ = fmt.Fprint(w, `</X:report-link>`)
		}
		_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "PROPPATCH":
		payload, _ := io.ReadAll(r.Body)
		var patch struct {
			Set struct {
				Prop struct {
					Links struct {
						Hrefs []string `xml:"href"`
					} `xml:"report-link"`
				} `xml:"prop"`
			} `xml:"set"`
		}
		if err := xml.Unmarshal(payload, &patch); err != nil {
			w.WriteHeader(400)
			return
		}
		f.links[path] = patch.Set.Prop.Links.Hrefs
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:response><D:href>%s</D:href><D:propstat><D:prop><X:report-link/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path)
	case "REPORT":
		f.expandReports++
		hrefs := f.links[path]
		f.expandedHrefCounts = append(f.expandedHrefCounts, len(hrefs))
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:A="urn:ietf:params:xml:ns:carddav" xmlns:X="urn:caldavtest:test"><D:response><D:href> %s </D:href><D:propstat><D:prop><X:report-link>`, path)
		for _, href := range hrefs {
			if f.skipExpansion {
				_, _ = fmt.Fprintf(w, `<D:href>%s</D:href>`, href)
				continue
			}
			canonical := strictReportPath(href)
			kind := f.collections[canonical]
			if kind == "" {
				kind = f.objects[canonical]
			}
			_, _ = fmt.Fprintf(w, `<D:response><D:href> %s </D:href><D:propstat><D:prop>`, href)
			strictReportsWriteResourcetype(w, kind)
			_, _ = fmt.Fprint(w, `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
		}
		_, _ = fmt.Fprint(w, `</X:report-link></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	case "DELETE":
		delete(f.collections, path)
		delete(f.objects, path)
		delete(f.links, path)
		prefix := path + "/"
		for candidate := range f.collections {
			if strings.HasPrefix(candidate, prefix) {
				delete(f.collections, candidate)
				delete(f.links, candidate)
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

func runStrictReportsFakeCase(t *testing.T, id string, setups ...func(*strictReportsFake)) (*strictReportsFake, []harness.Result) {
	t.Helper()
	fake := newStrictReportsFake()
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
		DAVTokens:        map[string]bool{"calendar-access": true, "addressbook": true},
		HasCalendar:      true,
		CalendarHome:     "/calendars/",
		HasAddressbook:   true,
		AddressbookHome:  "/addressbooks/",
		CurrentPrincipal: "/principals/alice/",
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/addressbooks/", "/principals/"},
	})
	registerStrictReports(runner)
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func TestStrictCalDAVReportDiscoveryEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name          string
		omitReport    string
		skipExpansion bool
		want          harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "missing required report", omitReport: "calendar-query", want: harness.StatusFail},
		{name: "missing collection free busy report", omitReport: "free-busy-query", want: harness.StatusFail},
		{name: "hrefs not expanded", skipExpansion: true, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictReportsFakeCase(t, "19d.1-caldav-report-discovery", func(fake *strictReportsFake) {
				fake.omitReport = probe.omitReport
				fake.skipExpansion = probe.skipExpansion
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("CalDAV report result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.expandReports != 2 || len(fake.expandedHrefCounts) != 2 || fake.expandedHrefCounts[0] != 2 || fake.expandedHrefCounts[1] != 1 {
				t.Fatalf("expand reports=%d href counts=%v; want two reports with counts 2 and 1", fake.expandReports, fake.expandedHrefCounts)
			}
			if len(fake.collections) != 0 || len(fake.objects) != 0 || len(fake.links) != 0 {
				t.Fatalf("report fixtures leaked: collections=%v objects=%v links=%v", fake.collections, fake.objects, fake.links)
			}
		})
	}
}

func TestStrictExpandPropertyReportOptional(t *testing.T) {
	for _, id := range []string{"19d.1-caldav-report-discovery", "19e.1-carddav-report-discovery"} {
		t.Run(id, func(t *testing.T) {
			fake, items := runStrictReportsFakeCase(t, id, func(fake *strictReportsFake) {
				fake.omitReport = "expand-property"
			})
			if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "SHOULD:") || !strings.Contains(items[0].Detail, "expand-property") {
				t.Fatalf("report result = %+v, want optional-report PASS with SHOULD note", items)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.expandReports != 0 || len(fake.expandedHrefCounts) != 0 {
				t.Fatalf("expand reports=%d href counts=%v, want no expansion execution", fake.expandReports, fake.expandedHrefCounts)
			}
			if len(fake.collections) != 0 || len(fake.objects) != 0 || len(fake.links) != 0 {
				t.Fatalf("report fixtures leaked: collections=%v objects=%v links=%v", fake.collections, fake.objects, fake.links)
			}
		})
	}
}

func TestStrictValidPrincipalAddress(t *testing.T) {
	for _, value := range []string{"/addressbooks/alice.vcf", "https://example.test/addressbooks/alice.vcf"} {
		if !strictValidPrincipalAddress(value) {
			t.Errorf("valid principal address %q was rejected", value)
		}
	}
	for _, value := range []string{"", "relative.vcf", "https:///missing-host", "https://example.test/a b", "://bad"} {
		if strictValidPrincipalAddress(value) {
			t.Errorf("invalid principal address %q was accepted", value)
		}
	}
}

func TestStrictCardDAVReportDiscoveryEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name  string
		setup func(*strictReportsFake)
		want  harness.Status
		note  string
	}{
		{name: "compliant", want: harness.StatusPass},
		{
			name: "optional principal address absent",
			setup: func(fake *strictReportsFake) {
				fake.omitPrincipalAddress = true
			},
			want: harness.StatusPass,
			note: "optional property validation was skipped",
		},
		{
			name: "present principal address with failed propstat",
			setup: func(fake *strictReportsFake) {
				fake.principalAddressStatus = 500
			},
			want: harness.StatusFail,
		},
		{
			name: "missing required report",
			setup: func(fake *strictReportsFake) {
				fake.omitReport = "addressbook-query"
			},
			want: harness.StatusFail,
		},
		{
			name: "invalid principal address",
			setup: func(fake *strictReportsFake) {
				fake.principalHref = "https:///missing-host"
			},
			want: harness.StatusFail,
		},
		{
			name: "principal address in allprop",
			setup: func(fake *strictReportsFake) {
				fake.includePrincipalAllprop = true
			},
			want: harness.StatusPass,
			note: "SHOULD NOT",
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var setups []func(*strictReportsFake)
			if probe.setup != nil {
				setups = append(setups, probe.setup)
			}
			fake, items := runStrictReportsFakeCase(t, "19e.1-carddav-report-discovery", setups...)
			if len(items) != 1 || items[0].Status != probe.want || probe.note != "" && !strings.Contains(items[0].Detail, probe.note) {
				t.Fatalf("CardDAV report result = %+v, want %s and note %q", items, probe.want, probe.note)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.expandReports != 2 || len(fake.expandedHrefCounts) != 2 || fake.expandedHrefCounts[0] != 2 || fake.expandedHrefCounts[1] != 1 {
				t.Fatalf("expand reports=%d href counts=%v; want two reports with counts 2 and 1", fake.expandReports, fake.expandedHrefCounts)
			}
			if len(fake.collections) != 0 || len(fake.objects) != 0 || len(fake.links) != 0 {
				t.Fatalf("report fixtures leaked: collections=%v objects=%v links=%v", fake.collections, fake.objects, fake.links)
			}
		})
	}
}
