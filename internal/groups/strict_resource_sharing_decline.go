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
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingDeclineFixture = strictResourceSharingAcceptInvalidFixture

var strictResourceSharingDeclineProfiles = []strictResourceSharingAcceptInvalidProfile{
	{name: "decline-full", bodyKind: "comment", mode: "decline"},
	{name: "decline-minimal", bodyKind: "minimal", mode: "decline"},
	{name: "delete-silent", mode: "delete"},
}

func strictResourceSharingDeclineSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.7 decline setup: %v", err)
	return err
}

func strictResourceSharingDeclineNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal, required bool) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		if required {
			return sharingUnsupported(principal.name + " notification collection is not discoverable; the resource-sharing draft defines no normative discovery property")
		}
		t.Notef("19l.7 %s notification collection is not advertised; owner reply observation and cleanup are reduced", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.7 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingDeclineValidateOwner(t *harness.T, fixture *strictResourceSharingDeclineFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.7 " + fixture.profile.name + " owner collection"
	if _, err := strictResourceSharingRequireSupportedShare(t, label, state.supported); err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, state.current)
	if err != nil {
		return err
	}
	if current[strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}] == 0 {
		return sharingUnsupported("owner does not have DAV:share on the fresh fixture")
	}
	if err := strictResourceSharingEnforcementOwnerHref(t, label, state, fixture.accept.base.principals[0].principal); err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return strictResourceSharingEnforcementEmptyInvite(t, label, state.invite, state.inviteFound)
}

func strictResourceSharingDeclineBody(fixture *strictResourceSharingDeclineFixture) []byte {
	fixture.accept.replyComment = ""
	comment := ""
	if fixture.profile.bodyKind == "comment" {
		fixture.accept.replyComment = fixture.accept.base.token + "-" + fixture.profile.name + " comment"
		comment = `<D:comment>` + xmlEsc(fixture.accept.replyComment) + `</D:comment>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:invite-reply xmlns:D="DAV:"><D:invite-declined/>` + comment + `</D:invite-reply>`)
}

func strictResourceSharingDeclineOwnerReplyDocument(fixture *strictResourceSharingDeclineFixture, value strictResourceSharingInviteValue) error {
	root, err := strictParseXML(value.body)
	if err != nil {
		return err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "notification" {
		return fmt.Errorf("owner reply root = {%s}%s, want DAV:notification", root.Name.Space, root.Name.Local)
	}
	types := strictXMLChildren(root, davNamespace, "share-reply-notification")
	if len(types) != 1 {
		return fmt.Errorf("owner notification contains %d share-reply-notification children, want one", len(types))
	}
	reply := types[0]
	sharees := strictXMLChildren(reply, davNamespace, "sharee")
	if len(sharees) != 1 {
		return fmt.Errorf("owner reply contains %d sharee elements, want one", len(sharees))
	}
	hrefs := strictXMLChildren(sharees[0], davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return fmt.Errorf("owner reply sharee has %d hrefs, want one nonempty href", len(hrefs))
	}
	sharee := strings.TrimSpace(strictXMLText(hrefs[0]))
	expectedSharee := fixture.accept.base.principals[1].principal
	if !strictSameHref(sharee, expectedSharee) {
		return fmt.Errorf("owner reply sharee = %q, want %q", sharee, expectedSharee)
	}
	statuses := []string{}
	for _, child := range sharees[0].Children {
		if child.Name.Space == davNamespace && strings.HasPrefix(child.Name.Local, "invite-") {
			statuses = append(statuses, child.Name.Local)
		}
	}
	if len(statuses) != 1 || statuses[0] != "invite-declined" {
		return fmt.Errorf("owner reply statuses = %v, want exactly one invite-declined", statuses)
	}
	resourceHrefs := strictXMLChildren(reply, davNamespace, "href")
	if len(resourceHrefs) != 1 || strings.TrimSpace(strictXMLText(resourceHrefs[0])) == "" {
		return fmt.Errorf("owner reply contains %d resource hrefs, want one nonempty href", len(resourceHrefs))
	}
	resource := strings.TrimSpace(strictXMLText(resourceHrefs[0]))
	canonical, err := strictResourceSharingInviteResourceURI(fixture.accept.base.principals[1].cl, fixture.accept.base.calendar, resource)
	if err != nil {
		return err
	}
	if canonical != fixture.accept.invite.resourceURI {
		return fmt.Errorf("owner reply resource href = %q, want original resource identifier %q", resource, fixture.accept.invite.resourceURI)
	}
	comments := strictXMLChildren(reply, davNamespace, "comment")
	if len(comments) > 1 {
		return fmt.Errorf("owner reply contains %d comments, want at most one", len(comments))
	}
	if len(comments) == 1 && strings.TrimSpace(strictXMLText(comments[0])) != fixture.accept.replyComment {
		return fmt.Errorf("owner reply comment = %q, want %q", strings.TrimSpace(strictXMLText(comments[0])), fixture.accept.replyComment)
	}
	return nil
}

func strictResourceSharingDeclineNotifications(label string, before, after map[string]strictResourceSharingInviteValue, owned map[string]bool, allowNew bool, removableHref string) error {
	var first error
	for href, old := range before {
		current, exists := after[href]
		if !exists {
			if href != removableHref && first == nil {
				first = fmt.Errorf("%s removed notification %s", label, href)
			}
			continue
		}
		if !strictResourceSharingInviteValuesEqual(old, current) && first == nil {
			first = fmt.Errorf("%s changed preexisting notification %s", label, href)
		}
	}
	for href := range after {
		if _, exists := before[href]; exists {
			continue
		}
		owned[href] = true
		if !allowNew && first == nil {
			first = fmt.Errorf("%s added unexpected notification %s", label, href)
		}
	}
	return first
}

func strictResourceSharingDeclineOwnerNotifications(ctx context.Context, t *harness.T, fixture *strictResourceSharingDeclineFixture, success bool) error {
	owner := fixture.accept.base.principals[0]
	label := "19l.7 " + fixture.profile.name
	if owner.notifications == "" {
		t.Notef("%s SHOULD: owner share-reply-notification observation is unavailable", label)
		return nil
	}
	after, err := strictResourceSharingInviteCapture(ctx, owner.cl, owner.notifications)
	if err != nil {
		return err
	}
	if fixture.profile.mode == "delete" || !success {
		return strictResourceSharingDeclineNotifications(label+" owner notifications", fixture.accept.ownerBefore, after, fixture.accept.ownerOwned, false, "")
	}
	if strictResourceSharingInviteStatesEqual(fixture.accept.ownerBefore, after) {
		t.Notef("%s SHOULD: owner share-reply-notification was not emitted", label)
		return nil
	}
	tracker := &strictResourceSharingInviteFixture{owned: fixture.accept.ownerOwned}
	href, value, err := strictResourceSharingInviteDelta(tracker, fixture.accept.ownerBefore, after, label+" owner reply")
	if err != nil {
		return err
	}
	mediaType := value.contentType
	if mediaType == "" {
		mediaType = "(absent)"
	}
	t.Notef("%s owner reply %s actual Content-Type = %s", label, href, mediaType)
	if err := strictResourceSharingDeclineOwnerReplyDocument(fixture, value); err != nil {
		return fmt.Errorf("%s owner reply %s: %w", label, href, err)
	}
	fixture.accept.ownerReplyEmitted = true
	t.Notef("%s owner share-reply-notification validated with declined sharee and original resource href", label)
	return nil
}

func strictResourceSharingDeclineShareeNotifications(ctx context.Context, t *harness.T, fixture *strictResourceSharingDeclineFixture, success bool) error {
	second := fixture.accept.base.principals[1]
	after, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return err
	}
	label := "19l.7 " + fixture.profile.name + " sharee notifications"
	removable := ""
	if fixture.profile.mode == "delete" || success {
		removable = fixture.accept.initialInviteHref
	}
	if err := strictResourceSharingDeclineNotifications(label, fixture.secondBefore, after, fixture.accept.invite.owned, false, removable); err != nil {
		return err
	}
	if fixture.profile.mode == "delete" {
		if _, exists := after[fixture.accept.initialInviteHref]; exists {
			t.Notef("19l.7 %s initial invite remains visible after silent DELETE", fixture.profile.name)
		} else {
			t.Notef("19l.7 %s silent DELETE removed the initial invite notification", fixture.profile.name)
		}
	}
	if fixture.profile.mode == "decline" && success {
		if _, exists := after[fixture.accept.initialInviteHref]; exists {
			t.Notef("19l.7 %s SHOULD: server retained the initial invite notification after decline", fixture.profile.name)
		} else {
			t.Notef("19l.7 %s server removed the initial invite notification after decline", fixture.profile.name)
		}
	}
	return nil
}

func strictResourceSharingDeclineHomeDelta(fixture *strictResourceSharingDeclineFixture, principal *strictResourceSharingEnforcementPrincipal, before, after map[string]strictResourceSharingEnforcementHomeValue) ([]string, error) {
	label := "19l.7 " + fixture.profile.name + " " + principal.name + " home"
	added := []string{}
	for path := range after {
		if _, exists := before[path]; exists {
			continue
		}
		added = append(added, path)
		fixture.mounts = append(fixture.mounts, strictResourceSharingAcceptInvalidMount{principal: principal, path: path})
	}
	sort.Strings(added)
	for path, old := range before {
		current, exists := after[path]
		if !exists {
			return added, fmt.Errorf("%s removed preexisting member %s", label, path)
		}
		oldCanonical := old.canonical
		currentCanonical := current.canonical
		if path == strictHrefPath(fixture.accept.base.calendar) && principal.name == "owner" {
			oldCanonical = strictResourceSharingAcceptInvalidCanonicalInviteStatus(oldCanonical)
			currentCanonical = strictResourceSharingAcceptInvalidCanonicalInviteStatus(currentCanonical)
		}
		if oldCanonical != currentCanonical || !strictNotificationXMLEqual(old.acl, current.acl) {
			return added, fmt.Errorf("%s changed preexisting member %s", label, path)
		}
	}
	return added, nil
}

func strictResourceSharingDeclineDeleteVerified(ctx context.Context, t *harness.T, fixture *strictResourceSharingDeclineFixture) (int, error) {
	second := fixture.accept.base.principals[1]
	href := fixture.accept.initialInviteHref
	label := "19l.7 " + fixture.profile.name + " silent invite DELETE"
	response, err := strictSharingRequest(ctx, second.cl, http.MethodDelete, href, nil, "")
	if err != nil {
		return 0, err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		return response.Status, fmt.Errorf("%s returned HTTP %d, want successful removal", label, response.Status)
	}
	check, err := strictSharingRequest(ctx, second.cl, http.MethodGet, href, nil, "")
	if err != nil {
		return response.Status, err
	}
	if check.Status == http.StatusNotFound {
		return response.Status, nil
	}
	probe, probeErr := strictSharingRequest(ctx, second.cl, "PROPFIND", href, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if probeErr == nil && probe.Status == http.StatusNotFound {
		return response.Status, nil
	}
	probeStatus := 0
	if probe != nil {
		probeStatus = probe.Status
	}
	return response.Status, fmt.Errorf("%s remains after DELETE: GET %d PROPFIND %d (%v)", label, check.Status, probeStatus, probeErr)
}

func strictResourceSharingDeclineState(ctx context.Context, t *harness.T, fixture *strictResourceSharingDeclineFixture, success bool, deleteErr error) error {
	base := fixture.accept.base
	owner := base.principals[0]
	second := base.principals[1]
	label := "19l.7 " + fixture.profile.name
	var first error
	fail := func(format string, args ...any) {
		err := fmt.Errorf(format, args...)
		t.Errorf("%v", err)
		if first == nil {
			first = err
		}
	}
	if deleteErr != nil {
		fail("%v", deleteErr)
	}
	ownerAfter, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, owner.home)
	if err != nil {
		return err
	}
	secondAfter, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	ownerAdded, err := strictResourceSharingDeclineHomeDelta(fixture, owner, fixture.ownerHomeBefore, ownerAfter)
	if err != nil {
		fail("%v", err)
	}
	secondAdded, err := strictResourceSharingDeclineHomeDelta(fixture, second, fixture.secondHomeBefore, secondAfter)
	if err != nil {
		fail("%v", err)
	}
	if len(ownerAdded) != 0 || len(secondAdded) != 0 {
		fail("%s created owner/sharee mounts %v/%v, want none", label, ownerAdded, secondAdded)
	}
	var current strictResourceSharingMutationSharee
	for attempt := 0; attempt < 3; attempt++ {
		current, err = strictResourceSharingInviteReadSharee(ctx, t, fixture.accept.invite, label+" owner invite read-back")
		if err != nil {
			return err
		}
		if fixture.profile.mode == "delete" || !success || current.status == "invite-declined" && current.access == "read" || attempt == 2 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if fixture.profile.mode == "delete" || !success {
		if current.status != fixture.addition.status || current.access != fixture.addition.access {
			fail("%s owner status/access changed from %s/%s to %s/%s, want retained invite-noresponse/read", label, fixture.addition.status, fixture.addition.access, current.status, current.access)
		}
	} else if current.status != "invite-declined" || current.access != "read" {
		fail("%s owner status/access = %s/%s, want invite-declined/read", label, current.status, current.access)
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, label+" owner object preservation", fixture.accept.baselineBody, false); err != nil && first == nil {
		first = err
	}
	if err := strictResourceSharingDeclineOwnerNotifications(ctx, t, fixture, success); err != nil {
		fail("%v", err)
	}
	if err := strictResourceSharingDeclineShareeNotifications(ctx, t, fixture, success); err != nil {
		fail("%v", err)
	}
	t.Notef("%s completed success=%t owner-home-additions=%d sharee-home-additions=%d owner-reply-emitted=%t", label, success, len(ownerAdded), len(secondAdded), fixture.accept.ownerReplyEmitted)
	return first
}

func strictResourceSharingDeclineReply(ctx context.Context, t *harness.T, fixture *strictResourceSharingDeclineFixture, response *client.Response) error {
	success := response.Status >= 200 && response.Status < 300
	label := "19l.7 " + fixture.profile.name
	if !success {
		t.Errorf("%s decline returned HTTP %d, want successful decline", label, response.Status)
	} else if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Notef("%s SHOULD: decline returned HTTP %d instead of 200 or 204", label, response.Status)
	}
	t.Notef("%s decline returned HTTP %d with %d Location values; no Location target is followed", label, response.Status, len(response.Headers.Values("Location")))
	if err := strictResourceSharingDeclineState(ctx, t, fixture, success, nil); err != nil {
		return err
	}
	if !success {
		return fmt.Errorf("%s decline status differs", label)
	}
	return nil
}

func strictResourceSharingDeclineRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAcceptInvalidProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	accept := &strictResourceSharingAcceptFixture{base: base, invite: invite, profile: strictResourceSharingAcceptProfile{name: profile.name}, ownerOwned: map[string]bool{}}
	fixture := &strictResourceSharingDeclineFixture{accept: accept, profile: profile}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingAcceptInvalidCleanup(cleanupCtx, t, fixture, "19l.7 "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.7 %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingDeclineSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingDeclineSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingDeclineNotificationPath(ctx, t, principal, principal.name == "second"); err != nil {
			return strictResourceSharingDeclineSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingDeclineSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.7 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-accept-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-accept-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.7 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.7 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingDeclineSetupError(t, err)
	}
	if err := strictResourceSharingDeclineValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	accept.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-accept-"+profile.name)+"@caldavtest.local", "20260808T090000Z", "20260808T100000Z", "Resource sharing accept "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), accept.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.7 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.7 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.7 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.7 "+profile.name+" baseline read-back", accept.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.7 %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	before, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return fmt.Errorf("19l.7 %s invitation before capture: %w", profile.name, err)
	}
	shareBody := strictResourceSharingInviteBody(invite, "addition", "read")
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), shareBody, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.7 "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.7 "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		after, captureErr := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if captureErr == nil {
			strictResourceSharingInviteTrackNew(invite, before, after)
		}
		t.Notef("19l.7 %s server applied instant sharing; reply and silent deletion are not applicable", profile.name)
		return sharingUnsupported("server uses instant sharing rather than the invitation process")
	}
	if addition.status != "invite-noresponse" || addition.access != "read" {
		t.Errorf("19l.7 %s initial invite status/access = %s/%s, want invite-noresponse/read", profile.name, addition.status, addition.access)
		return fmt.Errorf("initial invitation state differs")
	}
	fixture.addition = addition
	after, err := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, before)
	if err != nil {
		return fmt.Errorf("19l.7 %s invitation capture: %w", profile.name, err)
	}
	href, value, err := strictResourceSharingInviteDelta(invite, before, after, "19l.7 "+profile.name+" invitation")
	if err != nil {
		t.Errorf("%v", err)
		return err
	}
	document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", "read", true)
	if err != nil {
		t.Errorf("19l.7 %s invitation %s: %v", profile.name, href, err)
		return err
	}
	accept.initialInviteHref = href
	accept.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
	if err != nil {
		var unsafe *strictResourceSharingAcceptUnsafeURL
		if errors.As(err, &unsafe) {
			t.Notef("19l.7 %s %v; the target is not followed", profile.name, err)
			return sharingUnsupported("reply-url is outside the authenticated origin")
		}
		t.Errorf("19l.7 %s reply-url: %v", profile.name, err)
		return err
	}
	invite.resourceURI = document.resourceURI
	for _, element := range document.elements {
		invite.resourceElements[element] = true
	}
	currentHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if !strictResourceSharingEnforcementHomesEqual(currentHome, second.originalHome) {
		t.Notef("19l.7 %s sharee home changed before reply; new mount creation is unconfirmable", profile.name)
		return sharingUnsupported("a sharee home member already exists before reply")
	}
	if owner.notifications != "" {
		accept.ownerBefore, err = strictResourceSharingInviteCapture(ctx, owner.cl, owner.notifications)
		if err != nil {
			return fmt.Errorf("19l.7 %s owner before capture: %w", profile.name, err)
		}
	}
	fixture.secondBefore = after
	fixture.ownerHomeBefore, err = strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, owner.home)
	if err != nil {
		return err
	}
	fixture.secondHomeBefore, err = strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if profile.mode == "delete" {
		if owner.notifications == "" {
			return sharingUnsupported("owner notification collection is unavailable; silent deletion MUST NOT notify the owner and cannot be verified")
		}
		_, deleteErr := strictResourceSharingDeclineDeleteVerified(ctx, t, fixture)
		if err := strictResourceSharingDeclineState(ctx, t, fixture, false, deleteErr); err != nil {
			return err
		}
		return strictResourceSharingAcceptInvalidFinish(ctx, t, fixture, "19l.7 "+profile.name+" explicit cleanup")
	}
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPost, Path: accept.replyTarget, Body: strictResourceSharingDeclineBody(fixture), Headers: map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.7 "+profile.name+" decline POST", response)
	if err := strictResourceSharingDeclineReply(ctx, t, fixture, response); err != nil {
		return err
	}
	return strictResourceSharingAcceptInvalidFinish(ctx, t, fixture, "19l.7 "+profile.name+" explicit cleanup")
}

func strictResourceSharingDeclineRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.7 decline success SHOULD be 200 or 204; owner reply and initial-invite removal are SHOULD")
	t.Notef("19l.7 silent invitation DELETE MUST remove the notification without notifying the owner or changing invite-noresponse")
	t.Notef("19l.7 specification note: section 4.7.2 says invite-noreply, but that status is absent from the draft DTD and is treated as a typo, not a new status")
	for _, profile := range strictResourceSharingDeclineProfiles {
		if err := strictResourceSharingDeclineRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
