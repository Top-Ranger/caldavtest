package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictProxyDenialProperties struct {
	displayname  string
	resourcetype *strictXMLNode
}

type strictProxyDenialFixture struct {
	membership       *strictProxyMembershipFixture
	calendar         string
	object           string
	newObject        string
	outbox           string
	inbox            string
	user2Inbox       string
	uid              string
	original         []byte
	calendarMembers  map[string]bool
	calendarProps    strictProxyDenialProperties
	outboxProps      strictProxyDenialProperties
	scheduleMembers  map[string]map[string]bool
	scheduleClients  map[string]*client.Client
	baselineCalendar map[string]bool
	baselineOutbox   map[string]bool
	cleaned          bool
}

func strictProxyDenialPropertiesRead(ctx context.Context, t *harness.T, path, label string) (strictProxyDenialProperties, error) {
	var snapshot strictProxyDenialProperties
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:displayname/>", "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return snapshot, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return snapshot, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return snapshot, err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		return snapshot, fmt.Errorf("%s omitted %s", label, path)
	}
	displayname := strictXMLProperty(responseNode, davNamespace, "displayname", 200)
	resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200)
	if displayname == nil || resourcetype == nil {
		return snapshot, fmt.Errorf("%s omitted displayname or resourcetype", label)
	}
	snapshot.displayname = strictXMLText(displayname)
	snapshot.resourcetype = resourcetype
	return snapshot, nil
}

func strictProxyDenialPropertiesEqual(a, b strictProxyDenialProperties) bool {
	return a.displayname == b.displayname && strictNotificationXMLEqual(a.resourcetype, b.resourcetype)
}

func strictProxyDenialGet(ctx context.Context, cl *client.Client, path string) (*client.Response, error) {
	return cl.Do(ctx, client.Request{Method: "GET", Path: path, NoRedirect: true})
}

func strictProxyDenialExpect(t *harness.T, label string, response *client.Response, target, space, local string) error {
	if !strictExpectNeedPrivileges(t, label, response) {
		return fmt.Errorf("%s returned an inapplicable denial", label)
	}
	if response.Status == http.StatusNotFound {
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	need := strictXMLFirst(root, davNamespace, "need-privileges")
	for _, resource := range strictXMLChildren(need, davNamespace, "resource") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(resource, davNamespace, "href")))
		privilege := strictXMLFirst(resource, davNamespace, "privilege")
		if strictSameHref(href, target) && strictXMLFirst(privilege, space, local) != nil {
			return nil
		}
	}
	t.Errorf("%s need-privileges does not identify %s and {%s}%s", label, target, space, local)
	return fmt.Errorf("need-privileges target or privilege differs")
}

func strictProxyDenialVerifyCalendar(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture, label string) error {
	response, err := strictProxyDenialGet(ctx, t.Client, fixture.object)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK || !ical.EqualUnordered(response.Body, fixture.original) {
		t.Errorf("%s changed the protected object content", label)
		return fmt.Errorf("protected object content differs")
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.calendar)
	if err != nil {
		return err
	}
	if !strictNotificationMembersEqual(members, fixture.calendarMembers) {
		t.Errorf("%s changed calendar namespace members", label)
		return fmt.Errorf("calendar namespace differs")
	}
	properties, err := strictProxyDenialPropertiesRead(ctx, t, fixture.calendar, label+" properties")
	if err != nil {
		return err
	}
	if !strictProxyDenialPropertiesEqual(properties, fixture.calendarProps) {
		t.Errorf("%s changed calendar properties", label)
		return fmt.Errorf("calendar properties differ")
	}
	if err := strictNotificationAbsent(ctx, t.Client, fixture.newObject); err != nil {
		t.Errorf("%s created the attempted object namespace: %v", label, err)
		return err
	}
	return nil
}

func strictProxyDenialVerifySchedule(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture, label string) error {
	for collection, baseline := range fixture.scheduleMembers {
		members, err := strictSharingSchedulingMembers(ctx, fixture.scheduleClients[collection], collection)
		if err != nil {
			return err
		}
		if !strictNotificationMembersEqual(members, baseline) {
			t.Errorf("%s changed scheduling members on %s", label, collection)
			return fmt.Errorf("scheduling members differ")
		}
	}
	properties, err := strictProxyDenialPropertiesRead(ctx, t, fixture.outbox, label+" outbox properties")
	if err != nil {
		return err
	}
	if !strictProxyDenialPropertiesEqual(properties, fixture.outboxProps) {
		t.Errorf("%s changed outbox properties", label)
		return fmt.Errorf("outbox properties differ")
	}
	return nil
}

func strictProxyDenialSweepSchedule(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture, label string) error {
	var first error
	for collection, baseline := range fixture.scheduleMembers {
		cl := fixture.scheduleClients[collection]
		members, err := strictSharingSchedulingMembers(ctx, cl, collection)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		for href := range members {
			if baseline[href] {
				continue
			}
			response, err := strictProxyDenialGet(ctx, cl, href)
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			if response.Status == http.StatusNotFound {
				continue
			}
			if response.Status != http.StatusOK {
				if first == nil {
					first = fmt.Errorf("%s residual %s GET returned HTTP %d", label, href, response.Status)
				}
				continue
			}
			if !strings.Contains(string(response.Body), fixture.uid) {
				continue
			}
			if err := strictSharingDeleteVerified(ctx, cl, href, label+" fixture message "+href); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

func strictProxyDenialRestoreOutbox(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture, label string) error {
	current, err := strictProxyDenialPropertiesRead(ctx, t, fixture.outbox, label+" preflight")
	if err != nil {
		return err
	}
	if strictProxyDenialPropertiesEqual(current, fixture.outboxProps) {
		return nil
	}
	if !strictNotificationXMLEqual(current.resourcetype, fixture.outboxProps.resourcetype) {
		t.Errorf("%s changed the outbox resourcetype", label)
		return fmt.Errorf("outbox resourcetype differs")
	}
	body := dav.PropPatchSetBody(`<D:displayname xmlns:D="DAV:">` + xmlEsc(fixture.outboxProps.displayname) + `</D:displayname>`)
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPPATCH", Path: fixture.outbox, Body: body})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" restore displayname", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s restore returned HTTP %d", label, response.Status)
		return fmt.Errorf("outbox restoration failed")
	}
	restored, err := strictProxyDenialPropertiesRead(ctx, t, fixture.outbox, label+" read-back")
	if err != nil {
		return err
	}
	if !strictProxyDenialPropertiesEqual(restored, fixture.outboxProps) {
		t.Errorf("%s did not restore outbox properties", label)
		return fmt.Errorf("outbox restoration read-back differs")
	}
	return nil
}

func strictProxyDenialBaselinePrivileges(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture) error {
	for _, target := range []struct {
		path string
		dest *map[string]bool
	}{{fixture.calendar, &fixture.baselineCalendar}, {fixture.outbox, &fixture.baselineOutbox}} {
		privileges, err := strictProxyPrivilegeRead(ctx, t, target.path, "19i.3a non-proxy baseline "+target.path)
		if err != nil {
			var unavailable *strictProxyPrivilegeUnavailableError
			if errors.As(err, &unavailable) {
				*target.dest = map[string]bool{}
				continue
			}
			return strictProxyMembershipError(t, err)
		}
		*target.dest = privileges
	}
	return nil
}

func strictProxyDenialRequest(ctx context.Context, t *harness.T, fixture *strictProxyDenialFixture, method, path string, body []byte, contentType, label, space, local string) error {
	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
	if err != nil {
		return err
	}
	return strictProxyDenialExpect(t, label, response, path, space, local)
}

func strictProxyDenialSchedulingBody(fixture *strictProxyDenialFixture, organizer, attendee string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:" + fixture.uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20990202T090000Z\r\nDTEND:20990202T100000Z\r\nORGANIZER:" + organizer + "\r\nATTENDEE:" + attendee + "\r\nSUMMARY:Proxy denial scheduling control\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictProxyDenialRun(ctx context.Context, t *harness.T) error {
	if t.Feats.ScheduleInboxURL == "" || t.Feats.ScheduleOutboxURL == "" || len(t.Feats.CalendarUserAddresses) == 0 {
		return sharingUnsupported("owner scheduling URLs or calendar user address are unavailable")
	}
	user2, err := user2Principal(ctx, t)
	if err != nil {
		return err
	}
	attendee, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	user2Inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if user2 == "" || attendee == "" || user2Inbox == "" {
		return sharingUnsupported("second-user principal, address, or Inbox is unavailable")
	}
	read, write, err := proxyChildren(ctx, t)
	if err != nil {
		return err
	}
	if read == "" || write == "" {
		t.Errorf("19i.3a proxy read/write child principals are unavailable")
		return fmt.Errorf("proxy children missing")
	}
	membership := &strictProxyMembershipFixture{owner: ownPrincipal(t), user2: user2, read: read, write: write}
	if err := strictProxyMembershipCapture(ctx, t, membership); err != nil {
		return err
	}
	defer func() {
		if membership.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictProxyMembershipCleanup(cleanupCtx, t, membership, "19i.3a deferred membership cleanup"); err != nil {
			t.Errorf("19i.3a deferred membership cleanup: %v", err)
		}
	}()
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.3a non-proxy"); err != nil {
		return err
	}
	calendar := mkCal(ctx, t, "strict-proxy-denial", "VEVENT")
	fixture := &strictProxyDenialFixture{membership: membership, calendar: "/" + calendar, outbox: t.Feats.ScheduleOutboxURL, inbox: t.Feats.ScheduleInboxURL, user2Inbox: user2Inbox, uid: t.Fixtures.Path("proxy-denial") + "@caldavtest.local", scheduleMembers: map[string]map[string]bool{}, scheduleClients: map[string]*client.Client{}}
	fixture.object = fixture.calendar + "/target.ics"
	fixture.newObject = fixture.calendar + "/attempted.ics"
	if err := strictNotificationAbsent(ctx, t.Client, fixture.object); err != nil {
		return err
	}
	fixture.original = icalEvent(fixture.uid, "20990202T090000Z", "20990202T100000Z", "Proxy denial original")
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(fixture.object, "/"), "text/calendar; charset=utf-8", fixture.original); err != nil {
		return err
	}
	if err := strictNotificationAbsent(ctx, t.Client, fixture.newObject); err != nil {
		return err
	}
	t.Fixtures.Track(strings.TrimPrefix(fixture.newObject, "/"))
	fixture.calendarMembers, err = strictSharingSchedulingMembers(ctx, t.Client, fixture.calendar)
	if err != nil {
		return err
	}
	fixture.calendarProps, err = strictProxyDenialPropertiesRead(ctx, t, fixture.calendar, "19i.3a calendar baseline properties")
	if err != nil {
		return err
	}
	fixture.outboxProps, err = strictProxyDenialPropertiesRead(ctx, t, fixture.outbox, "19i.3a outbox baseline properties")
	if err != nil {
		return err
	}
	for collection, cl := range map[string]*client.Client{fixture.outbox: t.Client, fixture.inbox: t.Client, fixture.user2Inbox: t.Client2} {
		members, err := strictSharingSchedulingMembers(ctx, cl, collection)
		if err != nil {
			return err
		}
		fixture.scheduleMembers[collection] = members
		fixture.scheduleClients[collection] = cl
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictProxyDenialRestoreOutbox(cleanupCtx, t, fixture, "19i.3a deferred outbox restore"); err != nil {
			t.Errorf("19i.3a deferred outbox restore: %v", err)
		}
		if err := strictProxyDenialSweepSchedule(cleanupCtx, t, fixture, "19i.3a deferred schedule cleanup"); err != nil {
			t.Errorf("19i.3a deferred schedule cleanup: %v", err)
		}
	}()
	if err := strictProxyDenialBaselinePrivileges(ctx, t, fixture); err != nil {
		return err
	}
	organizer := t.Feats.CalendarUserAddresses[0]
	schedulingBody := strictProxyDenialSchedulingBody(fixture, organizer, attendee)
	if fixture.baselineCalendar[strictProxyPrivilegeKey(davNamespace, "read")] {
		t.Notef("19i.3a non-proxy calendar GET/PROPFIND denial is not applicable because public read is present")
	} else {
		if err := strictProxyDenialRequest(ctx, t, fixture, "GET", fixture.object, nil, "", "19i.3a non-proxy GET", davNamespace, "read"); err != nil {
			return err
		}
		if err := strictProxyDenialRequest(ctx, t, fixture, "PROPFIND", fixture.object, dav.PropfindBody(false, "<D:resourcetype/>"), "application/xml; charset=utf-8", "19i.3a non-proxy PROPFIND", davNamespace, "read"); err != nil {
			return err
		}
	}
	if fixture.baselineOutbox[strictProxyPrivilegeKey(davNamespace, "write")] || fixture.baselineOutbox[strictProxyPrivilegeKey(caldavNamespace, "schedule")] {
		t.Notef("19i.3a non-proxy scheduling denial is not applicable because public write or schedule is present")
	} else if err := strictProxyDenialRequest(ctx, t, fixture, "POST", fixture.outbox, schedulingBody, "text/calendar; charset=utf-8", "19i.3a non-proxy scheduling POST", caldavNamespace, "schedule"); err != nil {
		return err
	}
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.3a read-only"); err != nil {
		return err
	}
	if err := strictProxyMembershipApply(ctx, t, read, append(strictProxyMembershipIsolated(membership, read), user2), "19i.3a read-only add"); err != nil {
		return err
	}
	if err := strictProxyMembershipRequireReverse(ctx, t, membership, "calendar-proxy-read-for", true, "19i.3a read-only reverse"); err != nil {
		return err
	}
	readControl, err := strictProxyDenialGet(ctx, t.Client2, fixture.object)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19i.3a read-only GET control", readControl)
	if readControl.Status != http.StatusOK || !ical.EqualUnordered(readControl.Body, fixture.original) {
		t.Errorf("19i.3a read-only GET control failed with HTTP %d", readControl.Status)
		return fmt.Errorf("read control failed")
	}
	changed := icalEvent(fixture.uid, "20990202T090000Z", "20990202T100000Z", "Proxy denial changed")
	if err := strictProxyDenialRequest(ctx, t, fixture, "PUT", fixture.object, changed, "text/calendar; charset=utf-8", "19i.3a read-only PUT overwrite", davNamespace, "write"); err != nil {
		return err
	}
	if err := strictProxyDenialVerifyCalendar(ctx, t, fixture, "19i.3a PUT overwrite read-back"); err != nil {
		return err
	}
	if err := strictProxyDenialRequest(ctx, t, fixture, "PUT", fixture.newObject, changed, "text/calendar; charset=utf-8", "19i.3a read-only PUT create", davNamespace, "write"); err != nil {
		return err
	}
	if err := strictProxyDenialVerifyCalendar(ctx, t, fixture, "19i.3a PUT create read-back"); err != nil {
		return err
	}
	propertyBody := dav.PropPatchSetBody(`<D:displayname xmlns:D="DAV:">Changed by read-only proxy</D:displayname>`)
	if err := strictProxyDenialRequest(ctx, t, fixture, "PROPPATCH", fixture.calendar, propertyBody, "application/xml; charset=utf-8", "19i.3a read-only PROPPATCH", davNamespace, "write"); err != nil {
		return err
	}
	if err := strictProxyDenialVerifyCalendar(ctx, t, fixture, "19i.3a PROPPATCH read-back"); err != nil {
		return err
	}
	if fixture.baselineOutbox[strictProxyPrivilegeKey(davNamespace, "write")] || fixture.baselineOutbox[strictProxyPrivilegeKey(caldavNamespace, "schedule")] {
		t.Notef("19i.3a read-only scheduling denial is not applicable because public write or schedule is present")
	} else {
		if err := strictProxyDenialRequest(ctx, t, fixture, "POST", fixture.outbox, schedulingBody, "text/calendar; charset=utf-8", "19i.3a read-only scheduling POST", caldavNamespace, "schedule"); err != nil {
			return err
		}
		if err := strictProxyDenialVerifySchedule(ctx, t, fixture, "19i.3a scheduling read-back"); err != nil {
			return err
		}
	}
	if err := strictProxyDenialVerifyCalendar(ctx, t, fixture, "19i.3a final calendar"); err != nil {
		return err
	}
	if err := strictProxyDenialVerifySchedule(ctx, t, fixture, "19i.3a final schedule"); err != nil {
		return err
	}
	if err := strictProxyDenialSweepSchedule(ctx, t, fixture, "19i.3a schedule cleanup"); err != nil {
		return err
	}
	if err := strictProxyMembershipCleanup(ctx, t, membership, "19i.3a cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	membership.cleaned = true
	t.Notef("19i.3a denial responses and content/property/namespace/scheduling non-mutation verified; fixture cleanup completed")
	return nil
}
