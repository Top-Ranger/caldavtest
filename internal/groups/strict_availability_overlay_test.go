package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictAvailabilityOverlayCase(t *testing.T, fake *strictAvailabilityOverlayFake, id string, features *discovery.Features) harness.Result {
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
		Client: cl, Client2: cl2, Features: features, Seed: 73,
		FixturePrefixes: []string{"/calendars/alice/", "/inbox/alice/", "/outbox/alice/"},
	})
	registerStrictAvailability(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictAvailabilityOverlayExpectClean(t *testing.T, fake *strictAvailabilityOverlayFake, originallyPresent bool) strictAvailabilityOverlaySnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.calendars != 0 || snapshot.objects != 0 {
		t.Errorf("residual calendar state: calendars=%d objects=%d", snapshot.calendars, snapshot.objects)
	}
	property := snapshot.properties["bob"]
	if property.present != originallyPresent {
		t.Errorf("property presence = %v, want %v", property.present, originallyPresent)
	}
	if originallyPresent {
		original := string(strictAvailabilityOverlayDocuments("original-overlay", true)[0].body)
		if !strictTimezoneSemanticEqual(property.value, original) {
			t.Errorf("original property was not restored")
		}
	}
	return snapshot
}

func strictAvailabilityOverlayRequestCount(snapshot strictAvailabilityOverlaySnapshot, method string) int {
	count := 0
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, method+" ") {
			count++
		}
	}
	return count
}

func TestStrictAvailabilityOverlayReferenceMatrix(t *testing.T) {
	documents := strictAvailabilityOverlayDocuments("reference-overlay", true)
	objects := map[string][]byte{}
	for _, document := range documents {
		if err := strictAvailabilityOverlayValidateDocument(document); err != nil {
			t.Fatalf("%s: %v", document.name, err)
		}
		objects["/calendars/bob/overlay/"+document.name+".ics"] = document.body
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		start, _ := strictAvailabilityParseTime(query.start)
		end, _ := strictAvailabilityParseTime(query.end)
		periods, err := strictAvailabilityOverlayReferencePeriods(objects, "/calendars/bob/overlay/", start, end, strictAvailabilityOverlayReferenceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !strictAvailabilityOverlayPeriodsEqual(periods, query.want) {
			t.Errorf("%s periods = %+v, want %+v", query.name, periods, query.want)
		}
	}
	inboxObjects := map[string][]byte{}
	for _, document := range documents[1:] {
		inboxObjects["/calendars/bob/inbox/"+document.name+".ics"] = document.body
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		start, _ := strictAvailabilityParseTime(query.start)
		end, _ := strictAvailabilityParseTime(query.end)
		periods, err := strictAvailabilityOverlayReferencePeriods(inboxObjects, "/calendars/bob/inbox/", start, end, strictAvailabilityOverlayReferenceOptions{includeInbox: true, inboxAvailability: documents[0].body})
		if err != nil {
			t.Fatal(err)
		}
		if !strictAvailabilityOverlayPeriodsEqual(periods, query.want) {
			t.Errorf("Inbox %s periods = %+v, want %+v", query.name, periods, query.want)
		}
	}
	start, _ := strictAvailabilityParseTime("20260202T000000Z")
	end, _ := strictAvailabilityParseTime("20260203T000000Z")
	overlayOnly, err := strictAvailabilityOverlayReferencePeriods(inboxObjects, "/calendars/bob/inbox/", start, end, strictAvailabilityOverlayReferenceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantOverlayOnly := strictAvailabilityRangePeriods(
		"20260202T120000Z", "20260202T140000Z", "BUSY",
		"20260202T150000Z", "20260202T160000Z", "BUSY-TENTATIVE",
		"20260202T170000Z", "20260202T173000Z", "BUSY",
		"20260202T230000Z", "20260202T231500Z", "BUSY-UNAVAILABLE",
		"20260202T233000Z", "20260202T234500Z", "BUSY",
	)
	if !strictAvailabilityOverlayPeriodsEqual(overlayOnly, wantOverlayOnly) {
		t.Errorf("overlay-only periods = %+v, want %+v", overlayOnly, wantOverlayOnly)
	}
}

func TestStrictAvailabilityOverlayCompliant(t *testing.T) {
	for _, test := range []struct {
		id        string
		put       int
		report    int
		post      int
		proppatch int
	}{
		{id: "19g.9c-overlay-report", put: 5, report: 2},
		{id: "19g.9c-overlay-itip", put: 5, report: 2, post: 2, proppatch: 2},
		{id: "19g.9c-inbox-overlay", put: 4, post: 2, proppatch: 2},
	} {
		t.Run(test.id, func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake("")
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			snapshot := strictAvailabilityOverlayExpectClean(t, fake, true)
			for _, count := range []struct {
				method string
				want   int
			}{{"PUT", test.put}, {"REPORT", test.report}, {"POST", test.post}, {"PROPPATCH", test.proppatch}} {
				if got := strictAvailabilityOverlayRequestCount(snapshot, count.method); got != count.want {
					t.Errorf("%s count = %d, want %d; requests=%v", count.method, got, count.want, snapshot.requests)
				}
			}
		})
	}
}

func TestStrictAvailabilityOverlayPropertyAbsent(t *testing.T) {
	for _, test := range []struct {
		id        string
		proppatch int
	}{
		{id: "19g.9c-overlay-itip"},
		{id: "19g.9c-inbox-overlay", proppatch: 2},
	} {
		t.Run(test.id, func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake("")
			fake.properties["bob"] = strictAvailabilityOverlayPropertyState{}
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			snapshot := strictAvailabilityOverlayExpectClean(t, fake, false)
			if got := strictAvailabilityOverlayRequestCount(snapshot, "PROPPATCH"); got != test.proppatch {
				t.Errorf("PROPPATCH count = %d, want %d", got, test.proppatch)
			}
		})
	}
}

func TestStrictAvailabilityOverlayFaultMatrix(t *testing.T) {
	for _, test := range []struct {
		name         string
		id           string
		fault        string
		want         harness.Status
		detail       string
		restoreFault bool
	}{
		{name: "ignored events", id: "19g.9c-overlay-report", fault: "ignore-events", want: harness.StatusFail, detail: "REPORT full"},
		{name: "ignored stored freebusy", id: "19g.9c-overlay-report", fault: "ignore-freebusy", want: harness.StatusFail, detail: "REPORT full"},
		{name: "transparent event busy", id: "19g.9c-overlay-report", fault: "transparent-busy", want: harness.StatusFail, detail: "REPORT full"},
		{name: "free period busy", id: "19g.9c-overlay-report", fault: "free-as-busy", want: harness.StatusFail, detail: "REPORT full"},
		{name: "availability after overlay", id: "19g.9c-overlay-report", fault: "overlay-first", want: harness.StatusFail, detail: "REPORT full"},
		{name: "ignored report", id: "19g.9c-overlay-report", fault: "ignore-report", want: harness.StatusFail, detail: "REPORT full"},
		{name: "storage mutation", id: "19g.9c-overlay-report", fault: "storage-mutation", want: harness.StatusFail, detail: "stored object differs"},
		{name: "missing component", id: "19g.9c-overlay-report", fault: "missing-component", want: harness.StatusFail, detail: "lacks VFREEBUSY"},
		{name: "report fixture refused", id: "19g.9c-overlay-report", fault: "fixture-refused", want: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "ignored itip", id: "19g.9c-overlay-itip", fault: "ignore-itip", want: harness.StatusFail, detail: "iTIP full"},
		{name: "entrypoint divergence", id: "19g.9c-overlay-itip", fault: "entrypoint-diverge", want: harness.StatusFail, detail: "iTIP full"},
		{name: "post mutation", id: "19g.9c-overlay-itip", fault: "post-mutation", want: harness.StatusFail, detail: "post-iTIP read-back"},
		{name: "restoration failure", id: "19g.9c-overlay-itip", fault: "restore-failure", want: harness.StatusFail, detail: "deferred property restoration", restoreFault: true},
		{name: "protected baseline property", id: "19g.9c-overlay-itip", fault: "property-protected", want: harness.StatusSkip, detail: "protected"},
		{name: "itip fixture refused", id: "19g.9c-overlay-itip", fault: "fixture-refused", want: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "ignored inbox availability", id: "19g.9c-inbox-overlay", fault: "ignore-inbox", want: harness.StatusFail, detail: "iTIP full"},
		{name: "inbox post mutation", id: "19g.9c-inbox-overlay", fault: "post-mutation", want: harness.StatusFail, detail: "post-Inbox-iTIP read-back"},
		{name: "protected overlay property", id: "19g.9c-inbox-overlay", fault: "property-protected", want: harness.StatusSkip, detail: "protected"},
		{name: "inbox fixture refused", id: "19g.9c-inbox-overlay", fault: "fixture-refused", want: harness.StatusSkip, detail: "server refuses fixture"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityOverlayFake(test.fault)
			result := runStrictAvailabilityOverlayCase(t, fake, test.id, nil)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			if test.restoreFault {
				snapshot := fake.snapshot()
				if len(snapshot.unexpected) != 0 || snapshot.calendars != 0 || snapshot.objects != 0 {
					t.Errorf("unexpected residual state: %+v", snapshot)
				}
				if snapshot.properties["bob"].present {
					t.Errorf("restore fault unexpectedly preserved the original property")
				}
				return
			}
			strictAvailabilityOverlayExpectClean(t, fake, true)
		})
	}
}
