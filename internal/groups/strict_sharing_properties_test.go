package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingPropertiesClean(t *testing.T, fake *strictSharingNotificationFake) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != 0 || snapshot.mountOwners != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
		t.Errorf("residual state = %+v", snapshot)
	}
	return snapshot
}

func TestStrictSharingPropertyMatrixCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		replyPosts    int
		documentReads int
	}{
		{name: "default", replyPosts: 1, documentReads: 3},
		{name: "publish-allowed", fault: "publish-allowed", detail: "can-be-published=true", replyPosts: 1, documentReads: 3},
		{name: "organizer-omitted", fault: "organizer-missing", detail: "SHOULD", replyPosts: 1, documentReads: 3},
		{name: "privacy-no-users", fault: "privacy-no-users", detail: "0 CS:user", replyPosts: 1, documentReads: 3},
		{name: "mount-modes-absent", fault: "mount-modes-absent", detail: "does not advertise", replyPosts: 1, documentReads: 3},
		{name: "instant-accepted", fault: "instant-accepted-property", detail: "instant-accepted", documentReads: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4-sharing-property-matrix")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := strictSharingPropertiesClean(t, fake)
			if snapshot.created != 1 || snapshot.sharePosts != 2 || snapshot.replyPosts != test.replyPosts || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingPropertyMatrixPreservesPreexistingMount(t *testing.T) {
	fake := newStrictSharingNotificationFake("preexisting-mount")
	result := runStrictSharingCase(t, fake, "19h.4-sharing-property-matrix")
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != 1 || snapshot.mountOwners != 1 || snapshot.invites != 0 || snapshot.notifications != 2 {
		t.Errorf("residual state = %+v, want only the preexisting mount", snapshot)
	}
	if snapshot.created != 1 || snapshot.sharePosts != 2 || snapshot.replyPosts != 1 || snapshot.documentReads != 3 {
		t.Errorf("request counts = %+v", snapshot)
	}
}

func TestStrictSharingPropertyMatrixFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "modes-duplicate", fault: "modes-duplicate", status: harness.StatusFail, detail: "allowed-sharing-modes"},
		{name: "modes-unknown", fault: "modes-unknown", status: harness.StatusFail, detail: "allowed-sharing-modes"},
		{name: "owner-marker-missing", fault: "owner-marker-missing", status: harness.StatusFail, detail: "shared-owner"},
		{name: "owner-marker-stale", fault: "owner-marker-stale", status: harness.StatusFail, detail: "unshared owner"},
		{name: "owner-shared-marker", fault: "owner-shared-marker", status: harness.StatusFail, detail: "shared owner"},
		{name: "sharee-marker-missing", fault: "sharee-marker-missing", status: harness.StatusFail, detail: "sharee mount"},
		{name: "sharee-owner-marker", fault: "sharee-owner-marker", status: harness.StatusFail, detail: "sharee mount"},
		{name: "shared-url-missing", fault: "shared-url-missing", status: harness.StatusFail, detail: "shared-url"},
		{name: "shared-url-wrong", fault: "shared-url-wrong", status: harness.StatusFail, detail: "shared-url"},
		{name: "owner-missing", fault: "owner-missing", status: harness.StatusFail, detail: "DAV:owner"},
		{name: "owner-wrong", fault: "owner-wrong", status: harness.StatusFail, detail: "DAV:owner"},
		{name: "mount-invite-missing", fault: "mount-invite-missing", status: harness.StatusFail, detail: "CS:invite"},
		{name: "organizer-wrong", fault: "organizer-wrong", status: harness.StatusFail, detail: "CS:organizer"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.4-sharing-property-matrix")
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictSharingPropertiesClean(t, fake)
		})
	}
}

func TestStrictSharingAllowedModesReference(t *testing.T) {
	for _, test := range []struct {
		name      string
		body      string
		shared    bool
		published bool
		wantError bool
	}{
		{name: "empty", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"/>`},
		{name: "shared", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/></CS:allowed-sharing-modes>`, shared: true},
		{name: "published", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-published/></CS:allowed-sharing-modes>`, published: true},
		{name: "both", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/><CS:can-be-published/></CS:allowed-sharing-modes>`, shared: true, published: true},
		{name: "duplicate-shared", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/><CS:can-be-shared/></CS:allowed-sharing-modes>`, wantError: true},
		{name: "duplicate-published", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-published/><CS:can-be-published/></CS:allowed-sharing-modes>`, wantError: true},
		{name: "reversed", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-published/><CS:can-be-shared/></CS:allowed-sharing-modes>`, wantError: true},
		{name: "unknown", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:unknown/></CS:allowed-sharing-modes>`, wantError: true},
		{name: "nonempty", body: `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared>text</CS:can-be-shared></CS:allowed-sharing-modes>`, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, err := strictParseXML([]byte(test.body))
			if err != nil {
				t.Fatal(err)
			}
			shared, published, err := strictSharingAllowedModes(root)
			if (err != nil) != test.wantError || shared != test.shared || published != test.published {
				t.Fatalf("shared=%v published=%v err=%v", shared, published, err)
			}
		})
	}
}
