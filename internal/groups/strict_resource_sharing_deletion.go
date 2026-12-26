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
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

var strictResourceSharingDeletionProfiles = []strictResourceSharingAccessProfile{
	{name: "read", access: "read"},
	{name: "read-write", access: "read-write"},
}

func strictResourceSharingDeletionRequired(f *discovery.Features) bool {
	return strictResourceSharingInviteRequired(f)
}

func strictResourceSharingDeletionSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.10 deletion setup: %v", err)
	return err
}

func strictResourceSharingDeletionNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.10 %s notification collection is not advertised; invitation reply discovery will be required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.10 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingDeletionValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.10 " + fixture.profile.name + " owner collection"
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

func strictResourceSharingDeletionRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	fixture := &strictResourceSharingAccessFixture{base: base, invite: invite, profile: profile, generated: map[string]bool{}}
	ownerOwned := map[string]bool{}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingDeletionCleanup(cleanupCtx, t, fixture, ownerOwned, "19l.10 "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.10 %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingDeletionSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingDeletionSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingDeletionNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingDeletionSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingDeletionSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.10 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-deletion-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-deletion-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.10 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.10 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingDeletionSetupError(t, err)
	}
	if err := strictResourceSharingDeletionValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = strictResourceSharingAccessObjectPath(base.calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-deletion-"+profile.name)+"@caldavtest.local", "20260909T090000Z", "20260909T100000Z", "Resource sharing deletion "+profile.name)
	fixture.writeBody = icalEvent(t.Fixtures.Path("resource-sharing-deletion-"+profile.name+"-write")+"@caldavtest.local", "20260909T110000Z", "20260909T120000Z", "Resource sharing deletion write "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.10 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.10 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.10 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.10 "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.10 %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.10 %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.10 "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.10 "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.10 %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.10 %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.10 "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			if _, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false); parseErr != nil {
				t.Errorf("19l.10 %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
		} else {
			t.Notef("19l.10 %s instant sharing emitted no observable invitation notification; mount and owner reflection remain mandatory", profile.name)
		}
		t.Notef("19l.10 %s server uses instant-accepted sharing", profile.name)
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, second.originalHome, "19l.10"); err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			t.Notef("19l.10 %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.10 "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.10 %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				t.Notef("19l.10 %s %v; the target is not followed", profile.name, err)
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.10 %s reply-url: %v", profile.name, err)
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
		strictNoteStatus(t, "19l.10 "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.10 %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		t.Notef("19l.10 %s accept returned HTTP %d with %d Location values; mount discovery uses the authenticated home comparison and does not follow Location", profile.name, response.Status, len(response.Headers.Values("Location")))
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, homeBefore, "19l.10"); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.10 "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), "19l.10 "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingDeletionProbe(ctx, t, fixture, ownerOwned); err != nil {
		return err
	}
	t.Notef("19l.10 %s completed sharee mount DELETE with owner preservation and literal invite status update", profile.name)
	cleanupErr := strictResourceSharingDeletionCleanup(ctx, t, fixture, ownerOwned, "19l.10 "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

var strictResourceSharingDeletionOwnerProperties = []strictSharingPropertyName{
	{space: davNamespace, local: "resourcetype"},
	{space: davNamespace, local: "displayname"},
	{space: davNamespace, local: "owner"},
	{space: davNamespace, local: "acl"},
	{space: davNamespace, local: "share-access"},
	{space: davNamespace, local: "share-resource-uri"},
	{space: davNamespace, local: "supported-privilege-set"},
	{space: davNamespace, local: "current-user-privilege-set"},
}

func strictResourceSharingDeletionReadProperties(ctx context.Context, cl *client.Client, path string) (map[string]*strictXMLNode, error) {
	state := map[string]*strictXMLNode{}
	properties := make([]string, len(strictResourceSharingDeletionOwnerProperties))
	for index, name := range strictResourceSharingDeletionOwnerProperties {
		properties[index] = strictSharingEmptyProperty(name)
	}
	root, err := strictSharingPropfindRoot(ctx, cl, path, dav.PropfindBody(false, properties...), "0")
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return nil, fmt.Errorf("PROPFIND %s omitted the owner collection", path)
	}
	for _, name := range strictResourceSharingDeletionOwnerProperties {
		values, err := strictSharingSuccessfulProperties(response, name)
		if err != nil {
			return nil, err
		}
		if len(values) > 1 {
			return nil, fmt.Errorf("PROPFIND %s returned %d %s values", path, len(values), strictSharingPropertyLabel(name))
		}
		if len(values) == 1 {
			state[name.local] = values[0]
		}
	}
	return state, nil
}

func strictResourceSharingDeletionCompareProperties(t *harness.T, label string, before, after map[string]*strictXMLNode) error {
	for _, name := range strictResourceSharingDeletionOwnerProperties {
		if !strictNotificationXMLEqual(before[name.local], after[name.local]) {
			t.Errorf("%s owner collection changed DAV:%s", label, name.local)
			return fmt.Errorf("%s owner collection changed DAV:%s", label, name.local)
		}
	}
	return nil
}

func strictResourceSharingDeletionCompareOwnerHome(t *harness.T, label, calendar string, before, after map[string]strictResourceSharingEnforcementHomeValue) error {
	if len(before) != len(after) {
		t.Errorf("%s owner home membership changed from %d to %d members", label, len(before), len(after))
		return fmt.Errorf("%s owner home membership differs", label)
	}
	for path, old := range before {
		current, exists := after[path]
		if !exists {
			t.Errorf("%s owner home removed member %s", label, path)
			return fmt.Errorf("%s owner home member differs", label)
		}
		if path == strictHrefPath(calendar) {
			if !strictNotificationXMLEqual(old.acl, current.acl) {
				t.Errorf("%s owner fixture ACL changed", label)
				return fmt.Errorf("%s owner fixture ACL differs", label)
			}
			continue
		}
		if old.canonical != current.canonical || !strictNotificationXMLEqual(old.acl, current.acl) {
			t.Errorf("%s owner home changed unrelated member %s", label, path)
			return fmt.Errorf("%s owner home member differs", label)
		}
	}
	return nil
}

func strictResourceSharingDeletionRequireAbsent(ctx context.Context, t *harness.T, cl *client.Client, path, label string) error {
	get, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", get)
	probe, err := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPFIND", probe)
	if get.Status != http.StatusNotFound || probe.Status != http.StatusNotFound {
		t.Errorf("%s remains after DELETE: GET %d PROPFIND %d, want 404/404", label, get.Status, probe.Status)
		return fmt.Errorf("%s remains after DELETE", label)
	}
	return nil
}

func strictResourceSharingDeletionCorrelated(fixture *strictResourceSharingAccessFixture, value strictResourceSharingInviteValue) bool {
	body := string(value.body)
	if strings.Contains(body, fixture.base.token) || strings.Contains(body, fixture.base.calendar) {
		return true
	}
	return fixture.invite.resourceURI != "" && strings.Contains(body, fixture.invite.resourceURI)
}

func strictResourceSharingDeletionTrackSetup(fixture *strictResourceSharingAccessFixture, ownerOwned map[string]bool, ownerBefore, secondBefore map[string]strictResourceSharingInviteValue) {
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	for href, value := range ownerBefore {
		if _, exists := owner.notificationBaseline[href]; exists {
			continue
		}
		if strictResourceSharingDeletionCorrelated(fixture, value) {
			ownerOwned[href] = true
		}
	}
	for href, value := range secondBefore {
		if _, exists := second.notificationBaseline[href]; exists {
			continue
		}
		if strictResourceSharingDeletionCorrelated(fixture, value) {
			fixture.invite.owned[href] = true
		}
	}
}

func strictResourceSharingDeletionOptionalDocument(value strictResourceSharingInviteValue) error {
	root, err := strictParseXML(value.body)
	if err != nil {
		return err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "notification" {
		return fmt.Errorf("notification root = {%s}%s, want DAV:notification", root.Name.Space, root.Name.Local)
	}
	return nil
}

func strictResourceSharingDeletionCompareNotifications(t *harness.T, fixture *strictResourceSharingAccessFixture, label string, before, after map[string]strictResourceSharingInviteValue, owned map[string]bool) error {
	for href, old := range before {
		current, exists := after[href]
		if !exists {
			if owned[href] {
				t.Notef("%s removed fixture notification %s; section 4.7.4 assigns no retention requirement", label, href)
				continue
			}
			t.Errorf("%s removed unrelated notification %s", label, href)
			return fmt.Errorf("%s removed unrelated notification", label)
		}
		if strictResourceSharingInviteValuesEqual(old, current) {
			continue
		}
		if !owned[href] {
			t.Errorf("%s changed unrelated notification %s", label, href)
			return fmt.Errorf("%s changed unrelated notification", label)
		}
		if err := strictResourceSharingDeletionOptionalDocument(current); err != nil {
			t.Errorf("%s changed fixture notification %s is invalid: %v", label, href, err)
			return err
		}
		t.Notef("%s updated fixture notification %s; literal owner invite status is recorded separately", label, href)
	}
	for href, value := range after {
		if _, exists := before[href]; exists {
			continue
		}
		if !strictResourceSharingDeletionCorrelated(fixture, value) {
			t.Errorf("%s added unrelated notification %s", label, href)
			return fmt.Errorf("%s added unrelated notification", label)
		}
		if err := strictResourceSharingDeletionOptionalDocument(value); err != nil {
			t.Errorf("%s added invalid fixture notification %s: %v", label, href, err)
			return err
		}
		owned[href] = true
		t.Notef("%s observed optional fixture notification %s; section 4.7.4 does not require emission", label, href)
	}
	if strictResourceSharingInviteStatesEqual(before, after) {
		t.Notef("%s emitted no additional notification; section 4.7.4 assigns no emission requirement", label)
	}
	return nil
}

func strictResourceSharingDeletionCapture(ctx context.Context, fixture *strictResourceSharingAccessFixture, principal *strictResourceSharingEnforcementPrincipal) (map[string]strictResourceSharingInviteValue, error) {
	if principal.notifications == "" {
		return map[string]strictResourceSharingInviteValue{}, nil
	}
	return strictResourceSharingInviteCapture(ctx, principal.cl, principal.notifications)
}

func strictResourceSharingDeletionCheckInvite(t *harness.T, label string, before, after strictResourceSharingMutationSharee) error {
	if after.access != before.access {
		t.Errorf("%s owner invite access changed from %q to %q after mount DELETE", label, before.access, after.access)
		return fmt.Errorf("owner invite access changed")
	}
	if after.status == before.status {
		t.Errorf("%s owner invite status remained %q after mount DELETE, want an automatic update", label, after.status)
		return fmt.Errorf("owner invite status was not updated")
	}
	t.Notef("%s owner invite status after sharee mount DELETE: %s; access remains %s", label, after.status, after.access)
	return nil
}

func strictResourceSharingDeletionProbe(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, ownerOwned map[string]bool) error {
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	mount := fixture.mount
	label := "19l.10 " + fixture.profile.name
	beforeInvite, err := strictResourceSharingInviteReadSharee(ctx, t, fixture.invite, label+" before DELETE")
	if err != nil {
		return err
	}
	if beforeInvite.access != fixture.profile.access {
		t.Errorf("%s owner invite access before DELETE = %q, want %q", label, beforeInvite.access, fixture.profile.access)
		return fmt.Errorf("initial invite access differs")
	}
	beforeProperties, err := strictResourceSharingDeletionReadProperties(ctx, owner.cl, fixture.base.calendar)
	if err != nil {
		t.Errorf("%s owner properties before DELETE: %v", label, err)
		return err
	}
	beforeChildren, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, fixture.base.calendar)
	if err != nil {
		return err
	}
	beforeOwnerHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, owner.home)
	if err != nil {
		return err
	}
	beforeSecondHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	ownerBefore, err := strictResourceSharingDeletionCapture(ctx, fixture, owner)
	if err != nil {
		return err
	}
	secondBefore, err := strictResourceSharingDeletionCapture(ctx, fixture, second)
	if err != nil {
		return err
	}
	strictResourceSharingDeletionTrackSetup(fixture, ownerOwned, ownerBefore, secondBefore)
	response, err := strictSharingRequest(ctx, second.cl, "DELETE", mount, nil, "infinity")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" sharee mount DELETE", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s sharee mount DELETE returned HTTP %d, want successful removal", label, response.Status)
		return fmt.Errorf("sharee mount DELETE returned HTTP %d", response.Status)
	}
	if err := strictResourceSharingDeletionRequireAbsent(ctx, t, second.cl, mount, label+" sharee mount"); err != nil {
		return err
	}
	afterProperties, err := strictResourceSharingDeletionReadProperties(ctx, owner.cl, fixture.base.calendar)
	if err != nil {
		t.Errorf("%s owner properties after DELETE: %v", label, err)
		return err
	}
	if err := strictResourceSharingDeletionCompareProperties(t, label, beforeProperties, afterProperties); err != nil {
		return err
	}
	afterChildren, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, fixture.base.calendar)
	if err != nil {
		return err
	}
	if !strictResourceSharingEnforcementHomesEqual(beforeChildren, afterChildren) {
		t.Errorf("%s owner collection members changed after sharee mount DELETE", label)
		return fmt.Errorf("owner collection members differ")
	}
	afterOwnerHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, owner.home)
	if err != nil {
		return err
	}
	if err := strictResourceSharingDeletionCompareOwnerHome(t, label, fixture.base.calendar, beforeOwnerHome, afterOwnerHome); err != nil {
		return err
	}
	afterSecondHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	expectedSecondHome := map[string]strictResourceSharingEnforcementHomeValue{}
	for path, value := range beforeSecondHome {
		if path != strictHrefPath(mount) {
			expectedSecondHome[path] = value
		}
	}
	if !strictResourceSharingEnforcementHomesEqual(expectedSecondHome, afterSecondHome) {
		t.Errorf("%s sharee home changed beyond removing mount %s", label, mount)
		return fmt.Errorf("sharee home differs beyond mount removal")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, strictResourceSharingAccessObjectPath(fixture.base.calendar, "baseline.ics"), label+" owner baseline after DELETE", fixture.baselineBody, false); err != nil {
		return err
	}
	afterInvite, err := strictResourceSharingInviteReadSharee(ctx, t, fixture.invite, label+" owner invite after DELETE")
	if err != nil {
		return err
	}
	if err := strictResourceSharingDeletionCheckInvite(t, label, beforeInvite, afterInvite); err != nil {
		return err
	}
	afterOwner, err := strictResourceSharingDeletionCapture(ctx, fixture, owner)
	if err != nil {
		return err
	}
	if err := strictResourceSharingDeletionCompareNotifications(t, fixture, label+" owner notifications", ownerBefore, afterOwner, ownerOwned); err != nil {
		return err
	}
	afterSecond, err := strictResourceSharingDeletionCapture(ctx, fixture, second)
	if err != nil {
		return err
	}
	if err := strictResourceSharingDeletionCompareNotifications(t, fixture, label+" sharee notifications", secondBefore, afterSecond, fixture.invite.owned); err != nil {
		return err
	}
	fixture.mount = ""
	return nil
}

func strictResourceSharingDeletionCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, ownerOwned map[string]bool, label string) error {
	var first error
	owner := fixture.base.principals[0]
	hrefs := []string{}
	for href := range ownerOwned {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	for _, href := range hrefs {
		if err := strictSharingDeleteVerified(ctx, owner.cl, href, label+" owner notification "+href); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		delete(ownerOwned, href)
	}
	if err := strictResourceSharingAccessCleanup(ctx, t, fixture, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingDeletionRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.10 section 4.7.4 requires mount removal and an automatic owner invite status update but assigns no replacement status or notification emission; the literal status is recorded")
	t.Notef("19l.10 owner-driven no-access revocation notification remains implemented in 19l.5; post-revocation access denial remains separate in 19l.10a and is not probed here")
	for _, profile := range strictResourceSharingDeletionProfiles {
		if err := strictResourceSharingDeletionRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
