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

type strictResourceSharingEnforcementHomeValue struct {
	canonical string
	acl       *strictXMLNode
}

type strictResourceSharingEnforcementPrincipal struct {
	name                 string
	cl                   *client.Client
	principal            string
	home                 string
	notifications        string
	originalHome         map[string]strictResourceSharingEnforcementHomeValue
	notificationBaseline map[string]strictSharingSchedulingNotificationValue
}

type strictResourceSharingEnforcementFixture struct {
	token         string
	calendar      string
	object        string
	control       string
	controlAbsent bool
	principals    []*strictResourceSharingEnforcementPrincipal
	cleaned       bool
}

type strictResourceSharingEnforcementResource struct {
	canonical   string
	acl         *strictXMLNode
	invite      *strictXMLNode
	inviteFound bool
	supported   *strictXMLNode
	current     *strictXMLNode
	owner       *strictXMLNode
	shareAccess *strictXMLNode
	accessFound bool
}

type strictResourceSharingEnforcementState struct {
	ownerCollection strictResourceSharingEnforcementResource
	ownerObject     strictResourceSharingEnforcementResource
	actor           *strictResourceSharingEnforcementResource
	objectBody      []byte
	homes           map[string]map[string]strictResourceSharingEnforcementHomeValue
	notifications   map[string]map[string]strictSharingSchedulingNotificationValue
}

func strictResourceSharingEnforcementRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && f.HasThirdUser && f.HasACL && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingEnforcementSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.2 enforcement setup: %v", err)
	return err
}

func strictResourceSharingEnforcementPrincipalPath(ctx context.Context, cl *client.Client) (string, error) {
	root, err := strictSharingPropfindRoot(ctx, cl, "/", dav.PropfindBody(false, "<D:current-user-principal/>"), "0")
	if err != nil {
		return "", err
	}
	rootPath := strictCurrentPrincipalRootPath(cl)
	response := strictXMLResponse(root, rootPath)
	if response == nil {
		return "", fmt.Errorf("principal discovery omitted the root response")
	}
	property := strictXMLProperty(response, davNamespace, "current-user-principal", 200)
	if property == nil {
		return "", nil
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) == 0 {
		return "", nil
	}
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return "", fmt.Errorf("current-user-principal contains %d hrefs, want one nonempty href", len(hrefs))
	}
	return strictSharingResolvePath(cl, rootPath, strictXMLText(hrefs[0]))
}

func strictResourceSharingEnforcementHomePath(ctx context.Context, cl *client.Client, principal string) (string, error) {
	root, err := strictSharingPropfindRoot(ctx, cl, principal, dav.PropfindBody(false, `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), "0")
	if err != nil {
		return "", err
	}
	response := strictXMLResponse(root, principal)
	if response == nil {
		return "", fmt.Errorf("calendar-home-set PROPFIND omitted %s", principal)
	}
	property := strictXMLProperty(response, caldavNamespace, "calendar-home-set", 200)
	if property == nil {
		return "", nil
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) == 0 {
		return "", nil
	}
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return "", fmt.Errorf("calendar-home-set contains %d hrefs, want one nonempty href", len(hrefs))
	}
	return strictSharingResolvePath(cl, principal, strictXMLText(hrefs[0]))
}

func strictResourceSharingEnforcementNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	response, err := strictSharingRequest(ctx, principal.cl, "PROPFIND", principal.principal, dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		t.Notef("19l.2 %s notification collection is not observable: notification-URL PROPFIND returned HTTP %d", principal.name, response.Status)
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Notef("19l.2 %s notification collection is not observable: malformed notification-URL response: %v", principal.name, err)
		return nil
	}
	responseNode := strictXMLResponse(root, principal.principal)
	property := strictXMLProperty(responseNode, calendarserverNS, "notification-URL", 200)
	if property == nil {
		t.Notef("19l.2 %s notification collection is not advertised; notification comparison is reduced", principal.name)
		return nil
	}
	href, err := strictSharingSingleHref(property)
	if err != nil {
		t.Notef("19l.2 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, href)
	if err != nil {
		t.Notef("19l.2 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	principal.notifications = resolved
	t.Notef("19l.2 %s notification collection was discovered through the non-normative CS:notification-URL hint; the resource-sharing draft defines no discovery property", principal.name)
	return nil
}

func strictResourceSharingEnforcementHomeSnapshot(ctx context.Context, cl *client.Client, home string) (map[string]strictResourceSharingEnforcementHomeValue, error) {
	resolved, err := strictSharingResolvePath(cl, "/", home)
	if err != nil {
		return nil, err
	}
	body := dav.PropfindBody(false,
		"<D:resourcetype/>",
		"<D:displayname/>",
		"<D:owner/>",
		"<D:acl/>",
		"<D:share-access/>",
		"<D:invite/>",
		"<D:share-resource-uri/>",
	)
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", resolved, body, "1")
	if err != nil {
		return nil, err
	}
	switch response.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return nil, &strictPrivateEventsPublicUnavailable{label: "calendar home " + resolved, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("calendar home PROPFIND %s returned HTTP %d", resolved, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("calendar home PROPFIND %s returned malformed XML: %w", resolved, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("calendar home PROPFIND %s root is not DAV:multistatus", resolved)
	}
	state := map[string]strictResourceSharingEnforcementHomeValue{}
	parent := strings.TrimSuffix(strictHrefPath(resolved), "/")
	for _, responseNode := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(responseNode, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("calendar home %s returned an empty href", resolved)
		}
		candidate, err := strictSharingResolvePath(cl, resolved, href)
		if err != nil {
			return nil, err
		}
		candidatePath := strictHrefPath(candidate)
		if candidatePath == parent {
			continue
		}
		if !strings.HasPrefix(candidatePath, parent+"/") || strings.Contains(strings.TrimPrefix(candidatePath, parent+"/"), "/") {
			return nil, fmt.Errorf("calendar home %s returned non-immediate member %s", resolved, candidate)
		}
		if _, exists := state[candidatePath]; exists {
			return nil, fmt.Errorf("calendar home %s returned duplicate href %s", resolved, candidate)
		}
		state[candidatePath] = strictResourceSharingEnforcementHomeValue{canonical: strictPrivateEventsPublicCanonical(responseNode), acl: strictXMLProperty(responseNode, davNamespace, "acl", 200)}
	}
	return state, nil
}

func strictResourceSharingEnforcementHomesEqual(a, b map[string]strictResourceSharingEnforcementHomeValue) bool {
	if len(a) != len(b) {
		return false
	}
	for path, before := range a {
		after, ok := b[path]
		if !ok || before.canonical != after.canonical || !strictNotificationXMLEqual(before.acl, after.acl) {
			return false
		}
	}
	return true
}

func strictResourceSharingEnforcementResourceState(ctx context.Context, t *harness.T, cl *client.Client, path, label string, collection bool) (strictResourceSharingEnforcementResource, error) {
	state := strictResourceSharingEnforcementResource{}
	properties := []string{"<D:resourcetype/>", "<D:acl/>", "<D:share-access/>", "<D:invite/>", "<D:share-resource-uri/>"}
	if collection {
		properties = append(properties, "<D:owner/>", "<D:supported-privilege-set/>", "<D:current-user-privilege-set/>")
	}
	response, err := strictResourceSharingPropfind(ctx, t, cl, path, label, properties...)
	if err != nil {
		return state, err
	}
	state.canonical = strictPrivateEventsPublicCanonical(response)
	if _, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", label+" resourcetype", true); err != nil {
		return state, err
	}
	state.acl, _, err = strictResourceSharingProperty(t, response, davNamespace, "acl", label+" acl", collection && t.Feats.HasACL)
	if err != nil {
		return state, err
	}
	state.shareAccess, state.accessFound, err = strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" share-access", false)
	if err != nil {
		return state, err
	}
	state.invite, state.inviteFound, err = strictResourceSharingProperty(t, response, davNamespace, "invite", label+" invite", false)
	if err != nil {
		return state, err
	}
	if _, _, err := strictResourceSharingProperty(t, response, davNamespace, "share-resource-uri", label+" share-resource-uri", false); err != nil {
		return state, err
	}
	if !collection {
		return state, nil
	}
	state.owner, _, err = strictResourceSharingProperty(t, response, davNamespace, "owner", label+" owner", true)
	if err != nil {
		return state, err
	}
	state.supported, _, err = strictResourceSharingProperty(t, response, davNamespace, "supported-privilege-set", label+" supported-privilege-set", true)
	if err != nil {
		return state, err
	}
	state.current, _, err = strictResourceSharingProperty(t, response, davNamespace, "current-user-privilege-set", label+" current-user-privilege-set", true)
	if err != nil {
		return state, err
	}
	return state, nil
}

func strictResourceSharingEnforcementEmptyInvite(t *harness.T, label string, invite *strictXMLNode, present bool) error {
	if !present {
		t.Notef("%s DAV:invite is omitted on the fresh unshared fixture", label)
		return nil
	}
	if invite.Name.Space != davNamespace || invite.Name.Local != "invite" || len(invite.Children) != 0 || strings.TrimSpace(invite.Text) != "" {
		t.Errorf("%s fresh fixture has a nonempty or invalid DAV:invite", label)
		return fmt.Errorf("%s fresh fixture is already shared", label)
	}
	return nil
}

func strictResourceSharingEnforcementOwnerHref(t *harness.T, label string, state strictResourceSharingEnforcementResource, want string) error {
	hrefs := strictXMLHrefs(state.owner)
	if len(hrefs) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		t.Errorf("%s DAV:owner contains %d hrefs, want one nonempty href", label, len(hrefs))
		return fmt.Errorf("%s owner is invalid", label)
	}
	resolved, err := strictSharingResolvePath(t.Client, "/", hrefs[0])
	if err != nil {
		return err
	}
	if strictHrefPath(resolved) != strictHrefPath(want) {
		t.Errorf("%s DAV:owner = %s, want %s", label, resolved, want)
		return fmt.Errorf("%s owner differs", label)
	}
	return nil
}

func strictResourceSharingEnforcementValidateOwner(t *harness.T, fixture *strictResourceSharingEnforcementFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.2 owner collection"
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
	if err := strictResourceSharingEnforcementOwnerHref(t, label, state, fixture.principals[0].principal); err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return strictResourceSharingEnforcementEmptyInvite(t, label, state.invite, state.inviteFound)
}

func strictResourceSharingEnforcementValidateActor(t *harness.T, state strictResourceSharingEnforcementResource) error {
	label := "19l.2 second-user collection"
	if _, err := strictResourceSharingRequireSupportedShare(t, label, state.supported); err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, state.current)
	if err != nil {
		return err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if current[share] != 0 {
		return sharingUnsupported("second user still has DAV:share; the without-privilege precondition is absent")
	}
	read := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "read"}] != 0 || current[strictResourceSharingPrivilegeName{space: davNamespace, local: "all"}] != 0
	write := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write"}] != 0 || current[strictResourceSharingPrivilegeName{space: davNamespace, local: "all"}] != 0
	if !write {
		bind := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "bind"}] != 0
		unbind := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "unbind"}] != 0
		content := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write-content"}] != 0
		properties := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write-properties"}] != 0
		write = bind && unbind && content && properties
	}
	if !read || !write {
		return sharingUnsupported("second user does not have the required read/write access without DAV:share")
	}
	t.Notef("19l.2 second-user current-user-privilege-set proves read/write access and omits DAV:share")
	return nil
}

func strictResourceSharingEnforcementReadObject(ctx context.Context, t *harness.T, cl *client.Client, path, label string, want []byte, unsupported bool) error {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		if unsupported && (response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented) {
			return sharingUnsupported(fmt.Sprintf("%s returned HTTP %d", label, response.Status))
		}
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s status differs", label)
	}
	gotCanonical, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		t.Errorf("%s returned invalid iCalendar: %v", label, err)
		return err
	}
	wantCanonical, err := strictPrivateEventsCanonical(want)
	if err != nil {
		return err
	}
	if gotCanonical != wantCanonical {
		t.Errorf("%s changed or returned different calendar data", label)
		return fmt.Errorf("%s data differs", label)
	}
	return nil
}

func strictResourceSharingEnforcementObjectBody(ctx context.Context, t *harness.T, path, label string) ([]byte, error) {
	response, err := strictSharingRequest(ctx, t.Client, "GET", path, nil, "")
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s status differs", label)
	}
	return append([]byte(nil), response.Body...), nil
}

func strictResourceSharingEnforcementCaptureState(ctx context.Context, t *harness.T, fixture *strictResourceSharingEnforcementFixture, actorRequired bool) (strictResourceSharingEnforcementState, error) {
	state := strictResourceSharingEnforcementState{homes: map[string]map[string]strictResourceSharingEnforcementHomeValue{}, notifications: map[string]map[string]strictSharingSchedulingNotificationValue{}}
	var err error
	state.ownerCollection, err = strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.calendar, "19l.2 owner collection state", true)
	if err != nil {
		return state, err
	}
	state.ownerObject, err = strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.object, "19l.2 owner object state", false)
	if err != nil {
		return state, err
	}
	actor, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client2, fixture.calendar, "19l.2 second-user state", true)
	if err != nil {
		var unavailable *strictResourceSharingUnavailable
		if !actorRequired && errors.As(err, &unavailable) {
			t.Notef("19l.2 second-user read-back is hidden with HTTP %d; owner-side state comparison remains mandatory", unavailable.status)
		} else {
			return state, err
		}
	} else {
		state.actor = &actor
	}
	state.objectBody, err = strictResourceSharingEnforcementObjectBody(ctx, t, fixture.object, "19l.2 owner object read-back")
	if err != nil {
		return state, err
	}
	for _, principal := range fixture.principals {
		home, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return state, err
		}
		state.homes[principal.name] = home
		if principal.notifications == "" {
			continue
		}
		notifications, err := strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return state, fmt.Errorf("%s notifications: %w", principal.name, err)
		}
		state.notifications[principal.name] = notifications
	}
	return state, nil
}

func strictResourceSharingEnforcementResourceEqual(a, b strictResourceSharingEnforcementResource) bool {
	return a.canonical == b.canonical && strictNotificationXMLEqual(a.acl, b.acl)
}

func strictResourceSharingEnforcementCompareState(t *harness.T, before, after strictResourceSharingEnforcementState) error {
	if !strictResourceSharingEnforcementResourceEqual(before.ownerCollection, after.ownerCollection) {
		t.Errorf("19l.2 denied sharing changed the owner collection sharing state or ordered ACL")
		return fmt.Errorf("owner collection state changed")
	}
	if !strictResourceSharingEnforcementResourceEqual(before.ownerObject, after.ownerObject) {
		t.Errorf("19l.2 denied sharing changed the owner object sharing state or ACL")
		return fmt.Errorf("owner object state changed")
	}
	if before.actor != nil && after.actor != nil && !strictResourceSharingEnforcementResourceEqual(*before.actor, *after.actor) {
		t.Errorf("19l.2 denied sharing changed the second-user effective privileges or target ACL")
		return fmt.Errorf("second-user state changed")
	}
	beforeCanonical, err := strictPrivateEventsCanonical(before.objectBody)
	if err != nil {
		return err
	}
	afterCanonical, err := strictPrivateEventsCanonical(after.objectBody)
	if err != nil {
		t.Errorf("19l.2 post-denial object is invalid iCalendar: %v", err)
		return err
	}
	if beforeCanonical != afterCanonical {
		t.Errorf("19l.2 denied sharing changed the baseline object")
		return fmt.Errorf("baseline object changed")
	}
	for name, home := range before.homes {
		if !strictResourceSharingEnforcementHomesEqual(home, after.homes[name]) {
			t.Errorf("19l.2 denied sharing changed %s calendar-home membership or sharing properties", name)
			return fmt.Errorf("%s home changed", name)
		}
	}
	for name, notifications := range before.notifications {
		if !strictSharingSchedulingNotificationsEqual(notifications, after.notifications[name]) {
			t.Errorf("19l.2 denied sharing changed %s notifications", name)
			return fmt.Errorf("%s notifications changed", name)
		}
	}
	return nil
}

func strictResourceSharingEnforcementDenial(t *harness.T, cl *client.Client, response *client.Response, target string) error {
	label := "19l.2 sharing POST without DAV:share"
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusNotFound {
		t.Notef("19l.2 server hid the protected resource with 404; the draft assigns no universal denial status")
		return nil
	}
	if response.Status != http.StatusForbidden {
		t.Errorf("%s returned HTTP %d, want 403 with DAV:need-privileges or existence-hiding 404", label, response.Status)
		return fmt.Errorf("sharing denial status differs")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed error XML: %v", label, err)
		return err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s 403 body root is not DAV:error", label)
		return fmt.Errorf("sharing denial root differs")
	}
	need := strictXMLFirst(root, davNamespace, "need-privileges")
	if need == nil {
		t.Errorf("%s 403 DAV:error omitted direct DAV:need-privileges", label)
		return fmt.Errorf("sharing denial precondition is missing")
	}
	for _, resource := range strictXMLChildren(need, davNamespace, "resource") {
		hrefs := strictXMLChildren(resource, davNamespace, "href")
		privilege := strictXMLFirst(resource, davNamespace, "privilege")
		if len(hrefs) != 1 || privilege == nil {
			continue
		}
		resolved, err := strictSharingResolvePath(cl, target, strictXMLText(hrefs[0]))
		if err != nil {
			continue
		}
		if strictHrefPath(resolved) == strictHrefPath(target) && strictXMLFirst(privilege, davNamespace, "share") != nil {
			t.Notef("19l.2 denial identifies the target resource and lacking DAV:share privilege")
			return nil
		}
	}
	t.Errorf("%s need-privileges does not identify %s and DAV:share", label, target)
	return fmt.Errorf("sharing denial target or privilege differs")
}

func strictResourceSharingEnforcementBody(fixture *strictResourceSharingEnforcementFixture, sharee string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:share-resource xmlns:D="DAV:">` +
		`<D:sharee><D:href>` + xmlEsc(sharee) + `</D:href>` +
		`<D:prop><D:displayname>` + xmlEsc(fixture.token) + `</D:displayname></D:prop>` +
		`<D:comment>` + xmlEsc(fixture.token) + `</D:comment>` +
		`<D:share-access><D:read-write/></D:share-access>` +
		`</D:sharee></D:share-resource>`)
}

func strictResourceSharingEnforcementCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingEnforcementFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, principal := range fixture.principals {
		if principal.originalHome == nil {
			continue
		}
		current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		record(err)
		if err != nil {
			continue
		}
		for path, value := range current {
			if _, exists := principal.originalHome[path]; exists {
				continue
			}
			if path == fixture.calendar || path == fixture.object || path == fixture.control {
				continue
			}
			if !strings.Contains(value.canonical, fixture.token) && !strings.Contains(value.canonical, fixture.calendar) {
				continue
			}
			record(strictSharingDeleteVerified(ctx, principal.cl, path, label+" generated home member "+path))
		}
	}
	for _, principal := range fixture.principals {
		if principal.notifications == "" {
			continue
		}
		baseline := map[string]bool{}
		for href := range principal.notificationBaseline {
			baseline[href] = true
		}
		record(strictSharingCleanupNotifications(ctx, principal.cl, principal.notifications, baseline, map[string]bool{}, fixture.token, label+" "+principal.name))
	}
	if fixture.control != "" && !fixture.controlAbsent {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.control, label+" write-control object "+fixture.control))
		if first == nil {
			fixture.controlAbsent = true
		}
	}
	if fixture.object != "" {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.object, label+" baseline object "+fixture.object))
		if first == nil {
			fixture.object = ""
		}
	}
	if fixture.calendar != "" {
		record(strictSharingDeleteVerified(ctx, t.Client, fixture.calendar, label+" calendar "+fixture.calendar))
		if first == nil {
			fixture.calendar = ""
		}
	}
	for _, principal := range fixture.principals {
		if principal.originalHome != nil {
			current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
			record(err)
			if err == nil && !strictResourceSharingEnforcementHomesEqual(current, principal.originalHome) {
				t.Notef("%s %s calendar home differs from its original baseline", label, principal.name)
				record(fmt.Errorf("%s %s home baseline differs", label, principal.name))
			}
		}
		if principal.notifications != "" && principal.notificationBaseline != nil {
			current, err := strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
			record(err)
			if err == nil && !strictSharingSchedulingNotificationsEqual(current, principal.notificationBaseline) {
				t.Notef("%s %s notifications differ from their original baseline", label, principal.name)
				record(fmt.Errorf("%s %s notification baseline differs", label, principal.name))
			}
		}
	}
	return first
}

func strictResourceSharingEnforcementRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil || t.Client3 == nil {
		return sharingUnsupported("second or third user is unavailable")
	}
	fixture := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace}
	fixture.principals = []*strictResourceSharingEnforcementPrincipal{
		{name: "owner", cl: t.Client},
		{name: "second", cl: t.Client2},
		{name: "third", cl: t.Client3},
	}
	for _, principal := range fixture.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingEnforcementSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingEnforcementSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingEnforcementNotificationPath(ctx, t, principal); err != nil {
			return err
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingEnforcementSetupError(t, err)
		}
	}
	for i, principal := range fixture.principals {
		for j := 0; j < i; j++ {
			other := fixture.principals[j]
			if strictHrefPath(principal.principal) == strictHrefPath(other.principal) || strictHrefPath(principal.home) == strictHrefPath(other.home) {
				return sharingUnsupported("owner, second, and third principals and homes must be distinct")
			}
		}
	}
	if strictHrefPath(fixture.principals[0].principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(fixture.principals[0].home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.2 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingEnforcementCleanup(cleanupCtx, t, fixture, "19l.2 deferred cleanup"); err != nil {
			t.Notef("19l.2 deferred cleanup: %v", err)
		}
	}()
	owner := fixture.principals[0]
	fixture.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-enforcement")
	if err := strictNotificationAbsent(ctx, t.Client, fixture.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(fixture.calendar, "/"), "strict-resource-sharing-enforcement", "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, fixture.calendar, "19l.2 collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.calendar, "19l.2 initial owner collection", true)
	if err != nil {
		return strictResourceSharingEnforcementSetupError(t, err)
	}
	if err := strictResourceSharingEnforcementValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	fixture.object = fixture.calendar + "/baseline.ics"
	fixture.control = fixture.calendar + "/write-control.ics"
	for _, path := range []string{fixture.object, fixture.control} {
		if err := strictNotificationAbsent(ctx, t.Client, path); err != nil {
			return err
		}
	}
	objectBody := icalEvent(t.Fixtures.Path("resource-sharing-enforcement")+"@caldavtest.local", "20260303T090000Z", "20260303T100000Z", "Resource sharing enforcement")
	t.Fixtures.Track(strings.TrimPrefix(fixture.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(fixture.object, "/"), objectBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.2 baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.2 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.2 baseline PUT returned HTTP %d, want 201", created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, fixture.object, "19l.2 baseline read-back", objectBody, false); err != nil {
		return err
	}
	initialObject, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, fixture.object, "19l.2 initial owner object", false)
	if err != nil {
		return strictResourceSharingEnforcementSetupError(t, err)
	}
	if err := strictResourceSharingInitialAccess(t, "19l.2 owner object", initialObject.shareAccess, initialObject.accessFound); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementEmptyInvite(t, "19l.2 owner object", initialObject.invite, initialObject.inviteFound); err != nil {
		return err
	}
	grant := `<D:ace><D:principal><D:href>` + xmlEsc(fixture.principals[1].principal) + `</D:href></D:principal><D:grant>` +
		`<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege>` +
		`<D:privilege><D:read-acl/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>` +
		`</D:grant></D:ace>`
	aclBody, expectedACL, err := strictPrivateEventsAppendGrant(initial.acl, grant)
	if err != nil {
		t.Errorf("19l.2 could not construct the second-user read/write grant: %v", err)
		return err
	}
	aclResponse, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(fixture.calendar, "/"), aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.2 second-user read/write ACL grant", aclResponse)
	switch aclResponse.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return fmt.Errorf("19l.2 read/write ACL fixture returned HTTP %d: %w", aclResponse.Status, fixtures.ErrUnsupported)
	}
	if aclResponse.Status != http.StatusOK && aclResponse.Status != http.StatusNoContent {
		t.Errorf("19l.2 read/write ACL grant returned HTTP %d, want 200 or 204", aclResponse.Status)
		return fmt.Errorf("ACL grant status differs")
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.calendar, "19l.2 ACL grant read-back", expectedACL); err != nil {
		return err
	}
	actor, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client2, fixture.calendar, "19l.2 second-user precondition", true)
	if err != nil {
		return strictResourceSharingEnforcementSetupError(t, err)
	}
	if err := strictResourceSharingEnforcementValidateActor(t, actor); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client2, fixture.object, "19l.2 second-user read control", objectBody, true); err != nil {
		return err
	}
	controlBody := icalEvent(t.Fixtures.Path("resource-sharing-write-control")+"@caldavtest.local", "20260303T110000Z", "20260303T120000Z", "Resource sharing write control")
	t.Fixtures.Track(strings.TrimPrefix(fixture.control, "/"))
	controlCreated, err := t.Client2.Do(ctx, client.Request{Method: http.MethodPut, Path: fixture.control, Body: controlBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.2 second-user write control", controlCreated)
	switch controlCreated.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return sharingUnsupported(fmt.Sprintf("19l.2 second-user write control returned HTTP %d", controlCreated.Status))
	}
	if controlCreated.Status != http.StatusCreated {
		t.Errorf("19l.2 second-user write control returned HTTP %d, want 201", controlCreated.Status)
		return fmt.Errorf("write control status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, fixture.control, "19l.2 write-control owner read-back", controlBody, false); err != nil {
		return err
	}
	if err := strictSharingDeleteVerified(ctx, t.Client2, fixture.control, "19l.2 write-control cleanup"); err != nil {
		return err
	}
	fixture.controlAbsent = true
	if err := strictNotificationAbsent(ctx, t.Client, fixture.control); err != nil {
		return err
	}
	before, err := strictResourceSharingEnforcementCaptureState(ctx, t, fixture, true)
	if err != nil {
		return strictResourceSharingEnforcementSetupError(t, err)
	}
	for _, principal := range fixture.principals {
		principal.notificationBaseline = before.notifications[principal.name]
	}
	response, err := t.Client2.Do(ctx, client.Request{
		Method:     http.MethodPost,
		Path:       fixture.calendar,
		Body:       strictResourceSharingEnforcementBody(fixture, fixture.principals[2].principal),
		Headers:    map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"},
		NoRedirect: true,
	})
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementDenial(t, t.Client2, response, fixture.calendar); err != nil {
		return err
	}
	after, err := strictResourceSharingEnforcementCaptureState(ctx, t, fixture, false)
	if err != nil {
		t.Errorf("19l.2 post-denial state capture failed: %v", err)
		return err
	}
	if err := strictResourceSharingEnforcementCompareState(t, before, after); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementCleanup(ctx, t, fixture, "19l.2 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	observed := len(before.notifications)
	if observed == 0 {
		t.Notef("19l.2 completed targeted DAV:share enforcement and non-mutation checks; notification comparison is reduced because the draft defines no discovery property and no collection was advertised")
	} else {
		t.Notef("19l.2 completed targeted DAV:share enforcement and non-mutation checks across %d discovered notification collections with baseline-preserving cleanup", observed)
	}
	return nil
}
