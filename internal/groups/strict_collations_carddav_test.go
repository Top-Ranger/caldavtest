package groups

import (
	"context"
	"fmt"
	"io"
	"mime"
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

type strictCollationCardFakeObject struct {
	uid     string
	fn      string
	version string
}

type strictCollationCardFake struct {
	mu                 sync.Mutex
	addressbooks       map[string]bool
	objects            map[string]strictCollationCardFakeObject
	optionalOctet      bool
	addressDataPresent bool
	addressVersions    map[string]bool
	fault              string
	whitespace         bool
	puts               int
	reports            int
	depthErrors        int
}

func newStrictCollationCardFake() *strictCollationCardFake {
	return &strictCollationCardFake{
		addressbooks: map[string]bool{}, objects: map[string]strictCollationCardFakeObject{},
		addressVersions: map[string]bool{"3.0": true},
	}
}

func strictCollationCardPreparedMatch(matchType, query, target string) bool {
	switch matchType {
	case "equals":
		return query == target
	case "starts-with":
		return strings.HasPrefix(target, query)
	case "ends-with":
		return strings.HasSuffix(target, query)
	default:
		return strings.Contains(target, query)
	}
}

func strictCollationCardFakeMatch(fault, collation, matchType, query, target string) bool {
	resolved := collation
	if resolved == "" || resolved == strictCollationDefault {
		resolved = strictCollationUnicode
		if fault == "default-ascii" {
			resolved = strictCollationASCII
		}
	}
	if fault == "ascii-unicode-fold" && resolved == strictCollationASCII {
		resolved = strictCollationUnicode
	}
	if fault == "octet-case-fold" && resolved == strictCollationOctet {
		resolved = strictCollationASCII
	}
	if matchType == "" {
		matchType = "contains"
	}
	if fault == "match-type-contains-always" {
		matchType = "contains"
	}
	if fault == "match-type-equals-always" {
		matchType = "equals"
	}
	if fault == "unicode-no-decomposition" && resolved == strictCollationUnicode {
		return strictCollationCardPreparedMatch(matchType, strictTestTitleOnlyPrepare(query), strictTestTitleOnlyPrepare(target))
	}
	if fault == "unicode-retilecase" && resolved == strictCollationUnicode {
		return strictCollationCardPreparedMatch(matchType, strings.ToUpper(strictTestUnicodePrepare(query)), strings.ToUpper(strictTestUnicodePrepare(target)))
	}
	return strictTestMatch(resolved, strictCollationUnicode, matchType, query, target)
}

func (f *strictCollationCardFake) writeCollations(w http.ResponseWriter, path string) {
	code := 200
	if f.fault == "missing-property" {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-collation-set>`, path)
	if code == 200 {
		if f.fault != "missing-ascii" {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationASCII)
		}
		if f.fault != "missing-unicode" {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationUnicode)
		}
		if f.optionalOctet {
			_, _ = fmt.Fprintf(w, `<C:supported-collation>%s</C:supported-collation>`, strictCollationOctet)
		}
		if f.fault == "wildcard" {
			_, _ = fmt.Fprint(w, `<C:supported-collation>i;*</C:supported-collation>`)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-collation-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictCollationCardFake) writeAddressData(w http.ResponseWriter, path string) {
	code := 200
	if !f.addressDataPresent {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if code == 200 {
		for _, version := range []string{"3.0", "4.0"} {
			if f.addressVersions[version] {
				_, _ = fmt.Fprintf(w, `<C:address-data-type content-type="text/vcard" version="%s"/>`, version)
			}
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictCollationCardFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case "MKCOL":
		f.addressbooks[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if !f.addressbooks[path] {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "supported-address-data") {
			f.writeAddressData(w, path)
			return
		}
		if strings.Contains(string(payload), "supported-collation-set") {
			f.writeCollations(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		if !f.addressbooks[path[:strings.LastIndex(path, "/")]] {
			w.WriteHeader(404)
			return
		}
		contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		version := parameters["version"]
		if version == "" {
			version = "3.0"
		}
		if err != nil || !strings.EqualFold(contentType, "text/vcard") || !f.addressVersions[version] {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		uids := strictExtensionProperties(body, "VCARD", "UID")
		fns := strictExtensionProperties(body, "VCARD", "FN")
		versions := strictExtensionProperties(body, "VCARD", "VERSION")
		if len(uids) != 1 || len(fns) != 1 || len(versions) != 1 || versions[0].Value != version {
			w.WriteHeader(400)
			return
		}
		f.objects[path] = strictCollationCardFakeObject{uid: uids[0].Value, fn: fns[0].Value, version: version}
		w.WriteHeader(201)
	case "GET":
		object, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(strictCollationCardBody(object.version, object.uid, object.fn))
	case "REPORT":
		if !f.addressbooks[path] {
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
		match := strictXMLDescendant(root, carddavNamespace, "text-match")
		if match == nil {
			w.WriteHeader(400)
			return
		}
		collation := strictXMLAttr(match, "", "collation")
		matchType := strictXMLAttr(match, "", "match-type")
		query := strictXMLText(match)
		var matched []string
		for objectPath, object := range f.objects {
			if !strings.HasPrefix(objectPath, path+"/") {
				continue
			}
			include := strictCollationCardFakeMatch(f.fault, collation, matchType, query, object.fn)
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
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`)
		for _, objectPath := range matched {
			object := f.objects[objectPath]
			_, _ = fmt.Fprintf(w, `<D:response><D:href>  http://%s%s  </D:href><D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, r.Host, objectPath, xmlEsc(string(strictCollationCardBody(object.version, object.uid, object.fn))))
		}
		_, _ = fmt.Fprint(w, `</D:multistatus>`)
	case "DELETE":
		delete(f.objects, path)
		delete(f.addressbooks, path)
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

func strictCollationCardExpectedCounts(includeOctet bool) (int, int) {
	probes := strictCollationCardProbes(includeOctet)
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

func runStrictCollationCardFakeCase(t *testing.T, setup func(*strictCollationCardFake), fault string, whitespace bool) (*strictCollationCardFake, []harness.Result) {
	t.Helper()
	fake := newStrictCollationCardFake()
	if setup != nil {
		setup(fake)
	}
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictCollationCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"19d.32b-carddav-mandatory-collations"})
	return fake, results.Snapshot()
}

func TestStrictCollationCardProbeVectors(t *testing.T) {
	for _, includeOctet := range []bool{false, true} {
		probes := strictCollationCardProbes(includeOctet)
		strictTestCollationProbes(t, "ab", strictCollationUnicode, probes)
		for i, probe := range probes {
			if probe.wantMatch {
				continue
			}
			marker := strictCollationMarker("ab", i)
			for _, value := range probe.values {
				fn := strictCollationProbeValue(probe, marker, value)
				if !strictTestMatch(strictCollationUnicode, strictCollationUnicode, "equals", fn, fn) {
					t.Errorf("%s exact-unicode control does not match itself", probe.name)
				}
			}
		}
	}
}

func TestStrictCollationCardEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		setup        func(*strictCollationCardFake)
		fault        string
		whitespace   bool
		want         harness.Status
		wantDetail   string
		includeOctet bool
	}{
		{name: "compliant mandatory default vcard three", want: harness.StatusPass, wantDetail: "optional CardDAV"},
		{name: "optional octet folded absolute href responses", setup: func(fake *strictCollationCardFake) { fake.optionalOctet = true }, whitespace: true, want: harness.StatusPass, includeOctet: true},
		{name: "vcard four only", setup: func(fake *strictCollationCardFake) {
			fake.addressDataPresent = true
			fake.addressVersions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass},
		{name: "missing ascii advertisement", fault: "missing-ascii", want: harness.StatusFail},
		{name: "missing unicode advertisement", fault: "missing-unicode", want: harness.StatusFail},
		{name: "wildcard advertisement", fault: "wildcard", want: harness.StatusFail},
		{name: "missing advertisement property", fault: "missing-property", want: harness.StatusFail},
		{name: "default incorrectly ascii", fault: "default-ascii", want: harness.StatusFail},
		{name: "ascii incorrectly unicode folds", fault: "ascii-unicode-fold", want: harness.StatusFail},
		{name: "octet incorrectly case folds", setup: func(fake *strictCollationCardFake) { fake.optionalOctet = true }, fault: "octet-case-fold", want: harness.StatusFail, includeOctet: true},
		{name: "unicode missing decomposition", fault: "unicode-no-decomposition", want: harness.StatusFail},
		{name: "unicode retilecases decomposition", fault: "unicode-retilecase", want: harness.StatusFail},
		{name: "match type always contains", fault: "match-type-contains-always", want: harness.StatusFail},
		{name: "match type always equals", fault: "match-type-equals-always", want: harness.StatusFail},
		{name: "over-return", fault: "over-return", want: harness.StatusFail},
		{name: "under-return", fault: "under-return", want: harness.StatusFail},
		{name: "duplicate response", fault: "duplicate-response", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCollationCardFakeCase(t, probe.setup, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CardDAV collation result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			wantPuts, wantReports := strictCollationCardExpectedCounts(probe.includeOctet)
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
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV collation fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
