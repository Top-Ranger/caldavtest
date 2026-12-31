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
)

type strictBoundaryFake struct {
	mu              sync.Mutex
	addressbooks    map[string]bool
	objects         map[string][]byte
	versions        map[string]bool
	propertyPresent bool
	rejectStorage   bool
	mode            string
	puts            int
	gets            int
}

func newStrictBoundaryFake(mode string) *strictBoundaryFake {
	return &strictBoundaryFake{
		addressbooks: map[string]bool{}, objects: map[string][]byte{},
		versions: map[string]bool{"3.0": true, "4.0": true}, propertyPresent: true, mode: mode,
	}
}

func strictBoundaryFakeVersion(body []byte) string {
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "VERSION:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "VERSION:"))
		}
	}
	return ""
}

func (f *strictBoundaryFake) writeSupportedAddressData(w http.ResponseWriter, path string) {
	code := 200
	if !f.propertyPresent {
		code = 404
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data>`, path)
	if code == 200 {
		for _, version := range []string{"3.0", "4.0"} {
			if f.versions[version] {
				_, _ = fmt.Fprintf(w, `<C:address-data-type content-type="text/vcard" version="%s"/>`, version)
			}
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-address-data></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
}

func (f *strictBoundaryFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
			f.writeSupportedAddressData(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		slash := strings.LastIndex(path, "/")
		if slash < 0 || !f.addressbooks[path[:slash]] {
			w.WriteHeader(404)
			return
		}
		contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		version := parameters["version"]
		if version == "" {
			version = "3.0"
		}
		if err != nil || !strings.EqualFold(contentType, "text/vcard") || !f.versions[version] {
			w.WriteHeader(415)
			return
		}
		if f.rejectStorage {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(201)
	case "GET":
		accept := r.Header.Get("Accept")
		if accept != "" {
			f.gets++
		}
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		version := strictBoundaryFakeVersion(body)
		if version == "" {
			version = "3.0"
		}
		if accept != "" {
			_, parameters, err := mime.ParseMediaType(accept)
			if err == nil && parameters["version"] != "" {
				version = parameters["version"]
			}
		}
		if f.mode != "" {
			body = strictBoundaryReferenceNormalize(body, version, f.mode)
		}
		w.Header().Set("Content-Type", "text/vcard; version="+version)
		w.WriteHeader(200)
		_, _ = w.Write(body)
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

func runStrictBoundaryFakeCase(t *testing.T, mode string, setups ...func(*strictBoundaryFake)) (*strictBoundaryFake, []harness.Result) {
	t.Helper()
	fake := newStrictBoundaryFake(mode)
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
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictCardBoundaries(runner)
	runner.RunSelected(context.Background(), []string{"19e.14-carddav-valid-boundaries"})
	return fake, results.Snapshot()
}

func TestStrictBoundaryEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		mode       string
		setup      func(*strictBoundaryFake)
		want       harness.Status
		wantPuts   int
		wantGets   int
		wantDetail string
	}{
		{name: "compliant raw storage", want: harness.StatusPass, wantPuts: 14, wantGets: 14},
		{name: "semantic normalization", mode: "semantic", want: harness.StatusPass, wantPuts: 14, wantGets: 14},
		{name: "unfolded output is lexical only", mode: "unfolded", want: harness.StatusPass, wantPuts: 14, wantGets: 14, wantDetail: "longer than 75"},
		{name: "vCard 3 only", setup: func(fake *strictBoundaryFake) {
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, wantPuts: 6, wantGets: 6},
		{name: "vCard 4 only", setup: func(fake *strictBoundaryFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, wantPuts: 8, wantGets: 8},
		{name: "absent advertisement defaults to vCard 3", setup: func(fake *strictBoundaryFake) {
			fake.propertyPresent = false
		}, want: harness.StatusPass, wantPuts: 6, wantGets: 6},
		{name: "storage rejection fails", setup: func(fake *strictBoundaryFake) {
			fake.rejectStorage = true
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "PUT returned HTTP 403"},
		{name: "dropped extension property fails", mode: "drop-property", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "semantic properties differ"},
		{name: "duplicate singleton fails", mode: "duplicate-n", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "cardinality"},
		{name: "structured value mutation fails", mode: "mutate-org", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "semantic properties differ"},
		{name: "dropped language parameter fails", mode: "drop-parameter", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "semantic properties differ"},
		{name: "language value mutation fails", mode: "mutate-language", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "semantic properties differ"},
		{name: "date value mutation fails", mode: "mutate-date", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "semantic properties differ"},
		{name: "vCard 4 VERSION movement fails", mode: "move-version", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "VERSION is not immediately"},
		{name: "wrong returned version fails", mode: "wrong-version", want: harness.StatusFail, wantPuts: 14, wantGets: 14, wantDetail: "VERSION"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictBoundaryFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictBoundaryFakeCase(t, profile.mode, setups...)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("boundary result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("boundary fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
