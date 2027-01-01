package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func fakeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "OPTIONS":
			w.Header().Set("DAV", "1, 2, 3, calendar-access, addressbook, sync-collection")
			w.Header().Set("DASL", "<DAV:basicsearch>, <http://example.com/grammar>")
			w.Header().Set("Allow", "OPTIONS, GET, PUT, PROPFIND, REPORT")
			w.WriteHeader(200)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/.well-known/"):
			w.Header().Set("Location", "/dav/alice/")
			w.WriteHeader(301)
		case r.Method == "PROPFIND" && r.URL.Path == "/dav/alice/":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CR="urn:ietf:params:xml:ns:carddav">
<D:response><D:href>/dav/alice/</D:href><D:propstat><D:prop>
<D:current-user-principal><D:href>/dav/alice/</D:href></D:current-user-principal>
<D:calendar-home-set><D:href>/dav/alice/calendars/</D:href></D:calendar-home-set>
<CR:addressbook-home-set><D:href>/dav/alice/contacts/</D:href></CR:addressbook-home-set>
<C:schedule-inbox-URL><D:href>/dav/alice/inbox/</D:href></C:schedule-inbox-URL>
<C:schedule-outbox-URL><D:href>/dav/alice/outbox/</D:href></C:schedule-outbox-URL>
</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		case r.Method == "PROPFIND" && r.URL.Path == "/dav/alice/calendars/":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
<D:response><D:href>/dav/alice/calendars/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>
<D:response><D:href>/dav/alice/calendars/personal/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>Personal</D:displayname></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		case r.Method == "PROPFIND" && r.URL.Path == "/dav/alice/contacts/":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:CR="urn:ietf:params:xml:ns:carddav">
<D:response><D:href>/dav/alice/contacts/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>
<D:response><D:href>/dav/alice/contacts/main/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/><CR:addressbook/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
		default:
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestDiscoverEndToEnd(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: fakeServer(t).URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := Discover(context.Background(), cl, config.DiscoveryConfig{WellKnown: true})
	if err != nil {
		t.Fatal(err)
	}
	if !f.HasCalendar || !f.HasAddressbook || !f.HasSync {
		t.Errorf("feature flags wrong: cal=%v ab=%v sync=%v", f.HasCalendar, f.HasAddressbook, f.HasSync)
	}
	if f.CurrentPrincipal != "/dav/alice/" {
		t.Errorf("principal = %q", f.CurrentPrincipal)
	}
	if len(f.CalendarHomeSet) != 1 || f.CalendarHomeSet[0] != "/dav/alice/calendars/" {
		t.Errorf("calendar home set = %v", f.CalendarHomeSet)
	}
	if f.ScheduleInboxURL != "/dav/alice/inbox/" || f.ScheduleOutboxURL != "/dav/alice/outbox/" {
		t.Errorf("schedule urls = %q / %q", f.ScheduleInboxURL, f.ScheduleOutboxURL)
	}
	if len(f.CalendarCollections) != 1 || !f.CalendarCollections[0].IsCalendar {
		t.Errorf("calendar collections = %+v", f.CalendarCollections)
	}
	if len(f.AddressbookCollections) != 1 || !f.AddressbookCollections[0].IsAddressbook {
		t.Errorf("addressbook collections = %+v", f.AddressbookCollections)
	}
	paths := f.HomeSetPaths()
	found := false
	for _, p := range paths {
		if p == "/dav/alice/inbox/" {
			found = true
		}
	}
	if !found {
		t.Errorf("HomeSetPaths missing inbox: %v", paths)
	}
	if !f.HasDASL || !f.Requires("DAV:basicsearch") {
		t.Errorf("DASL header not detected: %v", f.DAVTokens)
	}
	if !f.Requires("calendar-access") || f.Requires("acl") {
		t.Error("Requires() logic wrong")
	}
}

func TestLocationToPath(t *testing.T) {
	cases := map[string]string{
		"/dav/alice/":                            "/dav/alice/",
		"https://dav.example.com/dav/alice/":     "/dav/alice/",
		"https://dav.example.com":                "/",
		"https://dav.example.com/dav/alice/?x=1": "/dav/alice/",
		"dav/alice/":                             "/dav/alice/",
	}
	for in, want := range cases {
		if got := locationToPath(in); got != want {
			t.Errorf("locationToPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRequiresIsCaseInsensitive(t *testing.T) {
	f := &Features{DAVTokens: map[string]bool{"dav:basicsearch": true, "calendar-access": true}}
	if !f.Requires("DAV:basicsearch") || !f.Requires("Calendar-Access") {
		t.Error("Requires should match DAV tokens case-insensitively")
	}
	if f.Requires("acl") {
		t.Error("Requires should reject absent token")
	}
}

func TestPlainHomeWorksDistinguishesGenericCollections(t *testing.T) {
	for _, probe := range []struct {
		name        string
		mkcolStatus int
		putStatus   int
		getBody     string
		wantPlain   bool
		wantGeneric bool
	}{
		{name: "MKCOL refused", mkcolStatus: http.StatusBadRequest, putStatus: http.StatusCreated, getBody: "probe", wantPlain: false, wantGeneric: false},
		{name: "generic collection only", mkcolStatus: http.StatusCreated, putStatus: http.StatusUnsupportedMediaType, getBody: "probe", wantPlain: false, wantGeneric: true},
		{name: "GET representation differs", mkcolStatus: http.StatusCreated, putStatus: http.StatusCreated, getBody: "different", wantPlain: false, wantGeneric: true},
		{name: "full plain home", mkcolStatus: http.StatusCreated, putStatus: http.StatusCreated, getBody: "probe", wantPlain: true, wantGeneric: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case "PROPFIND":
					w.WriteHeader(http.StatusMultiStatus)
				case "MKCOL":
					w.WriteHeader(probe.mkcolStatus)
				case "PUT":
					w.WriteHeader(probe.putStatus)
				case "GET":
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(probe.getBody))
				case "DELETE":
					w.WriteHeader(http.StatusNoContent)
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "x"})
			if err != nil {
				t.Fatal(err)
			}
			plain, generic := plainHomeWorks(context.Background(), cl, "/home/")
			if plain != probe.wantPlain || generic != probe.wantGeneric {
				t.Fatalf("plainHomeWorks = (%t, %t), want (%t, %t)", plain, generic, probe.wantPlain, probe.wantGeneric)
			}
		})
	}
}

func TestDiscoverMergesRepeatedDAVHeaderLines(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "OPTIONS" {
			w.Header().Add("DAV", "1, 2, 3")
			w.Header().Add("DAV", "calendar-access, calendar-auto-schedule")
			w.Header().Add("DAV", "addressbook")
			w.Header().Add("DAV", "access-control")
			w.Header().Add("Allow", "OPTIONS, GET")
			w.Header().Add("Allow", "PROPFIND, REPORT")
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(404)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := Discover(context.Background(), cl, config.DiscoveryConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if !f.HasCalendar || !f.HasAddressbook || !f.Requires("calendar-auto-schedule") {
		t.Errorf("tokens from repeated DAV header lines lost: %v", f.DAVTokens)
	}
	if !f.HasACL || !f.Requires("acl") || !f.Requires("access-control") {
		t.Errorf("access-control token was not detected: %v", f.DAVTokens)
	}
	if !f.Allow["REPORT"] {
		t.Errorf("methods from repeated Allow header lines lost: %v", f.Allow)
	}
}
