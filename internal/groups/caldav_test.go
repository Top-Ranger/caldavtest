package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestCalDAVFreeBusyCollectionCasesUseDepthOne(t *testing.T) {
	depths := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCALENDAR":
			w.WriteHeader(http.StatusCreated)
		case "PUT":
			w.WriteHeader(http.StatusCreated)
		case "REPORT":
			depths <- r.Header.Get("Depth")
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nUID:freebusy@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n"))
		case "DELETE":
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
	features := &discovery.Features{
		HasCalendar:     true,
		CalendarHome:    "/calendars/alice/",
		CalendarHomeSet: []string{"/calendars/alice/"},
		DAVTokens:       map[string]bool{"calendar-access": true},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client:          cl,
		Features:        features,
		Results:         results,
		FixturePrefixes: features.HomeSetPaths(),
	})
	registerCalDAV(runner)
	runner.RunSelected(context.Background(), []string{"5.30g-free-busy-fbtype", "5.62-free-busy-transparent-no-busy", "5.63-free-busy-tentative-busy-tentative", "5.64-free-busy-cancelled-no-busy"})
	items := results.Snapshot()
	if len(items) != 4 {
		t.Fatalf("results = %+v, want four", items)
	}
	for _, item := range items {
		if item.Status != harness.StatusPass {
			t.Errorf("%s: result = %+v, want PASS", item.Case.ID, item)
		}
	}
	close(depths)
	count := 0
	for depth := range depths {
		count++
		if depth != "1" {
			t.Errorf("REPORT Depth = %q, want 1", depth)
		}
	}
	if count != 4 {
		t.Fatalf("REPORT count = %d, want 4", count)
	}
}
