package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictInstantShareResponse(href, property string) string {
	return `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="` + csNS + `"><D:response><D:href>` + href + `</D:href><D:propstat><D:prop>` + property + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
}

func TestCSInviteAcceptShareInstantMount(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		body := string(payload)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		switch r.Method {
		case "POST":
			posts.Add(1)
			w.WriteHeader(200)
		case "PROPFIND":
			w.WriteHeader(207)
			switch {
			case strings.Contains(body, "current-user-principal"):
				_, _ = fmt.Fprint(w, strictInstantShareResponse("/dav/principals/bob/", "<D:current-user-principal><D:href>/dav/principals/bob/</D:href></D:current-user-principal>"))
			case strings.Contains(body, "calendar-user-address-set"):
				_, _ = fmt.Fprint(w, strictInstantShareResponse("/dav/principals/bob/", "<C:calendar-user-address-set><D:href>mailto:bob@example.test</D:href></C:calendar-user-address-set>"))
			case strings.Contains(body, "calendar-home-set"):
				_, _ = fmt.Fprint(w, strictInstantShareResponse("/dav/principals/bob/", "<C:calendar-home-set><D:href>/dav/calendars/bob/</D:href></C:calendar-home-set>"))
			case strings.Contains(body, "shared-url"):
				property := `<D:resourcetype><D:collection/><C:calendar/><CS:shared/></D:resourcetype><CS:shared-url><D:href>/dav/calendars/alice/calendar/</D:href></CS:shared-url>`
				_, _ = fmt.Fprint(w, strictInstantShareResponse("/dav/calendars/bob/mount/", property))
			case strings.Contains(body, "<CS:invite"):
				property := `<CS:invite><CS:user><D:href>mailto:bob@example.test</D:href><CS:invite-accepted/><CS:access><CS:read-write/></CS:access></CS:user></CS:invite>`
				_, _ = fmt.Fprint(w, strictInstantShareResponse("/dav/calendars/alice/calendar/", property))
			case strings.Contains(body, "resourcetype"):
				_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:"/>`)
			default:
				w.WriteHeader(400)
			}
		default:
			w.WriteHeader(405)
		}
	}))
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL + "/dav/", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	sharee, err := client.New(config.ClientConfig{Server: server.URL + "/dav/", User: "bob", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	testHarness := &harness.T{
		Client: owner, Client2: sharee,
		Fixtures: fixtures.NewRun(owner, 1, []string{"/dav/calendars/alice/"}),
	}
	mount, err := csInviteAcceptShare(context.Background(), testHarness, "dav/calendars/alice/calendar/", "read-write")
	if err != nil {
		t.Fatal(err)
	}
	want := server.URL + "/dav/calendars/bob/mount/"
	if mount != want {
		t.Fatalf("mount = %q, want %q", mount, want)
	}
	if posts.Load() != 1 {
		t.Fatalf("POST count = %d, want only the initial share", posts.Load())
	}
	for _, exchange := range owner.Log() {
		if strings.Contains(exchange.Request.Path, "/dav/dav/") {
			t.Fatalf("owner request doubled the base path: %s", exchange.Request.Path)
		}
	}
	for _, exchange := range sharee.Log() {
		if strings.Contains(exchange.Request.Path, "/dav/dav/") {
			t.Fatalf("sharee request doubled the base path: %s", exchange.Request.Path)
		}
	}
}

func TestCSExistingShareMountBaselineFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		property := `<D:resourcetype><D:collection/><C:calendar/><CS:shared/></D:resourcetype>`
		_, _ = fmt.Fprint(w, strictInstantShareResponse("/calendars/bob/mount/", property))
	}))
	t.Cleanup(server.Close)
	for _, test := range []struct {
		name     string
		baseline map[string]bool
		want     string
	}{
		{name: "new shared calendar", baseline: map[string]bool{}, want: server.URL + "/calendars/bob/mount/"},
		{name: "pre-existing calendar is not adopted", baseline: map[string]bool{"/calendars/bob/mount/": true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			sharee, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			testHarness := &harness.T{Client: owner, Client2: sharee}
			mount, err := csExistingShareMount(context.Background(), testHarness, "calendar/", "/calendars/bob/", test.baseline)
			if err != nil {
				t.Fatal(err)
			}
			if mount != test.want {
				t.Fatalf("mount = %q, want %q", mount, test.want)
			}
		})
	}
}

func TestCSInviteStatusUpdated(t *testing.T) {
	for _, status := range []string{"invite-noresponse", "invite-declined", "invite-invalid"} {
		if !csInviteStatusUpdated(status) {
			t.Errorf("changed recognized status %q was rejected", status)
		}
	}
	for _, status := range []string{"", "invite-accepted", "invite-unknown"} {
		if csInviteStatusUpdated(status) {
			t.Errorf("unchanged or unrecognized status %q was accepted", status)
		}
	}
}
