package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var strictResourceSharingRoleProfiles = []strictResourceSharingAccessProfile{
	{name: "read-only", access: "read"},
	{name: "read-write", access: "read-write"},
}

func strictResourceSharingRoleRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && f.HasACL && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingRoleSetupError(t *harness.T, err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return err
	}
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.8a role setup: %v", err)
	return err
}

func strictResourceSharingRoleNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.8a %s notification collection is not advertised; invitation reply discovery is required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.8a %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingRoleValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.8a " + fixture.profile.name + " owner collection"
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

func strictResourceSharingRoleACL(owner, grantee, access string) []byte {
	privileges := `<D:privilege><D:read/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
	if access == "read-write" {
		privileges = `<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege><D:privilege><D:write-content/></D:privilege><D:privilege><D:bind/></D:privilege><D:privilege><D:unbind/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:">` +
		`<D:ace><D:principal><D:href>` + xmlEsc(owner) + `</D:href></D:principal><D:grant><D:privilege><D:all/></D:privilege></D:grant></D:ace>` +
		`<D:ace><D:principal><D:href>` + xmlEsc(grantee) + `</D:href></D:principal><D:grant>` + privileges + `</D:grant></D:ace></D:acl>`)
}

func strictResourceSharingRoleGrant(ctx context.Context, t *harness.T, cl *client.Client, path, owner, grantee, access, label string) error {
	response, err := cl.Do(ctx, client.Request{Method: "ACL", Path: path, Body: strictResourceSharingRoleACL(owner, grantee, access), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" ACL", response)
	if response.Status < 200 || response.Status >= 300 {
		return sharingUnsupported(fmt.Sprintf("%s ACL returned HTTP %d; direct cross-access precondition is unavailable", label, response.Status))
	}
	t.Notef("%s granted %s direct %s access with HTTP %d; no exact sharing-to-ACL privilege mapping is asserted", label, grantee, access, response.Status)
	return nil
}

func strictResourceSharingRoleReadControl(ctx context.Context, t *harness.T, cl *client.Client, path string, want []byte, label string) error {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" direct cross-access GET", response)
	if response.Status != http.StatusOK {
		return sharingUnsupported(fmt.Sprintf("%s direct cross-access GET returned HTTP %d; the instance-role profile cannot be established", label, response.Status))
	}
	got, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		t.Errorf("%s direct cross-access GET returned invalid iCalendar: %v", label, err)
		return err
	}
	expected, err := strictPrivateEventsCanonical(want)
	if err != nil {
		return err
	}
	if got != expected {
		t.Errorf("%s direct cross-access GET returned different calendar data", label)
		return fmt.Errorf("cross-access data differs")
	}
	t.Notef("%s direct cross-access GET returned the semantic baseline", label)
	return nil
}

func strictResourceSharingRoleProperty(ctx context.Context, t *harness.T, cl *client.Client, path, want, label string) error {
	response, err := strictResourceSharingPropfind(ctx, t, cl, path, label+" instance role", "<D:share-access/>", "<D:current-user-privilege-set/>")
	if err != nil {
		return err
	}
	access, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" share-access", true)
	if err != nil {
		return err
	}
	if !found || len(access.Children) != 1 || access.Children[0].Name.Space != davNamespace || access.Children[0].Name.Local != want {
		t.Errorf("%s share-access does not contain exactly DAV:%s", label, want)
		return fmt.Errorf("%s instance role differs", label)
	}
	current, currentFound, err := strictResourceSharingProperty(t, response, davNamespace, "current-user-privilege-set", label+" current-user-privilege-set", false)
	if err != nil {
		return err
	}
	if !currentFound {
		t.Notef("%s current-user-privilege-set is omitted; effective privileges are recorded only when advertised", label)
	} else {
		privileges, err := strictResourceSharingCurrentPrivileges(t, label+" current-user-privilege-set", current)
		if err != nil {
			return err
		}
		names := []string{}
		for name := range privileges {
			names = append(names, name.local)
		}
		sort.Strings(names)
		t.Notef("%s actual current-user-privilege-set = %s; no exact ACL mapping is asserted", label, strings.Join(names, ","))
	}
	t.Notef("%s share-access = DAV:%s for the accessed instance", label, want)
	return nil
}

func strictResourceSharingRoleMountWrite(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	label := "19l.8a " + fixture.profile.name + " owner-on-mount PUT"
	owner := fixture.base.principals[0]
	mountObject := strictResourceSharingAccessObjectPath(fixture.mount, "owner-cross-write.ics")
	ownerObject := strictResourceSharingAccessObjectPath(fixture.base.calendar, "owner-cross-write.ics")
	fixture.generated[mountObject] = true
	fixture.generated[ownerObject] = true
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, mountObject, label+" mount precondition"); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner precondition"); err != nil {
		return err
	}
	response, err := owner.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: mountObject, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if fixture.profile.access == "read" {
		if response.Status < 400 || response.Status >= 500 {
			t.Errorf("%s returned HTTP %d for the owner on a read instance, want a recorded 4xx refusal", label, response.Status)
			return fmt.Errorf("owner bypassed read instance role")
		}
		t.Notef("%s refused the owner principal with HTTP %d because the accessed mount instance is read-only", label, response.Status)
		if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, mountObject, label+" mount postcondition"); err != nil {
			return err
		}
		if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner postcondition"); err != nil {
			return err
		}
		return nil
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d for the owner on a read-write instance, want success", label, response.Status)
		return fmt.Errorf("read-write instance refused owner write")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, mountObject, label+" mount read-back", fixture.writeBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, ownerObject, label+" owner reflection", fixture.writeBody, false); err != nil {
		return err
	}
	t.Notef("%s allowed the owner principal with HTTP %d because the accessed mount instance is read-write", label, response.Status)
	return nil
}

func strictResourceSharingRoleOwnerWrite(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	label := "19l.8a " + fixture.profile.name + " sharee-on-owner PUT"
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	ownerObject := strictResourceSharingAccessObjectPath(fixture.base.calendar, "owner-instance-write.ics")
	mountObject := strictResourceSharingAccessObjectPath(fixture.mount, "owner-instance-write.ics")
	fixture.generated[ownerObject] = true
	fixture.generated[mountObject] = true
	if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, ownerObject, label+" owner precondition"); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, mountObject, label+" mount precondition"); err != nil {
		return err
	}
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: ownerObject, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d despite the independent direct read-write ACL grant", label, response.Status)
		return fmt.Errorf("direct owner-instance write was refused")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, ownerObject, label+" owner read-back", fixture.writeBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountObject, label+" mount reflection", fixture.writeBody, false); err != nil {
		return err
	}
	t.Notef("%s allowed the sharee with HTTP %d through the explicit owner-instance ACL, independently of the mount's DAV:%s role; shared-owner itself grants no privilege", label, response.Status, fixture.profile.access)
	return nil
}

func strictResourceSharingRoleRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	fixture := &strictResourceSharingAccessFixture{base: base, invite: invite, profile: profile, generated: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingAccessCleanup(cleanupCtx, t, fixture, "19l.8a "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.8a %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingRoleSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingRoleSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingRoleNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingRoleSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingRoleSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.8a discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-role-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-role-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.8a "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.8a "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingRoleSetupError(t, err)
	}
	if err := strictResourceSharingRoleValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = strictResourceSharingAccessObjectPath(base.calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-role-"+profile.name)+"@caldavtest.local", "20261010T090000Z", "20261010T100000Z", "Resource sharing role "+profile.name)
	fixture.writeBody = icalEvent(t.Fixtures.Path("resource-sharing-role-"+profile.name+"-write")+"@caldavtest.local", "20261010T110000Z", "20261010T120000Z", "Resource sharing role write "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.8a "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.8a baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.8a %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.8a "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.8a %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.8a %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.8a "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.8a "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.8a %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.8a %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.8a "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			if _, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false); parseErr != nil {
				t.Errorf("19l.8a %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
		} else {
			t.Notef("19l.8a %s instant sharing emitted no observable invitation notification", profile.name)
		}
		t.Notef("19l.8a %s server uses instant-accepted sharing", profile.name)
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, second.originalHome, "19l.8a"); err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.8a "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.8a %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.8a %s reply-url: %v", profile.name, err)
			return err
		}
		invite.resourceURI = document.resourceURI
		for _, element := range document.elements {
			invite.resourceElements[element] = true
		}
		response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPost, Path: fixture.replyTarget, Body: strictResourceSharingAccessAcceptBody(fixture), Headers: map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19l.8a "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.8a %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, homeBefore, "19l.8a"); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.8a "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	mountBaseline := strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics")
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountBaseline, "19l.8a "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingRoleGrant(ctx, t, second.cl, fixture.mount, second.principal, owner.principal, profile.access, "19l.8a "+profile.name+" owner-on-mount"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleReadControl(ctx, t, owner.cl, mountBaseline, fixture.baselineBody, "19l.8a "+profile.name+" owner-on-mount"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleGrant(ctx, t, owner.cl, base.calendar, owner.principal, second.principal, "read-write", "19l.8a "+profile.name+" sharee-on-owner"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleReadControl(ctx, t, second.cl, base.object, fixture.baselineBody, "19l.8a "+profile.name+" sharee-on-owner"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleProperty(ctx, t, owner.cl, fixture.mount, profile.access, "19l.8a "+profile.name+" owner-on-mount"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleProperty(ctx, t, second.cl, fixture.mount, profile.access, "19l.8a "+profile.name+" sharee-on-mount"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleProperty(ctx, t, second.cl, base.calendar, "shared-owner", "19l.8a "+profile.name+" sharee-on-owner"); err != nil {
		return err
	}
	if err := strictResourceSharingRoleProperty(ctx, t, owner.cl, base.calendar, "shared-owner", "19l.8a "+profile.name+" owner-on-owner"); err != nil {
		return err
	}
	before, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingRoleMountWrite(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingRoleOwnerWrite(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.8a "+profile.name+" final owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountBaseline, "19l.8a "+profile.name+" final mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	after, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingAccessCompareObservation(t, fixture, before, after, "19l.8a "+profile.name+" instance-role writes"); err != nil {
		return err
	}
	t.Notef("19l.8a %s completed instance-property and enforcement checks for both principals", profile.name)
	cleanupErr := strictResourceSharingAccessCleanup(ctx, t, fixture, "19l.8a "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

func strictResourceSharingRoleRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.8a DAV:share-access describes the accessed instance, not the logged-in principal; explicit direct ACL grants establish both cross-access preconditions")
	t.Notef("19l.8a current-user-privilege-set values are recorded without asserting an exact ACL mapping; shared-owner does not itself grant DAV:share or content privileges")
	for _, profile := range strictResourceSharingRoleProfiles {
		if err := strictResourceSharingRoleRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
