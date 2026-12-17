package groups

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type fakeDAV struct {
	mu          sync.Mutex
	collections map[string]bool
	objects     map[string][]byte
}

func newFakeDAV(t *testing.T) (*fakeDAV, *httptest.Server) {
	t.Helper()
	f := &fakeDAV{
		collections: map[string]bool{"/dav/alice/calendars/": true},
		objects:     map[string][]byte{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case "OPTIONS":
			w.Header().Set("DAV", "1, 2, 3, calendar-access")
			w.Header().Set("Allow", "OPTIONS, GET, PUT, DELETE, MKCOL, MKCALENDAR, PROPFIND, REPORT")
			w.WriteHeader(200)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			fmt.Fprintf(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
<D:response><D:href>%s</D:href><D:propstat><D:prop>
<D:current-user-principal><D:href>/dav/alice/</D:href></D:current-user-principal>
<D:calendar-home-set><D:href>/dav/alice/calendars/</D:href></D:calendar-home-set>
</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, r.URL.Path)
		case "MKCOL", "MKCALENDAR":
			f.collections[r.URL.Path] = true
			w.WriteHeader(201)
		case "PUT":
			body := make([]byte, r.ContentLength)
			r.Body.Read(body)
			if strings.HasSuffix(r.URL.Path, ".ics") && ical.Validate(body) != nil {
				w.WriteHeader(400)
				return
			}
			f.objects[r.URL.Path] = body
			w.WriteHeader(201)
		case "GET":
			if body, ok := f.objects[r.URL.Path]; ok {
				w.Write(body)
				return
			}
			w.WriteHeader(404)
		case "DELETE":
			delete(f.objects, r.URL.Path)
			delete(f.collections, r.URL.Path)
			w.WriteHeader(204)
		case "REPORT":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			var hrefs []string
			for p := range f.objects {
				if strings.HasPrefix(p, r.URL.Path) {
					hrefs = append(hrefs, p)
				}
			}
			var b strings.Builder
			b.WriteString(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">`)
			for _, h := range hrefs {
				fmt.Fprintf(&b, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getetag>"e"</D:getetag></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, h)
			}
			b.WriteString(`</D:multistatus>`)
			w.Write([]byte(b.String()))
		default:
			w.WriteHeader(405)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func TestEndToEndMiniRun(t *testing.T) {
	fake, srv := newFakeDAV(t)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	feats, err := discovery.Discover(ctx, cl, config.DiscoveryConfig{WellKnown: false})
	if err != nil {
		t.Fatal(err)
	}
	if !feats.HasCalendar {
		t.Fatal("expected calendar-access")
	}

	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client:          cl,
		Features:        feats,
		Parallel:        1,
		Results:         results,
		Seed:            7,
		FixturePrefixes: feats.HomeSetPaths(),
	})

	runner.Register(harness.Group{Name: "e2e", Cases: []harness.Case{
		{
			ID: "put-get-query", Group: "e2e", Kind: harness.Positive,
			Run: func(ctx context.Context, tt *harness.T) error {
				fx := tt.Fixtures
				calPath := strings.TrimSuffix(strings.TrimPrefix(feats.CalendarHome, "/"), "/") + "/" + fx.Path("cal")
				if err := fx.MKCALENDAR(ctx, calPath, "E2E cal", "VEVENT"); err != nil {
					return err
				}
				objPath := calPath + "/event.ics"
				start := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
				event := ical.Event("e2e-1@caldavtest.local", start, start.Add(time.Hour), "E2E")
				if err := fx.PUT(ctx, objPath, "text/calendar; charset=utf-8", event); err != nil {
					return err
				}
				getResp, err := fx.GET(ctx, objPath)
				if err != nil {
					return err
				}
				tt.ExpectStatus(getResp.Status, 200)
				tt.ExpectBodyContains(getResp.Body, "UID:e2e-1@caldavtest.local")
				ms, _, err := fx.REPORT(ctx, calPath, "1", dav.CalendarQueryBody(`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`))
				if err != nil {
					return err
				}
				tt.ExpectHref(ms, "/"+objPath)
				return nil
			},
		},
		{
			ID: "put-invalid-rejected", Group: "e2e", Kind: harness.Negative,
			Run: func(ctx context.Context, tt *harness.T) error {
				fx := tt.Fixtures
				calPath := strings.TrimSuffix(strings.TrimPrefix(feats.CalendarHome, "/"), "/") + "/" + fx.Path("cal")
				if err := fx.MKCALENDAR(ctx, calPath, "E2E cal", "VEVENT"); err != nil {
					return err
				}
				resp, err := tt.Client.Do(ctx, client.Request{
					Method:  "PUT",
					Path:    "/" + calPath + "/bad.ics",
					Body:    []byte("BEGIN:VCALENDAR\nEND:VCALENDAR\n"),
					Headers: map[string]string{"Content-Type": "text/calendar"},
				})
				if err != nil {
					return err
				}
				tt.ExpectStatus(resp.Status, 400)
				return nil
			},
		},
	}})
	runner.Run(ctx)

	items := results.Snapshot()
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	for _, it := range items {
		if it.Status != harness.StatusPass {
			t.Errorf("case %s = %s: %s", it.Case.ID, it.Status, it.Detail)
		}
	}
	if results.HasFailures() {
		t.Fatal("run has failures")
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.objects) != 0 {
		t.Errorf("fixtures leaked objects: %v", fake.objects)
	}
	if len(fake.collections) != 1 {
		t.Errorf("fixtures leaked collections: %v", fake.collections)
	}
}

func TestParseStatusCode(t *testing.T) {
	for line, want := range map[string]int{
		"HTTP/1.1 400 Bad Request": 400,
		"HTTP/2 207":               207,
	} {
		got, err := parseStatusCode(line)
		if err != nil || got != want {
			t.Errorf("parseStatusCode(%q) = %d, %v; want %d", line, got, err, want)
		}
	}
	if _, err := parseStatusCode("garbage"); err == nil {
		t.Error("expected error for non-status line")
	}
}

func TestOptionsAsterisk(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lineCh := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nDAV: 1, 2, 3\r\nAllow: OPTIONS\r\nContent-Length: 0\r\n\r\n")
		lineCh <- strings.TrimSpace(line)
	}()
	cl, err := client.New(config.ClientConfig{Server: "http://" + ln.Addr().String(), User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := cl.Do(context.Background(), client.Request{Method: "OPTIONS", Path: "*"})
	if err != nil {
		t.Fatalf("OPTIONS *: %v", err)
	}
	if resp.Status != 200 {
		t.Errorf("status = %d, want 200", resp.Status)
	}
	if line := <-lineCh; line != "OPTIONS * HTTP/1.1" {
		t.Errorf("server saw request line %q, want %q", line, "OPTIONS * HTTP/1.1")
	}
}
