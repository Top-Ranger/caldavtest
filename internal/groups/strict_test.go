package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func TestStrictHasXMLElementChecksNamespaceAndWellFormedness(t *testing.T) {
	body := []byte(`<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:valid-calendar-object-resource/></D:error>`)
	found, err := strictHasXMLElement(body, caldavNamespace, "valid-calendar-object-resource")
	if err != nil || !found {
		t.Fatalf("matching element = %v, %v", found, err)
	}
	found, err = strictHasXMLElement(body, davNamespace, "valid-calendar-object-resource")
	if err != nil || found {
		t.Fatalf("wrong namespace matched = %v, %v", found, err)
	}
	for _, body := range []string{
		``,
		`   `,
		`<D:error xmlns:D="DAV:">`,
		`<D:error xmlns:D="DAV:"/><D:error xmlns:D="DAV:"/>`,
		`outside<D:error xmlns:D="DAV:"/>`,
		`<D:error xmlns:D="DAV:"/>outside`,
		`<D:error xmlns:D="DAV:"></D:multistatus>`,
	} {
		if _, err := strictHasXMLElement([]byte(body), davNamespace, "error"); err == nil {
			t.Errorf("malformed XML was accepted: %q", body)
		}
	}
}

func TestStrictNotePreconditionRemainsShouldLevel(t *testing.T) {
	got := runStrictHelper(t, func(ht *harness.T) {
		strictNotePrecondition(ht, "UNLOCK wrong token", nil, davNamespace, "lock-token-matches-request-uri")
	})
	if got.Status != harness.StatusPass || !strings.Contains(got.Detail, "SHOULD") {
		t.Fatalf("missing SHOULD-level precondition produced %+v", got)
	}
}

func TestAdvertisedPatchMediaTypes(t *testing.T) {
	h := http.Header{"Accept-Patch": []string{`application/xml; profile="a,b", text/calendar`, `application/merge-patch+json`}}
	formats, err := advertisedPatchMediaTypes(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(formats) != 3 || formats[0].kind != "application/xml" || formats[1].kind != "text/calendar" || formats[2].kind != "application/merge-patch+json" {
		t.Fatalf("formats = %+v", formats)
	}
	xmlFormat, ok := xmlPatchMediaType(formats)
	if !ok || xmlFormat.value != `application/xml; profile="a,b"` {
		t.Fatalf("XML format = %+v, %v", xmlFormat, ok)
	}
	if _, err := advertisedPatchMediaTypes(http.Header{"Accept-Patch": []string{`application/xml; profile="unterminated`}}); err == nil {
		t.Fatal("unterminated Accept-Patch parameter was accepted")
	}
}

func TestStrictProtectedPropupdateResponseAllowsHighLevel4xx(t *testing.T) {
	for _, probe := range []struct {
		status int
		want   harness.Status
	}{
		{status: 403, want: harness.StatusPass},
		{status: 409, want: harness.StatusPass},
		{status: 200, want: harness.StatusFail},
		{status: 500, want: harness.StatusFail},
	} {
		got := runStrictHelper(t, func(ht *harness.T) {
			strictProtectedPropupdateResponse(ht, "protected property", "/x", &client.Response{Status: probe.status})
		})
		if got.Status != probe.want {
			t.Errorf("status %d produced %+v, want %s", probe.status, got, probe.want)
		}
	}
}

func TestStrictPropstatMatchesExactPropertyAndStatus(t *testing.T) {
	ms, err := dav.ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/x</D:href><D:propstat><D:prop><C:schedule-tag>tag</C:schedule-tag></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat><D:propstat><D:prop><D:displayname>wrong status</D:displayname></D:prop><D:status>HTTP/1.1 4200 Not Found</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	r := &ms.Responses[0]
	if strictPropstat(r, caldavNamespace, "schedule-tag", 403) == nil {
		t.Fatal("matching namespaced propstat not found")
	}
	if strictPropstat(r, davNamespace, "schedule-tag", 403) != nil {
		t.Fatal("propstat matched the wrong namespace")
	}
	if strictPropstat(r, davNamespace, "displayname", 404) != nil {
		t.Fatal("status substring matched a different status")
	}
}

func TestStrictChildNamesReturnsOnlyDirectProperties(t *testing.T) {
	names, err := strictChildNames(`<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype><D:displayname xmlns:D="DAV:">x</D:displayname>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0].Local != "resourcetype" || names[1].Local != "displayname" {
		t.Fatalf("direct property names = %+v", names)
	}
}

func TestPropfindReqOmitsDefaultDepth(t *testing.T) {
	req := propfindReq("/", "", nil)
	if _, present := req.Headers["Depth"]; present {
		t.Fatal("empty depth produced a Depth header instead of omitting it")
	}
	req = propfindReq("/", "0", nil)
	if req.Headers["Depth"] != "0" {
		t.Fatalf("Depth = %q, want 0", req.Headers["Depth"])
	}
}

func runStrictHelper(t *testing.T, fn func(*harness.T)) harness.Result {
	t.Helper()
	results := &harness.Results{}
	r := harness.New(harness.Options{Features: &discovery.Features{}, Results: results})
	r.Register(harness.Group{Name: "strict", Cases: []harness.Case{{ID: "helper", Run: func(ctx context.Context, ht *harness.T) error {
		fn(ht)
		return nil
	}}}})
	r.Run(context.Background())
	items := results.Snapshot()
	if len(items) != 1 {
		t.Fatalf("got %d results, want 1", len(items))
	}
	return items[0]
}

func TestStrictOptionsStatusAssertions(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			server.Config.DisableGeneralOptionsHandler = true
			server.Start()
			defer server.Close()
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			results := &harness.Results{}
			runner := harness.New(harness.Options{Client: cl, Features: &discovery.Features{}, Results: results})
			registerCore(runner)
			runner.RunSelected(context.Background(), []string{"0.2-options-missing-path-404", "0.15-options-asterisk"})
			items := results.Snapshot()
			if len(items) != 2 {
				t.Fatalf("results = %+v", items)
			}
			want := harness.StatusPass
			if status >= 500 {
				want = harness.StatusFail
			}
			for _, item := range items {
				if item.Status != want {
					t.Errorf("%s: result = %+v, want %s", item.Case.ID, item, want)
				}
			}
		})
	}
}

func TestExtendedMKCOLPositiveRefusalAndCleanup(t *testing.T) {
	for _, probe := range []struct {
		name   string
		status int
		want   harness.Status
	}{
		{name: "unsupported media type", status: http.StatusUnsupportedMediaType, want: harness.StatusSkip},
		{name: "refused fixture", status: http.StatusForbidden, want: harness.StatusSkip},
		{name: "invalid rejection", status: http.StatusBadRequest, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "MKCOL" {
					t.Errorf("unexpected %s after MKCOL status %d", r.Method, probe.status)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.WriteHeader(probe.status)
			}))
			defer server.Close()
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			results := &harness.Results{}
			runner := harness.New(harness.Options{Client: cl, Features: &discovery.Features{DavBase: "/", PlainHome: "/", CalendarHomeSet: []string{"/"}}, FixturePrefixes: []string{"/"}, Results: results})
			registerWebDAV(runner)
			runner.RunSelected(context.Background(), []string{"1.9-extended-mkcol-sets-props"})
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("results = %+v, want %s", items, probe.want)
			}
			if requests.Load() != 1 {
				t.Fatalf("requests = %d, want only MKCOL", requests.Load())
			}
		})
	}

	t.Run("created collection", func(t *testing.T) {
		var deleted atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case "MKCOL":
				w.WriteHeader(http.StatusCreated)
			case "PROPFIND":
				w.Header().Set("Content-Type", "application/xml; charset=utf-8")
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + r.URL.Path + `</D:href><D:propstat><D:prop><D:displayname>ext-mkcol-1-9</D:displayname><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
			case "DELETE":
				deleted.Store(true)
				w.WriteHeader(http.StatusNoContent)
			case "GET":
				w.WriteHeader(http.StatusNotFound)
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		}))
		defer server.Close()
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		results := &harness.Results{}
		runner := harness.New(harness.Options{Client: cl, Features: &discovery.Features{DavBase: "/", PlainHome: "/", CalendarHomeSet: []string{"/"}}, FixturePrefixes: []string{"/"}, Results: results})
		registerWebDAV(runner)
		runner.RunSelected(context.Background(), []string{"1.9-extended-mkcol-sets-props"})
		items := results.Snapshot()
		if len(items) != 1 || items[0].Status != harness.StatusPass {
			t.Fatalf("results = %+v, want PASS", items)
		}
		if !deleted.Load() {
			t.Fatal("created collection was not cleaned up")
		}
	})
}

func TestDavColRequiresVerifiedPlainHome(t *testing.T) {
	fx := fixtures.NewRun(nil, 42, []string{"/"})
	ht := &harness.T{Feats: &discovery.Features{GenericHome: "/generic/"}, Fixtures: fx}
	if got := davGenericCol(ht, "collection"); !strings.HasPrefix(got, "generic/") {
		t.Fatalf("GenericHome path = %q", got)
	}
	ht.Feats.PlainHome = "/plain/"
	if got := davCol(ht, "collection"); !strings.HasPrefix(got, "plain/") {
		t.Fatalf("PlainHome path = %q", got)
	}

	for _, probe := range []struct {
		name string
		run  func(*harness.T)
		want harness.Status
	}{
		{name: "file fixture", run: func(t *harness.T) { davCol(t, "collection") }, want: harness.StatusSkip},
		{name: "collection fixture", run: func(t *harness.T) { davGenericCol(t, "collection") }, want: harness.StatusPass},
	} {
		t.Run(probe.name, func(t *testing.T) {
			results := &harness.Results{}
			runner := harness.New(harness.Options{Features: &discovery.Features{GenericHome: "/generic/"}, Results: results, FixturePrefixes: []string{"/"}})
			runner.Register(harness.Group{Name: "generic", Cases: []harness.Case{{ID: "home", Run: func(_ context.Context, t *harness.T) error {
				probe.run(t)
				return nil
			}}}})
			runner.Run(context.Background())
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("results = %+v, want %s", items, probe.want)
			}
		})
	}
}

func TestDavPathDoesNotRequireGenericHome(t *testing.T) {
	fx := fixtures.NewRun(nil, 42, []string{"/"})
	ht := &harness.T{Feats: &discovery.Features{CalendarHome: "/calendar/"}, Fixtures: fx}
	if got := davPath(ht, "collection"); !strings.HasPrefix(got, "calendar/") {
		t.Fatalf("path-only fallback = %q", got)
	}
}

func TestStrictACLFileMatricesRequirePlainHome(t *testing.T) {
	for _, probe := range []struct {
		name string
		run  func(context.Context, *harness.T) error
	}{
		{name: "evaluation", run: func(ctx context.Context, t *harness.T) error {
			_, err := strictACEvaluationNewState(ctx, t)
			return err
		}},
		{name: "denial", run: func(ctx context.Context, t *harness.T) error {
			_, err := strictPrivilegeDenialNewState(ctx, t)
			return err
		}},
		{name: "lifecycle", run: func(ctx context.Context, t *harness.T) error {
			_, err := strictACLLifecycleNewState(ctx, t)
			return err
		}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			results := &harness.Results{}
			features := &discovery.Features{GenericHome: "/generic/", CalendarHome: "/calendar/"}
			runner := harness.New(harness.Options{Features: features, Results: results})
			runner.Register(harness.Group{Name: "plain-home", Cases: []harness.Case{{ID: "file-matrix", Run: probe.run}}})
			runner.Run(context.Background())
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "no verified plain WebDAV home") {
				t.Fatalf("results = %+v, want plain-home SKIP", items)
			}
		})
	}
}

func TestACLPrincipalReportsUseDepthZero(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "REPORT" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		requests.Add(1)
		if got := r.Header.Get("Depth"); got != "0" {
			t.Errorf("Depth = %q, want 0", got)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"></D:multistatus>`))
	}))
	defer server.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	results := &harness.Results{}
	features := &discovery.Features{DAVTokens: map[string]bool{"access-control": true}, HasACL: true, CurrentPrincipal: "/principal/"}
	runner := harness.New(harness.Options{Client: cl, Features: features, FixturePrefixes: []string{"/"}, Results: results})
	registerACL(runner)
	runner.RunSelected(context.Background(), []string{"3.6-acl-principal-prop-set-report", "3.12-acl-report-expand"})
	items := results.Snapshot()
	if len(items) != 2 || items[0].Status != harness.StatusPass || items[1].Status != harness.StatusPass {
		t.Fatalf("results = %+v, want two PASS results", items)
	}
	if requests.Load() != 2 {
		t.Fatalf("REPORT requests = %d, want 2", requests.Load())
	}
}

func TestStrictCheckLock(t *testing.T) {
	body := []byte(`<?xml version="1.0"?><D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:timeout>Second-60</D:timeout><D:locktoken><D:href>urn:uuid:test</D:href></D:locktoken><D:lockroot><D:href>/x</D:href></D:lockroot></D:activelock></D:lockdiscovery></D:prop>`)
	for _, probe := range []struct {
		name     string
		creation bool
		headers  http.Header
		want     harness.Status
	}{
		{name: "creation", creation: true, headers: http.Header{"Lock-Token": []string{"<urn:uuid:test>"}}, want: harness.StatusPass},
		{name: "refresh", headers: http.Header{}, want: harness.StatusPass},
		{name: "refresh with creation header", headers: http.Header{"Lock-Token": []string{"<urn:uuid:test>"}}, want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			results := &harness.Results{}
			r := harness.New(harness.Options{Features: &discovery.Features{}, Results: results})
			r.Register(harness.Group{Name: "strict", Cases: []harness.Case{{ID: "lock", Run: func(ctx context.Context, tt *harness.T) error {
				token := ""
				if !probe.creation {
					token = "urn:uuid:test"
				}
				strictCheckLock(tt, "test lock", &client.Response{Status: 200, Headers: probe.headers, Body: body}, "exclusive", "caldavtest", token, "infinity", probe.creation)
				return nil
			}}}})
			r.Run(context.Background())
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
		})
	}
}

func TestStrictCheckLockLockrootOptional(t *testing.T) {
	body := []byte(`<?xml version="1.0"?><D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>infinity</D:depth><D:owner><D:href>caldavtest</D:href></D:owner><D:locktoken><D:href>urn:uuid:test</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`)
	for _, probe := range []struct {
		name string
		body []byte
		want harness.Status
	}{
		{name: "omitted", body: body, want: harness.StatusPass},
		{name: "wrong depth remains mandatory", body: []byte(strings.Replace(string(body), "<D:depth>infinity</D:depth>", "<D:depth>0</D:depth>", 1)), want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				strictCheckLock(ht, "test lock", &client.Response{Status: 200, Headers: http.Header{}, Body: probe.body}, "exclusive", "caldavtest", "urn:uuid:test", "infinity", false)
			})
			if result.Status != probe.want {
				t.Fatalf("result = %+v, want %s", result, probe.want)
			}
			if probe.want == harness.StatusPass && (!strings.Contains(result.Detail, "SHOULD:") || !strings.Contains(result.Detail, "omitted DAV:lockroot")) {
				t.Fatalf("result detail = %q, want lockroot note", result.Detail)
			}
		})
	}
}

func TestStrictLockTokens(t *testing.T) {
	for _, probe := range []struct {
		name       string
		body       string
		want       string
		wantStatus harness.Status
	}{
		{
			name:       "selected response",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/other</D:href><D:propstat><D:prop><D:lockdiscovery><D:activelock><D:locktoken><D:href>urn:uuid:other</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>/parent</D:href><D:propstat><D:prop><D:lockdiscovery><D:activelock><D:locktoken><D:href>urn:uuid:child</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			want:       "urn:uuid:child",
			wantStatus: harness.StatusPass,
		},
		{
			name:       "empty lockdiscovery",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/parent</D:href><D:propstat><D:prop><D:lockdiscovery/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusPass,
		},
		{
			name:       "missing property",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/parent</D:href><D:propstat><D:prop><D:displayname>parent</D:displayname></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusFail,
		},
		{
			name:       "missing token",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/parent</D:href><D:propstat><D:prop><D:lockdiscovery><D:activelock/></D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusFail,
		},
		{
			name:       "malformed XML",
			body:       `<D:multistatus xmlns:D="DAV:">`,
			wantStatus: harness.StatusFail,
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var got []string
			result := runStrictHelper(t, func(ht *harness.T) {
				got, _ = strictLockTokens(ht, "test lockdiscovery", "/parent", []byte(probe.body))
			})
			if result.Status != probe.wantStatus {
				t.Fatalf("result = %+v, want %s", result, probe.wantStatus)
			}
			if strings.Join(got, ",") != probe.want {
				t.Fatalf("tokens = %q, want %q", got, probe.want)
			}
		})
	}
}

func TestStrictExpectActivelock(t *testing.T) {
	valid := `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/locked</D:href><D:propstat><D:prop><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:owner><D:href>child-owner</D:href></D:owner><D:timeout>Second-300</D:timeout><D:locktoken><D:href>urn:uuid:child</D:href></D:locktoken><D:lockroot><D:href>/locked</D:href></D:lockroot></D:activelock></D:lockdiscovery></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
	for _, probe := range []struct {
		name       string
		body       string
		wantStatus harness.Status
		wantNote   bool
	}{
		{name: "valid", body: valid, wantStatus: harness.StatusPass},
		{name: "wrong token", body: strings.Replace(valid, "urn:uuid:child", "urn:uuid:other", 1), wantStatus: harness.StatusFail},
		{name: "wrong scope", body: strings.Replace(valid, "<D:exclusive/>", "<D:shared/>", 1), wantStatus: harness.StatusFail},
		{name: "wrong depth", body: strings.Replace(valid, "<D:depth>0</D:depth>", "<D:depth>infinity</D:depth>", 1), wantStatus: harness.StatusFail},
		{name: "wrong owner", body: strings.Replace(valid, "child-owner", "other-owner", 1), wantStatus: harness.StatusFail},
		{name: "wrong root", body: strings.Replace(valid, "<D:lockroot><D:href>/locked</D:href></D:lockroot>", "<D:lockroot><D:href>/other</D:href></D:lockroot>", 1), wantStatus: harness.StatusFail},
		{name: "owner omitted", body: strings.Replace(valid, "<D:owner><D:href>child-owner</D:href></D:owner>", "", 1), wantStatus: harness.StatusPass},
		{name: "root omitted", body: strings.Replace(valid, "<D:lockroot><D:href>/locked</D:href></D:lockroot>", "", 1), wantStatus: harness.StatusPass, wantNote: true},
		{name: "multiple locks", body: strings.Replace(valid, "</D:activelock>", "</D:activelock><D:activelock/>", 1), wantStatus: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				strictExpectActivelock(ht, "test activelock", "/locked", []byte(probe.body), "urn:uuid:child", "exclusive", "child-owner", "0", "/locked")
			})
			if result.Status != probe.wantStatus {
				t.Fatalf("result = %+v, want %s", result, probe.wantStatus)
			}
			if probe.wantNote && !strings.Contains(result.Detail, "SHOULD") {
				t.Fatalf("detail = %q, want SHOULD note", result.Detail)
			}
		})
	}
}

func TestStrictLockTimeout(t *testing.T) {
	for _, probe := range []struct {
		name    string
		timeout string
		want    harness.Status
	}{
		{name: "seconds", timeout: "Second-60", want: harness.StatusPass},
		{name: "infinite", timeout: "Infinite", want: harness.StatusPass},
		{name: "zero", timeout: "Second-0", want: harness.StatusFail},
		{name: "overflow", timeout: "Second-4294967296", want: harness.StatusFail},
		{name: "malformed", timeout: "soon", want: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			body := []byte(`<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:timeout>` + probe.timeout + `</D:timeout><D:locktoken><D:href>urn:uuid:test</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`)
			got := "unset"
			result := runStrictHelper(t, func(ht *harness.T) {
				got = strictLockTimeout(ht, "test timeout", &client.Response{Status: 200, Body: body}, "urn:uuid:test")
			})
			if result.Status != probe.want {
				t.Fatalf("result = %+v, want %s", result, probe.want)
			}
			if probe.want == harness.StatusPass && got != probe.timeout {
				t.Fatalf("timeout = %q, want %q", got, probe.timeout)
			}
		})
	}
}

func TestCSInviteReplyBodyIncludesSharee(t *testing.T) {
	root, err := strictParseXML(csInviteReplyBody("mailto:sharee@example.test", "invite-1", "/cal", "accept"))
	if err != nil {
		t.Fatal(err)
	}
	if root == nil || root.Name.Space != calendarserverNS || root.Name.Local != "invite-reply" {
		t.Fatalf("root = %+v", root)
	}
	hrefs := strictXMLChildren(root, davNamespace, "href")
	if len(hrefs) != 1 || strictXMLText(hrefs[0]) != "mailto:sharee@example.test" {
		t.Fatalf("sharee hrefs = %+v", hrefs)
	}
	if strictXMLFirst(root, calendarserverNS, "invite-accepted") == nil || strictXMLFirst(root, calendarserverNS, "invite-declined") != nil {
		t.Fatal("accept action is missing or has an extra decline action")
	}
	if strictXMLText(strictXMLFirst(root, calendarserverNS, "in-reply-to")) != "invite-1" {
		t.Fatal("in-reply-to does not match the invitation UID")
	}
}

func TestSharingMountHrefStaysWithinAuthenticatedHome(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "https://example.test/base", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	ht := &harness.T{Client2: cl}
	got, ok := sharingMountHref(ht, "test mount", "/base/calendars/alice/", "shared.ics")
	if !ok || got != "https://example.test/base/calendars/alice/shared.ics" {
		t.Fatalf("valid mount = %q, %v", got, ok)
	}
	got, ok = sharingMountHref(ht, "test mount", "/base/calendars/alice/", "https://example.test:443/base/calendars/alice/shared.ics")
	if !ok || got != "https://example.test:443/base/calendars/alice/shared.ics" {
		t.Fatalf("default-port mount = %q, %v", got, ok)
	}
	for _, probe := range []struct{ home, href string }{
		{"/base/calendars/alice/", "https://other.test/base/calendars/alice/shared.ics"},
		{"/base/calendars/alice/", "/base/calendars/other/shared.ics"},
		{"https://other.test/base/calendars/alice/", "/base/calendars/alice/shared.ics"},
		{"/base/calendars/alice/", "https://user:pass@example.test/base/calendars/alice/shared.ics"},
		{"/base/calendars/alice/", "/base/calendars/alice/shared.ics#fragment"},
	} {
		if got, ok := sharingMountHref(ht, "test mount", probe.home, probe.href); ok {
			t.Errorf("unsafe mount %q from home %q was accepted as %q", probe.href, probe.home, got)
		}
	}
}

func TestStrictHrefPath(t *testing.T) {
	relative := strictHrefPath("/dav/cal%20one/")
	absolute := strictHrefPath("https://example.test/dav/cal%20one/")
	if relative != absolute || relative != "/dav/cal one" {
		t.Fatalf("href paths differ: relative %q, absolute %q", relative, absolute)
	}
	if got := strictHrefPath("/"); got != "/" {
		t.Fatalf("root href path = %q, want /", got)
	}
	root, err := strictParseXML([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strictXMLResponse(root, "/"); got == nil {
		t.Fatal("root response was not matched")
	}
	cl, err := client.New(config.ClientConfig{Server: "https://example.test/dav/"})
	if err != nil {
		t.Fatal(err)
	}
	basePath, err := strictSharingBasePath(cl)
	if err != nil {
		t.Fatal(err)
	}
	if basePath != "/dav/" {
		t.Fatalf("base path = %q, want /dav/", basePath)
	}
	root, err = strictParseXML([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/</D:href></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strictXMLResponse(root, basePath); got == nil {
		t.Fatal("base-qualified root response was not matched")
	}
	if strictHTTPURLCanonical("https://one.test/principal", "https://two.test/principal") {
		t.Fatal("principal comparison discarded the origin")
	}
}

func strictHTTPURLCanonical(a, b string) bool {
	ac, aok := strictHTTPURL(a)
	bc, bok := strictHTTPURL(b)
	return aok && bok && ac == bc
}

func TestStrictPrincipalMatchResponse(t *testing.T) {
	valid := `<D:multistatus xmlns:D="DAV:"><D:response><D:href>https://example.test/col/owned.txt</D:href><D:propstat><D:prop><D:resourcetype/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
	for _, probe := range []struct {
		name       string
		body       string
		wantStatus harness.Status
	}{
		{name: "absolute member href", body: valid, wantStatus: harness.StatusPass},
		{name: "wrong member", body: strings.Replace(valid, "owned.txt", "other.txt", 1), wantStatus: harness.StatusFail},
		{name: "extra response", body: strings.Replace(valid, "</D:multistatus>", `<D:response><D:href>/other</D:href></D:response></D:multistatus>`, 1), wantStatus: harness.StatusFail},
		{name: "collection root returned", body: strings.Replace(valid, "/col/owned.txt", "/col/", 1), wantStatus: harness.StatusFail},
		{name: "missing requested property", body: strings.ReplaceAll(valid, "resourcetype", "displayname"), wantStatus: harness.StatusFail},
		{name: "wrong root", body: strings.ReplaceAll(valid, "multistatus", "response"), wantStatus: harness.StatusFail},
		{name: "malformed XML", body: `<D:multistatus xmlns:D="DAV:">`, wantStatus: harness.StatusFail},
	} {
		t.Run(probe.name, func(t *testing.T) {
			result := runStrictHelper(t, func(ht *harness.T) {
				strictPrincipalMatchResponse(ht, "test principal-match", "/col/owned.txt", []byte(probe.body))
			})
			if result.Status != probe.wantStatus {
				t.Fatalf("result = %+v, want %s", result, probe.wantStatus)
			}
		})
	}
}

func TestStrictExpectPrincipalSearchPropertySet(t *testing.T) {
	valid := []byte(`<D:principal-search-property-set xmlns:D="DAV:"><D:principal-search-property><D:prop><D:displayname/></D:prop><D:description xml:lang="en">Name</D:description></D:principal-search-property></D:principal-search-property-set>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectPrincipalSearchPropertySet(ht, "property set", &client.Response{Status: 200, Body: valid})
	}); got.Status != harness.StatusPass {
		t.Fatalf("valid property set failed: %s", got.Detail)
	}
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectPrincipalSearchPropertySet(ht, "property set", &client.Response{Status: http.StatusMultiStatus, Body: valid})
	}); got.Status != harness.StatusFail || !strings.Contains(got.Detail, "want 200") {
		t.Fatalf("207 property set result = %+v, want FAIL with status assertion", got)
	}
	missingLang := []byte(`<D:principal-search-property-set xmlns:D="DAV:"><D:principal-search-property><D:prop><D:displayname/></D:prop><D:description>Name</D:description></D:principal-search-property></D:principal-search-property-set>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectPrincipalSearchPropertySet(ht, "property set", &client.Response{Status: 200, Body: missingLang})
	}); got.Status != harness.StatusFail {
		t.Fatal("description without xml:lang passed")
	}
}

func TestStrictExpectNeedPrivileges(t *testing.T) {
	valid := []byte(`<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>/x</D:href><D:privilege><D:write/></D:privilege></D:resource></D:need-privileges></D:error>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectNeedPrivileges(ht, "denied", &client.Response{Status: 403, Body: valid})
	}); got.Status != harness.StatusPass {
		t.Fatalf("valid need-privileges failed: %s", got.Detail)
	}
	nested := []byte(`<D:error xmlns:D="DAV:"><D:wrapper><D:need-privileges><D:resource><D:href>/x</D:href><D:privilege><D:write/></D:privilege></D:resource></D:need-privileges></D:wrapper></D:error>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectNeedPrivileges(ht, "denied", &client.Response{Status: 403, Body: nested})
	}); got.Status != harness.StatusFail {
		t.Fatal("nested need-privileges passed as a direct precondition")
	}
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectNeedPrivileges(ht, "hidden", &client.Response{Status: 404})
	}); got.Status != harness.StatusPass {
		t.Fatalf("existence-hiding 404 failed: %s", got.Detail)
	}
}

func TestStrictExpectScheduleResponse(t *testing.T) {
	body := []byte(`<C:schedule-response xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><C:response><C:recipient><D:href>mailto:a@example.test</D:href></C:recipient><C:request-status>2.0;Success</C:request-status><C:calendar-data>BEGIN:VCALENDAR\r\nBEGIN:VFREEBUSY\r\nEND:VFREEBUSY\r\nEND:VCALENDAR</C:calendar-data></C:response><C:response><C:recipient><D:href>mailto:b@example.test</D:href></C:recipient><C:request-status>3.7;Invalid Calendar User</C:request-status></C:response></C:schedule-response>`)
	recipients := map[string]bool{"mailto:a@example.test": true, "mailto:b@example.test": false}
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectScheduleResponse(ht, "free-busy", &client.Response{Status: 200, Body: body}, recipients)
	}); got.Status != harness.StatusPass {
		t.Fatalf("valid schedule-response failed: %s", got.Detail)
	}
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectScheduleResponse(ht, "free-busy", &client.Response{Status: 200, Body: body}, map[string]bool{"mailto:a@example.test": true})
	}); got.Status != harness.StatusFail {
		t.Fatal("unexpected recipient passed")
	}
}

func TestStrictSyncResponseShapes(t *testing.T) {
	valid := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/c/a</D:href><D:propstat><D:prop><D:getetag>"1"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>https://example.test/c/gone</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response><D:response><D:href>/c</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response></D:multistatus>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictSyncResponseShapes(ht, "sync", valid, true)
	}); got.Status != harness.StatusPass {
		t.Fatalf("valid sync shapes failed: %s", got.Detail)
	}
	duplicate := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/c/a</D:href><D:propstat><D:prop><D:getetag>"1"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:response><D:href>https://example.test/c/a</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:multistatus>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictSyncResponseShapes(ht, "sync", duplicate, false)
	}); got.Status != harness.StatusFail {
		t.Fatal("absolute and relative duplicates passed")
	}
}

func TestStrictSyncResponseShapesChildCollection(t *testing.T) {
	valid := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/c/child</D:href><D:status>HTTP/1.1 403 Forbidden</D:status><D:error><D:sync-traversal-supported/></D:error></D:response></D:multistatus>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictSyncResponseShapes(ht, "infinite sync", valid, false)
	}); got.Status != harness.StatusPass {
		t.Fatalf("valid child-collection response failed: %s", got.Detail)
	}
	invalid := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/c/child</D:href><D:status>HTTP/1.1 403 Forbidden</D:status></D:response></D:multistatus>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictSyncResponseShapes(ht, "infinite sync", invalid, false)
	}); got.Status != harness.StatusFail {
		t.Fatal("child-collection 403 without its required error passed")
	}
}

func TestStrictCurrentPrincipalRequiresSuccessfulProperty(t *testing.T) {
	body := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/root</D:href><D:propstat><D:prop><D:current-user-principal/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`)
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictCurrentPrincipal(ht, "principal", &client.Response{Status: 207, Body: body}, "/root", false)
	}); got.Status != harness.StatusFail {
		t.Fatal("missing successful current-user-principal passed")
	}
}

func TestStrictValidCollationIdentifier(t *testing.T) {
	for _, valid := range []string{"i;unicode-casemap", "i;ascii-casemap", "custom-collation"} {
		if !strictValidCollationIdentifier(valid) {
			t.Errorf("valid collation %q was rejected", valid)
		}
	}
	for _, invalid := range []string{"", "*", "i;*", "i;unicode-*"} {
		if strictValidCollationIdentifier(invalid) {
			t.Errorf("wildcard or empty collation %q was accepted", invalid)
		}
	}
}

func TestStrictHrefSets(t *testing.T) {
	if !strictSameHref("/principals/a/", "https://example.test/principals/a") {
		t.Fatal("equivalent absolute and relative hrefs did not match")
	}
	if strictSameHref("https://one.test/principals/a", "https://two.test/principals/a") {
		t.Fatal("hrefs on different origins matched")
	}
	if !strictSameHref("mailto:User@example.test", "mailto:User@example.test") {
		t.Fatal("identical non-HTTP identifiers did not match")
	}
	if !strictHrefSetEqual([]string{"/a", "https://example.test/b"}, []string{"https://example.test/b", "/a"}) {
		t.Fatal("equivalent href sets did not match")
	}
	if strictHrefSetEqual([]string{"/a"}, []string{"/a", "/b"}) {
		t.Fatal("href sets of different sizes matched")
	}
}

func TestStrictXMLResponseProperty(t *testing.T) {
	root, err := strictParseXML([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>https://example.test/x</D:href><D:propstat><D:prop><D:displayname>Example</D:displayname></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	response := strictXMLResponse(root, "/x")
	if response == nil {
		t.Fatal("absolute response href did not match a relative fixture path")
	}
	property := strictXMLProperty(response, davNamespace, "displayname", 200)
	if strictXMLText(property) != "Example" {
		t.Fatalf("property = %q, want Example", strictXMLText(property))
	}
	if strictXMLProperty(response, davNamespace, "displayname", 404) != nil {
		t.Fatal("property matched the wrong propstat status")
	}
}

func TestStrictQuotaValueArbitraryPrecision(t *testing.T) {
	const value = "123456789012345678901234567890"
	ms, err := dav.ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/quota</D:href><D:propstat><D:prop><D:quota-used-bytes>` + value + `</D:quota-used-bytes></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := runStrictHelper(t, func(ht *harness.T) {
		got, present := strictQuotaValue(ht, "quota", &ms.Responses[0], "quota-used-bytes", true)
		if !present || got.String() != value {
			t.Errorf("quota value = %s, present=%v", got, present)
		}
	}); got.Status != harness.StatusPass {
		t.Fatalf("arbitrary-precision quota failed: %s", got.Detail)
	}
}

func TestStrictITIPStatusClass(t *testing.T) {
	for _, valid := range []string{"2.0;Success", "3.7;Invalid Calendar User", "4.1;Error;details"} {
		if _, ok := strictITIPStatusClass(valid); !ok {
			t.Errorf("valid request-status %q was rejected", valid)
		}
	}
	for _, invalid := range []string{"200;Success", "2.0", "2.x;Success", "2.0.0.0;Success"} {
		if _, ok := strictITIPStatusClass(invalid); ok {
			t.Errorf("invalid request-status %q was accepted", invalid)
		}
	}
}

func TestStrictExpectFailedPropstatRecordsUnusualStatus(t *testing.T) {
	ms, err := dav.ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/x</D:href><D:propstat><D:prop><D:displayname/></D:prop><D:status>HTTP/1.1 409 Conflict</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := runStrictHelper(t, func(ht *harness.T) {
		strictExpectFailedPropstat(ht, "protected property", &ms.Responses[0], davNamespace, "displayname", 403)
	}); got.Status != harness.StatusPass {
		t.Fatalf("non-2xx propstat failed: %s", got.Detail)
	}
}
