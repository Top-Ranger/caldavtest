package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
)

func TestSplitTestIDs(t *testing.T) {
	probes := []struct {
		value string
		want  []string
	}{
		{value: ""},
		{value: "a,b", want: []string{"a", "b"}},
		{value: " a, b ,c ", want: []string{"a", "b", "c"}},
	}
	for _, probe := range probes {
		if got := splitTestIDs(probe.value); !slices.Equal(got, probe.want) {
			t.Errorf("splitTestIDs(%q) = %v, want %v", probe.value, got, probe.want)
		}
	}
}

func TestSchedulingBaselineLifecycle(t *testing.T) {
	var methods []string
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		methods = append(methods, r.Method)
		bodies = append(bodies, string(body))
		switch r.Method {
		case "MKCALENDAR":
			w.WriteHeader(http.StatusCreated)
		case "PROPPATCH":
			w.WriteHeader(207)
		case "DELETE":
			w.WriteHeader(http.StatusNoContent)
		case "GET":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "test"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{CalendarHome: "/dav/calendars/alice/", ScheduleInboxURL: "/dav/calendars/alice/inbox/"}
	baseline, err := ensureSchedulingBaseline(context.Background(), cl, features, 1)
	if err != nil {
		t.Fatal(err)
	}
	if baseline == nil {
		t.Fatal("ensureSchedulingBaseline returned no baseline for a user without calendars")
	}
	if errs := baseline.Cleanup(context.Background()); len(errs) != 0 {
		t.Fatalf("cleanup errors: %v", errs)
	}
	wantMethods := []string{"MKCALENDAR", "PROPPATCH", "PROPPATCH", "DELETE", "GET"}
	if !slices.Equal(methods, wantMethods) {
		t.Fatalf("methods = %v, want %v", methods, wantMethods)
	}
	for _, component := range []string{"VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"} {
		if !strings.Contains(bodies[0], `<C:comp name="`+component+`"/>`) {
			t.Errorf("MKCALENDAR body does not advertise %s: %s", component, bodies[0])
		}
	}
	if !strings.Contains(bodies[1], "schedule-default-calendar-URL") || !strings.Contains(bodies[1], "scheduling-baseline") {
		t.Errorf("default calendar setup body = %s", bodies[1])
	}
	if !strings.Contains(bodies[2], "<remove>") || !strings.Contains(bodies[2], "schedule-default-calendar-URL") {
		t.Errorf("default calendar removal body = %s", bodies[2])
	}
	features.CalendarCollections = []discovery.CollectionInfo{{Href: "/dav/calendars/alice/existing/"}}
	baseline, err = ensureSchedulingBaseline(context.Background(), cl, features, 1)
	if err != nil {
		t.Fatal(err)
	}
	if baseline != nil {
		t.Error("ensureSchedulingBaseline created a baseline despite an existing calendar")
	}
	if len(methods) != len(wantMethods) {
		t.Errorf("existing-calendar check issued requests: %v", methods[len(wantMethods):])
	}
}
