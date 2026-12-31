package groups

import (
	"bytes"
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

var strictResourceSharingRevocationProfiles = []strictResourceSharingAccessProfile{
	{name: "owner-revocation", access: "read-write"},
	{name: "sharee-removal", access: "read-write"},
}

func strictResourceSharingRevocationRequired(f *discovery.Features) bool {
	return strictResourceSharingInviteRequired(f)
}

func strictResourceSharingRevocationSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.10a revocation setup: %v", err)
	return err
}

func strictResourceSharingRevocationNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.10a %s notification collection is not advertised; invitation reply discovery will be required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.10a %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingRevocationValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.10a " + fixture.profile.name + " owner collection"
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

func strictResourceSharingRevocationRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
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
		if err := strictResourceSharingRevocationCleanup(cleanupCtx, t, fixture, "19l.10a "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.10a %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingRevocationSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingRevocationSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingRevocationNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingRevocationSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingRevocationSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.10a discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-revocation-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-revocation-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.10a "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.10a "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingRevocationSetupError(t, err)
	}
	if err := strictResourceSharingRevocationValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = strictResourceSharingAccessObjectPath(base.calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-revocation-"+profile.name)+"@caldavtest.local", "20260909T090000Z", "20260909T100000Z", "Resource sharing revocation "+profile.name)
	fixture.writeBody = icalEvent(t.Fixtures.Path("resource-sharing-revocation-"+profile.name+"-write")+"@caldavtest.local", "20260909T110000Z", "20260909T120000Z", "Resource sharing revocation write "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.10a "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.10a baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.10a %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.10a "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingRevocationDirectPrecondition(ctx, t, fixture); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.10a %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.10a %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.10a "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.10a "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.10a %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.10a %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	var aliases []string
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.10a "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			if _, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false); parseErr != nil {
				t.Errorf("19l.10a %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
		} else {
			t.Notef("19l.10a %s instant sharing emitted no observable invitation notification; mount and owner reflection remain mandatory", profile.name)
		}
		t.Notef("19l.10a %s server uses instant-accepted sharing", profile.name)
		aliases, err = strictResourceSharingRevocationDiscoverMounts(ctx, t, fixture, second.originalHome, "19l.10a")
		if err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			t.Notef("19l.10a %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.10a "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.10a %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				t.Notef("19l.10a %s %v; the target is not followed", profile.name, err)
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.10a %s reply-url: %v", profile.name, err)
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
		strictNoteStatus(t, "19l.10a "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.10a %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		t.Notef("19l.10a %s accept returned HTTP %d with %d Location values; mount discovery uses the authenticated home comparison and does not follow Location", profile.name, response.Status, len(response.Headers.Values("Location")))
		aliases, err = strictResourceSharingRevocationDiscoverMounts(ctx, t, fixture, homeBefore, "19l.10a")
		if err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.10a "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), "19l.10a "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingRevocationPositiveControl(ctx, t, fixture, aliases); err != nil {
		return err
	}
	if err := strictResourceSharingRevocationProbe(ctx, t, fixture, profile.name, aliases); err != nil {
		return err
	}
	t.Notef("19l.10a %s completed post-transition read/write denial with owner and sharing-state preservation", profile.name)
	cleanupErr := strictResourceSharingRevocationCleanup(ctx, t, fixture, "19l.10a "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

type strictResourceSharingRevocationState struct {
	ownerCollection strictResourceSharingEnforcementResource
	ownerObject     strictResourceSharingEnforcementResource
	objectBody      []byte
	observation     strictResourceSharingAccessObservation
}

func strictResourceSharingRevocationCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, label string) error {
	return strictResourceSharingAccessCleanup(ctx, t, fixture, label)
}

func strictResourceSharingRevocationDenial(t *harness.T, cl *client.Client, response *client.Response, target, privilege, label string, uid string, required bool) error {
	strictNoteStatus(t, label, response)
	fail := func(format string, args ...any) error {
		message := fmt.Sprintf(format, args...)
		if required {
			t.Errorf("%s", message)
		} else {
			t.Notef("%s", message)
		}
		return fmt.Errorf("%s", message)
	}
	if response.Status != http.StatusNotFound && response.Status != http.StatusForbidden {
		return fail("%s returned HTTP %d, want 403 with DAV:need-privileges or existence-hiding 404", label, response.Status)
	}
	upper := strings.ToUpper(string(response.Body))
	if strings.Contains(upper, "BEGIN:VCALENDAR") || strings.Contains(upper, strings.ToUpper(uid)) {
		return fail("%s leaked calendar data in the denial response", label)
	}
	if response.Status == http.StatusNotFound {
		t.Notef("%s recorded existence-hiding HTTP 404 without calendar data", label)
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fail("%s returned malformed error XML: %v", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return fail("%s 403 body root is not DAV:error", label)
	}
	need := strictXMLFirst(root, davNamespace, "need-privileges")
	if need == nil {
		return fail("%s 403 DAV:error omitted direct DAV:need-privileges", label)
	}
	for _, resource := range strictXMLChildren(need, davNamespace, "resource") {
		hrefs := strictXMLChildren(resource, davNamespace, "href")
		priv := strictXMLFirst(resource, davNamespace, "privilege")
		if len(hrefs) != 1 || priv == nil {
			continue
		}
		resolved, resolveErr := strictSharingResolvePath(cl, target, strictXMLText(hrefs[0]))
		if resolveErr != nil || strictHrefPath(resolved) != strictHrefPath(target) {
			continue
		}
		matched := strictXMLFirst(priv, davNamespace, "all") != nil
		if privilege == "read" {
			matched = matched || strictXMLFirst(priv, davNamespace, "read") != nil
		} else {
			matched = matched || strictXMLFirst(priv, davNamespace, "write-content") != nil || strictXMLFirst(priv, davNamespace, "write") != nil
		}
		if matched {
			t.Notef("%s recorded HTTP 403 with DAV:need-privileges for %s and DAV:%s", label, target, privilege)
			return nil
		}
	}
	return fail("%s need-privileges does not identify %s and applicable DAV:%s", label, target, privilege)
}

func strictResourceSharingRevocationDirectPrecondition(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	label := "19l.10a " + fixture.profile.name + " direct-access precondition"
	uid := t.Fixtures.Path("resource-sharing-revocation-"+fixture.profile.name) + "@caldavtest.local"
	response, err := strictSharingRequest(ctx, second.cl, http.MethodGet, fixture.base.object, nil, "")
	if err != nil {
		return err
	}
	if err := strictResourceSharingRevocationDenial(t, second.cl, response, fixture.base.object, "read", label+" owner GET", uid, false); err != nil {
		return sharingUnsupported("separate direct read access or an inconclusive precondition was observed")
	}
	probe := strictResourceSharingAccessObjectPath(fixture.base.calendar, "direct-probe.ics")
	fixture.generated[probe] = true
	response, err = second.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: probe, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if err := strictResourceSharingRevocationDenial(t, second.cl, response, probe, "write-content", label+" owner PUT", t.Fixtures.Path("resource-sharing-revocation-"+fixture.profile.name+"-write")+"@caldavtest.local", false); err != nil {
		return sharingUnsupported("separate direct write access or an inconclusive precondition was observed")
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, probe, label+" refused-write absence"); err != nil {
		return err
	}
	delete(fixture.generated, probe)
	t.Notef("%s proved no separate direct read/write grant before sharing", label)
	return nil
}

func strictResourceSharingRevocationDiscoverMounts(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, before map[string]strictResourceSharingEnforcementHomeValue, label string) ([]string, error) {
	second := fixture.base.principals[1]
	owner := fixture.base.principals[0]
	current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return nil, err
	}
	added := []string{}
	for path := range current {
		if _, exists := before[path]; !exists {
			added = append(added, path)
		}
	}
	sort.Strings(added)
	if len(added) == 0 {
		t.Errorf("%s %s mount discovery found no new share-created alias", label, fixture.profile.name)
		return nil, fmt.Errorf("mount discovery found no candidates")
	}
	aliases := []string{}
	for _, path := range added {
		response, err := strictResourceSharingPropfind(ctx, t, second.cl, path, label+" "+fixture.profile.name+" alias", "<D:resourcetype/>", "<D:share-access/>", "<D:share-resource-uri/>")
		if err != nil {
			return nil, err
		}
		resourcetype, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", label+" alias resourcetype", true)
		if err != nil {
			return nil, err
		}
		if strictXMLFirst(resourcetype, davNamespace, "collection") == nil || strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
			t.Errorf("%s %s alias %s is not a CALDAV calendar collection", label, fixture.profile.name, path)
			return nil, fmt.Errorf("alias resourcetype differs")
		}
		access, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" alias share-access", true)
		if err != nil {
			return nil, err
		}
		if !found || len(access.Children) != 1 || access.Children[0].Name.Space != davNamespace || access.Children[0].Name.Local != fixture.profile.access {
			t.Errorf("%s %s alias %s does not contain exactly DAV:%s", label, fixture.profile.name, path, fixture.profile.access)
			return nil, fmt.Errorf("alias access differs")
		}
		resourceURI, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-resource-uri", label+" alias share-resource-uri", false)
		if err != nil {
			return nil, err
		}
		if found {
			hrefs := strictXMLHrefs(resourceURI)
			if len(hrefs) != 1 || strings.TrimSpace(hrefs[0]) == "" {
				t.Errorf("%s %s alias %s has %d share-resource-uri hrefs, want one", label, fixture.profile.name, path, len(hrefs))
				return nil, fmt.Errorf("alias resource identifier differs")
			}
			resolved, err := strictSharingResolvePath(second.cl, path, hrefs[0])
			if err != nil {
				return nil, err
			}
			if strictHrefPath(resolved) != strictHrefPath(fixture.base.calendar) {
				t.Errorf("%s %s alias %s identifies %s, want fresh owner %s", label, fixture.profile.name, path, resolved, fixture.base.calendar)
				return nil, fmt.Errorf("alias identifies a different owner")
			}
		} else {
			t.Notef("%s %s alias %s omits SHOULD share-resource-uri; home delta and exact access identify the fresh share", label, fixture.profile.name, path)
		}
		aliases = append(aliases, path)
	}
	fixture.mount = aliases[0]
	for _, alias := range aliases[1:] {
		fixture.generated[alias] = true
	}
	t.Notef("%s %s discovered %d share-created aliases for fresh owner %s; every alias will be controlled and probed", label, fixture.profile.name, len(aliases), owner.principal)
	return aliases, nil
}

func strictResourceSharingRevocationPositiveControl(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, aliases []string) error {
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	label := "19l.10a " + fixture.profile.name + " accepted-mount control"
	for index, alias := range aliases {
		name := "control.ics"
		if index > 0 {
			name = fmt.Sprintf("control-%d.ics", index)
		}
		mountObject := strictResourceSharingAccessObjectPath(alias, name)
		ownerObject := strictResourceSharingAccessObjectPath(fixture.base.calendar, name)
		fixture.generated[mountObject] = true
		fixture.generated[ownerObject] = true
		if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, mountObject, label+" mount precondition"); err != nil {
			return err
		}
		if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner precondition"); err != nil {
			return err
		}
		response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: mountObject, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" PUT "+mountObject, response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("%s returned HTTP %d, want successful share-created write access", label, response.Status)
			return fmt.Errorf("accepted-mount write control was refused")
		}
		if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountObject, label+" mount read-back", fixture.writeBody, false); err != nil {
			return err
		}
		if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, ownerObject, label+" owner reflection", fixture.writeBody, false); err != nil {
			return err
		}
		t.Notef("%s proved share-created read/write access through alias %s before transition with HTTP %d", label, alias, response.Status)
	}
	return nil
}

func strictResourceSharingRevocationTransition(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, scenario, formerMount string) error {
	label := "19l.10a " + scenario
	second := fixture.base.principals[1]
	if scenario == "owner-revocation" {
		response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(fixture.base.calendar, "/"), strictResourceSharingInviteBody(fixture.invite, "revocation", "no-access"), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
		if err != nil {
			return err
		}
		if err := strictResourceSharingMutationResponse(t, label+" no-access POST", response); err != nil {
			return err
		}
		state, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, label+" revoked invite")
		if err != nil {
			return err
		}
		sharees, err := strictResourceSharingMutationParseInvite(t, label+" revoked invite", state)
		if err != nil {
			return err
		}
		if len(sharees) != 0 {
			t.Errorf("%s DAV:invite contains %d sharees after no-access revocation, want none", label, len(sharees))
			return fmt.Errorf("revoked sharee remains in DAV:invite")
		}
		t.Notef("%s owner no-access revocation removed the sharee; the former mount is retained only as a probe target", label)
		return nil
	}
	before, err := strictResourceSharingInviteReadSharee(ctx, t, fixture.invite, label+" before mount DELETE")
	if err != nil {
		return err
	}
	response, err := strictSharingRequest(ctx, second.cl, http.MethodDelete, formerMount, nil, "infinity")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" sharee mount DELETE", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s sharee mount DELETE returned HTTP %d, want successful removal", label, response.Status)
		return fmt.Errorf("sharee mount DELETE returned HTTP %d", response.Status)
	}
	if err := strictResourceSharingDeletionRequireAbsent(ctx, t, second.cl, formerMount, label+" removed mount"); err != nil {
		return err
	}
	after, err := strictResourceSharingInviteReadSharee(ctx, t, fixture.invite, label+" owner invite after mount DELETE")
	if err != nil {
		return err
	}
	if err := strictResourceSharingDeletionCheckInvite(t, label, before, after); err != nil {
		return err
	}
	fixture.mount = ""
	t.Notef("%s sharee mount removal recorded literal owner invite status %s with access %s", label, after.status, after.access)
	return nil
}

func strictResourceSharingRevocationCapture(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, label string) (strictResourceSharingRevocationState, error) {
	state := strictResourceSharingRevocationState{}
	var err error
	state.ownerCollection, err = strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.base.calendar, label+" owner collection", true)
	if err != nil {
		return state, err
	}
	state.ownerObject, err = strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.base.object, label+" owner object", false)
	if err != nil {
		return state, err
	}
	state.objectBody, err = strictResourceSharingEnforcementObjectBody(ctx, t, fixture.base.object, label+" owner object body")
	if err != nil {
		return state, err
	}
	state.observation, err = strictResourceSharingAccessObserve(ctx, t, fixture)
	return state, err
}

func strictResourceSharingRevocationCompare(t *harness.T, fixture *strictResourceSharingAccessFixture, before, after strictResourceSharingRevocationState, label string) error {
	if !strictResourceSharingEnforcementResourceEqual(before.ownerCollection, after.ownerCollection) {
		t.Errorf("%s changed owner collection sharing state or ordered ACL", label)
		return fmt.Errorf("owner collection state changed")
	}
	if !strictResourceSharingEnforcementResourceEqual(before.ownerObject, after.ownerObject) {
		t.Errorf("%s changed owner object properties or ordered ACL", label)
		return fmt.Errorf("owner object state changed")
	}
	beforeCanonical, err := strictPrivateEventsCanonical(before.objectBody)
	if err != nil {
		return err
	}
	afterCanonical, err := strictPrivateEventsCanonical(after.objectBody)
	if err != nil {
		t.Errorf("%s owner object became invalid iCalendar: %v", label, err)
		return err
	}
	if beforeCanonical != afterCanonical {
		t.Errorf("%s changed semantic owner calendar data", label)
		return fmt.Errorf("owner calendar data changed")
	}
	if err := strictResourceSharingAccessCompareObservation(t, fixture, before.observation, after.observation, label); err != nil {
		return err
	}
	return nil
}

func strictResourceSharingRevocationDeniedBody(fixture *strictResourceSharingAccessFixture) []byte {
	return bytes.Replace(fixture.baselineBody, []byte("Resource sharing revocation "+fixture.profile.name), []byte("Denied revocation write "+fixture.profile.name), 1)
}

func strictResourceSharingRevocationProbe(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, scenario string, aliases []string) error {
	if err := strictResourceSharingRevocationTransition(ctx, t, fixture, scenario, aliases[0]); err != nil {
		return err
	}
	label := "19l.10a " + scenario + " post-transition"
	before, err := strictResourceSharingRevocationCapture(ctx, t, fixture, label+" before probes")
	if err != nil {
		return err
	}
	second := fixture.base.principals[1]
	deniedBody := strictResourceSharingRevocationDeniedBody(fixture)
	type probeRequest struct {
		method    string
		path      string
		privilege string
		body      []byte
	}
	probes := []probeRequest{}
	for _, alias := range aliases {
		path := strictResourceSharingAccessObjectPath(alias, "baseline.ics")
		probes = append(probes, probeRequest{method: http.MethodGet, path: path, privilege: "read"}, probeRequest{method: http.MethodPut, path: path, privilege: "write-content", body: deniedBody})
	}
	probes = append(probes, probeRequest{method: http.MethodGet, path: fixture.base.object, privilege: "read"}, probeRequest{method: http.MethodPut, path: fixture.base.object, privilege: "write-content", body: deniedBody})
	for _, probe := range probes {
		response, requestErr := second.cl.Do(ctx, client.Request{Method: probe.method, Path: probe.path, Body: probe.body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if requestErr != nil {
			return requestErr
		}
		probeLabel := label + " " + probe.method + " " + probe.path
		if err := strictResourceSharingRevocationDenial(t, second.cl, response, probe.path, probe.privilege, probeLabel, t.Fixtures.Path("resource-sharing-revocation-"+fixture.profile.name)+"@caldavtest.local", true); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, fixture.base.object, label+" owner semantic read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	after, err := strictResourceSharingRevocationCapture(ctx, t, fixture, label+" after probes")
	if err != nil {
		return err
	}
	if err := strictResourceSharingRevocationCompare(t, fixture, before, after, label+" denied probes"); err != nil {
		return err
	}
	t.Notef("%s denied every share-created alias and the owner URI for GET/overwrite PUT without changing owner data, homes, notifications, or sharing state", label)
	return nil
}

func strictResourceSharingRevocationRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.10a section 4.3 defines no-access as revocation and section 4.7.4 requires mount removal; no universal post-transition denial status is assigned")
	t.Notef("19l.10a direct owner-URI probes are negative alternate-path checks only; the draft does not require owner-URI access while sharing is active")
	for _, profile := range strictResourceSharingRevocationProfiles {
		if err := strictResourceSharingRevocationRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
