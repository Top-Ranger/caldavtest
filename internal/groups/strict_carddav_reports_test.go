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

type strictCardMultigetFakeObject struct {
	body    []byte
	fn      string
	version string
}

type strictCardMultigetFake struct {
	mu          sync.Mutex
	collections map[string]bool
	objects     map[string]strictCardMultigetFakeObject
	acls        map[string]string
	secondUser  bool
	fault       string
	whitespace  bool
	puts        int
	reports     int
	depthErrors int
}

func newStrictCardMultigetFake() *strictCardMultigetFake {
	return &strictCardMultigetFake{collections: map[string]bool{}, objects: map[string]strictCardMultigetFakeObject{}, acls: map[string]string{}}
}

func strictCardMultigetFakePath(path string) string {
	if path == "/" {
		return path
	}
	return strings.TrimSuffix(path, "/")
}

func strictCardMultigetFakeSecond(r *http.Request) bool {
	user, _, _ := r.BasicAuth()
	return user == "bob"
}

func (f *strictCardMultigetFake) denied(path string, second bool) bool {
	if !second {
		return false
	}
	if strings.Contains(f.acls[path], "<D:deny>") {
		return true
	}
	parent := path[:strings.LastIndex(path, "/")]
	return !strings.Contains(f.acls[parent], "<D:grant>")
}

func (f *strictCardMultigetFake) writePrincipal(w http.ResponseWriter, r *http.Request) {
	principal := "/principals/alice/"
	if strictCardMultigetFakeSecond(r) {
		principal = "/principals/bob/"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:current-user-principal><D:href>%s</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, principal)
}

func (f *strictCardMultigetFake) writeAddressData(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-address-data/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, path)
}

func strictCardMultigetFakeSuccess(r *http.Request, path string, object strictCardMultigetFakeObject, whitespace bool) string {
	href := path
	if whitespace {
		href = "  http://" + r.Host + path + "  "
	}
	return fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, xmlEsc(string(object.body)))
}

func strictCardMultigetFakeError(r *http.Request, path string, code int, object strictCardMultigetFakeObject, fault string, whitespace bool) string {
	href := path
	if whitespace {
		href = "  http://" + r.Host + path + "  "
	}
	if fault == "error-in-propstat" {
		return fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag/></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response>`, href, code)
	}
	data := ""
	if fault == "error-data-leak" {
		body := object.body
		if len(body) == 0 {
			body = strictCollationCardBody("3.0", "missing@caldavtest.local", "Missing Card")
		}
		data = fmt.Sprintf(`<D:propstat><D:prop><C:address-data>%s</C:address-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`, xmlEsc(string(body)))
	}
	return fmt.Sprintf(`<D:response><D:href>%s</D:href>%s<D:status>HTTP/1.1 %d Status</D:status></D:response>`, href, data, code)
}

func (f *strictCardMultigetFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strictCardMultigetFakePath(r.URL.Path)
	second := strictCardMultigetFakeSecond(r)
	switch r.Method {
	case "MKCOL":
		f.collections[path] = true
		w.WriteHeader(201)
	case "PROPFIND":
		if path == "/" {
			f.writePrincipal(w, r)
			return
		}
		if !f.collections[path] {
			w.WriteHeader(404)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "supported-address-data") {
			f.writeAddressData(w, path)
			return
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href></D:response></D:multistatus>`, path)
	case "PUT":
		f.puts++
		parent := path[:strings.LastIndex(path, "/")]
		if !f.collections[parent] {
			w.WriteHeader(404)
			return
		}
		contentType, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		version := parameters["version"]
		if version == "" {
			version = "3.0"
		}
		if err != nil || !strings.EqualFold(contentType, "text/vcard") || version != "3.0" {
			w.WriteHeader(403)
			return
		}
		body, _ := io.ReadAll(r.Body)
		fns := strictExtensionProperties(body, "VCARD", "FN")
		versions := strictExtensionProperties(body, "VCARD", "VERSION")
		if len(fns) != 1 || len(versions) != 1 || versions[0].Value != version {
			w.WriteHeader(400)
			return
		}
		f.objects[path] = strictCardMultigetFakeObject{body: append([]byte(nil), body...), fn: fns[0].Value, version: version}
		w.WriteHeader(201)
	case "GET":
		object, ok := f.objects[path]
		if !ok || f.denied(path, second) {
			status := 403
			if !ok {
				status = 404
			}
			w.WriteHeader(status)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(object.body)
	case "ACL":
		body, _ := io.ReadAll(r.Body)
		f.acls[path] = string(body)
		w.WriteHeader(200)
	case "REPORT":
		if !f.collections[path] {
			w.WriteHeader(404)
			return
		}
		f.reports++
		if r.Header.Get("Depth") != "0" {
			f.depthErrors++
		}
		if f.fault == "top-level-error" || second && !strings.Contains(f.acls[path], "<D:grant>") {
			w.WriteHeader(403)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		root, err := strictParseXML(payload)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		var responses []string
		requested := map[string]bool{}
		for _, hrefNode := range strictXMLChildren(root, davNamespace, "href") {
			href := strictXMLText(hrefNode)
			objectPath := strictHrefPath(href)
			requested[objectPath] = true
			object, exists := f.objects[objectPath]
			parent := objectPath[:strings.LastIndex(objectPath, "/")]
			code := 0
			switch {
			case !exists:
				code = 404
				if f.fault == "missing-not-404" {
					code = 403
				}
			case parent != path:
				code = 403
			case second && strings.Contains(f.acls[objectPath], "<D:deny>") && f.fault != "report-ignores-deny":
				code = 403
			case second && !strings.Contains(f.acls[parent], "<D:grant>"):
				code = 403
			case f.fault == "accessible-error":
				code = 403
			}
			if code != 0 {
				if f.fault == "omit-error-response" {
					continue
				}
				responses = append(responses, strictCardMultigetFakeError(r, objectPath, code, object, f.fault, f.whitespace))
				continue
			}
			responses = append(responses, strictCardMultigetFakeSuccess(r, objectPath, object, f.whitespace))
		}
		if f.fault == "over-return" {
			for objectPath, object := range f.objects {
				if strings.HasPrefix(objectPath, path+"/") && !requested[objectPath] {
					responses = append(responses, strictCardMultigetFakeSuccess(r, objectPath, object, f.whitespace))
				}
			}
		}
		if f.whitespace {
			for left, right := 0, len(responses)-1; left < right; left, right = left+1, right-1 {
				responses[left], responses[right] = responses[right], responses[left]
			}
		}
		if f.fault == "duplicate-response" && len(responses) > 0 {
			responses = append(responses, responses[0])
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">`+strings.Join(responses, "")+`</D:multistatus>`)
	case "DELETE":
		delete(f.objects, path)
		delete(f.collections, path)
		delete(f.acls, path)
		prefix := path + "/"
		for objectPath := range f.objects {
			if strings.HasPrefix(objectPath, prefix) {
				delete(f.objects, objectPath)
			}
		}
		for aclPath := range f.acls {
			if strings.HasPrefix(aclPath, prefix) {
				delete(f.acls, aclPath)
			}
		}
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func runStrictCardMultigetFakeCase(t *testing.T, secondUser bool, fault string, whitespace bool) (*strictCardMultigetFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardMultigetFake()
	fake.secondUser = secondUser
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	options := harness.Options{Client: cl, Features: &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"}, CurrentPrincipal: "/principals/alice/",
	}, Results: &harness.Results{}, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}}
	if secondUser {
		cl2, err := client.New(config.ClientConfig{Server: srv.URL, User: "bob", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		options.Client2 = cl2
		options.Features.HasACL = true
		options.Features.HasSecondUser = true
		options.Features.DAVTokens["acl"] = true
	}
	runner := harness.New(options)
	registerStrictCardMultiget(runner)
	runner.RunSelected(context.Background(), []string{"19e.4a-carddav-multiget-href-errors"})
	return fake, options.Results.Snapshot()
}

func TestStrictCardMultigetEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		secondUser bool
		fault      string
		whitespace bool
		want       harness.Status
	}{
		{name: "compliant", want: harness.StatusPass},
		{name: "whitespace reordered absolute hrefs", whitespace: true, want: harness.StatusPass},
		{name: "compliant second-user ACL", secondUser: true, want: harness.StatusPass},
		{name: "missing wrong status", fault: "missing-not-404", want: harness.StatusFail},
		{name: "error only in propstat", fault: "error-in-propstat", want: harness.StatusFail},
		{name: "error address data leak", fault: "error-data-leak", want: harness.StatusFail},
		{name: "omitted error response", fault: "omit-error-response", want: harness.StatusFail},
		{name: "over-return", fault: "over-return", want: harness.StatusFail},
		{name: "duplicate response", fault: "duplicate-response", want: harness.StatusFail},
		{name: "top-level error", fault: "top-level-error", want: harness.StatusFail},
		{name: "accessible href error", fault: "accessible-error", want: harness.StatusFail},
		{name: "report ignores object deny", secondUser: true, fault: "report-ignores-deny", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardMultigetFakeCase(t, probe.secondUser, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("CardDAV multiget result = %+v, want %s", items, probe.want)
			}
			wantPuts, wantReports := 3, 4
			if probe.secondUser {
				wantPuts, wantReports = 4, 5
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != wantPuts {
				t.Errorf("PUT count = %d, want %d", fake.puts, wantPuts)
			}
			if fake.reports != wantReports {
				t.Errorf("REPORT count = %d, want %d", fake.reports, wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("multiget Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.collections) != 0 || len(fake.objects) != 0 || len(fake.acls) != 0 {
				t.Errorf("CardDAV multiget fixtures leaked: collections=%v objects=%v acls=%v", fake.collections, fake.objects, fake.acls)
			}
		})
	}
}
