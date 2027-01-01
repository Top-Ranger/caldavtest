package groups

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestSyncCollectionUsesRequestedDAVProperties(t *testing.T) {
	for _, test := range []struct {
		name        string
		includeType bool
		wantStatus  harness.Status
	}{
		{name: "requested properties returned", includeType: true, wantStatus: harness.StatusPass},
		{name: "requested property missing", includeType: false, wantStatus: harness.StatusFail},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case "MKCALENDAR", "PUT":
					w.WriteHeader(201)
				case "REPORT":
					payload, _ := io.ReadAll(r.Body)
					requests <- string(payload)
					contentType := ""
					if test.includeType {
						contentType = "<D:getcontenttype>text/calendar; charset=utf-8</D:getcontenttype>"
					}
					href := strings.TrimSuffix(r.URL.Path, "/") + "/d.ics"
					w.Header().Set("Content-Type", "application/xml; charset=utf-8")
					w.WriteHeader(207)
					_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"sync"</D:getetag>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response><D:sync-token>token</D:sync-token></D:multistatus>`, href, contentType)
				case "DELETE":
					w.WriteHeader(204)
				case "GET":
					w.WriteHeader(404)
				default:
					w.WriteHeader(405)
				}
			}))
			t.Cleanup(server.Close)
			cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			features := &discovery.Features{
				HasSync: true, HasCalendar: true, CalendarHome: "/calendars/alice/",
				CalendarHomeSet: []string{"/calendars/alice/"},
				DAVTokens:       map[string]bool{"sync-collection": true, "calendar-access": true},
			}
			runner := harness.New(harness.Options{Client: cl, Features: features, Results: &harness.Results{}, FixturePrefixes: features.HomeSetPaths()})
			registerSync(runner)
			items := runner.RunSelected(context.Background(), []string{"9.7-sync-includes-calendar-data"}).Snapshot()
			if len(items) != 1 || items[0].Status != test.wantStatus {
				t.Fatalf("results = %+v, want %s", items, test.wantStatus)
			}
			request := <-requests
			if strings.Contains(request, "calendar-data") {
				t.Fatalf("sync request contained non-DAV calendar-data: %s", request)
			}
			for _, property := range []string{"<D:getetag", "<D:getcontenttype"} {
				if !strings.Contains(request, property) {
					t.Errorf("sync request lacks %s: %s", property, request)
				}
			}
		})
	}
}
