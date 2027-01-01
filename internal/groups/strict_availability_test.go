package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictAvailabilityFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens:             map[string]bool{"calendar-access": true, "calendar-availability": true, "calendar-auto-schedule": true},
		HasCalendar:           true,
		CalendarHome:          "/calendars/alice/",
		CalendarHomeSet:       []string{"/calendars/alice/"},
		ScheduleInboxURL:      "/inbox/alice/",
		ScheduleOutboxURL:     "/outbox/alice/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"},
		HasSecondUser:         true,
	}
}

func runStrictAvailabilityCase(t *testing.T, fake *strictAvailabilityFake, id string, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	cl2, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2"})
	if err != nil {
		t.Fatal(err)
	}
	if features == nil {
		features = strictAvailabilityFeatures()
	}
	runner := harness.New(harness.Options{
		Client: cl, Client2: cl2, Features: features, Seed: 41,
		FixturePrefixes: []string{"/calendars/alice/", "/inbox/alice/", "/outbox/alice/"},
	})
	registerStrictAvailability(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictAvailabilityExpectClean(t *testing.T, fake *strictAvailabilityFake) strictAvailabilitySnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.calendars != 0 || snapshot.objects != 0 {
		t.Errorf("residual calendar state: calendars=%d objects=%d", snapshot.calendars, snapshot.objects)
	}
	original := string(strictAvailabilityDocument("original-availability@caldavtest.local"))
	if !snapshot.availabilitySet || !strictTimezoneSemanticEqual(snapshot.availability, original) {
		t.Errorf("availability property was not restored: present=%v", snapshot.availabilitySet)
	}
	return snapshot
}

func strictAvailabilityExpectAbsentClean(t *testing.T, fake *strictAvailabilityFake) {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.calendars != 0 || snapshot.objects != 0 {
		t.Errorf("residual calendar state: calendars=%d objects=%d", snapshot.calendars, snapshot.objects)
	}
	if snapshot.availabilitySet {
		t.Errorf("originally absent availability property was not removed")
	}
}

func TestStrictAvailabilityDiscovery(t *testing.T) {
	fake := newStrictAvailabilityFake("")
	result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictAvailabilityExpectClean(t, fake)
	foundITIP := false
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, "POST /outbox/alice ") {
			foundITIP = true
		}
	}
	if !foundITIP {
		t.Errorf("discovery did not exercise second-user iTIP aggregation: %v", snapshot.requests)
	}
}

func TestStrictAvailabilityDiscoveryDurationPeriods(t *testing.T) {
	fake := newStrictAvailabilityFake("duration-periods")
	result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictAvailabilityExpectClean(t, fake)
}

func TestStrictAvailabilityProperty(t *testing.T) {
	fake := newStrictAvailabilityFake("")
	result := runStrictAvailabilityCase(t, fake, "19g.9-inbox-property", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictAvailabilityExpectClean(t, fake)
}

func TestStrictAvailabilityComplexityLimit(t *testing.T) {
	fake := newStrictAvailabilityFake("complexity-limit")
	result := runStrictAvailabilityCase(t, fake, "19g.9-complexity-limit", nil)
	if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "HTTP 413") {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictAvailabilityExpectClean(t, fake)
}

func TestStrictAvailabilityComplexityNotEstablished(t *testing.T) {
	fake := newStrictAvailabilityFake("")
	result := runStrictAvailabilityCase(t, fake, "19g.9-complexity-limit", nil)
	if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, "not established through 8") {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	writes := 0
	for _, request := range fake.snapshot().requests {
		if strings.HasPrefix(request, "PUT ") && strings.Contains(request, "/complexity-") {
			writes++
		}
	}
	if writes != 8 {
		t.Errorf("complexity PUT count = %d, want 8", writes)
	}
	strictAvailabilityExpectClean(t, fake)
}

func TestStrictAvailabilityPropertyPatchStatusPrecedence(t *testing.T) {
	run := func(body string) (harness.Result, string) {
		results := &harness.Results{}
		runner := harness.New(harness.Options{Features: &discovery.Features{}, Results: results})
		outcome := ""
		runner.Register(harness.Group{Name: "availability", Cases: []harness.Case{{ID: "availability", Group: "availability", Run: func(_ context.Context, t *harness.T) error {
			outcome = strictAvailabilityPropertyPatch(t, "test restore", "/inbox/alice/", &client.Response{Status: http.StatusMultiStatus, Body: []byte(body)})
			return nil
		}}}})
		runner.Run(context.Background())
		items := results.Snapshot()
		if len(items) != 1 {
			t.Fatalf("results = %+v", items)
		}
		return items[0], outcome
	}
	body := func(extra string) string {
		return `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>/inbox/alice/</D:href><D:propstat><D:prop><C:calendar-availability/></D:prop><D:status>HTTP/1.1 204 No Content</D:status></D:propstat>` + extra + `</D:response></D:multistatus>`
	}
	result, outcome := run(body(""))
	if result.Status != harness.StatusPass || outcome != "success" {
		t.Errorf("204 restoration: result = %+v, outcome = %q", result, outcome)
	}
	extra := `<D:propstat><D:prop><C:other/></D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat>`
	result, outcome = run(body(extra))
	if result.Status != harness.StatusFail || outcome != "failure" || !strings.Contains(result.Detail, "failing propstat 403") {
		t.Errorf("independent propstat failure was hidden: result = %+v, outcome = %q", result, outcome)
	}
}

func TestStrictAvailabilityDuration(t *testing.T) {
	for _, test := range []struct {
		value string
		want  time.Duration
	}{
		{value: "PT1H", want: time.Hour},
		{value: "PT30M", want: 30 * time.Minute},
		{value: "P1DT2H", want: 26 * time.Hour},
		{value: "P1W", want: 7 * 24 * time.Hour},
		{value: "P1DT2H3M4S", want: 26*time.Hour + 3*time.Minute + 4*time.Second},
		{value: "PT1H2M3S", want: time.Hour + 2*time.Minute + 3*time.Second},
		{value: "-PT1H", want: -time.Hour},
		{value: "PT0S", want: 0},
	} {
		got, err := strictAvailabilityDuration(test.value)
		if err != nil || got != test.want {
			t.Errorf("duration %q = %v, %v; want %v", test.value, got, err, test.want)
		}
	}
	for _, value := range []string{"", "P", "PT", "P1DT", "1H", "PT1H2", "P1W2D"} {
		if _, err := strictAvailabilityDuration(value); err == nil {
			t.Errorf("duration %q unexpectedly accepted", value)
		}
	}
}

func TestStrictAvailabilityPeriods(t *testing.T) {
	body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nFREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T100000Z/PT30M,20260202T090000Z/20260202T093000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	periods, err := strictAvailabilityPeriods(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(periods) != 2 || !periods[0].start.Equal(time.Date(2026, 2, 2, 9, 0, 0, 0, time.UTC)) || !periods[1].end.Equal(time.Date(2026, 2, 2, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("periods = %+v", periods)
	}
	for _, value := range []string{"20260202T100000Z/PT0S", "20260202T100000Z/-PT1H", "20260202T100000Z/P1DT", "20260202T100000Z/not-a-time"} {
		body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VFREEBUSY\r\nFREEBUSY:" + value + "\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
		if _, err := strictAvailabilityPeriods(body); err == nil {
			t.Errorf("period %q unexpectedly accepted", value)
		}
	}
}

func TestStrictAvailabilityITIPDurationPeriods(t *testing.T) {
	fake := newStrictAvailabilityFake("itip-duration-periods")
	result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", nil)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	strictAvailabilityExpectClean(t, fake)
}

func TestStrictAvailabilityFaultMatrix(t *testing.T) {
	tests := []struct {
		name   string
		fault  string
		id     string
		want   harness.Status
		detail string
	}{
		{name: "missing token", fault: "missing-token", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "missing component", fault: "missing-component", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "ignored report", fault: "ignore-report", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "busy available control", fault: "available-control-busy", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "ignored itip", fault: "ignore-itip", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "required itip refused", fault: "itip-refused", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "required itip calendar refused", fault: "itip-fixture-refused", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "required itip object refused", fault: "itip-put-refused", id: "19g.9-discovery-aggregation", want: harness.StatusFail},
		{name: "fixture unavailable", fault: "fixture-refused", id: "19g.9-discovery-aggregation", want: harness.StatusSkip},
		{name: "generic property refusal", fault: "generic-refusal", id: "19g.9-inbox-property", want: harness.StatusFail},
		{name: "invalid property", fault: "invalid-property", id: "19g.9-inbox-property", want: harness.StatusFail},
		{name: "restoration failure", fault: "restore-failure", id: "19g.9-inbox-property", want: harness.StatusFail},
		{name: "complexity mutation", fault: "complexity-mutation", id: "19g.9-complexity-limit", want: harness.StatusFail},
		{name: "accepted write mutates control", fault: "complexity-control-mutation", id: "19g.9-complexity-limit", want: harness.StatusFail},
		{name: "generic complexity refusal", fault: "complexity-generic", id: "19g.9-complexity-limit", want: harness.StatusSkip, detail: "inconclusive HTTP 403"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityFake(test.fault)
			result := runStrictAvailabilityCase(t, fake, test.id, nil)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictAvailabilityExpectClean(t, fake)
		})
	}
}

func TestStrictAvailabilityPropertyProfiles(t *testing.T) {
	for _, test := range []struct {
		name       string
		fault      string
		want       harness.Status
		detail     string
		originally bool
	}{
		{name: "protected", fault: "protected", want: harness.StatusPass, detail: "protected", originally: true},
		{name: "allprop inclusion is a note", fault: "allprop-include", want: harness.StatusPass, detail: "SHOULD NOT", originally: true},
		{name: "originally absent", want: harness.StatusPass, originally: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityFake(test.fault)
			fake.availabilitySet = test.originally
			if !test.originally {
				fake.availability = ""
			}
			result := runStrictAvailabilityCase(t, fake, "19g.9-inbox-property", nil)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			if test.originally {
				strictAvailabilityExpectClean(t, fake)
			} else {
				strictAvailabilityExpectAbsentClean(t, fake)
			}
		})
	}
}

func TestStrictAvailabilityOptionalProfiles(t *testing.T) {
	t.Run("no second user", func(t *testing.T) {
		features := strictAvailabilityFeatures()
		features.HasSecondUser = false
		fake := newStrictAvailabilityFake("")
		result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", features)
		if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "second user is not available") {
			t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
		}
		strictAvailabilityExpectClean(t, fake)
	})
	t.Run("no auto schedule", func(t *testing.T) {
		features := strictAvailabilityFeatures()
		delete(features.DAVTokens, "calendar-auto-schedule")
		fake := newStrictAvailabilityFake("")
		result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", features)
		if result.Status != harness.StatusPass || !strings.Contains(result.Detail, "calendar-auto-schedule is not available") {
			t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
		}
		strictAvailabilityExpectClean(t, fake)
	})
	t.Run("property not applicable", func(t *testing.T) {
		features := strictAvailabilityFeatures()
		delete(features.DAVTokens, "calendar-auto-schedule")
		fake := newStrictAvailabilityFake("")
		result := runStrictAvailabilityCase(t, fake, "19g.9-inbox-property", features)
		if result.Status != harness.StatusSkip {
			t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
		}
		strictAvailabilityExpectClean(t, fake)
	})
}

func TestStrictAvailabilityComplexityBoundAndValidity(t *testing.T) {
	for _, count := range []int{2, 4, 8} {
		body := strictAvailabilityComplexityDocument("availability-validity", count)
		if err := strictAvailabilityValidateDocument(body, 1); err != nil {
			t.Errorf("complexity object %d is invalid: %v", count, err)
		}
		counts, err := strictAvailabilityComponentCounts(body)
		if err != nil || counts["VAVAILABILITY"] != 1 {
			t.Errorf("complexity object %d counts = %v, %v", count, counts, err)
		}
	}
}

func TestStrictAvailabilityCleanupResidualFails(t *testing.T) {
	fake := newStrictAvailabilityFake("cleanup-residual")
	result := runStrictAvailabilityCase(t, fake, "19g.9-discovery-aggregation", nil)
	if result.Status != harness.StatusFail {
		t.Fatalf("status = %s, detail = %q", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.calendars == 0 || snapshot.objects == 0 {
		t.Fatalf("residual state was not retained by the fault: %+v", snapshot)
	}
}

func TestStrictAvailabilitySecondPathGuard(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL, User: "bob", Password: "secret2"})
	if err != nil {
		t.Fatal(err)
	}
	ht := &harness.T{Client2: cl}
	valid, err := strictAvailabilitySecondPath(ht, "/calendars/bob/", "/calendars/bob/calendar/availability.ics")
	if err != nil || valid != "/calendars/bob/calendar/availability.ics" {
		t.Fatalf("valid path = %q, %v", valid, err)
	}
	absolute, err := strictAvailabilitySecondPath(ht, "/calendars/bob/", server.URL+"/calendars/bob/calendar/availability.ics")
	if err != nil || absolute != "/calendars/bob/calendar/availability.ics" {
		t.Fatalf("same-origin absolute path = %q, %v", absolute, err)
	}
	for _, candidate := range []string{
		"/calendars/bob/../alice/availability.ics",
		"/calendars/bob/%2e%2e/alice/availability.ics",
		"/calendars/bob/%2f..%2falice/availability.ics",
		"/calendars/alice/availability.ics",
		other.URL + "/calendars/bob/availability.ics",
		"//" + strings.TrimPrefix(other.URL, "http://") + "/calendars/bob/availability.ics",
	} {
		if _, err := strictAvailabilitySecondRequest(context.Background(), ht, "/calendars/bob/", "PUT", candidate, []byte("x")); err == nil {
			t.Errorf("unsafe candidate %q was accepted", candidate)
		}
	}
	if _, err := strictAvailabilitySecondRequest(context.Background(), ht, other.URL+"/calendars/bob/", "PUT", "/calendars/bob/availability.ics", []byte("x")); err == nil {
		t.Errorf("cross-origin home was accepted")
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("rejected paths generated %d requests", got)
	}
}

func strictAvailabilityTestFreeBusy(lines ...string) []byte {
	content := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VFREEBUSY", "UID:freebusy@caldavtest.local", "DTSTAMP:20260101T000000Z"}
	content = append(content, lines...)
	content = append(content, "END:VFREEBUSY", "END:VCALENDAR")
	return []byte(strings.Join(content, "\r\n") + "\r\n")
}

func TestStrictAvailabilityPeriodSemantics(t *testing.T) {
	ht := &harness.T{}
	want := []strictAvailabilityPeriod{strictAvailabilityMustPeriod("20260202T090000Z", "20260202T100000Z", "BUSY-UNAVAILABLE")}
	equivalent := strictAvailabilityTestFreeBusy(
		"FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T093000Z/PT30M",
		"FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T090000Z/20260202T093000Z",
	)
	if !strictAvailabilityExpectPeriods(ht, "equivalent", equivalent, want) {
		t.Errorf("equivalent duration and split periods were rejected")
	}
	differentType := strictAvailabilityTestFreeBusy("FREEBUSY;FBTYPE=BUSY:20260202T090000Z/20260202T100000Z")
	if strictAvailabilityExpectPeriods(ht, "different type", differentType, want) {
		t.Errorf("different FBTYPE was accepted")
	}
}

func TestStrictAvailabilityRecursiveValidation(t *testing.T) {
	valid := strictAvailabilityDocument("valid@caldavtest.local")
	if err := strictAvailabilityValidateDocument(valid, 1); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}
	tests := []struct {
		name string
		body []byte
	}{
		{name: "nested event", body: []byte(strings.Replace(string(valid), "END:VAVAILABILITY", "BEGIN:VEVENT\r\nUID:nested@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VEVENT\r\nEND:VAVAILABILITY", 1))},
		{name: "nested available event", body: []byte(strings.Replace(string(valid), "END:AVAILABLE", "BEGIN:VEVENT\r\nUID:nested@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VEVENT\r\nEND:AVAILABLE", 1))},
		{name: "top-level event", body: []byte(strings.Replace(string(valid), "END:VCALENDAR", "BEGIN:VEVENT\r\nUID:nested@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1))},
		{name: "missing available start", body: []byte(strings.Replace(string(valid), "DTSTART:20260202T090000Z\r\n", "", 1))},
		{name: "duplicate availability uid", body: []byte(strings.Replace(string(valid), "DTSTAMP:20260101T000000Z", "UID:duplicate@caldavtest.local\r\nDTSTAMP:20260101T000000Z", 1))},
		{name: "duration without start", body: []byte(strings.Replace(string(valid), "DTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z", "DURATION:P1D", 1))},
		{name: "method in object", body: []byte(strings.Replace(string(valid), "PRODID:-//caldavtest//EN", "PRODID:-//caldavtest//EN\r\nMETHOD:PUBLISH", 1))},
		{name: "mismatched framing", body: []byte(strings.Replace(string(valid), "END:AVAILABLE", "END:VAVAILABILITY", 1))},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := strictAvailabilityValidateDocument(test.body, 1); err == nil {
				t.Errorf("invalid document was accepted")
			}
		})
	}
}
