package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictNotificationStatusDocument(stamp, inner string) string {
	return `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>` + stamp + `</CS:dtstamp>` + inner + `</CS:notification>`
}

func strictNotificationStatusProperty(inner string) string {
	return `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:" xmlns:X="urn:example:future">` + inner + `</CS:notificationtype>`
}

func strictNotificationStatusReferenceType(t *testing.T, inner string) *strictXMLNode {
	t.Helper()
	document, err := strictNotificationStatusParse([]byte(strictNotificationStatusDocument("2011-12-09T11:12:53-05:00", inner)))
	if err != nil {
		t.Fatal(err)
	}
	return document.typeChild
}

func TestStrictNotificationStatusTimestamps(t *testing.T) {
	for _, value := range []string{
		"2011-12-09T11:12:53-05:00",
		"2011-12-09T11:12:53.123Z",
		"20111209T111253Z",
		"20111209T111253-0500",
		"20111209T111253+0000",
		"20111209T111253.123Z",
	} {
		t.Run("valid_"+value, func(t *testing.T) {
			if err := strictNotificationStatusTimestamp(value); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, value := range []string{"", "yesterday", "2011-12-09", "20111209T111253", "2011-12-09T11:12:53"} {
		t.Run("invalid_"+value, func(t *testing.T) {
			if err := strictNotificationStatusTimestamp(value); err == nil {
				t.Fatalf("timestamp %q was accepted", value)
			}
		})
	}
}

func TestStrictSharingNotificationAcceptsCompactTimestamp(t *testing.T) {
	document, err := strictSharingParseNotification([]byte(strictNotificationStatusDocument("20111209T111253Z", `<CS:systemstatus/>`)))
	if err != nil {
		t.Fatal(err)
	}
	if document.typeName != "systemstatus" {
		t.Fatalf("notification type = %q", document.typeName)
	}
}

func TestStrictNotificationStatusReferenceMatrix(t *testing.T) {
	for _, test := range []struct {
		name  string
		kind  string
		inner string
	}{
		{name: "system-default-low-description", kind: "system", inner: `<CS:systemstatus><CS:description>Outage</CS:description></CS:systemstatus>`},
		{name: "system-medium-href", kind: "system", inner: `<CS:systemstatus type="medium"><D:href>https://example.test/status</D:href></CS:systemstatus>`},
		{name: "system-high-both-language", kind: "system", inner: `<CS:systemstatus type="high"><D:href>https://example.test/status</D:href><CS:description xml:lang="en_US">Emergency</CS:description></CS:systemstatus>`},
		{name: "system-empty-description-present", kind: "system", inner: `<CS:systemstatus><CS:description/></CS:systemstatus>`},
		{name: "quota-warning", kind: "quota", inner: `<CS:quota-status><CS:quota type="warning"><CS:quota-type><CS:attachments/></CS:quota-type><CS:quota-percent-used>80</CS:quota-percent-used><CS:quota-count>0</CS:quota-count><D:href>https://example.test/quota</D:href></CS:quota></CS:quota-status>`},
		{name: "quota-default-exceeded", kind: "quota", inner: `<CS:quotastatus><CS:quota><CS:quota-type><CS:events/></CS:quota-type></CS:quota></CS:quotastatus>`},
		{name: "quota-zero-and-large", kind: "quota", inner: `<CS:quota-status><CS:quota type="exceeded"><CS:quota-type/><CS:quota-percent-used>100</CS:quota-percent-used><CS:quota-count>999999999999999999999999999999</CS:quota-count></CS:quota></CS:quota-status>`},
		{name: "quota-leading-zeroes", kind: "quota", inner: `<CS:quota-status><CS:quota type="warning"><CS:quota-type/><CS:quota-percent-used>000</CS:quota-percent-used><CS:quota-count>0004980</CS:quota-count></CS:quota></CS:quota-status>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			node := strictNotificationStatusReferenceType(t, test.inner)
			var err error
			if test.kind == "system" {
				err = strictNotificationStatusSystem(node)
			} else {
				err = strictNotificationStatusQuota(node)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, test := range []struct {
		name   string
		kind   string
		inner  string
		detail string
	}{
		{name: "system-type", kind: "system", inner: `<CS:systemstatus type="urgent"><CS:description>Outage</CS:description></CS:systemstatus>`, detail: "not low, medium, or high"},
		{name: "system-neither", kind: "system", inner: `<CS:systemstatus/>`, detail: "at least one present"},
		{name: "system-duplicate-href", kind: "system", inner: `<CS:systemstatus><D:href>https://example.test/a</D:href><D:href>https://example.test/b</D:href></CS:systemstatus>`, detail: "at most one href"},
		{name: "system-relative-href", kind: "system", inner: `<CS:systemstatus><D:href>/status</D:href></CS:systemstatus>`, detail: "absolute HTTP(S)"},
		{name: "system-structured-description", kind: "system", inner: `<CS:systemstatus><CS:description><CS:b>Outage</CS:b></CS:description></CS:systemstatus>`, detail: "CDATA"},
		{name: "system-empty-language", kind: "system", inner: `<CS:systemstatus><CS:description xml:lang="">Outage</CS:description></CS:systemstatus>`, detail: "xml:lang is empty"},
		{name: "system-reversed", kind: "system", inner: `<CS:systemstatus><CS:description>Outage</CS:description><D:href>https://example.test/status</D:href></CS:systemstatus>`, detail: "out-of-order"},
		{name: "quota-empty", kind: "quota", inner: `<CS:quota-status/>`, detail: "no CS:quota"},
		{name: "quota-type", kind: "quota", inner: `<CS:quota-status><CS:quota type="critical"><CS:quota-type/></CS:quota></CS:quota-status>`, detail: "not warning or exceeded"},
		{name: "quota-missing-type", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-percent-used>80</CS:quota-percent-used></CS:quota></CS:quota-status>`, detail: "requires one quota-type"},
		{name: "quota-percent-negative", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-percent-used>-1</CS:quota-percent-used></CS:quota></CS:quota-status>`, detail: "not a nonnegative integer"},
		{name: "quota-count-negative", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-count>-2</CS:quota-count></CS:quota></CS:quota-status>`, detail: "not a nonnegative integer"},
		{name: "quota-percent-decimal", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-percent-used>1.5</CS:quota-percent-used></CS:quota></CS:quota-status>`, detail: "not a nonnegative integer"},
		{name: "quota-count-empty", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-count/></CS:quota></CS:quota-status>`, detail: "is empty"},
		{name: "quota-relative-href", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><D:href>/quota</D:href></CS:quota></CS:quota-status>`, detail: "absolute HTTP(S)"},
		{name: "quota-reversed", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-percent-used>80</CS:quota-percent-used><CS:quota-type/></CS:quota></CS:quota-status>`, detail: "out-of-order"},
		{name: "quota-duplicate-count", kind: "quota", inner: `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-count>1</CS:quota-count><CS:quota-count>2</CS:quota-count></CS:quota></CS:quota-status>`, detail: "at most one percent, count, and href"},
	} {
		t.Run(test.name, func(t *testing.T) {
			node := strictNotificationStatusReferenceType(t, test.inner)
			var err error
			if test.kind == "system" {
				err = strictNotificationStatusSystem(node)
			} else {
				err = strictNotificationStatusQuota(node)
			}
			if err == nil || !strings.Contains(err.Error(), test.detail) {
				t.Fatalf("error = %v, want substring %q", err, test.detail)
			}
		})
	}
}

func strictNotificationStatusAdd(fake *strictSharingNotificationFake, user, name, body, property string) {
	fake.notifications["/notifications/"+user+"/"+name] = strictSharingFakeNotification{body: body, property: property}
}

func newStrictNotificationStatusFake(fault string, controlled bool) *strictSharingNotificationFake {
	fake := newStrictSharingNotificationFake(fault)
	if controlled {
		strictNotificationStatusAdd(fake, "alice", "status-href.xml", strictNotificationStatusDocument("20111209T111253Z", `<CS:systemstatus type="medium"><D:href>https://example.test/status</D:href></CS:systemstatus>`), strictNotificationStatusProperty(`<CS:systemstatus type="medium"/>`))
		strictNotificationStatusAdd(fake, "alice", "quota.xml", strictNotificationStatusDocument("20111209T111253-0500", `<CS:quota-status><CS:quota type="warning"><CS:quota-type><CS:attachments/></CS:quota-type><CS:quota-percent-used>80</CS:quota-percent-used><D:href>https://example.test/quota</D:href></CS:quota><CS:quota type="exceeded"><CS:quota-type><CS:events/></CS:quota-type><CS:quota-percent-used>102</CS:quota-percent-used><CS:quota-count>4980</CS:quota-count></CS:quota></CS:quota-status>`), strictNotificationStatusProperty(`<CS:quota-status/>`))
		strictNotificationStatusAdd(fake, "alice", "unknown.xml", `not-xml`, strictNotificationStatusProperty(`<X:future-status mode="opaque"/>`))
		strictNotificationStatusAdd(fake, "bob", "status-description.xml", strictNotificationStatusDocument("2011-12-09T11:12:53-05:00", `<CS:systemstatus type="high"><CS:description xml:lang="en_US">Emergency</CS:description></CS:systemstatus>`), strictNotificationStatusProperty(`<CS:systemstatus type="high"/>`))
		strictNotificationStatusAdd(fake, "bob", "quota-compact.xml", strictNotificationStatusDocument("20111209T111253Z", `<CS:quotastatus><CS:quota><CS:quota-type><CS:events/></CS:quota-type><CS:quota-percent-used>0</CS:quota-percent-used><CS:quota-count>0</CS:quota-count></CS:quota></CS:quotastatus>`), strictNotificationStatusProperty(`<CS:quotastatus/>`))
		strictNotificationStatusAdd(fake, "bob", "unknown.xml", `<not-xml`, strictNotificationStatusProperty(`<CS:future-notification/>`))
	}
	switch fault {
	case "status-system-type":
		strictNotificationStatusAdd(fake, "alice", "existing.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:systemstatus type="urgent"><CS:description>Existing</CS:description></CS:systemstatus>`), strictNotificationStatusProperty(`<CS:systemstatus type="urgent"/>`))
	case "status-system-neither":
		strictNotificationStatusAdd(fake, "alice", "existing.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:systemstatus type="low"/>`), strictNotificationStatusProperty(`<CS:systemstatus type="low"/>`))
	case "status-system-href":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:systemstatus type="medium"><D:href>/status</D:href></CS:systemstatus>`), strictNotificationStatusProperty(`<CS:systemstatus type="medium"/>`))
	case "status-system-property":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:systemstatus type="high"><CS:description>Outage</CS:description></CS:systemstatus>`), strictNotificationStatusProperty(`<CS:systemstatus type="low"/>`))
	case "status-quota-empty":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quota-status/>`), strictNotificationStatusProperty(`<CS:quota-status/>`))
	case "status-quota-type":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quota-status><CS:quota type="critical"><CS:quota-type/></CS:quota></CS:quota-status>`), strictNotificationStatusProperty(`<CS:quota-status/>`))
	case "status-quota-negative":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quota-status><CS:quota><CS:quota-type/><CS:quota-percent-used>-1</CS:quota-percent-used></CS:quota></CS:quota-status>`), strictNotificationStatusProperty(`<CS:quota-status/>`))
	case "status-quota-count":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quotastatus><CS:quota><CS:quota-type/><CS:quota-count>1.5</CS:quota-count></CS:quota></CS:quotastatus>`), strictNotificationStatusProperty(`<CS:quotastatus/>`))
	case "status-quota-href":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quota-status><CS:quota><CS:quota-type/><D:href>/quota</D:href></CS:quota></CS:quota-status>`), strictNotificationStatusProperty(`<CS:quota-status/>`))
	case "status-quota-mismatch":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", strictNotificationStatusDocument("2026-01-01T00:00:00Z", `<CS:quota-status><CS:quota><CS:quota-type/></CS:quota></CS:quota-status>`), strictNotificationStatusProperty(`<CS:quotastatus/>`))
	case "status-known-malformed":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", `not-xml`, strictNotificationStatusProperty(`<CS:systemstatus type="low"/>`))
	case "status-unknown-missing-property":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", `not-xml`, "")
	case "status-unknown-structured-property":
		strictNotificationStatusAdd(fake, "alice", "fault.xml", `not-xml`, strictNotificationStatusProperty(`<CS:future-notification>text</CS:future-notification>`))
	}
	return fake
}

func strictNotificationStatusClean(t *testing.T, fake *strictSharingNotificationFake, baseline int, preexisting bool) strictSharingNotificationSnapshot {
	t.Helper()
	snapshot := fake.snapshot()
	mounts := 0
	if preexisting {
		mounts = 1
	}
	if snapshot.calendars != 0 || snapshot.calendarOwners != 0 || snapshot.collections != 0 || snapshot.sharedOwners != 0 || snapshot.mounts != mounts || snapshot.mountOwners != mounts || snapshot.invites != 0 || snapshot.notifications != baseline || snapshot.propertyOverrides != 0 || snapshot.objects != 0 || snapshot.perUserObjects != 0 || snapshot.componentObjects != 0 || snapshot.notifyChanges != 0 || snapshot.notifyChangeCounts != 0 {
		t.Errorf("residual state = %+v, want %d baseline notifications", snapshot, baseline)
	}
	return snapshot
}

func strictNotificationStatusRequireCompletion(t *testing.T, detail string) {
	t.Helper()
	for _, want := range []string{
		"section 5.2.1 names quotastatus while its DTD and examples use quota-status",
		"known-type control and baseline preservation verified before and after cleanup",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail = %q, want substring %q", detail, want)
		}
	}
}

func TestStrictNotificationStatusCompliant(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		controlled    bool
		replyPosts    int
		documentReads int
		preexisting   bool
	}{
		{name: "minimal", replyPosts: 1, documentReads: 11},
		{name: "full", fault: "status-full", controlled: true, replyPosts: 1, documentReads: 23},
		{name: "instant", fault: "instant-accepted-property", controlled: true, replyPosts: 0, documentReads: 21},
		{name: "preexisting", fault: "preexisting-mount", controlled: true, replyPosts: 1, documentReads: 23, preexisting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictNotificationStatusFake(test.fault, test.controlled)
			baseline := len(fake.notifications)
			result := runStrictSharingCase(t, fake, "19h.12a-system-quota-unknown")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			strictNotificationStatusRequireCompletion(t, result.Detail)
			snapshot := strictNotificationStatusClean(t, fake, baseline, test.preexisting)
			if snapshot.created != 1 || snapshot.sharePosts != 1 || snapshot.replyPosts != test.replyPosts || snapshot.objectPuts != 0 || snapshot.patchRequests != 0 || snapshot.documentReads != test.documentReads || snapshot.reportRequests != 0 {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictNotificationStatusSkipProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", detail: "can-be-shared"},
		{name: "fixture-refused", fault: "fixture-refused", detail: "MKCALENDAR"},
		{name: "notification-url-missing", fault: "notification-url-missing", detail: "notifications"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictNotificationStatusFake(test.fault, false)
			baseline := len(fake.notifications)
			result := runStrictSharingCase(t, fake, "19h.12a-system-quota-unknown")
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			strictNotificationStatusClean(t, fake, baseline, false)
		})
	}
}

func TestStrictNotificationStatusFaults(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		controlled    bool
		baselineDelta int
	}{
		{name: "share-refused", fault: "share-refused", detail: "CS:share returned HTTP 403"},
		{name: "control-missing", fault: "missing-notification", detail: "required invitation"},
		{name: "system-type", fault: "status-system-type", detail: "not low, medium, or high"},
		{name: "system-neither", fault: "status-system-neither", detail: "at least one present"},
		{name: "system-href", fault: "status-system-href", detail: "absolute HTTP(S)"},
		{name: "system-property", fault: "status-system-property", detail: "notificationtype"},
		{name: "quota-empty", fault: "status-quota-empty", detail: "no CS:quota"},
		{name: "quota-type", fault: "status-quota-type", detail: "not warning or exceeded"},
		{name: "quota-negative", fault: "status-quota-negative", detail: "not a nonnegative integer"},
		{name: "quota-count", fault: "status-quota-count", detail: "not a nonnegative integer"},
		{name: "quota-href", fault: "status-quota-href", detail: "absolute HTTP(S)"},
		{name: "quota-mismatch", fault: "status-quota-mismatch", detail: "notificationtype"},
		{name: "known-malformed", fault: "status-known-malformed", detail: "character data outside the XML root"},
		{name: "unknown-missing-property", fault: "status-unknown-missing-property", detail: "notificationtype property is missing"},
		{name: "unknown-structured-property", fault: "status-unknown-structured-property", detail: "is not empty"},
		{name: "unknown-discarded", fault: "status-unknown-discarded", detail: "discarded unrelated notification", controlled: true, baselineDelta: -1},
		{name: "valid-mutated", fault: "status-valid-mutation", detail: "changed unrelated valid notification", controlled: true},
		{name: "cleanup-residual", fault: "cleanup-residual", detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictNotificationStatusFake(test.fault, test.controlled)
			baseline := len(fake.notifications)
			result := runStrictSharingCase(t, fake, "19h.12a-system-quota-unknown")
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL; detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= baseline {
					t.Fatal("cleanup fault left no residual notification")
				}
				return
			}
			strictNotificationStatusClean(t, fake, baseline+test.baselineDelta, false)
		})
	}
}
