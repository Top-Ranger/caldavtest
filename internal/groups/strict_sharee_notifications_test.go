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

func runStrictShareeCase(t *testing.T, fake *strictShareeFake, id string) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	newClient := func(user, password string) *client.Client {
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: user, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	features := &discovery.Features{
		DAVTokens:   map[string]bool{"calendarserver-sharing": true, "calendar-access": true},
		HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: "/principals/alice/",
		HasSecondUser: true, HasThirdUser: fake.fault != "third-user-disabled",
	}
	runner := harness.New(harness.Options{
		Client: newClient("alice", "secret"), Client2: newClient("bob", "secret2"), Client3: newClient("charlie", "secret3"),
		Features: features, Seed: 73, FixturePrefixes: []string{"/calendars/alice/"},
	})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func strictShareeClean(t *testing.T, fake *strictShareeFake, preexisting bool) strictShareeFakeSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	if preexisting {
		mounts = 1
	}
	if snapshot.calendars != 0 || snapshot.invites != 0 || snapshot.mounts != mounts || snapshot.notifications != 3 {
		t.Errorf("residual state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictShareeNotificationsCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		documentReads int
		preexisting   bool
	}{
		{name: "default", documentReads: 53},
		{name: "instant-accepted", fault: "instant-accepted", documentReads: 53},
		{name: "duplicate-unchanged", fault: "duplicate-unchanged", detail: "SHOULD NOT/unmatched", documentReads: 65},
		{name: "duplicate-changed", fault: "duplicate-changed", detail: "duplicate changed-sharee", documentReads: 106},
		{name: "coalesce-updates", fault: "coalesce-updates", documentReads: 36},
		{name: "preexisting-mount", fault: "preexisting-mount", documentReads: 53, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.5a-sharee-notification-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictShareeClean(t, fake, test.preexisting)
			if snapshot.created != 2 || snapshot.sharePosts != 5 || test.documentReads >= 0 && snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictShareeNotificationsFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "third-user-disabled", fault: "third-user-disabled", status: harness.StatusSkip},
		{name: "third-user-missing", fault: "third-user-missing", status: harness.StatusSkip, detail: "third-user"},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "missing-second", fault: "missing-second", status: harness.StatusFail, detail: "MUST notification missing for second"},
		{name: "missing-third", fault: "missing-third", status: harness.StatusFail, detail: "MUST notification missing for third"},
		{name: "missing-multi-third", fault: "missing-multi-third", status: harness.StatusFail, detail: "MUST notification missing for third"},
		{name: "wrong-status", fault: "wrong-status", status: harness.StatusFail, detail: "MUST notification missing"},
		{name: "wrong-access", fault: "wrong-access", status: harness.StatusFail, detail: "MUST notification missing"},
		{name: "share-refused", fault: "share-refused", status: harness.StatusFail, detail: "CS:share returned HTTP 403"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictShareeFake(test.fault)
			result := runStrictShareeCase(t, fake, "19h.5a-sharee-notification-matrix")
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 3 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictShareeClean(t, fake, false)
		})
	}
}
