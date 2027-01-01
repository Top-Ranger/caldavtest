package groups

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictRedirectBootstrapRequest struct {
	method        string
	path          string
	body          string
	authorization string
}

type strictRedirectBootstrapFake struct {
	mu         sync.Mutex
	fault      string
	service    string
	external   string
	finalReads int
	requests   []strictRedirectBootstrapRequest
}

func (f *strictRedirectBootstrapFake) serviceKind() string {
	if f.service == "" {
		return "caldav"
	}
	return f.service
}

func (f *strictRedirectBootstrapFake) token() string {
	if f.serviceKind() == "carddav" {
		return "addressbook"
	}
	return "calendar-access"
}

func strictRedirectBootstrapPrincipal(w http.ResponseWriter, href string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/final</D:href><D:propstat><D:prop><D:current-user-principal><D:href>` + href + `</D:href></D:current-user-principal></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
}

func (f *strictRedirectBootstrapFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, strictRedirectBootstrapRequest{method: r.Method, path: r.URL.EscapedPath(), body: string(body), authorization: r.Header.Get("Authorization")})
	wellKnown := "/.well-known/" + f.serviceKind()
	switch r.URL.EscapedPath() {
	case wellKnown:
		switch f.fault {
		case "no-redirect":
			strictRedirectBootstrapPrincipal(w, "../principals/alice/")
			return
		case "cross-origin":
			w.Header().Set("Location", f.external+"/final")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		case "missing-location":
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		case "unsupported-status":
			w.Header().Set("Location", "/dav/start")
			w.WriteHeader(http.StatusMultipleChoices)
			return
		}
		w.Header().Set("Location", "../dav/start")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusTemporaryRedirect)
	case "/dav/start":
		if f.fault == "cross-origin-chain" {
			w.Header().Set("Location", f.external+"/final")
			w.WriteHeader(http.StatusPermanentRedirect)
			return
		}
		location := "final"
		if f.fault == "query-redirect" {
			location = "final?signature=secret"
			if f.finalReads > 0 {
				location = "final?signature=secret2"
			}
		}
		w.Header().Set("Location", location)
		if f.fault == "cache-headers" {
			w.Header().Set("Cache-Control", "max-age=60")
		}
		w.WriteHeader(http.StatusPermanentRedirect)
	case "/dav/final":
		if r.Method == "OPTIONS" {
			switch f.fault {
			case "options-cross-origin":
				w.Header().Set("Location", f.external+"/final")
				w.WriteHeader(http.StatusTemporaryRedirect)
			case "wrong-dav":
				w.Header().Set("DAV", "1")
				w.WriteHeader(http.StatusOK)
			case "malformed-dav":
				w.Header().Set("DAV", "1, bad token")
				w.WriteHeader(http.StatusOK)
			case "options-status":
				w.WriteHeader(http.StatusInternalServerError)
			default:
				w.Header().Set("DAV", "1, "+f.token())
				w.WriteHeader(http.StatusOK)
			}
			return
		}
		f.finalReads++
		if f.fault == "cache-redirect" && f.finalReads > 1 {
			w.Header().Set("Location", "other")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		if f.fault == "missing-principal" {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"></D:multistatus>`))
			return
		}
		if f.fault == "malformed" {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte("not-xml"))
			return
		}
		href := "../principals/alice/"
		if f.fault == "cross-origin-principal" {
			href = f.external + "/principals/alice/"
		}
		strictRedirectBootstrapPrincipal(w, href)
	case "/dav/other":
		strictRedirectBootstrapPrincipal(w, "../principals/alice/")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *strictRedirectBootstrapFake) snapshot() []strictRedirectBootstrapRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictRedirectBootstrapRequest(nil), f.requests...)
}

func strictRedirectBootstrapFeatures(service string) *discovery.Features {
	features := &discovery.Features{DAVTokens: map[string]bool{"1": true}}
	if service == "carddav" {
		features.HasAddressbook = true
		features.DAVTokens["addressbook"] = true
	} else {
		features.HasCalendar = true
		features.DAVTokens["calendar-access"] = true
	}
	return features
}

func runStrictRedirectBootstrapFakeCase(t *testing.T, fake *strictRedirectBootstrapFake, features *discovery.Features) []harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 52})
	runner.Register(harness.Group{Name: "strict-service-discovery", Cases: []harness.Case{strictRedirectBootstrapCase(nil)}})
	runner.RunSelected(context.Background(), []string{strictRedirectBootstrapCaseID})
	return results.Snapshot()
}

func TestStrictRedirectBootstrapEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		service      string
		fault        string
		gate         bool
		want         harness.Status
		wantDetail   string
		wantRequests int
	}{
		{name: "compliant caldav", want: harness.StatusPass, wantDetail: "redirects=2 cache-hit=true requests=4 principal=true dav=calendar-access", wantRequests: 5},
		{name: "cache headers", fault: "cache-headers", want: harness.StatusPass, wantDetail: "declared Cache-Control: max-age=60", wantRequests: 5},
		{name: "compliant carddav", service: "carddav", want: harness.StatusPass, wantDetail: "dav=addressbook", wantRequests: 5},
		{name: "cross-origin principal", fault: "cross-origin-principal", want: harness.StatusPass, wantDetail: "principal URL is cross-origin and was not dereferenced", wantRequests: 5},
		{name: "no redirect", fault: "no-redirect", want: harness.StatusFail, wantDetail: "remained at the well-known URI", wantRequests: 1},
		{name: "missing location", fault: "missing-location", want: harness.StatusFail, wantDetail: "omitted a valid Location", wantRequests: 1},
		{name: "unsupported status", fault: "unsupported-status", want: harness.StatusFail, wantDetail: "unsupported redirect HTTP 300", wantRequests: 1},
		{name: "missing final service dav token", fault: "wrong-dav", want: harness.StatusPass, wantDetail: "omitted DAV token calendar-access", wantRequests: 5},
		{name: "malformed dav", fault: "malformed-dav", want: harness.StatusFail, wantDetail: "malformed DAV token", wantRequests: 5},
		{name: "options status", fault: "options-status", want: harness.StatusFail, wantDetail: "final OPTIONS returned HTTP 500", wantRequests: 5},
		{name: "cache redirect", fault: "cache-redirect", want: harness.StatusFail, wantDetail: "account cache did not reuse the final service identity and URL", wantRequests: 5},
		{name: "missing principal", fault: "missing-principal", want: harness.StatusError, wantDetail: "bootstrap response has no current-user-principal", wantRequests: 3},
		{name: "malformed", fault: "malformed", want: harness.StatusError, wantDetail: "invalid bootstrap multistatus", wantRequests: 3},
		{name: "cross-origin", fault: "cross-origin", want: harness.StatusSkip, wantDetail: "left the configured origin", wantRequests: 1},
		{name: "cross-origin chain", fault: "cross-origin-chain", want: harness.StatusSkip, wantDetail: "left the configured origin", wantRequests: 2},
		{name: "options cross-origin", fault: "options-cross-origin", want: harness.StatusSkip, wantDetail: "final OPTIONS redirect left the configured origin", wantRequests: 5},
		{name: "registration gate", gate: true, want: harness.StatusSkip, wantDetail: "no CalDAV or CardDAV service advertised", wantRequests: 0},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var externalRequests atomic.Int32
			external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				externalRequests.Add(1)
				w.WriteHeader(http.StatusMultiStatus)
			}))
			defer external.Close()
			fake := &strictRedirectBootstrapFake{fault: profile.fault, service: profile.service, external: external.URL}
			features := strictRedirectBootstrapFeatures(profile.service)
			if profile.gate {
				features.HasCalendar = false
				features.HasAddressbook = false
			}
			items := runStrictRedirectBootstrapFakeCase(t, fake, features)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Errorf("result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if got := len(fake.snapshot()); got != profile.wantRequests {
				t.Errorf("requests = %d, want %d", got, profile.wantRequests)
			}
			if got := externalRequests.Load(); got != 0 {
				t.Errorf("external target received %d requests", got)
			}
		})
	}
}

func TestStrictRedirectBootstrapWire(t *testing.T) {
	fake := &strictRedirectBootstrapFake{}
	items := runStrictRedirectBootstrapFakeCase(t, fake, strictRedirectBootstrapFeatures(""))
	if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "SHOULD: 19f.4 caldav redirect 2 omitted Cache-Control") {
		t.Fatalf("results = %+v", items)
	}
	requests := fake.snapshot()
	want := []strictRedirectBootstrapRequest{
		{method: "PROPFIND", path: "/.well-known/caldav"},
		{method: "PROPFIND", path: "/dav/start"},
		{method: "PROPFIND", path: "/dav/final"},
		{method: "PROPFIND", path: "/dav/final"},
		{method: "OPTIONS", path: "/dav/final"},
	}
	if len(requests) != len(want) {
		t.Fatalf("requests = %+v", requests)
	}
	for index := range want {
		if requests[index].method != want[index].method || requests[index].path != want[index].path {
			t.Errorf("request %d = %+v, want %+v", index, requests[index], want[index])
		}
		if requests[index].authorization == "" {
			t.Errorf("request %d omitted Authorization", index)
		}
		if requests[index].method == "PROPFIND" && !strings.Contains(requests[index].body, "current-user-principal") {
			t.Errorf("request %d omitted current-user-principal", index)
		}
	}
	if requests[0].body != requests[1].body || requests[1].body != requests[2].body || requests[2].body != requests[3].body {
		t.Errorf("PROPFIND body was not preserved across redirects and cache reuse")
	}
}

func TestStrictRedirectBootstrapQueryURLNotReusedOrLogged(t *testing.T) {
	fake := &strictRedirectBootstrapFake{fault: "query-redirect"}
	items := runStrictRedirectBootstrapFakeCase(t, fake, strictRedirectBootstrapFeatures(""))
	if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "query-bearing final URL was rediscovered instead of reused") {
		t.Fatalf("results = %+v", items)
	}
	if strings.Contains(items[0].Detail, "signature") || strings.Contains(items[0].Detail, "secret") {
		t.Errorf("result exposed query credentials: %s", items[0].Detail)
	}
	if got := len(fake.snapshot()); got != 7 {
		t.Errorf("requests = %d, want 7", got)
	}
}

func TestStrictRedirectBootstrapRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictServiceDiscovery(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-service-discovery" || len(groups[0].Cases) != 5 {
		t.Fatalf("groups = %+v", groups)
	}
	found := 0
	for _, testCase := range groups[0].Cases {
		if testCase.ID == strictRedirectBootstrapCaseID {
			found++
			if testCase.Group != "strict-service-discovery" || testCase.Kind != harness.Positive {
				t.Errorf("case = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered case count = %d", found)
	}
}

func TestStrictRedirectStoppedReducedReferences(t *testing.T) {
	root, _ := url.Parse("https://example.test")
	for _, profile := range []struct {
		name        string
		status      int
		responseURL string
		location    string
		wantReduced bool
		wantError   bool
	}{
		{name: "relative same origin error", status: 307, responseURL: "https://example.test/.well-known/caldav", location: "../dav/", wantError: true},
		{name: "relative cross origin", status: 308, responseURL: "https://example.test/dav/start", location: "http://other.test/final", wantReduced: true},
		{name: "userinfo reduced", status: 307, responseURL: "https://example.test/dav/start", location: "https://alice@example.test/final", wantReduced: true},
		{name: "missing", status: 307, responseURL: "https://example.test/dav/start", wantError: true},
		{name: "status", status: 300, responseURL: "https://example.test/dav/start", location: "/final", wantError: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			reduced, err := strictRedirectStoppedReduced(root, profile.status, profile.responseURL, profile.location)
			if reduced != profile.wantReduced || (err != nil) != profile.wantError {
				t.Errorf("reduced/error = %t/%v, want %t/%t", reduced, err, profile.wantReduced, profile.wantError)
			}
		})
	}
}

func TestStrictRedirectSafeURL(t *testing.T) {
	got := strictRedirectSafeURL("https://alice:secret@example.test/dav/final?signature=secret#fragment")
	if got != "https://example.test/dav/final" || strings.Contains(got, "secret") {
		t.Errorf("safe URL = %q", got)
	}
}

func TestStrictRedirectBootstrapFeatureReference(t *testing.T) {
	features := strictRedirectBootstrapFeatures("carddav")
	testCase := strictRedirectBootstrapCase(nil)
	if !testCase.RequiresFunc(features) {
		t.Fatal("CardDAV feature gate rejected an advertised service")
	}
	features.HasAddressbook = false
	if testCase.RequiresFunc(features) {
		t.Fatal("feature gate accepted no advertised service")
	}
	if got := strictRedirectBootstrapFeatures("caldav").DAVTokens; !reflect.DeepEqual(got, map[string]bool{"1": true, "calendar-access": true}) {
		t.Errorf("CalDAV features = %v", got)
	}
}
