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

var strictResourceSharingProtectionProfiles = []strictResourceSharingAccessProfile{
	{name: "read-write", access: "read-write"},
}

func strictResourceSharingProtectionRequired(f *discovery.Features) bool {
	return strictResourceSharingInviteRequired(f)
}

func strictResourceSharingProtectionSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.9a protection setup: %v", err)
	return err
}

func strictResourceSharingProtectionNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.9a %s notification collection is not advertised; invitation reply discovery will be required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.9a %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingProtectionValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.9a " + fixture.profile.name + " owner collection"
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

func strictResourceSharingProtectionRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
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
		if err := strictResourceSharingAccessCleanup(cleanupCtx, t, fixture, "19l.9a "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.9a %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingProtectionSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingProtectionSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingProtectionNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingProtectionSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingProtectionSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.9a discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-protection-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-protection-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.9a "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.9a "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingProtectionSetupError(t, err)
	}
	if err := strictResourceSharingProtectionValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = strictResourceSharingAccessObjectPath(base.calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-protection-"+profile.name)+"@caldavtest.local", "20260909T090000Z", "20260909T100000Z", "Resource sharing protection "+profile.name)
	fixture.writeBody = icalEvent(t.Fixtures.Path("resource-sharing-protection-"+profile.name+"-write")+"@caldavtest.local", "20260909T110000Z", "20260909T120000Z", "Resource sharing protection write "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.9a "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.9a baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.9a %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.9a "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.9a %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.9a %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.9a "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.9a "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.9a %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.9a %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.9a "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			if _, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false); parseErr != nil {
				t.Errorf("19l.9a %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
		} else {
			t.Notef("19l.9a %s instant sharing emitted no observable invitation notification; mount and owner reflection remain mandatory", profile.name)
		}
		t.Notef("19l.9a %s server uses instant-accepted sharing", profile.name)
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, second.originalHome, "19l.9a"); err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			t.Notef("19l.9a %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.9a "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.9a %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				t.Notef("19l.9a %s %v; the target is not followed", profile.name, err)
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.9a %s reply-url: %v", profile.name, err)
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
		strictNoteStatus(t, "19l.9a "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.9a %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		t.Notef("19l.9a %s accept returned HTTP %d with %d Location values; mount discovery uses the authenticated home comparison and does not follow Location", profile.name, response.Status, len(response.Headers.Values("Location")))
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, homeBefore, "19l.9a"); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.9a "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), "19l.9a "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingProtectionProbe(ctx, t, fixture); err != nil {
		return err
	}
	t.Notef("19l.9a %s completed protected sharing-property set/remove refusals with unchanged owner and mount state", profile.name)
	cleanupErr := strictResourceSharingAccessCleanup(ctx, t, fixture, "19l.9a "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

var strictResourceSharingProtectionProperties = []strictSharingPropertyName{
	{space: davNamespace, local: "share-access"},
	{space: davNamespace, local: "invite"},
	{space: davNamespace, local: "share-resource-uri"},
}

var strictResourceSharingProtectionSnapshotProperties = []strictSharingPropertyName{
	{space: davNamespace, local: "share-access"},
	{space: davNamespace, local: "invite"},
	{space: davNamespace, local: "share-resource-uri"},
	{space: davNamespace, local: "displayname"},
}

type strictResourceSharingProtectionTarget struct {
	label string
	cl    *client.Client
	path  string
}

type strictResourceSharingProtectionSnapshot struct {
	properties map[string]*strictXMLNode
}

func strictResourceSharingProtectionReadSnapshot(ctx context.Context, cl *client.Client, path string) (strictResourceSharingProtectionSnapshot, error) {
	state := strictResourceSharingProtectionSnapshot{properties: map[string]*strictXMLNode{}}
	properties := make([]string, len(strictResourceSharingProtectionSnapshotProperties))
	for index, name := range strictResourceSharingProtectionSnapshotProperties {
		properties[index] = strictSharingEmptyProperty(name)
	}
	root, err := strictSharingPropfindRoot(ctx, cl, path, dav.PropfindBody(false, properties...), "0")
	if err != nil {
		return state, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return state, fmt.Errorf("PROPFIND %s omitted the resource", path)
	}
	for _, name := range strictResourceSharingProtectionSnapshotProperties {
		values, err := strictSharingSuccessfulProperties(response, name)
		if err != nil {
			return state, err
		}
		if len(values) > 1 {
			return state, fmt.Errorf("PROPFIND %s returned %d %s values", path, len(values), strictSharingPropertyLabel(name))
		}
		if len(values) == 1 {
			state.properties[name.local] = values[0]
		}
	}
	return state, nil
}

func strictResourceSharingProtectionReadBoth(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, label string) (strictResourceSharingProtectionSnapshot, strictResourceSharingProtectionSnapshot, error) {
	owner, err := strictResourceSharingProtectionReadSnapshot(ctx, t.Client, fixture.base.calendar)
	if err != nil {
		t.Errorf("%s owner read-back: %v", label, err)
		return owner, strictResourceSharingProtectionSnapshot{}, err
	}
	mount, err := strictResourceSharingProtectionReadSnapshot(ctx, t.Client2, fixture.mount)
	if err != nil {
		t.Errorf("%s mount read-back: %v", label, err)
		return owner, mount, err
	}
	return owner, mount, nil
}

func strictResourceSharingProtectionCompare(t *harness.T, label, instance string, before, after strictResourceSharingProtectionSnapshot) error {
	for _, name := range strictResourceSharingProtectionSnapshotProperties {
		if !strictNotificationXMLEqual(before.properties[name.local], after.properties[name.local]) {
			t.Errorf("%s %s changed DAV:%s", label, instance, name.local)
			return fmt.Errorf("%s %s changed DAV:%s", label, instance, name.local)
		}
	}
	return nil
}

func strictResourceSharingProtectionVerify(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, label string, beforeOwner, beforeMount strictResourceSharingProtectionSnapshot) error {
	afterOwner, afterMount, err := strictResourceSharingProtectionReadBoth(ctx, t, fixture, label)
	if err != nil {
		return err
	}
	if err := strictResourceSharingProtectionCompare(t, label, "owner", beforeOwner, afterOwner); err != nil {
		return err
	}
	if err := strictResourceSharingProtectionCompare(t, label, "mount", beforeMount, afterMount); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, strictResourceSharingAccessObjectPath(fixture.base.calendar, "baseline.ics"), label+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	return strictResourceSharingEnforcementReadObject(ctx, t, t.Client2, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), label+" mount baseline", fixture.baselineBody, false)
}

func strictResourceSharingProtectionSetProperty(name strictSharingPropertyName) string {
	switch name.local {
	case "share-access":
		return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`
	case "invite":
		return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-accepted/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`
	case "share-resource-uri":
		return `<D:share-resource-uri xmlns:D="DAV:"><D:href>urn:uuid:forged-sharing-protection</D:href></D:share-resource-uri>`
	}
	return strictSharingEmptyProperty(name)
}

func strictResourceSharingProtectionResponse(t *harness.T, target strictResourceSharingProtectionTarget, name strictSharingPropertyName, response *client.Response, remove bool) error {
	action := "set"
	if remove {
		action = "remove"
	}
	label := "19l.9a " + target.label + " " + name.local + " " + action
	strictNoteStatus(t, label, response)
	strictNoteXMLElement(t, label+" protected-property error", response.Body, davNamespace, "cannot-modify-protected-property")
	if response.Status != http.StatusMultiStatus {
		if response.Status >= 400 && response.Status < 500 {
			return nil
		}
		t.Errorf("%s returned HTTP %d, want 207 property failure or high-level 4xx rejection", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	ms, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus: %v", label, err)
		return err
	}
	responseNode := strictResponse(t, ms, target.path, label)
	if responseNode == nil {
		return fmt.Errorf("%s omitted the target response", label)
	}
	propstat := strictPropstat(responseNode, name.space, name.local)
	if propstat == nil {
		t.Errorf("%s omitted the failing propstat for DAV:%s", label, name.local)
		return fmt.Errorf("%s omitted the target propstat", label)
	}
	code, err := dav.StatusCode(propstat.Status)
	if err != nil {
		t.Errorf("%s returned an invalid propstat status: %v", label, err)
		return err
	}
	if code >= 200 && code < 300 {
		t.Errorf("%s unexpectedly succeeded with propstat HTTP %d", label, code)
		return fmt.Errorf("%s unexpectedly succeeded", label)
	}
	if code < 400 || code >= 500 {
		t.Errorf("%s returned propstat HTTP %d, want a 4xx failure", label, code)
		return fmt.Errorf("%s returned propstat HTTP %d", label, code)
	}
	if code != http.StatusForbidden {
		t.Notef("SHOULD: %s used propstat HTTP %d instead of the usual 403", label, code)
	}
	for _, candidate := range responseNode.Propstats {
		candidateCode, statusErr := dav.StatusCode(candidate.Status)
		if statusErr == nil && candidateCode >= 200 && candidateCode < 300 {
			t.Errorf("%s contained successful propstat HTTP %d", label, candidateCode)
			return fmt.Errorf("%s contained a successful propstat", label)
		}
	}
	return nil
}

func strictResourceSharingProtectionProbe(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	targets := []strictResourceSharingProtectionTarget{
		{label: "owner", cl: t.Client, path: fixture.base.calendar},
		{label: "mount", cl: t.Client2, path: fixture.mount},
	}
	beforeOwner, beforeMount, err := strictResourceSharingProtectionReadBoth(ctx, t, fixture, "19l.9a initial protection state")
	if err != nil {
		return err
	}
	for _, target := range targets {
		before := beforeOwner
		if target.label == "mount" {
			before = beforeMount
		}
		if before.properties["share-resource-uri"] == nil {
			t.Notef("SHOULD: 19l.9a %s share-resource-uri is absent; protected set/remove probes still apply", target.label)
		}
		if err := strictSharingAllprop(ctx, t, target.cl, target.path, "19l.9a "+target.label, strictResourceSharingProtectionProperties...); err != nil {
			return err
		}
	}
	if err := strictResourceSharingProtectionVerify(ctx, t, fixture, "19l.9a after allprop", beforeOwner, beforeMount); err != nil {
		return err
	}
	for _, target := range targets {
		for _, name := range strictResourceSharingProtectionProperties {
			for _, remove := range []bool{false, true} {
				body := dav.PropPatchSetBody(strictResourceSharingProtectionSetProperty(name))
				if remove {
					body = dav.PropPatchRemoveBody(strictSharingEmptyProperty(name))
				}
				response, err := strictSharingRequest(ctx, target.cl, "PROPPATCH", target.path, body, "")
				if err != nil {
					return err
				}
				action := "set"
				if remove {
					action = "remove"
				}
				label := "19l.9a " + target.label + " " + name.local + " " + action
				responseErr := strictResourceSharingProtectionResponse(t, target, name, response, remove)
				if err := strictResourceSharingProtectionVerify(ctx, t, fixture, label+" read-back", beforeOwner, beforeMount); err != nil {
					return err
				}
				if responseErr != nil {
					return responseErr
				}
			}
		}
	}
	return nil
}

func strictResourceSharingProtectionRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.9a share-access, invite, and share-resource-uri MUST be protected; every set/remove requires a failing propstat or high-level 4xx and unchanged state")
	t.Notef("19l.9a allprop inclusion is SHOULD NOT and cannot-modify-protected-property is recorded at the RFC 4918 SHOULD level; COPY/MOVE transfers remain separate in 19l.9")
	for _, profile := range strictResourceSharingProtectionProfiles {
		if err := strictResourceSharingProtectionRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
