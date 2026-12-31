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

func runStrictSharingCase(t *testing.T, fake *strictSharingNotificationFake, id string) harness.Result {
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
	features := &discovery.Features{
		DAVTokens:   map[string]bool{"calendarserver-sharing": true, "calendar-access": true},
		HasCalendar: true, CalendarHome: "/calendars/alice/", CurrentPrincipal: "/principals/alice/", HasSecondUser: true,
	}
	runner := harness.New(harness.Options{Client: cl, Client2: cl2, Features: features, Seed: 73, FixturePrefixes: []string{"/calendars/alice/"}})
	registerSharing(runner)
	results := runner.RunSelected(context.Background(), []string{id}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	return results[0]
}

func runStrictSharingNotificationCase(t *testing.T, fake *strictSharingNotificationFake) harness.Result {
	t.Helper()
	return runStrictSharingCase(t, fake, "19h.2-notification-type-agreement")
}

func strictSharingReferenceInvite(status string) (string, *strictXMLNode) {
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:invite-notification><CS:uid>invite-1</CS:uid><D:href>mailto:bob@example.test</D:href><CS:` + status + `/><CS:access><CS:read-write/></CS:access><CS:hosturl><D:href>/calendars/alice/shared</D:href></CS:hosturl><CS:organizer><D:href>mailto:alice@example.test</D:href></CS:organizer></CS:invite-notification></CS:notification>`
	property, err := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-notification/></CS:notificationtype>`))
	if err != nil {
		panic(err)
	}
	return body, property
}

func TestStrictSharingNotificationReferenceStatuses(t *testing.T) {
	for _, status := range []string{"invite-noresponse", "invite-deleted", "invite-accepted", "invite-declined"} {
		t.Run(status, func(t *testing.T) {
			body, property := strictSharingReferenceInvite(status)
			document, err := strictSharingParseNotification([]byte(body))
			if err != nil {
				t.Fatal(err)
			}
			if document.status != status || document.uid != "invite-1" {
				t.Fatalf("document = %+v", document)
			}
			if err := strictSharingCompareNotificationType(document, property); err != nil {
				t.Fatal(err)
			}
		})
	}
	body, _ := strictSharingReferenceInvite("invite-invalid")
	if _, err := strictSharingParseNotification([]byte(body)); err == nil {
		t.Fatal("invite-invalid was accepted as an invite-notification status")
	}
	for _, status := range []string{"invite-accepted", "invite-declined"} {
		body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:invite-reply><D:href>mailto:bob@example.test</D:href><CS:` + status + `/><CS:hosturl><D:href>/calendars/alice/shared</D:href></CS:hosturl><CS:in-reply-to>invite-1</CS:in-reply-to></CS:invite-reply></CS:notification>`
		document, err := strictSharingParseNotification([]byte(body))
		if err != nil || document.status != status || document.inReplyTo != "invite-1" {
			t.Errorf("invite-reply %s: document=%+v err=%v", status, document, err)
		}
	}
}

func TestStrictSharingNotificationDocumentAndPropertyMatrix(t *testing.T) {
	validBody, validProperty := strictSharingReferenceInvite("invite-noresponse")
	validDocument, err := strictSharingParseNotification([]byte(validBody))
	if err != nil {
		t.Fatal(err)
	}
	attributeBody := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:systemstatus type="high"><CS:description>Outage</CS:description></CS:systemstatus></CS:notification>`
	attributeProperty, _ := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="high"/></CS:notificationtype>`))
	attributeDocument, err := strictSharingParseNotification([]byte(attributeBody))
	if err != nil {
		t.Fatal(err)
	}
	if err := strictSharingCompareNotificationType(attributeDocument, attributeProperty); err != nil {
		t.Fatalf("matching attributes: %v", err)
	}
	for _, test := range []struct {
		name     string
		body     string
		property *strictXMLNode
	}{
		{name: "missing-dtstamp", body: strings.Replace(validBody, `<CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp>`, "", 1), property: validProperty},
		{name: "invalid-dtstamp", body: strings.Replace(validBody, "2026-02-03T04:05:06Z", "yesterday", 1), property: validProperty},
		{name: "extra-type", body: strings.Replace(validBody, "</CS:notification>", `<CS:invite-reply/></CS:notification>`, 1), property: validProperty},
		{name: "wrong-root", body: strings.Replace(validBody, `<CS:notification `, `<CS:other `, 1), property: validProperty},
		{name: "multiple-statuses", body: strings.Replace(validBody, "<CS:access>", "<CS:invite-deleted/><CS:access>", 1), property: validProperty},
		{name: "missing-property", body: validBody, property: nil},
		{name: "type-mismatch", body: validBody, property: func() *strictXMLNode {
			node, _ := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`))
			return node
		}()},
		{name: "nonempty-property", body: validBody, property: func() *strictXMLNode {
			node, _ := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-notification>copied</CS:invite-notification></CS:notificationtype>`))
			return node
		}()},
		{name: "attribute-mismatch", body: attributeBody, property: func() *strictXMLNode {
			node, _ := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="low"/></CS:notificationtype>`))
			return node
		}()},
		{name: "missing-attribute", body: attributeBody, property: func() *strictXMLNode {
			node, _ := strictParseXML([]byte(`<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus/></CS:notificationtype>`))
			return node
		}()},
	} {
		t.Run(test.name, func(t *testing.T) {
			document, err := strictSharingParseNotification([]byte(test.body))
			if err == nil {
				err = strictSharingCompareNotificationType(document, test.property)
			}
			if err == nil {
				t.Fatal("invalid notification was accepted")
			}
		})
	}
	if document, err := strictSharingParseNotification([]byte(validBody)); err != nil || document == nil || validDocument == nil {
		t.Fatalf("valid control changed: %+v, %v", document, err)
	}
}

func TestStrictSharingNotificationPathGuards(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "https://example.test/base/", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := strictSharingCollectionPath(cl, "/notifications/alice/", "/notifications/alice/n-1.xml"); err != nil || got != "/notifications/alice/n-1.xml" {
		t.Fatalf("valid collection path = %q, %v", got, err)
	}
	for _, href := range []string{"https://other.test/notifications/alice/n-1.xml", "/notifications/bob/n-1.xml", "/notifications/alice/../bob/n-1.xml", "/notifications/alice/n-1.xml#fragment"} {
		if _, err := strictSharingCollectionPath(cl, "/notifications/alice/", href); err == nil {
			t.Errorf("unsafe notification href %q was accepted", href)
		}
	}
}

func TestStrictSharingNotificationCompliant(t *testing.T) {
	fake := newStrictSharingNotificationFake("")
	result := runStrictSharingNotificationCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
		t.Errorf("residual state = %+v", snapshot)
	}
	if snapshot.created != 4 || snapshot.sharePosts != 7 || snapshot.replyPosts != 2 || snapshot.documentReads != 15 {
		t.Errorf("request counts = %+v, want created=4 shares=7 replies=2 documents=15", snapshot)
	}
}

func TestStrictSharingNotificationCleanupAcceptsGet405(t *testing.T) {
	fake := newStrictSharingNotificationFake("cleanup-get-405")
	result := runStrictSharingNotificationCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
		t.Errorf("residual state = %+v", snapshot)
	}
}

func TestStrictSharingNotificationOptionalProfiles(t *testing.T) {
	for _, test := range []struct {
		name          string
		fault         string
		detail        string
		created       int
		sharePosts    int
		replyPosts    int
		documentReads int
	}{
		{name: "owner-reply-omitted", fault: "ignore-owner-reply", detail: "SHOULD", created: 4, sharePosts: 7, replyPosts: 2, documentReads: 13},
		{name: "instant-accepted", fault: "instant-accepted", detail: "instant-invite-accepted", created: 4, sharePosts: 6, replyPosts: 0, documentReads: 11},
		{name: "instant-accepted-coalesced", fault: "instant-accepted-coalesce", detail: "instant-invite-accepted", created: 4, sharePosts: 6, replyPosts: 0, documentReads: 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingNotificationCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if snapshot.calendars != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
				t.Errorf("residual state = %+v", snapshot)
			}
			if snapshot.created != test.created || snapshot.sharePosts != test.sharePosts || snapshot.replyPosts != test.replyPosts || snapshot.documentReads != test.documentReads {
				t.Errorf("request counts = %+v", snapshot)
			}
		})
	}
}

func TestStrictSharingNotificationPreservesUnrelatedMessage(t *testing.T) {
	fake := newStrictSharingNotificationFake("unrelated-notification")
	result := runStrictSharingNotificationCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
	}
	snapshot := fake.snapshot()
	if snapshot.calendars != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 3 {
		t.Errorf("residual state = %+v, want only the two baselines and unrelated message", snapshot)
	}
	if snapshot.created != 4 || snapshot.sharePosts != 7 || snapshot.replyPosts != 2 || snapshot.documentReads != 16 {
		t.Errorf("request counts = %+v", snapshot)
	}
}

func TestStrictSharingNotificationFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		status harness.Status
		detail string
	}{
		{name: "sharing-disabled", fault: "sharing-disabled", status: harness.StatusSkip},
		{name: "fixture-refused", fault: "fixture-refused", status: harness.StatusSkip},
		{name: "notification-url-missing", fault: "notification-url-missing", status: harness.StatusSkip},
		{name: "share-refused", fault: "share-refused", status: harness.StatusFail, detail: "initial CS:share"},
		{name: "missing-notification", fault: "missing-notification", status: harness.StatusFail, detail: "invite-noresponse"},
		{name: "missing-dtstamp", fault: "missing-dtstamp", status: harness.StatusFail, detail: "dtstamp"},
		{name: "type-mismatch", fault: "type-mismatch", status: harness.StatusFail, detail: "notification not found"},
		{name: "property-content", fault: "property-content", status: harness.StatusFail, detail: "not empty"},
		{name: "attribute-mismatch", fault: "attribute-mismatch", status: harness.StatusFail, detail: "attribute"},
		{name: "invalid-status", fault: "invalid-status", status: harness.StatusFail, detail: "forbidden status"},
		{name: "ignore-accepted-update", fault: "ignore-accepted-update", status: harness.StatusFail, detail: "invite-accepted"},
		{name: "ignore-declined-update", fault: "ignore-declined-update", status: harness.StatusFail, detail: "invite-declined"},
		{name: "cleanup-residual", fault: "cleanup-residual", status: harness.StatusFail, detail: "cleanup"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictSharingNotificationFake(test.fault)
			result := runStrictSharingNotificationCase(t, fake)
			if result.Status != test.status {
				t.Fatalf("status = %s, want %s; detail = %s", result.Status, test.status, result.Detail)
			}
			if test.detail != "" && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.detail)
			}
			snapshot := fake.snapshot()
			if test.fault == "cleanup-residual" {
				if snapshot.notifications <= 2 {
					t.Fatal("cleanup fault left no observable residual notification")
				}
				return
			}
			if snapshot.calendars != 0 || snapshot.mounts != 0 || snapshot.invites != 0 || snapshot.notifications != 2 {
				t.Errorf("residual state = %+v", snapshot)
			}
		})
	}
}
