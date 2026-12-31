package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictNotificationProtectionClean(t *testing.T, fake *strictSharingNotificationFake) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.collections != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
		t.Errorf("residual state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictNotificationProtectionCompliant(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "propstat"},
		{name: "high-level", fault: "proppatch-high-level"},
		{name: "allprop-inclusion", fault: "allprop-includes", detail: "SHOULD NOT"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.3-notification-protection")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictNotificationProtectionClean(t, fake)
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != 0 || snapshot.putRequests != 1 || snapshot.mkcolRequests != 1 || snapshot.patchRequests != 2 || snapshot.documentReads != 5 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictNotificationProtectionFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "put-accept", fault: "put-accept", status: harness.StatusFail, detail: "unexpectedly succeeded"},
		{name: "put-mutation", fault: "put-mutation", status: harness.StatusFail, detail: "absence check"},
		{name: "mkcol-accept", fault: "mkcol-accept", status: harness.StatusFail, detail: "unexpectedly succeeded"},
		{name: "mkcol-mutation", fault: "mkcol-mutation", status: harness.StatusFail, detail: "absence check"},
		{name: "proppatch-accept", fault: "proppatch-accept", status: harness.StatusFail, detail: "unexpectedly succeeded"},
		{name: "proppatch-mutation", fault: "proppatch-mutation", status: harness.StatusFail, detail: "changed protected state"},
		{name: "proppatch-ok", fault: "proppatch-ok", status: harness.StatusFail, detail: "high-level 4xx"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.3-notification-protection")
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 && snapshot.collections == 0 {
					t.Fatal("cleanup fault left no observable residual state")
				}
				return
			}
			strictNotificationProtectionClean(t, fake)
		})
	}
}

func TestStrictNotificationXMLEquality(t *testing.T) {
	a, err := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `" type="primary"><CS:invite-notification/></CS:notificationtype>`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := strictParseXML([]byte(`<notificationtype xmlns="` + csNS + `" type="primary"><invite-notification/></notificationtype>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strictNotificationXMLEqual(a, b) {
		t.Fatal("semantically equivalent XML differs")
	}
	for _, candidate := range []string{
		`<CS:notificationtype xmlns:CS="` + csNS + `" type="secondary"><CS:invite-notification/></CS:notificationtype>`,
		`<CS:notificationtype xmlns:CS="` + csNS + `" type="primary"><CS:invite-reply/></CS:notificationtype>`,
		`<CS:notificationtype xmlns:CS="` + csNS + `" type="primary"><CS:invite-notification>changed</CS:invite-notification></CS:notificationtype>`,
	} {
		node, err := strictParseXML([]byte(candidate))
		if err != nil {
			t.Fatal(err)
		}
		if strictNotificationXMLEqual(a, node) {
			t.Errorf("changed XML was accepted: %s", candidate)
		}
	}
}
