package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictSharingCapabilityClean(t *testing.T, fake *strictSharingNotificationFake, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := strictSharingIsolationClean(t, fake, preexisting)
	if snapshot.calendarOwners != 0 || snapshot.defaultPresent || snapshot.defaultHref != "" {
		t.Errorf("residual capability state = %+v", snapshot)
	}
	return snapshot
}

func strictSharingCapabilityRequireClassifications(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"empty modes present=true can-be-shared=false can-be-published=false",
		"publish-only modes present=true can-be-shared=false can-be-published=true",
		"modes-absent modes present=false can-be-shared=false can-be-published=false",
		"control modes present=true can-be-shared=true can-be-published=false",
		"no publication request was attempted",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictSharingCapabilityCompliant(t *testing.T) {
	for _, test := range []struct {
		name        string
		fault       string
		detail      string
		preexisting bool
	}{
		{name: "default", detail: "empty CS:share returned HTTP 403"},
		{name: "high-level-405", fault: "capability-high-level", detail: "empty CS:share returned HTTP 405"},
		{name: "ignored-200", fault: "capability-ignored", detail: "empty CS:share returned HTTP 200"},
		{name: "preexisting-mount", fault: "preexisting-mount", detail: "empty CS:share returned HTTP 403", preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.10-share-without-capability")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingCapabilityRequireClassifications(t, result.Detail)
			snapshot := strictSharingCapabilityClean(t, fake, test.preexisting)
			if snapshot.created != 4 || snapshot.sharePosts != 4 || snapshot.replyPosts != 0 || snapshot.documentReads != 19 || snapshot.objectPuts != 0 || snapshot.patchRequests != 0 || snapshot.reportRequests != 0 || snapshot.moveRequests != 0 || snapshot.copyRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingCapabilitySkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.10-share-without-capability")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictSharingCapabilityClean(t, fake, false)
		})
	}
}

func TestStrictSharingCapabilityUniform(t *testing.T) {
	for _, fault := range []string{"sharing-disabled", "capability-all-capable"} {
		t.Run(fault, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(fault)
			result := runStrictSharingCase(t, fake, "19h.10-share-without-capability")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			for _, want := range []string{"capability matrix is uniform", "no publication request was attempted"} {
				if !strings.Contains(result.Detail, want) {
					t.Errorf("detail = %q, want substring %q", result.Detail, want)
				}
			}
			strictSharingCapabilityClean(t, fake, false)
		})
	}
}

func TestStrictSharingCapabilityFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "share-accepted", fault: "capability-share-accepted", detail: "owner resourcetype changed"},
		{name: "refused-mutation", fault: "capability-refused-mutation", detail: "owner resourcetype changed"},
		{name: "invite-only", fault: "capability-invite-only", detail: "owner invite changed"},
		{name: "mount-only", fault: "capability-mount-only", detail: "sharee home membership changed"},
		{name: "owner-notification", fault: "capability-owner-notification", detail: "owner notifications changed"},
		{name: "sharee-notification", fault: "capability-sharee-notification", detail: "sharee notifications changed"},
		{name: "modes-mutation", fault: "capability-modes-mutation", detail: "allowed-sharing-modes changed"},
		{name: "invalid-modes", fault: "capability-invalid-modes", detail: "allowed-sharing-modes"},
		{name: "control-refused", fault: "capability-control-refused", detail: "capable CS:share returned HTTP 403"},
		{name: "control-refused-mutation", fault: "capability-control-refused-mutation", detail: "capable CS:share returned HTTP 403"},
		{name: "control-ignored", fault: "capability-control-ignored", detail: "CS:shared-owner"},
		{name: "control-notification-missing", fault: "capability-control-no-notification", detail: "required capable invitation"},
		{name: "control-marker-missing", fault: "owner-marker-missing", detail: "CS:shared-owner"},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingCase(t, fake, "19h.10-share-without-capability")
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictSharingCapabilityClean(t, fake, false)
		})
	}
}

func TestStrictSharingCapabilityXMLUnordered(t *testing.T) {
	first, err := strictParseXML([]byte(`<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:collection/><C:calendar/></D:resourcetype>`))
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := strictParseXML([]byte(`<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:calendar/><D:collection/></D:resourcetype>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strictSharingCapabilityXMLUnorderedEqual(first, reordered) {
		t.Fatal("property child reordering was treated as a mutation")
	}
	duplicate, err := strictParseXML([]byte(`<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:calendar/><D:collection/><D:collection/></D:resourcetype>`))
	if err != nil {
		t.Fatal(err)
	}
	if strictSharingCapabilityXMLUnorderedEqual(first, duplicate) {
		t.Fatal("duplicate property child was not detected")
	}
}
