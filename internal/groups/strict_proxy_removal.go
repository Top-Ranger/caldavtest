package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictProxyRemovalProperties struct {
	groupMembership strictProxyPropertyValue
	readFor         strictProxyPropertyValue
	writeFor        strictProxyPropertyValue
}

type strictProxyRemovalProfile struct {
	name      string
	inner     string
	outer     string
	effective string
	wantRead  bool
	wantWrite bool
}

type strictProxyRemovalFixture struct {
	membership *strictProxyMembershipFixture
	resources  []strictProxyPrivilegeResource
	baseline   map[string]map[string]bool
	calendar   string
	object     string
	original   []byte
}

func strictProxyRemovalCaptureProperties(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, label string) (strictProxyRemovalProperties, error) {
	var properties strictProxyRemovalProperties
	for _, item := range []struct {
		space string
		local string
		dest  *strictProxyPropertyValue
	}{{davNamespace, "group-membership", &properties.groupMembership}, {calendarserverNS, "calendar-proxy-read-for", &properties.readFor}, {calendarserverNS, "calendar-proxy-write-for", &properties.writeFor}} {
		value, err := strictProxyPropertyRead(ctx, t, t.Client2, fixture.user2, item.space, item.local, label+" "+item.local)
		if err != nil {
			return properties, err
		}
		*item.dest = value
	}
	return properties, nil
}

func strictProxyRemovalPropertyEqual(a, b strictProxyPropertyValue) bool {
	return a.present == b.present && strictProxyMembershipEqual(a.hrefs, b.hrefs)
}

func strictProxyRemovalRequireProperties(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, want strictProxyRemovalProperties, label string) error {
	actual, err := strictProxyRemovalCaptureProperties(ctx, t, fixture, label)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	for _, item := range []struct {
		local  string
		want   strictProxyPropertyValue
		actual strictProxyPropertyValue
	}{{"group-membership", want.groupMembership, actual.groupMembership}, {"calendar-proxy-read-for", want.readFor, actual.readFor}, {"calendar-proxy-write-for", want.writeFor, actual.writeFor}} {
		if !strictProxyRemovalPropertyEqual(item.want, item.actual) {
			t.Errorf("%s changed %s: before %+v after %+v", label, item.local, item.want, item.actual)
			return fmt.Errorf("%s differs", item.local)
		}
	}
	return nil
}

func strictProxyRemovalRequireOwnerAccess(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, profile strictProxyRemovalProfile, label string) error {
	properties, err := strictProxyRemovalCaptureProperties(ctx, t, fixture, label)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	read := properties.readFor.present && strictHrefSetContains(properties.readFor.hrefs, fixture.owner)
	write := properties.writeFor.present && strictHrefSetContains(properties.writeFor.hrefs, fixture.owner)
	if read != profile.wantRead || write != profile.wantWrite {
		t.Errorf("%s reverse access read=%v write=%v, want %v/%v", label, read, write, profile.wantRead, profile.wantWrite)
		return fmt.Errorf("reverse proxy access differs")
	}
	if !properties.groupMembership.present || !strictHrefSetContains(properties.groupMembership.hrefs, profile.inner) {
		t.Errorf("%s omitted direct inner group %s", label, profile.inner)
		return fmt.Errorf("direct inner group missing")
	}
	return nil
}

func strictProxyRemovalRequireGroups(ctx context.Context, t *harness.T, fixture *strictProxyMembershipFixture, want map[string][]string, label string) error {
	for _, group := range []string{fixture.read, fixture.write} {
		actual, err := strictProxyMembers(ctx, t, group, label+" "+group)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return err
		}
		if !strictProxyMembershipEqual(actual, want[group]) {
			t.Errorf("%s members on %s = %v, want %v", label, group, actual, want[group])
			return fmt.Errorf("group members differ on %s", group)
		}
	}
	return nil
}

func strictProxyRemovalMemberSets(fixture *strictProxyRemovalFixture, profile strictProxyRemovalProfile) (map[string][]string, map[string][]string) {
	setup := map[string][]string{
		fixture.membership.read:  append([]string{}, strictProxyMembershipIsolated(fixture.membership, fixture.membership.read)...),
		fixture.membership.write: append([]string{}, strictProxyMembershipIsolated(fixture.membership, fixture.membership.write)...),
	}
	after := map[string][]string{
		fixture.membership.read:  append([]string{}, strictProxyMembershipIsolated(fixture.membership, fixture.membership.read)...),
		fixture.membership.write: append([]string{}, strictProxyMembershipIsolated(fixture.membership, fixture.membership.write)...),
	}
	setup[profile.inner] = append(setup[profile.inner], fixture.membership.user2)
	if profile.outer != "" {
		setup[profile.outer] = append(setup[profile.outer], profile.inner)
		after[profile.outer] = append(after[profile.outer], profile.inner)
	}
	return setup, after
}

func strictProxyRemovalOwnerBody(ctx context.Context, t *harness.T, path string, want []byte, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK || !ical.EqualUnordered(response.Body, want) {
		t.Errorf("%s owner read-back returned HTTP %d with different content", label, response.Status)
		return fmt.Errorf("owner content differs")
	}
	return nil
}

func strictProxyRemovalGet(ctx context.Context, t *harness.T, path string, want []byte, publicRead bool, denied bool, label string) error {
	response, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	if !denied || publicRead {
		strictNoteStatus(t, label, response)
		if response.Status != http.StatusOK || !ical.EqualUnordered(response.Body, want) {
			t.Errorf("%s returned HTTP %d with different content", label, response.Status)
			return fmt.Errorf("operational read control differs")
		}
		if denied && publicRead {
			t.Notef("%s: public baseline read preserves operational access; exact privilege restoration is checked separately", label)
		}
		return nil
	}
	return strictProxyDenialExpect(t, label, response, path, davNamespace, "read")
}

func strictProxyRemovalDeniedPut(ctx context.Context, t *harness.T, path string, body []byte, label string) error {
	response, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	return strictProxyDenialExpect(t, label, response, path, davNamespace, "write")
}

func strictProxyRemovalRunProfile(ctx context.Context, t *harness.T, fixture *strictProxyRemovalFixture, profile strictProxyRemovalProfile) error {
	membership := fixture.membership
	label := "19i.4 " + profile.name
	if err := strictProxyMembershipReset(ctx, t, membership, label+" reset"); err != nil {
		return err
	}
	isolated, err := strictProxyRemovalCaptureProperties(ctx, t, membership, label+" isolated properties")
	if err != nil {
		t.Errorf("%s isolated properties: %v", label, err)
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, fixture.resources, fixture.baseline, "baseline", label+" baseline privileges"); err != nil {
		return err
	}
	setup, after := strictProxyRemovalMemberSets(fixture, profile)
	if err := strictProxyMembershipApply(ctx, t, profile.inner, setup[profile.inner], label+" inner add"); err != nil {
		return err
	}
	if profile.outer != "" {
		if err := strictProxyMembershipApply(ctx, t, profile.outer, setup[profile.outer], label+" outer nest"); err != nil {
			return err
		}
	}
	if err := strictProxyRemovalRequireGroups(ctx, t, membership, setup, label+" setup groups"); err != nil {
		return err
	}
	if err := strictProxyRemovalRequireOwnerAccess(ctx, t, membership, profile, label+" setup reverse"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, fixture.resources, fixture.baseline, profile.effective, label+" granted privileges"); err != nil {
		return err
	}
	if err := strictProxyRemovalGet(ctx, t, fixture.object, fixture.original, false, false, label+" granted GET"); err != nil {
		return err
	}
	writePath := ""
	var writeBody []byte
	if profile.effective == "write" {
		writePath = fixture.calendar + "/removal-" + profile.name + ".ics"
		if err := strictNotificationAbsent(ctx, t.Client, writePath); err != nil {
			return err
		}
		t.Fixtures.Track(strings.TrimPrefix(writePath, "/"))
		uid := t.Fixtures.Path("proxy-removal-"+profile.name) + "@caldavtest.local"
		writeBody = icalEvent(uid, "20990203T090000Z", "20990203T100000Z", "Proxy removal granted write")
		response, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: writePath, Body: writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" granted PUT", response)
		if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
			t.Errorf("%s granted PUT returned HTTP %d", label, response.Status)
			return fmt.Errorf("granted write failed")
		}
		if err := strictProxyRemovalOwnerBody(ctx, t, writePath, writeBody, label+" granted PUT read-back"); err != nil {
			return err
		}
	}
	if err := strictProxyMembershipApply(ctx, t, profile.inner, after[profile.inner], label+" removal"); err != nil {
		return err
	}
	if err := strictProxyRemovalRequireGroups(ctx, t, membership, after, label+" removed groups"); err != nil {
		return err
	}
	if err := strictProxyRemovalRequireProperties(ctx, t, membership, isolated, label+" removed properties"); err != nil {
		return err
	}
	if err := strictProxyPrivilegeRequire(ctx, t, fixture.resources, fixture.baseline, "baseline", label+" revoked privileges"); err != nil {
		return err
	}
	publicRead := fixture.baseline["calendar"][strictProxyPrivilegeKey(davNamespace, "read")]
	if err := strictProxyRemovalGet(ctx, t, fixture.object, fixture.original, publicRead, true, label+" revoked GET"); err != nil {
		return err
	}
	if writePath != "" {
		if err := strictProxyRemovalGet(ctx, t, writePath, writeBody, publicRead, true, label+" revoked written-object GET"); err != nil {
			return err
		}
		if fixture.baseline["calendar"][strictProxyPrivilegeKey(davNamespace, "write")] {
			t.Notef("%s: public baseline write makes the post-removal PUT denial inapplicable; exact privilege restoration is checked separately", label)
		} else {
			changed := icalEvent(t.Fixtures.Path("proxy-removal-denied-"+profile.name)+"@caldavtest.local", "20990203T090000Z", "20990203T100000Z", "Proxy removal denied write")
			if err := strictProxyRemovalDeniedPut(ctx, t, writePath, changed, label+" revoked PUT"); err != nil {
				return err
			}
			if err := strictProxyRemovalOwnerBody(ctx, t, writePath, writeBody, label+" revoked PUT read-back"); err != nil {
				return err
			}
		}
	}
	if err := strictProxyRemovalOwnerBody(ctx, t, fixture.object, fixture.original, label+" final owner content"); err != nil {
		return err
	}
	t.Notef("%s immediate reverse-property, effective-privilege, operational-access, and unrelated-membership removal checks completed", label)
	return nil
}

func strictProxyRemovalRun(ctx context.Context, t *harness.T) error {
	if t.Feats.ScheduleInboxURL == "" || t.Feats.ScheduleOutboxURL == "" {
		return sharingUnsupported("owner scheduling Inbox and Outbox are unavailable")
	}
	user2, err := user2Principal(ctx, t)
	if err != nil {
		return err
	}
	if user2 == "" {
		return sharingUnsupported("second-user principal is unavailable")
	}
	read, write, err := proxyChildren(ctx, t)
	if err != nil {
		return err
	}
	if read == "" || write == "" {
		t.Errorf("19i.4 proxy read/write child principals are unavailable")
		return fmt.Errorf("proxy children missing")
	}
	membership := &strictProxyMembershipFixture{owner: ownPrincipal(t), user2: user2, read: read, write: write}
	if strictSameHref(membership.owner, membership.user2) || strictSameHref(membership.read, membership.write) {
		t.Errorf("19i.4 owner, user2, and proxy groups must be distinct")
		return fmt.Errorf("proxy principals are not distinct")
	}
	if err := strictProxyMembershipCapture(ctx, t, membership); err != nil {
		return err
	}
	defer func() {
		if membership.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictProxyMembershipCleanup(cleanupCtx, t, membership, "19i.4 deferred cleanup"); err != nil {
			t.Errorf("19i.4 deferred cleanup: %v", err)
		}
	}()
	if err := strictProxyMembershipReset(ctx, t, membership, "19i.4 initial reset"); err != nil {
		return err
	}
	calendar := mkCal(ctx, t, "strict-proxy-removal", "VEVENT")
	fixture := &strictProxyRemovalFixture{membership: membership, calendar: "/" + calendar}
	fixture.object = fixture.calendar + "/original.ics"
	fixture.original = icalEvent(t.Fixtures.Path("proxy-removal-original")+"@caldavtest.local", "20990202T090000Z", "20990202T100000Z", "Proxy removal original")
	if err := strictNotificationAbsent(ctx, t.Client, fixture.object); err != nil {
		return err
	}
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(fixture.object, "/"), "text/calendar; charset=utf-8", fixture.original); err != nil {
		return err
	}
	if err := strictProxyRemovalOwnerBody(ctx, t, fixture.object, fixture.original, "19i.4 original owner read-back"); err != nil {
		return err
	}
	fixture.resources = []strictProxyPrivilegeResource{{name: "calendar", path: fixture.calendar}, {name: "inbox", path: t.Feats.ScheduleInboxURL, scheduling: true}, {name: "outbox", path: t.Feats.ScheduleOutboxURL, scheduling: true}}
	fixture.baseline, err = strictProxyPrivilegeCapture(ctx, t, fixture.resources, "19i.4 non-proxy baseline")
	if err != nil {
		var unavailable *strictProxyPrivilegeUnavailableError
		if errors.As(err, &unavailable) {
			return harness.NotApplicablef("19i.4 non-proxy privilege baseline is inconclusive: %v", unavailable)
		}
		t.Errorf("19i.4 baseline privileges: %v", err)
		return err
	}
	profiles := []strictProxyRemovalProfile{
		{name: "direct-read", inner: read, effective: "read", wantRead: true},
		{name: "direct-write", inner: write, effective: "write", wantWrite: true},
		{name: "indirect-read", inner: write, outer: read, effective: "write", wantRead: true, wantWrite: true},
		{name: "indirect-write", inner: read, outer: write, effective: "write", wantRead: true, wantWrite: true},
	}
	for _, profile := range profiles {
		if err := strictProxyRemovalRunProfile(ctx, t, fixture, profile); err != nil {
			return err
		}
	}
	if err := strictProxyMembershipCleanup(ctx, t, membership, "19i.4 cleanup"); err != nil {
		return err
	}
	membership.cleaned = true
	t.Notef("19i.4 direct/indirect removal immediately revoked reverse properties and effective/operational access while preserving unrelated members; original baseline restoration completed")
	return nil
}
