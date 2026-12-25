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
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var errStrictResourceSharingInstantUnconfirmed = errors.New("instant sharing is unconfirmed")

type strictResourceSharingInstantFixture struct {
	base         *strictResourceSharingEnforcementFixture
	baselineBody []byte
	mount        string
	cleaned      bool
}

func strictResourceSharingInstantRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingInstantSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.3a instant setup: %v", err)
	return err
}

func strictResourceSharingInstantNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	response, err := strictSharingRequest(ctx, principal.cl, "PROPFIND", principal.principal, dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		t.Notef("19l.3a %s notification collection is not observable: notification-URL PROPFIND returned HTTP %d", principal.name, response.Status)
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Notef("19l.3a %s notification collection is not observable: malformed notification-URL response: %v", principal.name, err)
		return nil
	}
	responseNode := strictXMLResponse(root, principal.principal)
	property := strictXMLProperty(responseNode, calendarserverNS, "notification-URL", 200)
	if property == nil {
		t.Notef("19l.3a %s notification collection is not advertised; notification observation is reduced", principal.name)
		return nil
	}
	href, err := strictSharingSingleHref(property)
	if err != nil {
		t.Notef("19l.3a %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, href)
	if err != nil {
		t.Notef("19l.3a %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	principal.notifications = resolved
	t.Notef("19l.3a %s notification collection was discovered through the non-normative CS:notification-URL hint for observation and cleanup only", principal.name)
	return nil
}

func strictResourceSharingInstantValidateOwner(t *harness.T, fixture *strictResourceSharingInstantFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.3a owner collection"
	if _, err := strictResourceSharingRequireSupportedShare(t, label, state.supported); err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, state.current)
	if err != nil {
		return err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if current[share] == 0 {
		return sharingUnsupported("owner does not have DAV:share on the fresh fixture")
	}
	if err := strictResourceSharingEnforcementOwnerHref(t, label, state, fixture.base.principals[0].principal); err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return strictResourceSharingEnforcementEmptyInvite(t, label, state.invite, state.inviteFound)
}

func strictResourceSharingInstantResponse(t *harness.T, response *client.Response) error {
	label := "19l.3a instant sharing POST"
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusNoContent {
		t.Errorf("%s returned HTTP %d, want 204 No Content", label, response.Status)
		return fmt.Errorf("instant sharing status differs")
	}
	if len(response.Body) != 0 {
		t.Errorf("%s returned %d body bytes, want an empty response", label, len(response.Body))
		return fmt.Errorf("instant sharing response body differs")
	}
	return nil
}

func strictResourceSharingInstantBody(fixture *strictResourceSharingInstantFixture) []byte {
	sharee := fixture.base.principals[1].principal
	marker := fixture.base.token + "-instant"
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:share-resource xmlns:D="DAV:">` +
		`<D:sharee><D:href>` + xmlEsc(sharee) + `</D:href>` +
		`<D:prop><D:displayname>` + xmlEsc(marker) + `</D:displayname></D:prop>` +
		`<D:comment>` + xmlEsc(marker) + `</D:comment>` +
		`<D:share-access><D:read-write/></D:share-access></D:sharee></D:share-resource>`)
}

func strictResourceSharingInstantInviteStatus(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture) (string, error) {
	label := "19l.3a instant invite read-back"
	state, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, label)
	if err != nil {
		return "", err
	}
	sharee := fixture.base.principals[1].principal
	statuses, err := strictResourceSharingMutationExpect(t, label, state, []strictResourceSharingMutationExpectation{{href: sharee, access: "read-write", initial: true}})
	if err != nil {
		return "", err
	}
	return statuses[strictHrefPath(sharee)], nil
}

func strictResourceSharingInstantCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture, label string) error {
	var first error
	if fixture.mount != "" {
		principal := fixture.base.principals[1]
		if err := strictSharingDeleteVerified(ctx, principal.cl, fixture.mount, label+" instant mount "+fixture.mount); err != nil {
			first = err
		} else {
			fixture.mount = ""
		}
	}
	if err := strictResourceSharingEnforcementCleanup(ctx, t, fixture.base, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingInstantSkip(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture, reason string) error {
	t.Notef("19l.3a %s", reason)
	if err := strictResourceSharingInstantCleanup(ctx, t, fixture, "19l.3a reduced-profile cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	fixture.base.cleaned = true
	return sharingUnsupported(reason)
}

func strictResourceSharingInstantProbeFailure(t *harness.T, required bool, label, format string, args ...any) error {
	if required {
		t.Errorf(label+": "+format, args...)
		return fmt.Errorf(label+": "+format, args...)
	}
	t.Notef(label+": "+format+"; instant behavior is unconfirmed with invite-noresponse", args...)
	return errStrictResourceSharingInstantUnconfirmed
}

func strictResourceSharingInstantMount(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture, required bool) (string, bool, error) {
	principal := fixture.base.principals[1]
	current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
	if err != nil {
		return "", false, err
	}
	added := []string{}
	for path := range current {
		if _, exists := principal.originalHome[path]; !exists {
			added = append(added, path)
		}
	}
	if len(added) == 0 {
		return "", false, nil
	}
	if len(added) != 1 {
		return "", false, strictResourceSharingInstantProbeFailure(t, required, "19l.3a instant mount discovery", "found %d new home members, want at most one unambiguous mount", len(added))
	}
	mount := added[0]
	response, err := strictResourceSharingPropfind(ctx, t, principal.cl, mount, "19l.3a instant mount", "<D:resourcetype/>", "<D:displayname/>")
	if err != nil {
		var unavailable *strictResourceSharingUnavailable
		if !required && errors.As(err, &unavailable) {
			return "", false, strictResourceSharingInstantProbeFailure(t, false, "19l.3a instant mount discovery", "new home member is unavailable with HTTP %d", unavailable.status)
		}
		return "", false, err
	}
	resourcetype, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", "19l.3a instant mount resourcetype", true)
	if err != nil {
		return "", false, err
	}
	if strictXMLFirst(resourcetype, davNamespace, "collection") == nil || strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
		return "", false, strictResourceSharingInstantProbeFailure(t, required, "19l.3a instant mount discovery", "new home member %s is not a CALDAV calendar collection", mount)
	}
	return mount, true, nil
}

func strictResourceSharingInstantRead(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture, required bool) error {
	principal := fixture.base.principals[1]
	path := strings.TrimSuffix(fixture.mount, "/") + "/baseline.ics"
	response, err := strictSharingRequest(ctx, principal.cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	label := "19l.3a immediate mount GET"
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictResourceSharingInstantProbeFailure(t, required, label, "returned HTTP %d, want 200", response.Status)
	}
	got, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		return strictResourceSharingInstantProbeFailure(t, required, label, "returned invalid iCalendar: %v", err)
	}
	want, err := strictPrivateEventsCanonical(fixture.baselineBody)
	if err != nil {
		return err
	}
	if got != want {
		return strictResourceSharingInstantProbeFailure(t, required, label, "returned different calendar data")
	}
	return nil
}

func strictResourceSharingInstantWrite(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture, required bool, body []byte) error {
	principal := fixture.base.principals[1]
	ownerPath := strings.TrimSuffix(fixture.base.calendar, "/") + "/instant-write.ics"
	mountPath := strings.TrimSuffix(fixture.mount, "/") + "/instant-write.ics"
	if err := strictNotificationAbsent(ctx, t.Client, ownerPath); err != nil {
		return err
	}
	if err := strictNotificationAbsent(ctx, principal.cl, mountPath); err != nil {
		return err
	}
	fixture.base.control = ownerPath
	fixture.base.controlAbsent = false
	t.Fixtures.Track(strings.TrimPrefix(ownerPath, "/"))
	response, err := principal.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: mountPath, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	label := "19l.3a immediate mount PUT"
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return strictResourceSharingInstantProbeFailure(t, required, label, "returned HTTP %d, want 200, 201, or 204", response.Status)
	}
	readback, err := strictSharingRequest(ctx, principal.cl, "GET", mountPath, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.3a immediate write read-back", readback)
	if readback.Status != http.StatusOK {
		return strictResourceSharingInstantProbeFailure(t, required, "19l.3a immediate write read-back", "returned HTTP %d, want 200", readback.Status)
	}
	got, err := strictPrivateEventsCanonical(readback.Body)
	if err != nil {
		return strictResourceSharingInstantProbeFailure(t, required, "19l.3a immediate write read-back", "returned invalid iCalendar: %v", err)
	}
	want, err := strictPrivateEventsCanonical(body)
	if err != nil {
		return err
	}
	if got != want {
		return strictResourceSharingInstantProbeFailure(t, required, "19l.3a immediate write read-back", "returned different calendar data")
	}
	return nil
}

func strictResourceSharingInstantObserveNotifications(ctx context.Context, t *harness.T, fixture *strictResourceSharingInstantFixture) ([2]int, error) {
	var newResources [2]int
	for index, principal := range fixture.base.principals {
		if principal.notifications == "" {
			continue
		}
		after, err := strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return newResources, fmt.Errorf("19l.3a %s notification observation: %w", principal.name, err)
		}
		for href, before := range principal.notificationBaseline {
			current, exists := after[href]
			if !exists || !strictNotificationXMLEqual(before.body, current.body) || !strictNotificationXMLEqual(before.property, current.property) {
				t.Errorf("19l.3a instant sharing changed or removed unrelated %s notification %s", principal.name, href)
				return newResources, fmt.Errorf("unrelated notification changed")
			}
		}
		for href := range after {
			if _, exists := principal.notificationBaseline[href]; !exists {
				newResources[index]++
			}
		}
	}
	return newResources, nil
}

func strictResourceSharingInstantRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{
		{name: "owner", cl: t.Client},
		{name: "second", cl: t.Client2},
	}
	fixture := &strictResourceSharingInstantFixture{base: base}
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingInstantSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingInstantSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingInstantNotificationPath(ctx, t, principal); err != nil {
			return err
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingInstantSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.3a discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingInstantCleanup(cleanupCtx, t, fixture, "19l.3a deferred cleanup"); err != nil {
			t.Notef("19l.3a deferred cleanup: %v", err)
		}
	}()
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-instant")
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-instant", "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.3a collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.3a initial owner collection", true)
	if err != nil {
		return strictResourceSharingInstantSetupError(t, err)
	}
	if err := strictResourceSharingInstantValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-instant")+"@caldavtest.local", "20260505T090000Z", "20260505T100000Z", "Resource sharing instant")
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.3a baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.3a baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.3a baseline PUT returned HTTP %d, want 201", created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.3a baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	initialObject, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.object, "19l.3a initial owner object", false)
	if err != nil {
		return strictResourceSharingInstantSetupError(t, err)
	}
	if err := strictResourceSharingInitialAccess(t, "19l.3a owner object", initialObject.shareAccess, initialObject.accessFound); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementEmptyInvite(t, "19l.3a owner object", initialObject.invite, initialObject.inviteFound); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.3a %s notification baseline: %w", principal.name, err)
		}
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInstantBody(fixture), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingInstantResponse(t, response); err != nil {
		return err
	}
	status, err := strictResourceSharingInstantInviteStatus(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.3a owner baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	required := status == "invite-accepted"
	mount, found, err := strictResourceSharingInstantMount(ctx, t, fixture, required)
	if errors.Is(err, errStrictResourceSharingInstantUnconfirmed) {
		return strictResourceSharingInstantSkip(ctx, t, fixture, "server uses the invitation profile; immediate access was not confirmable with invite-noresponse")
	}
	if err != nil {
		return err
	}
	if !found {
		if required {
			t.Errorf("19l.3a accepted instant share has no new calendar mount in the second user's home")
			return fmt.Errorf("accepted instant mount is missing")
		}
		return strictResourceSharingInstantSkip(ctx, t, fixture, "server uses the invitation profile; no instant mount was created")
	}
	fixture.mount = mount
	if err := strictResourceSharingInstantRead(ctx, t, fixture, required); errors.Is(err, errStrictResourceSharingInstantUnconfirmed) {
		return strictResourceSharingInstantSkip(ctx, t, fixture, "server uses the invitation profile; immediate read access was not confirmable with invite-noresponse")
	} else if err != nil {
		return err
	}
	writeBody := icalEvent(t.Fixtures.Path("resource-sharing-instant-write")+"@caldavtest.local", "20260505T110000Z", "20260505T120000Z", "Resource sharing instant write")
	writeErr := strictResourceSharingInstantWrite(ctx, t, fixture, required, writeBody)
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.3a final owner baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	if errors.Is(writeErr, errStrictResourceSharingInstantUnconfirmed) {
		return strictResourceSharingInstantSkip(ctx, t, fixture, "server uses the invitation profile; immediate write access was not confirmable with invite-noresponse")
	} else if writeErr != nil {
		return writeErr
	}
	notifications, err := strictResourceSharingInstantObserveNotifications(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingInstantCleanup(ctx, t, fixture, "19l.3a explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	base.cleaned = true
	t.Notef("19l.3a completed immediate mount read/write access with invite status %s; observed %d owner and %d sharee new notification resources without requiring emission or validating document semantics; no accept/reply, read-only denial, owner-reflection, or per-instance property assertion was made", status, notifications[0], notifications[1])
	return nil
}
