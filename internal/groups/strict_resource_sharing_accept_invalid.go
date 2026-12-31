package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingAcceptInvalidProfile struct {
	name        string
	bodyKind    string
	contentType string
	targetKind  string
	mode        string
}

type strictResourceSharingAcceptInvalidMount struct {
	principal *strictResourceSharingEnforcementPrincipal
	path      string
}

type strictResourceSharingAcceptInvalidFixture struct {
	accept           *strictResourceSharingAcceptFixture
	profile          strictResourceSharingAcceptInvalidProfile
	addition         strictResourceSharingMutationSharee
	ownerHomeBefore  map[string]strictResourceSharingEnforcementHomeValue
	secondHomeBefore map[string]strictResourceSharingEnforcementHomeValue
	secondBefore     map[string]strictResourceSharingInviteValue
	mounts           []strictResourceSharingAcceptInvalidMount
	cleaned          bool
}

var strictResourceSharingAcceptInvalidProfiles = []strictResourceSharingAcceptInvalidProfile{
	{name: "invalid-control", bodyKind: "valid", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "success"},
	{name: "invalid-missing-create-in", bodyKind: "missing-create-in", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "reject"},
	{name: "invalid-empty-create-in", bodyKind: "empty-create-in", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "reject"},
	{name: "invalid-empty-href", bodyKind: "empty-href", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "reject"},
	{name: "invalid-multiple-href", bodyKind: "multiple-href", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "reject"},
	{name: "invalid-malformed-href", bodyKind: "malformed-href", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "home", mode: "reject"},
	{name: "invalid-missing-target", bodyKind: "valid", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "missing", mode: "reject"},
	{name: "invalid-non-collection-target", bodyKind: "valid", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "noncollection", mode: "reject"},
	{name: "invalid-read-only-target", bodyKind: "valid", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "readonly", mode: "reject"},
	{name: "invalid-cross-origin-target", bodyKind: "valid", contentType: "application/davsharing+xml; charset=utf-8", targetKind: "crossorigin", mode: "reject"},
	{name: "invalid-wrong-media", bodyKind: "valid", contentType: "application/xml; charset=utf-8", targetKind: "home", mode: "media"},
	{name: "invalid-missing-media", bodyKind: "valid", contentType: "", targetKind: "home", mode: "media"},
}

func strictResourceSharingAcceptInvalidSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.6a invalid accept setup: %v", err)
	return err
}

func strictResourceSharingAcceptInvalidNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal, required bool) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		if required {
			return sharingUnsupported(principal.name + " notification collection is not discoverable; the resource-sharing draft defines no normative discovery property")
		}
		t.Notef("19l.6a %s notification collection is not advertised; owner reply observation and cleanup are reduced", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.6a %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingAcceptInvalidValidateOwner(t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.6a " + fixture.profile.name + " owner collection"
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

func strictResourceSharingAcceptInvalidTarget(fixture *strictResourceSharingAcceptInvalidFixture) string {
	base := fixture.accept.base
	second := base.principals[1]
	switch fixture.profile.targetKind {
	case "missing":
		return strings.TrimSuffix(second.home, "/") + "/strict-resource-sharing-accept-missing-" + fixture.profile.name
	case "noncollection":
		return base.object
	case "readonly":
		return base.calendar
	case "crossorigin":
		return "http://example.test" + second.home
	default:
		return second.home
	}
}

func strictResourceSharingAcceptInvalidBody(fixture *strictResourceSharingAcceptInvalidFixture) []byte {
	target := strictResourceSharingAcceptInvalidTarget(fixture)
	createIn := ""
	switch fixture.profile.bodyKind {
	case "missing-create-in":
	case "empty-create-in":
		createIn = `<D:create-in/>`
	case "empty-href":
		createIn = `<D:create-in><D:href/></D:create-in>`
	case "multiple-href":
		createIn = `<D:create-in><D:href>` + xmlEsc(target) + `</D:href><D:href>` + xmlEsc(fixture.accept.base.principals[1].home) + `</D:href></D:create-in>`
	case "malformed-href":
		createIn = `<D:create-in><D:href>http://[::1</D:href></D:create-in>`
	default:
		createIn = `<D:create-in><D:href>` + xmlEsc(target) + `</D:href></D:create-in>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:invite-reply xmlns:D="DAV:"><D:invite-accepted/>` + createIn + `</D:invite-reply>`)
}

func strictResourceSharingAcceptInvalidProbeTarget(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, target string) (bool, error) {
	kind := fixture.profile.targetKind
	if kind != "missing" && kind != "noncollection" && kind != "readonly" {
		return true, nil
	}
	label := "19l.6a " + fixture.profile.name + " create-in target"
	second := fixture.accept.base.principals[1]
	response, err := second.cl.Do(ctx, client.Request{Method: "PROPFIND", Path: target, Body: dav.PropfindBody(false, "<D:resourcetype/>", "<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" PROPFIND", response)
	if kind == "missing" {
		if response.Status == http.StatusMultiStatus {
			root, err := strictParseXML(response.Body)
			if err != nil {
				return false, err
			}
			node := strictXMLResponse(root, target)
			property := strictXMLProperty(node, davNamespace, "resourcetype", 200)
			if property == nil {
				t.Notef("19l.6a %s existing target omits resourcetype; missing-target precondition is unconfirmable", fixture.profile.name)
				return false, nil
			}
			if strictXMLFirst(property, davNamespace, "collection") != nil {
				t.Notef("19l.6a %s target unexpectedly exists as a collection; missing-target rejection is not applicable", fixture.profile.name)
				return false, nil
			}
		}
		return true, nil
	}
	if response.Status != http.StatusMultiStatus {
		if kind == "readonly" {
			t.Notef("19l.6a %s read-only target is not readable with HTTP %d; reply rejection will be recorded", fixture.profile.name, response.Status)
			return true, nil
		}
		return false, fmt.Errorf("%s returned HTTP %d, want 207 for the baseline object", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return false, err
	}
	node := strictXMLResponse(root, target)
	if node == nil {
		return false, fmt.Errorf("%s omitted the target response", label)
	}
	resourceType := strictXMLProperty(node, davNamespace, "resourcetype", 200)
	if resourceType == nil {
		t.Notef("19l.6a %s target omits resourcetype; creation precondition is unconfirmable", fixture.profile.name)
		return false, nil
	}
	collection := strictXMLFirst(resourceType, davNamespace, "collection") != nil
	if kind == "noncollection" {
		if collection {
			return false, fmt.Errorf("%s fixture target is a collection, want a non-collection object", label)
		}
		return true, nil
	}
	if !collection {
		t.Notef("19l.6a %s read-only target is not a collection; read-only precondition is not applicable", fixture.profile.name)
		return false, nil
	}
	property := strictXMLProperty(node, davNamespace, "current-user-privilege-set", 200)
	if property == nil {
		t.Notef("19l.6a %s target omits current-user-privilege-set; read-only precondition is unconfirmable", fixture.profile.name)
		return false, nil
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, property)
	if err != nil {
		return false, err
	}
	write := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write"}] != 0 || current[strictResourceSharingPrivilegeName{space: davNamespace, local: "all"}] != 0
	if !write {
		bind := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "bind"}] != 0
		unbind := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "unbind"}] != 0
		content := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write-content"}] != 0
		properties := current[strictResourceSharingPrivilegeName{space: davNamespace, local: "write-properties"}] != 0
		write = bind && unbind && content && properties
	}
	if write {
		t.Notef("19l.6a %s target grants write access; read-only rejection is not applicable", fixture.profile.name)
		return false, nil
	}
	t.Notef("19l.6a %s target is a readable collection without DAV:write", fixture.profile.name)
	return true, nil
}

func strictResourceSharingAcceptInvalidCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, label string) error {
	var first error
	sort.Slice(fixture.mounts, func(i, j int) bool { return fixture.mounts[i].path < fixture.mounts[j].path })
	remaining := fixture.mounts[:0]
	for _, mount := range fixture.mounts {
		if err := strictSharingDeleteVerified(ctx, mount.principal.cl, mount.path, label+" unexpected or control mount "+mount.path); err != nil {
			if first == nil {
				first = err
			}
			remaining = append(remaining, mount)
		}
	}
	fixture.mounts = remaining
	fixture.accept.mount = ""
	if err := strictResourceSharingAcceptCleanup(ctx, t, fixture.accept, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingAcceptInvalidFinish(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, label string) error {
	err := strictResourceSharingAcceptInvalidCleanup(ctx, t, fixture, label)
	fixture.cleaned = true
	fixture.accept.cleaned = true
	fixture.accept.base.cleaned = true
	return err
}

func strictResourceSharingAcceptInvalidLocation(t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, response *client.Response) (string, string, error) {
	label := "19l.6a " + fixture.profile.name + " accept Location"
	values := response.Headers.Values("Location")
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
		t.Errorf("%s contains %d values, want exactly one nonempty full URL", label, len(values))
		return "", "", fmt.Errorf("Location cardinality differs")
	}
	value := strings.TrimSpace(values[0])
	parsed, err := url.Parse(value)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		t.Errorf("%s = %q, want an absolute HTTP(S) URL", label, value)
		return "", "", fmt.Errorf("Location is not a full URL")
	}
	resolved, ok := sharingMountHref(t, label, fixture.accept.base.principals[1].home, value)
	if !ok {
		return "", "", fmt.Errorf("Location mount href is invalid")
	}
	return value, strictHrefPath(resolved), nil
}

func strictResourceSharingAcceptInvalidCanonicalInviteStatus(value string) string {
	return strings.NewReplacer(
		`"invite-noresponse"`, `"invite-status"`,
		`"invite-accepted"`, `"invite-status"`,
		`"invite-declined"`, `"invite-status"`,
		`"invite-noreply"`, `"invite-status"`,
	).Replace(value)
}

func strictResourceSharingAcceptInvalidHomeDelta(t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, principal *strictResourceSharingEnforcementPrincipal, before, after map[string]strictResourceSharingEnforcementHomeValue, invitePath string) ([]string, error) {
	label := "19l.6a " + fixture.profile.name + " " + principal.name + " home"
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
		if path == invitePath {
			oldCanonical = strictResourceSharingAcceptInvalidCanonicalInviteStatus(oldCanonical)
			currentCanonical = strictResourceSharingAcceptInvalidCanonicalInviteStatus(currentCanonical)
		}
		if oldCanonical != currentCanonical || !strictNotificationXMLEqual(old.acl, current.acl) {
			return added, fmt.Errorf("%s changed preexisting member %s", label, path)
		}
	}
	return added, nil
}

func strictResourceSharingAcceptInvalidNotifications(t *harness.T, label string, before, after map[string]strictResourceSharingInviteValue, owned map[string]bool, allowNew bool, removableHref string) error {
	var first error
	for href, old := range before {
		current, exists := after[href]
		if !exists {
			if href == removableHref {
				t.Notef("%s server removed the initial invite after a successful reply", label)
				continue
			}
			if first == nil {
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

func strictResourceSharingAcceptInvalidMountProperties(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, location string) error {
	label := "19l.6a " + fixture.profile.name + " control mount"
	response, err := strictResourceSharingAcceptPropfind(ctx, t, fixture.accept.base.principals[1].cl, location, label, "<D:resourcetype/>")
	if err != nil {
		return err
	}
	resourceType, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", label+" resourcetype", true)
	if err != nil {
		return err
	}
	if strictXMLFirst(resourceType, davNamespace, "collection") == nil || strictXMLFirst(resourceType, caldavNamespace, "calendar") == nil {
		return fmt.Errorf("%s is not a CALDAV calendar collection", label)
	}
	return strictResourceSharingAcceptReadObject(ctx, t, fixture.accept, location, label+" baseline object")
}

func strictResourceSharingAcceptInvalidReply(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptInvalidFixture, response *client.Response) error {
	profile := fixture.profile
	base := fixture.accept.base
	owner := base.principals[0]
	second := base.principals[1]
	label := "19l.6a " + profile.name
	success := response.Status >= 200 && response.Status < 300 && profile.mode != "reject"
	var first error
	fail := func(format string, args ...any) {
		err := fmt.Errorf(format, args...)
		t.Errorf("%v", err)
		if first == nil {
			first = err
		}
	}
	if profile.mode == "reject" && response.Status >= 200 && response.Status < 300 {
		fail("%s invalid accept returned HTTP %d, want non-2xx", label, response.Status)
	}
	if profile.mode == "success" && (response.Status < 200 || response.Status >= 300) {
		fail("%s valid control returned HTTP %d, want successful creation", label, response.Status)
	}
	if profile.mode == "media" {
		if success {
			t.Notef("%s SHOULD: server accepted missing/wrong reply media with HTTP %d; rejection is SHOULD rather than MUST", label, response.Status)
		} else {
			t.Notef("%s missing/wrong reply media was rejected with HTTP %d", label, response.Status)
		}
	}
	if success && response.Status != http.StatusCreated {
		t.Notef("%s SHOULD: successful accept returned HTTP %d instead of 201", label, response.Status)
	}
	location := ""
	locationPath := ""
	var locationErr error
	if success {
		location, locationPath, locationErr = strictResourceSharingAcceptInvalidLocation(t, fixture, response)
		if locationErr != nil && first == nil {
			first = locationErr
		}
	} else {
		t.Notef("%s rejected reply returned HTTP %d with %d Location values; no Location target is followed", label, response.Status, len(response.Headers.Values("Location")))
	}
	ownerAfter, err := strictResourceSharingEnforcementHomeSnapshot(ctx, owner.cl, owner.home)
	if err != nil {
		return err
	}
	secondAfter, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	ownerAdded, err := strictResourceSharingAcceptInvalidHomeDelta(t, fixture, owner, fixture.ownerHomeBefore, ownerAfter, strictHrefPath(base.calendar))
	if err != nil {
		fail("%v", err)
	}
	secondAdded, err := strictResourceSharingAcceptInvalidHomeDelta(t, fixture, second, fixture.secondHomeBefore, secondAfter, "")
	if err != nil {
		fail("%v", err)
	}
	if success {
		if len(ownerAdded) != 0 {
			fail("%s successful accept created %d unexpected owner-home mounts", label, len(ownerAdded))
		}
		if len(secondAdded) != 1 {
			fail("%s successful accept created %d sharee-home mounts, want one", label, len(secondAdded))
		} else if locationErr == nil && strictHrefPath(secondAdded[0]) != locationPath {
			fail("%s Location identifies %s but the new mount is %s", label, locationPath, secondAdded[0])
		}
	} else {
		if len(ownerAdded) != 0 || len(secondAdded) != 0 {
			fail("%s rejected invalid reply created owner/sharee mounts %v/%v", label, ownerAdded, secondAdded)
		}
	}
	var current strictResourceSharingMutationSharee
	for attempt := 0; attempt < 3; attempt++ {
		current, err = strictResourceSharingInviteReadSharee(ctx, t, fixture.accept.invite, label+" owner invite read-back")
		if err != nil {
			return err
		}
		if !success || current.status == "invite-accepted" && current.access == "read" || attempt == 2 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if success {
		if current.status != "invite-accepted" || current.access != "read" {
			fail("%s successful accept owner status/access = %s/%s, want invite-accepted/read", label, current.status, current.access)
		}
	} else if current.status != fixture.addition.status || current.access != fixture.addition.access {
		fail("%s rejected invalid reply changed owner status/access from %s/%s to %s/%s", label, fixture.addition.status, fixture.addition.access, current.status, current.access)
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, label+" owner object preservation", fixture.accept.baselineBody, false); err != nil && first == nil {
		first = err
	}
	ownerNotifications := map[string]strictResourceSharingInviteValue{}
	if owner.notifications != "" {
		ownerNotifications, err = strictResourceSharingInviteCapture(ctx, owner.cl, owner.notifications)
		if err != nil {
			return err
		}
	}
	secondNotifications, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return err
	}
	if owner.notifications != "" {
		if err := strictResourceSharingAcceptInvalidNotifications(t, label+" owner notifications", fixture.accept.ownerBefore, ownerNotifications, fixture.accept.ownerOwned, success, ""); err != nil {
			fail("%v", err)
		}
	}
	removableHref := ""
	if success {
		removableHref = fixture.accept.initialInviteHref
	}
	if err := strictResourceSharingAcceptInvalidNotifications(t, label+" sharee notifications", fixture.secondBefore, secondNotifications, fixture.accept.invite.owned, false, removableHref); err != nil {
		fail("%v", err)
	}
	if success && locationErr == nil && len(secondAdded) == 1 && strictHrefPath(secondAdded[0]) == locationPath {
		if err := strictResourceSharingAcceptInvalidMountProperties(ctx, t, fixture, location); err != nil {
			fail("%v", err)
		}
	}
	t.Notef("%s completed actual HTTP %d success=%t owner-home-additions=%d sharee-home-additions=%d", label, response.Status, success, len(ownerAdded), len(secondAdded))
	return first
}

func strictResourceSharingAcceptInvalidRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAcceptInvalidProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	accept := &strictResourceSharingAcceptFixture{base: base, invite: invite, profile: strictResourceSharingAcceptProfile{name: profile.name}, ownerOwned: map[string]bool{}}
	fixture := &strictResourceSharingAcceptInvalidFixture{accept: accept, profile: profile}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingAcceptInvalidCleanup(cleanupCtx, t, fixture, "19l.6a "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.6a %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingAcceptInvalidSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingAcceptInvalidSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingAcceptInvalidNotificationPath(ctx, t, principal, principal.name == "second"); err != nil {
			return strictResourceSharingAcceptInvalidSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingAcceptInvalidSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.6a discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-accept-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-accept-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.6a "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.6a "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingAcceptInvalidSetupError(t, err)
	}
	if err := strictResourceSharingAcceptInvalidValidateOwner(t, fixture, initial); err != nil {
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
	strictNoteStatus(t, "19l.6a "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.6a baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.6a %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.6a "+profile.name+" baseline read-back", accept.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.6a %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	before, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return fmt.Errorf("19l.6a %s invitation before capture: %w", profile.name, err)
	}
	shareBody := strictResourceSharingInviteBody(invite, "addition", "read")
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), shareBody, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.6a "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.6a "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		after, captureErr := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if captureErr == nil {
			strictResourceSharingInviteTrackNew(invite, before, after)
		}
		t.Notef("19l.6a %s server applied instant sharing; accept reply is not applicable", profile.name)
		return sharingUnsupported("server uses instant sharing rather than the invitation process")
	}
	if addition.status != "invite-noresponse" || addition.access != "read" {
		t.Errorf("19l.6a %s initial invite status/access = %s/%s, want invite-noresponse/read", profile.name, addition.status, addition.access)
		return fmt.Errorf("initial invitation state differs")
	}
	fixture.addition = addition
	after, err := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, before)
	if err != nil {
		return fmt.Errorf("19l.6a %s invitation capture: %w", profile.name, err)
	}
	href, value, err := strictResourceSharingInviteDelta(invite, before, after, "19l.6a "+profile.name+" invitation")
	if err != nil {
		t.Errorf("%v", err)
		return err
	}
	document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", "read", true)
	if err != nil {
		t.Errorf("19l.6a %s invitation %s: %v", profile.name, href, err)
		return err
	}
	accept.initialInviteHref = href
	accept.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
	if err != nil {
		var unsafe *strictResourceSharingAcceptUnsafeURL
		if errors.As(err, &unsafe) {
			t.Notef("19l.6a %s %v; the target is not followed", profile.name, err)
			return sharingUnsupported("reply-url is outside the authenticated origin")
		}
		t.Errorf("19l.6a %s reply-url: %v", profile.name, err)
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
		t.Notef("19l.6a %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
		return sharingUnsupported("a sharee home member already exists before accept")
	}
	if owner.notifications != "" {
		accept.ownerBefore, err = strictResourceSharingInviteCapture(ctx, owner.cl, owner.notifications)
		if err != nil {
			return fmt.Errorf("19l.6a %s owner before capture: %w", profile.name, err)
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
	target := strictResourceSharingAcceptInvalidTarget(fixture)
	proceed, err := strictResourceSharingAcceptInvalidProbeTarget(ctx, t, fixture, target)
	if err != nil {
		return err
	}
	if !proceed {
		t.Notef("19l.6a %s target precondition is absent; invalid reply is not sent", profile.name)
		return strictResourceSharingAcceptInvalidFinish(ctx, t, fixture, "19l.6a "+profile.name+" reduced-profile cleanup")
	}
	headers := map[string]string{}
	if profile.contentType != "" {
		headers["Content-Type"] = profile.contentType
	}
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPost, Path: accept.replyTarget, Body: strictResourceSharingAcceptInvalidBody(fixture), Headers: headers, NoRedirect: true, SuppressContentType: profile.contentType == ""})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.6a "+profile.name+" accept POST", response)
	if err := strictResourceSharingAcceptInvalidReply(ctx, t, fixture, response); err != nil {
		return err
	}
	return strictResourceSharingAcceptInvalidFinish(ctx, t, fixture, "19l.6a "+profile.name+" explicit cleanup")
}

func strictResourceSharingAcceptInvalidRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.6a accepted replies MUST contain one create-in href; usual creation preconditions apply at that target")
	t.Notef("19l.6a missing/wrong media rejection is SHOULD; actual statuses and any accepted-media success state are recorded")
	t.Notef("19l.6a rejected invalid replies must not create mounts or change owner invite state, objects, or notifications")
	for _, profile := range strictResourceSharingAcceptInvalidProfiles {
		if err := strictResourceSharingAcceptInvalidRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
