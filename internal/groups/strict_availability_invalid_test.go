package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func runStrictAvailabilityInvalidCase(t *testing.T, fake *strictAvailabilityInvalidFake, id string) harness.Result {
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
	features := strictAvailabilityFeatures()
	features.DAVTokens["acl"] = true
	features.HasACL = true
	runner := harness.New(harness.Options{
		Client: cl, Client2: cl2, Features: features, Seed: 97,
		FixturePrefixes: []string{"/calendars/alice/", "/inbox/alice/", "/outbox/alice/"},
	})
	registerStrictAvailability(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results for %s, want 1", len(results), id)
	}
	return results[0]
}

func strictAvailabilityInvalidExpectClean(t *testing.T, fake *strictAvailabilityInvalidFake, originallyPresent bool) strictAvailabilityInvalidSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if len(snapshot.unexpected) != 0 {
		t.Errorf("unexpected fake requests: %v", snapshot.unexpected)
	}
	if snapshot.calendars != 0 || snapshot.objects != 0 {
		t.Errorf("residual state: calendars=%d objects=%d", snapshot.calendars, snapshot.objects)
	}
	if snapshot.property.present != originallyPresent {
		t.Errorf("property presence = %v, want %v", snapshot.property.present, originallyPresent)
	}
	if originallyPresent {
		original := string(strictAvailabilityDocument("original-invalid@caldavtest.local"))
		if !strictTimezoneSemanticEqual(snapshot.property.value, original) {
			t.Errorf("original property was not restored")
		}
	}
	return snapshot
}

func strictAvailabilityInvalidRequestCount(snapshot strictAvailabilityInvalidSnapshot, method string) int {
	count := 0
	for _, request := range snapshot.requests {
		if strings.HasPrefix(request, method+" ") {
			count++
		}
	}
	return count
}

func TestStrictAvailabilityInvalidClassifier(t *testing.T) {
	if got := strictAvailabilityInvalidClassifier(strictAvailabilityDocument("classifier-valid@caldavtest.local")); got != "" {
		t.Fatalf("valid control classified as %q", got)
	}
	if got := strictAvailabilityInvalidClassifier(strictAvailabilityInvalidPrivateDocument("classifier-private@caldavtest.local")); got != "" {
		t.Fatalf("private valid control classified as %q", got)
	}
	for _, probe := range strictAvailabilityInvalidProbes() {
		uid := "classifier-" + probe.name + "@caldavtest.local"
		if got := strictAvailabilityInvalidClassifier(strictAvailabilityInvalidDocument(uid, probe.name)); got != probe.precondition {
			t.Errorf("%s classifier = %q, want %q", probe.name, got, probe.precondition)
		}
	}
}

func TestStrictAvailabilityInvalidCompliant(t *testing.T) {
	for _, test := range []struct {
		id        string
		put       int
		report    int
		proppatch int
		acl       int
	}{
		{id: "19g.10-invalid-availability", put: 46, report: 2},
		{id: "19g.10-invalid-property", proppatch: 8},
		{id: "19g.10-complexity-limit", put: 4, report: 4},
		{id: "19g.10-unauthorized-availability", put: 3, report: 1, proppatch: 1, acl: 1},
	} {
		t.Run(test.id, func(t *testing.T) {
			fake := newStrictAvailabilityInvalidFake("")
			result := runStrictAvailabilityInvalidCase(t, fake, test.id)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			snapshot := strictAvailabilityInvalidExpectClean(t, fake, true)
			for _, count := range []struct {
				method string
				want   int
			}{{"PUT", test.put}, {"REPORT", test.report}, {"PROPPATCH", test.proppatch}, {"ACL", test.acl}} {
				if got := strictAvailabilityInvalidRequestCount(snapshot, count.method); got != count.want {
					t.Errorf("%s count = %d, want %d; requests=%v", count.method, got, count.want, snapshot.requests)
				}
			}
		})
	}
}

func TestStrictAvailabilityInvalidPropertyAbsent(t *testing.T) {
	fake := newStrictAvailabilityInvalidFake("")
	fake.property = strictAvailabilityOverlayPropertyState{}
	result := runStrictAvailabilityInvalidCase(t, fake, "19g.10-invalid-property")
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := strictAvailabilityInvalidExpectClean(t, fake, false)
	if got := strictAvailabilityInvalidRequestCount(snapshot, "PROPPATCH"); got != 8 {
		t.Errorf("PROPPATCH count = %d, want 8", got)
	}
}

func TestStrictAvailabilityInvalidFaultMatrix(t *testing.T) {
	for _, test := range []struct {
		name         string
		id           string
		fault        string
		want         harness.Status
		detail       string
		restoreFault bool
	}{
		{name: "accepted invalid object", id: "19g.10-invalid-availability", fault: "accept-invalid", want: harness.StatusFail, detail: "missing-uid"},
		{name: "wrong precondition", id: "19g.10-invalid-availability", fault: "wrong-precondition", want: harness.StatusFail, detail: "multiple-availability"},
		{name: "refusal mutation", id: "19g.10-invalid-availability", fault: "mutation-on-refusal", want: harness.StatusFail, detail: "created absence"},
		{name: "generic status", id: "19g.10-invalid-availability", fault: "generic-status", want: harness.StatusFail, detail: "missing-uid"},
		{name: "private freebusy leak", id: "19g.10-invalid-availability", fault: "privacy-leak", want: harness.StatusFail, detail: "leaked private"},
		{name: "stored fixture refused", id: "19g.10-invalid-availability", fault: "stored-fixture-refused", want: harness.StatusSkip, detail: "server refuses fixture"},
		{name: "accepted invalid property", id: "19g.10-invalid-property", fault: "accept-invalid-property", want: harness.StatusFail, detail: "missing-uid"},
		{name: "property refusal mutation", id: "19g.10-invalid-property", fault: "property-mutation", want: harness.StatusFail, detail: "prior property value changed"},
		{name: "property restoration failure", id: "19g.10-invalid-property", fault: "restore-failure", want: harness.StatusFail, detail: "restoration", restoreFault: true},
		{name: "protected property", id: "19g.10-invalid-property", fault: "property-protected", want: harness.StatusSkip, detail: "protected"},
		{name: "complexity refusal mutation", id: "19g.10-complexity-limit", fault: "complexity-mutation", want: harness.StatusFail, detail: "refused candidate absence"},
		{name: "control report mutation", id: "19g.10-complexity-limit", fault: "report-mutation", want: harness.StatusFail, detail: "complexity initial control"},
		{name: "complexity accepted through cap", id: "19g.10-complexity-limit", fault: "complexity-accepted", want: harness.StatusSkip, detail: "through 16"},
		{name: "generic complexity refusal", id: "19g.10-complexity-limit", fault: "complexity-generic", want: harness.StatusSkip, detail: "inconclusive: HTTP 403"},
		{name: "unauthorized write accepted", id: "19g.10-unauthorized-availability", fault: "unauthorized-accept", want: harness.StatusFail, detail: "unauthorized create"},
		{name: "ACL fixture refused", id: "19g.10-unauthorized-availability", fault: "acl-refused", want: harness.StatusSkip, detail: "read-only ACL fixture"},
		{name: "Inbox write already granted", id: "19g.10-unauthorized-availability", fault: "inbox-write-granted", want: harness.StatusPass, detail: "second user has write privileges"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictAvailabilityInvalidFake(test.fault)
			result := runStrictAvailabilityInvalidCase(t, fake, test.id)
			if result.Status != test.want {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.want, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			if test.restoreFault {
				snapshot := fake.snapshot()
				if len(snapshot.unexpected) != 0 || snapshot.calendars != 0 || snapshot.objects != 0 || snapshot.patches < 8 {
					t.Errorf("unexpected restoration-fault state: %+v", snapshot)
				}
				return
			}
			snapshot := strictAvailabilityInvalidExpectClean(t, fake, true)
			if test.fault == "complexity-accepted" {
				if got := strictAvailabilityInvalidRequestCount(snapshot, "PUT"); got != 16 {
					t.Errorf("accepted-cap PUT count = %d, want 16", got)
				}
				if got := strictAvailabilityInvalidRequestCount(snapshot, "REPORT"); got != 16 {
					t.Errorf("accepted-cap REPORT count = %d, want 16", got)
				}
			}
		})
	}
}
