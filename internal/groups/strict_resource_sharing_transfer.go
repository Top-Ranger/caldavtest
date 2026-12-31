package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var strictResourceSharingTransferProfiles = []strictResourceSharingAccessProfile{
	{name: "owner", access: "read-write"},
	{name: "mount-read", access: "read"},
	{name: "mount-write", access: "read-write"},
}

func strictResourceSharingTransferRequired(f *discovery.Features) bool {
	return strictResourceSharingAccessRequired(f)
}

func strictResourceSharingTransferSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.9 transfer setup: %v", err)
	return err
}

func strictResourceSharingTransferNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.9 %s notification collection is not advertised; invitation reply discovery is required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.9 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingTransferValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.9 " + fixture.profile.name + " owner collection"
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

type strictResourceSharingTransferState struct {
	mount            bool
	originalCalendar string
	copyDestination  string
	moveDestination  string
	source           strictResourceSharingTransferProperties
	other            strictResourceSharingTransferProperties
}

type strictResourceSharingTransferProperties struct {
	accessValue     string
	accessFound     bool
	inviteCanonical string
	uriFound        bool
	uriValue        string
	uriCanonical    string
}

func strictResourceSharingTransferReadProperties(ctx context.Context, t *harness.T, cl *client.Client, path, originalCalendar, label string) (strictResourceSharingTransferProperties, error) {
	state := strictResourceSharingTransferProperties{}
	response, err := strictResourceSharingPropfind(ctx, t, cl, path, label+" sharing properties", "<D:share-access/>", "<D:invite/>", "<D:share-resource-uri/>")
	if err != nil {
		return state, err
	}
	access, accessFound, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" share-access", false)
	if err != nil {
		return state, err
	}
	state.accessValue = "not-shared"
	state.accessFound = accessFound
	if accessFound {
		if len(access.Children) != 1 || access.Children[0].Name.Space != davNamespace {
			t.Errorf("%s share-access must contain exactly one DAV value", label)
			return state, fmt.Errorf("share-access shape differs")
		}
		state.accessValue = access.Children[0].Name.Local
	}
	invite, inviteFound, err := strictResourceSharingProperty(t, response, davNamespace, "invite", label+" invite", false)
	if err != nil {
		return state, err
	}
	if inviteFound && (len(invite.Children) != 0 || strings.TrimSpace(strictXMLText(invite)) != "") {
		state.inviteCanonical = strictPrivateEventsPublicCanonical(invite)
	}
	uri, uriFound, err := strictResourceSharingProperty(t, response, davNamespace, "share-resource-uri", label+" share-resource-uri", false)
	if err != nil {
		return state, err
	}
	state.uriFound = uriFound
	if !uriFound {
		return state, nil
	}
	hrefs := strictXMLChildren(uri, davNamespace, "href")
	if len(uri.Children) != 1 || len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		t.Errorf("%s share-resource-uri must contain exactly one nonempty DAV:href", label)
		return state, fmt.Errorf("share-resource-uri shape differs")
	}
	state.uriValue = strings.TrimSpace(strictXMLText(hrefs[0]))
	state.uriCanonical, err = strictResourceSharingInviteResourceURI(cl, originalCalendar, state.uriValue)
	if err != nil {
		t.Errorf("%s share-resource-uri = %q: %v", label, state.uriValue, err)
		return state, err
	}
	return state, nil
}

func strictResourceSharingTransferCompareExact(t *harness.T, before, after strictResourceSharingTransferProperties, label string) error {
	if before.accessValue != after.accessValue || before.accessFound != after.accessFound || before.inviteCanonical != after.inviteCanonical || before.uriFound != after.uriFound || before.uriValue != after.uriValue || before.uriCanonical != after.uriCanonical {
		t.Errorf("%s changed sharing properties: access %q/%t to %q/%t, invite canonical changed=%t, URI %q/%t to %q/%t", label, before.accessValue, before.accessFound, after.accessValue, after.accessFound, before.inviteCanonical != after.inviteCanonical, before.uriValue, before.uriFound, after.uriValue, after.uriFound)
		return fmt.Errorf("%s sharing properties changed", label)
	}
	return nil
}

func strictResourceSharingTransferCheckURI(t *harness.T, source, destination strictResourceSharingTransferProperties, label string) error {
	if source.uriFound {
		if !destination.uriFound || destination.uriValue != source.uriValue || destination.uriCanonical != source.uriCanonical {
			t.Errorf("%s share-resource-uri = %q present=%t canonical=%q, want preserved %q canonical=%q", label, destination.uriValue, destination.uriFound, destination.uriCanonical, source.uriValue, source.uriCanonical)
			return fmt.Errorf("share-resource-uri was not preserved")
		}
		t.Notef("%s preserved share-resource-uri %q with canonical identity %q", label, destination.uriValue, destination.uriCanonical)
		return nil
	}
	if destination.uriFound {
		t.Notef("%s share-resource-uri appeared with value %q and canonical identity %q; presence is SHOULD and the original value was absent", label, destination.uriValue, destination.uriCanonical)
	} else {
		t.Notef("%s share-resource-uri remains absent; presence is SHOULD", label)
	}
	return nil
}

func strictResourceSharingTransferCheckCopy(t *harness.T, source, destination strictResourceSharingTransferProperties, label string) error {
	if destination.accessValue != "not-shared" {
		t.Errorf("%s COPY preserved share-access %q, want not-shared", label, destination.accessValue)
		return fmt.Errorf("COPY preserved share-access")
	}
	if destination.inviteCanonical != "" {
		t.Errorf("%s COPY preserved a nonempty invite", label)
		return fmt.Errorf("COPY preserved invite")
	}
	return strictResourceSharingTransferCheckURI(t, source, destination, label)
}

func strictResourceSharingTransferCheckMove(t *harness.T, source, destination strictResourceSharingTransferProperties, label string) error {
	if !destination.accessFound || destination.accessValue != source.accessValue {
		t.Errorf("%s MOVE share-access = %q present=%t, want preserved %q", label, destination.accessValue, destination.accessFound, source.accessValue)
		return fmt.Errorf("MOVE did not preserve share-access")
	}
	if destination.inviteCanonical != source.inviteCanonical {
		t.Errorf("%s MOVE invite canonical value changed", label)
		return fmt.Errorf("MOVE did not preserve invite")
	}
	return strictResourceSharingTransferCheckURI(t, source, destination, label)
}

func strictResourceSharingTransferDestination(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, method, source, destination string) error {
	cl := strictResourceSharingAccessOwner(fixture, source).cl
	if err := strictResourceSharingAccessAbsent(ctx, t, cl, destination, "19l.9 "+fixture.profile.name+" "+method+" destination precondition"); err != nil {
		return err
	}
	fixture.generated[destination] = true
	ownerHome := fixture.base.principals[0].home
	if ownerHome != "" && (destination == ownerHome || strings.HasPrefix(destination, strings.TrimSuffix(ownerHome, "/")+"/")) {
		t.Fixtures.Track(strings.TrimPrefix(destination, "/"))
	}
	response, err := cl.Do(ctx, client.Request{Method: method, Path: source, Headers: map[string]string{
		"Destination": strings.TrimSuffix(cl.Root(), "/") + "/" + strings.TrimPrefix(destination, "/"),
		"Overwrite":   "F",
		"Depth":       "infinity",
	}, NoRedirect: true})
	if err != nil {
		return err
	}
	label := "19l.9 " + fixture.profile.name + " " + method
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want successful collection transfer", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", method, response.Status)
	}
	t.Notef("%s returned HTTP %d with Overwrite:F and Depth:infinity", label, response.Status)
	return nil
}

func strictResourceSharingTransferReadBaseline(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, path, label string) error {
	cl := strictResourceSharingAccessOwner(fixture, path).cl
	return strictResourceSharingEnforcementReadObject(ctx, t, cl, strictResourceSharingAccessObjectPath(path, "baseline.ics"), label, fixture.baselineBody, false)
}

func strictResourceSharingTransferRunOperations(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	state := fixture.transfer
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	source := fixture.base.calendar
	other := fixture.mount
	if state.mount {
		source = fixture.mount
		other = fixture.base.calendar
	}
	sourceClient := strictResourceSharingAccessOwner(fixture, source).cl
	otherClient := strictResourceSharingAccessOwner(fixture, other).cl
	sourceProperties, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, source, state.originalCalendar, "19l.9 "+fixture.profile.name+" source")
	if err != nil {
		return err
	}
	expectedAccess := "shared-owner"
	if state.mount {
		expectedAccess = fixture.profile.access
	}
	if !sourceProperties.accessFound || sourceProperties.accessValue != expectedAccess {
		t.Errorf("19l.9 %s source share-access = %q present=%t, want %q", fixture.profile.name, sourceProperties.accessValue, sourceProperties.accessFound, expectedAccess)
		return fmt.Errorf("source share-access differs")
	}
	if !state.mount && sourceProperties.inviteCanonical == "" {
		t.Errorf("19l.9 owner source has an empty invite, want the accepted sharee")
		return fmt.Errorf("owner source invite is empty")
	}
	if sourceProperties.uriFound {
		if fixture.invite.resourceURI != "" && sourceProperties.uriCanonical != fixture.invite.resourceURI {
			t.Errorf("19l.9 %s share-resource-uri canonical identity %q does not match invitation identity %q", fixture.profile.name, sourceProperties.uriCanonical, fixture.invite.resourceURI)
			return fmt.Errorf("share-resource-uri identifies a different resource")
		}
		if fixture.invite.resourceURI == "" {
			t.Notef("19l.9 %s share-resource-uri canonical identity %q is recorded without an invitation identifier for correlation; raw stability remains mandatory", fixture.profile.name, sourceProperties.uriCanonical)
		}
	} else {
		t.Notef("19l.9 %s source share-resource-uri is absent; presence is SHOULD", fixture.profile.name)
	}
	state.source = sourceProperties
	otherProperties, err := strictResourceSharingTransferReadProperties(ctx, t, otherClient, other, state.originalCalendar, "19l.9 "+fixture.profile.name+" other instance")
	if err != nil {
		return err
	}
	state.other = otherProperties
	home := owner.home
	if state.mount {
		home = second.home
	}
	state.copyDestination = t.Fixtures.HomePath(home, "strict-resource-sharing-transfer-"+fixture.profile.name+"-copy")
	state.moveDestination = t.Fixtures.HomePath(home, "strict-resource-sharing-transfer-"+fixture.profile.name+"-move")
	if err := strictResourceSharingTransferDestination(ctx, t, fixture, "COPY", source, state.copyDestination); err != nil {
		return err
	}
	sourceAfterCopy, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, source, state.originalCalendar, "19l.9 "+fixture.profile.name+" source after COPY")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCompareExact(t, sourceProperties, sourceAfterCopy, "19l.9 "+fixture.profile.name+" source after COPY"); err != nil {
		return err
	}
	copyProperties, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, state.copyDestination, state.originalCalendar, "19l.9 "+fixture.profile.name+" COPY destination")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCheckCopy(t, sourceProperties, copyProperties, "19l.9 "+fixture.profile.name+" COPY destination"); err != nil {
		return err
	}
	if err := strictResourceSharingTransferReadBaseline(ctx, t, fixture, source, "19l.9 "+fixture.profile.name+" source baseline after COPY"); err != nil {
		return err
	}
	if err := strictResourceSharingTransferReadBaseline(ctx, t, fixture, state.copyDestination, "19l.9 "+fixture.profile.name+" COPY destination baseline"); err != nil {
		return err
	}
	otherAfterCopy, err := strictResourceSharingTransferReadProperties(ctx, t, otherClient, other, state.originalCalendar, "19l.9 "+fixture.profile.name+" other instance after COPY")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCompareExact(t, otherProperties, otherAfterCopy, "19l.9 "+fixture.profile.name+" other instance after COPY"); err != nil {
		return err
	}
	if err := strictResourceSharingTransferDestination(ctx, t, fixture, "MOVE", source, state.moveDestination); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, sourceClient, source, "19l.9 "+fixture.profile.name+" MOVE source postcondition"); err != nil {
		return err
	}
	moveProperties, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, state.moveDestination, state.originalCalendar, "19l.9 "+fixture.profile.name+" MOVE destination")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCheckMove(t, sourceProperties, moveProperties, "19l.9 "+fixture.profile.name+" MOVE destination"); err != nil {
		return err
	}
	if err := strictResourceSharingTransferReadBaseline(ctx, t, fixture, state.moveDestination, "19l.9 "+fixture.profile.name+" MOVE destination baseline"); err != nil {
		return err
	}
	copyAfterMove, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, state.copyDestination, state.originalCalendar, "19l.9 "+fixture.profile.name+" COPY destination after MOVE")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCheckCopy(t, sourceProperties, copyAfterMove, "19l.9 "+fixture.profile.name+" COPY destination after MOVE"); err != nil {
		return err
	}
	otherAfterMove, err := strictResourceSharingTransferReadProperties(ctx, t, otherClient, other, state.originalCalendar, "19l.9 "+fixture.profile.name+" other instance after MOVE")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCompareExact(t, otherProperties, otherAfterMove, "19l.9 "+fixture.profile.name+" other instance after MOVE"); err != nil {
		return err
	}
	if err := strictResourceSharingTransferReadBaseline(ctx, t, fixture, other, "19l.9 "+fixture.profile.name+" other instance baseline after MOVE"); err != nil {
		return err
	}
	if state.mount {
		fixture.mount = state.moveDestination
	} else {
		fixture.base.calendar = state.moveDestination
	}
	fixture.base.object = strictResourceSharingAccessObjectPath(state.moveDestination, "baseline.ics")
	finalProperties, err := strictResourceSharingTransferReadProperties(ctx, t, sourceClient, state.moveDestination, state.originalCalendar, "19l.9 "+fixture.profile.name+" final moved instance")
	if err != nil {
		return err
	}
	if err := strictResourceSharingTransferCheckMove(t, sourceProperties, finalProperties, "19l.9 "+fixture.profile.name+" final moved instance"); err != nil {
		return err
	}
	t.Notef("19l.9 %s completed COPY stripping, MOVE preservation, original-resource URI stability, and semantic content checks", fixture.profile.name)
	return nil
}

func strictResourceSharingTransferRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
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
		if err := strictResourceSharingAccessCleanup(cleanupCtx, t, fixture, "19l.9 "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.9 %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingTransferSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingTransferSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingTransferNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingTransferSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingTransferSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.9 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-transfer-"+profile.name)
	fixture.transfer = &strictResourceSharingTransferState{mount: profile.name != "owner", originalCalendar: base.calendar}
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-transfer-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.9 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.9 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingTransferSetupError(t, err)
	}
	if err := strictResourceSharingTransferValidateOwner(t, fixture, initial); err != nil {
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
	strictNoteStatus(t, "19l.9 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.9 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.9 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.9 "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.9 %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.9 %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.9 "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.9 "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.9 %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.9 %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.9 "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			document, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false)
			if parseErr != nil {
				t.Errorf("19l.9 %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
			invite.resourceURI = document.resourceURI
		} else {
			t.Notef("19l.9 %s instant sharing emitted no observable invitation notification", profile.name)
		}
		t.Notef("19l.9 %s server uses instant-accepted sharing", profile.name)
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, second.originalHome, "19l.9"); err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.9 "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.9 %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.9 %s reply-url: %v", profile.name, err)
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
		strictNoteStatus(t, "19l.9 "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.9 %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, homeBefore, "19l.9"); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.9 "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	mountBaseline := strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics")
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountBaseline, "19l.9 "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingTransferRunOperations(ctx, t, fixture); err != nil {
		return err
	}
	cleanupErr := strictResourceSharingAccessCleanup(ctx, t, fixture, "19l.9 "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

func strictResourceSharingTransferRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.9 share-resource-uri presence is SHOULD; every emitted value must contain one href, identify the original resource when confirmable, and remain raw-value stable through COPY and MOVE")
	t.Notef("19l.9 protected sharing-property PROPPATCH behavior remains separate in 19l.9a")
	for _, profile := range strictResourceSharingTransferProfiles {
		if err := strictResourceSharingTransferRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
