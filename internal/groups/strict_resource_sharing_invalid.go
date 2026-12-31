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

type strictResourceSharingInvalidProfile struct {
	name        string
	contentType string
	bodyKind    string
	mode        string
	access      string
}

type strictResourceSharingInvalidMount struct {
	principal *strictResourceSharingEnforcementPrincipal
	path      string
}

type strictResourceSharingInvalidFixture struct {
	base         *strictResourceSharingEnforcementFixture
	profile      strictResourceSharingInvalidProfile
	baselineBody []byte
	initialACL   *strictXMLNode
	directBefore map[string]int
	mounts       []strictResourceSharingInvalidMount
	applied      bool
	cleaned      bool
}

type strictResourceSharingInvalidInviteEntry struct {
	href   string
	status string
	access string
}

var strictResourceSharingInvalidProfiles = []strictResourceSharingInvalidProfile{
	{name: "missing-media", contentType: "", bodyKind: "valid", mode: "valid", access: "read"},
	{name: "wrong-media", contentType: "application/xml; charset=utf-8", bodyKind: "valid", mode: "valid", access: "read-write"},
	{name: "malformed-xml", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "malformed-xml", mode: "none"},
	{name: "wrong-root", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "wrong-root", mode: "invalid"},
	{name: "empty-share", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "empty-share", mode: "none"},
	{name: "missing-href", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "missing-href", mode: "none"},
	{name: "empty-href", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "empty-href", mode: "none"},
	{name: "missing-access", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "missing-access", mode: "invalid"},
	{name: "empty-access", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "empty-access", mode: "invalid"},
	{name: "multiple-access", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "multiple-access", mode: "invalid"},
	{name: "unknown-access", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "unknown-access", mode: "invalid"},
	{name: "mixed", contentType: "application/davsharing+xml; charset=utf-8", bodyKind: "mixed", mode: "mixed", access: "read-write"},
}

func strictResourceSharingInvalidRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && f.HasThirdUser && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingInvalidSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.4 invalid-request setup: %v", err)
	return err
}

func strictResourceSharingInvalidNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	response, err := strictSharingRequest(ctx, principal.cl, "PROPFIND", principal.principal, dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		t.Notef("19l.4 %s notification collection is not observable: notification-URL PROPFIND returned HTTP %d", principal.name, response.Status)
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Notef("19l.4 %s notification collection is not observable: malformed notification-URL response: %v", principal.name, err)
		return nil
	}
	property := strictXMLProperty(strictXMLResponse(root, principal.principal), calendarserverNS, "notification-URL", 200)
	if property == nil {
		t.Notef("19l.4 %s notification collection is not advertised; notification observation is reduced", principal.name)
		return nil
	}
	href, err := strictSharingSingleHref(property)
	if err != nil {
		t.Notef("19l.4 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, href)
	if err != nil {
		t.Notef("19l.4 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	principal.notifications = resolved
	return nil
}

func strictResourceSharingInvalidValidateOwner(t *harness.T, fixture *strictResourceSharingInvalidFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.4 " + fixture.profile.name + " owner collection"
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
	if err := strictResourceSharingEnforcementOwnerHref(t, label, state, fixture.base.principals[0].principal); err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return strictResourceSharingEnforcementEmptyInvite(t, label, state.invite, state.inviteFound)
}

func strictResourceSharingInvalidSharee(href, access, marker string, includeHref, includeAccess bool) string {
	var body strings.Builder
	body.WriteString(`<D:sharee>`)
	if includeHref {
		body.WriteString(`<D:href>` + xmlEsc(href) + `</D:href>`)
	}
	body.WriteString(`<D:prop><D:displayname>` + xmlEsc(marker) + `</D:displayname></D:prop><D:comment>` + xmlEsc(marker) + `</D:comment>`)
	if includeAccess {
		body.WriteString(`<D:share-access>` + access + `</D:share-access>`)
	}
	body.WriteString(`</D:sharee>`)
	return body.String()
}

func strictResourceSharingInvalidBody(fixture *strictResourceSharingInvalidFixture) []byte {
	profile := fixture.profile
	second := fixture.base.principals[1].principal
	third := fixture.base.principals[2].principal
	marker := fixture.base.token + "-" + profile.name
	access := profile.access
	if access == "" {
		access = "read"
	}
	validSecond := strictResourceSharingInvalidSharee(second, `<D:`+access+`/>`, marker+"-second", true, true)
	switch profile.bodyKind {
	case "malformed-xml":
		return []byte(`<D:share-resource xmlns:D="DAV:">`)
	case "valid":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:share-resource xmlns:D="DAV:">` + validSecond + `</D:share-resource>`)
	case "wrong-root":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:not-share-resource xmlns:D="DAV:">` + validSecond + `</D:not-share-resource>`)
	case "empty-share":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:share-resource xmlns:D="DAV:"/>`)
	case "missing-href":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee("", `<D:read/>`, marker, false, true) + `</D:share-resource>`)
	case "empty-href":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee("", `<D:read/>`, marker, true, true) + `</D:share-resource>`)
	case "missing-access":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee(second, "", marker, true, false) + `</D:share-resource>`)
	case "empty-access":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee(second, "", marker, true, true) + `</D:share-resource>`)
	case "multiple-access":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee(second, `<D:read/><D:read-write/>`, marker, true, true) + `</D:share-resource>`)
	case "unknown-access":
		return []byte(`<D:share-resource xmlns:D="DAV:">` + strictResourceSharingInvalidSharee(second, `<D:write/>`, marker, true, true) + `</D:share-resource>`)
	case "mixed":
		invalidThird := strictResourceSharingInvalidSharee(third, "", marker+"-third", true, false)
		return []byte(`<D:share-resource xmlns:D="DAV:">` + validSecond + invalidThird + `</D:share-resource>`)
	}
	return nil
}

func strictResourceSharingInvalidParseInvite(t *harness.T, label string, state strictResourceSharingMutationInviteValue) (map[string]strictResourceSharingInvalidInviteEntry, error) {
	entries := map[string]strictResourceSharingInvalidInviteEntry{}
	if !state.present {
		return entries, nil
	}
	invite := state.invite
	if invite == nil || invite.Name.Space != davNamespace || invite.Name.Local != "invite" {
		t.Errorf("%s has an invalid DAV:invite root", label)
		return nil, fmt.Errorf("invite root differs")
	}
	for _, candidate := range strictXMLChildren(invite, davNamespace, "sharee") {
		hrefs := strictXMLChildren(candidate, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			t.Errorf("%s sharee has %d hrefs, want one nonempty href", label, len(hrefs))
			return nil, fmt.Errorf("sharee href differs")
		}
		href := strings.TrimSpace(strictXMLText(hrefs[0]))
		path := strictHrefPath(href)
		if _, exists := entries[path]; exists {
			t.Errorf("%s contains duplicate sharee %s", label, href)
			return nil, fmt.Errorf("duplicate sharee")
		}
		status := ""
		for _, child := range candidate.Children {
			if child.Name.Space != davNamespace {
				continue
			}
			switch child.Name.Local {
			case "invite-noresponse", "invite-accepted", "invite-declined", "invite-invalid":
				if status != "" {
					t.Errorf("%s sharee %s has multiple invitation statuses", label, href)
					return nil, fmt.Errorf("multiple statuses")
				}
				status = child.Name.Local
			}
		}
		if status == "" {
			t.Errorf("%s sharee %s has no recognized invitation status", label, href)
			return nil, fmt.Errorf("status missing")
		}
		accessNodes := strictXMLChildren(candidate, davNamespace, "share-access")
		if len(accessNodes) != 1 || len(accessNodes[0].Children) != 1 {
			t.Errorf("%s sharee %s has an invalid DAV:share-access shape", label, href)
			return nil, fmt.Errorf("share-access shape differs")
		}
		access := accessNodes[0].Children[0]
		if access.Name.Space != davNamespace || access.Name.Local != "read" && access.Name.Local != "read-write" && access.Name.Local != "no-access" {
			t.Errorf("%s sharee %s has unrecognized access {%s}%s", label, href, access.Name.Space, access.Name.Local)
			return nil, fmt.Errorf("share-access differs")
		}
		entries[path] = strictResourceSharingInvalidInviteEntry{href: href, status: status, access: access.Name.Local}
	}
	return entries, nil
}

func strictResourceSharingInvalidReadInvite(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture) (map[string]strictResourceSharingInvalidInviteEntry, error) {
	label := "19l.4 " + fixture.profile.name + " invite read-back"
	state, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, label)
	if err != nil {
		return nil, err
	}
	return strictResourceSharingInvalidParseInvite(t, label, state)
}

func strictResourceSharingInvalidExpectInvites(t *harness.T, fixture *strictResourceSharingInvalidFixture, entries map[string]strictResourceSharingInvalidInviteEntry) error {
	second := strictHrefPath(fixture.base.principals[1].principal)
	third := strictHrefPath(fixture.base.principals[2].principal)
	for path, entry := range entries {
		switch fixture.profile.mode {
		case "none":
			t.Errorf("19l.4 %s created unexpected invite state for %s", fixture.profile.name, entry.href)
			return fmt.Errorf("unexpected invite state")
		case "valid":
			if path != second || entry.access != fixture.profile.access || entry.status != "invite-noresponse" && entry.status != "invite-accepted" && entry.status != "invite-invalid" {
				t.Errorf("19l.4 %s produced invalid valid-sharee state %+v", fixture.profile.name, entry)
				return fmt.Errorf("valid sharee state differs")
			}
			fixture.applied = entry.status != "invite-invalid"
		case "invalid":
			if path != second || entry.status != "invite-invalid" {
				t.Errorf("19l.4 %s gave invalid sharee %s status %s", fixture.profile.name, entry.href, entry.status)
				return fmt.Errorf("invalid sharee received invitation state")
			}
		case "mixed":
			switch path {
			case second:
				if entry.access != "read-write" || entry.status != "invite-noresponse" && entry.status != "invite-accepted" && entry.status != "invite-invalid" {
					t.Errorf("19l.4 mixed valid sharee has invalid state %+v", entry)
					return fmt.Errorf("mixed valid sharee state differs")
				}
				fixture.applied = entry.status != "invite-invalid"
			case third:
				if entry.status != "invite-invalid" {
					t.Errorf("19l.4 mixed invalid sharee %s has status %s", entry.href, entry.status)
					return fmt.Errorf("mixed invalid sharee received invitation state")
				}
			default:
				t.Errorf("19l.4 mixed request created unrelated invite state for %s", entry.href)
				return fmt.Errorf("unrelated invite state")
			}
		}
	}
	return nil
}

func strictResourceSharingInvalidHomeValueEqual(a, b strictResourceSharingEnforcementHomeValue) bool {
	return a.canonical == b.canonical && strictNotificationXMLEqual(a.acl, b.acl)
}

func strictResourceSharingInvalidHomes(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture) error {
	for index, principal := range fixture.base.principals[1:] {
		current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return err
		}
		for path, before := range principal.originalHome {
			after, exists := current[path]
			if !exists || !strictResourceSharingInvalidHomeValueEqual(before, after) {
				t.Errorf("19l.4 %s changed preexisting %s home member %s", fixture.profile.name, principal.name, path)
				return fmt.Errorf("preexisting home changed")
			}
		}
		for path := range current {
			if _, exists := principal.originalHome[path]; exists {
				continue
			}
			fixture.mounts = append(fixture.mounts, strictResourceSharingInvalidMount{principal: principal, path: path})
			validTarget := index == 0 && fixture.applied && (fixture.profile.mode == "valid" || fixture.profile.mode == "mixed")
			if !validTarget {
				t.Errorf("19l.4 %s created mount %s for invalid or unrelated sharee %s", fixture.profile.name, path, principal.name)
				return fmt.Errorf("invalid sharee mount")
			}
		}
	}
	return nil
}

func strictResourceSharingInvalidDirect(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture, principal *strictResourceSharingEnforcementPrincipal, label string) (int, error) {
	response, err := strictSharingRequest(ctx, principal.cl, "GET", fixture.base.object, nil, "")
	if err != nil {
		return 0, err
	}
	strictNoteStatus(t, label, response)
	return response.Status, nil
}

func strictResourceSharingInvalidDirectAfter(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture) error {
	for index, principal := range fixture.base.principals[1:] {
		before := fixture.directBefore[principal.name]
		after, err := strictResourceSharingInvalidDirect(ctx, t, fixture, principal, "19l.4 "+fixture.profile.name+" "+principal.name+" direct read-back")
		if err != nil {
			return err
		}
		beforeAccessible := before >= 200 && before < 300
		afterAccessible := after >= 200 && after < 300
		if beforeAccessible && !afterAccessible {
			t.Errorf("19l.4 %s removed preexisting direct access for %s", fixture.profile.name, principal.name)
			return fmt.Errorf("preexisting direct access removed")
		}
		validTarget := index == 0 && fixture.applied && (fixture.profile.mode == "valid" || fixture.profile.mode == "mixed")
		if !beforeAccessible && afterAccessible && !validTarget {
			t.Errorf("19l.4 %s gave invalid or unrelated sharee %s direct read access with HTTP %d", fixture.profile.name, principal.name, after)
			return fmt.Errorf("invalid direct access")
		}
		if beforeAccessible {
			t.Notef("19l.4 %s %s direct-access probe is inconclusive because access preexisted", fixture.profile.name, principal.name)
		}
	}
	return nil
}

func strictResourceSharingInvalidOwnerACL(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture) error {
	if fixture.applied && (fixture.profile.mode == "valid" || fixture.profile.mode == "mixed") {
		return nil
	}
	if !t.Feats.HasACL {
		t.Notef("19l.4 %s owner ACL comparison is reduced because DAV:acl is not advertised", fixture.profile.name)
		return nil
	}
	response, err := strictResourceSharingPropfind(ctx, t, t.Client, fixture.base.calendar, "19l.4 "+fixture.profile.name+" owner ACL", "<D:acl/>")
	if err != nil {
		return err
	}
	acl, _, err := strictResourceSharingProperty(t, response, davNamespace, "acl", "19l.4 "+fixture.profile.name+" owner ACL", true)
	if err != nil {
		return err
	}
	if !strictNotificationXMLEqual(fixture.initialACL, acl) {
		t.Errorf("19l.4 %s changed the owner ACL for an invalid-only request", fixture.profile.name)
		return fmt.Errorf("owner ACL changed")
	}
	return nil
}

func strictResourceSharingInvalidNotifications(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture) error {
	for _, principal := range fixture.base.principals {
		if principal.notifications == "" {
			continue
		}
		after, err := strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return err
		}
		for href, before := range principal.notificationBaseline {
			current, exists := after[href]
			if !exists || !strictNotificationXMLEqual(before.body, current.body) || !strictNotificationXMLEqual(before.property, current.property) {
				t.Errorf("19l.4 %s changed or removed unrelated %s notification %s", fixture.profile.name, principal.name, href)
				return fmt.Errorf("unrelated notification changed")
			}
		}
	}
	return nil
}

func strictResourceSharingInvalidCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingInvalidFixture, label string) error {
	var first error
	remaining := fixture.mounts[:0]
	for _, mount := range fixture.mounts {
		if err := strictSharingDeleteVerified(ctx, mount.principal.cl, mount.path, label+" mount "+mount.path); err != nil {
			if first == nil {
				first = err
			}
			remaining = append(remaining, mount)
		}
	}
	fixture.mounts = remaining
	if err := strictResourceSharingEnforcementCleanup(ctx, t, fixture.base, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingInvalidRunProfile(ctx context.Context, t *harness.T, principals []*strictResourceSharingEnforcementPrincipal, profile strictResourceSharingInvalidProfile, token string) error {
	base := &strictResourceSharingEnforcementFixture{token: token, controlAbsent: true, principals: principals}
	fixture := &strictResourceSharingInvalidFixture{base: base, profile: profile, directBefore: map[string]int{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingInvalidCleanup(cleanupCtx, t, fixture, "19l.4 "+profile.name+" deferred cleanup"); err != nil {
			t.Notef("19l.4 %s deferred cleanup: %v", profile.name, err)
		}
	}()
	owner := principals[0]
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-invalid-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-invalid-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.4 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.4 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingInvalidSetupError(t, err)
	}
	if err := strictResourceSharingInvalidValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	fixture.initialACL = initial.acl
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-invalid-"+profile.name)+"@caldavtest.local", "20260606T090000Z", "20260606T100000Z", "Resource sharing invalid "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.4 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.4 %s baseline PUT returned HTTP %d: %w", profile.name, created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.4 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.4 "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	initialObject, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.object, "19l.4 "+profile.name+" initial owner object", false)
	if err != nil {
		return strictResourceSharingInvalidSetupError(t, err)
	}
	if err := strictResourceSharingInitialAccess(t, "19l.4 "+profile.name+" owner object", initialObject.shareAccess, initialObject.accessFound); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementEmptyInvite(t, "19l.4 "+profile.name+" owner object", initialObject.invite, initialObject.inviteFound); err != nil {
		return err
	}
	for _, principal := range principals[1:] {
		fixture.directBefore[principal.name], err = strictResourceSharingInvalidDirect(ctx, t, fixture, principal, "19l.4 "+profile.name+" "+principal.name+" direct baseline")
		if err != nil {
			return err
		}
	}
	headers := map[string]string{}
	if profile.contentType != "" {
		headers["Content-Type"] = profile.contentType
	}
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodPost, Path: base.calendar, Body: strictResourceSharingInvalidBody(fixture), Headers: headers, NoRedirect: true, SuppressContentType: profile.contentType == ""})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.4 "+profile.name+" actual status", response)
	if profile.mode == "valid" && response.Status >= 200 && response.Status < 300 {
		t.Notef("SHOULD: 19l.4 %s accepted missing/wrong media type with HTTP %d; rejection is SHOULD rather than MUST", profile.name, response.Status)
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.4 "+profile.name+" owner baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	entries, err := strictResourceSharingInvalidReadInvite(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingInvalidExpectInvites(t, fixture, entries); err != nil {
		return err
	}
	if err := strictResourceSharingInvalidHomes(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingInvalidDirectAfter(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingInvalidOwnerACL(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingInvalidNotifications(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingInvalidCleanup(ctx, t, fixture, "19l.4 "+profile.name+" explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	base.cleaned = true
	t.Notef("19l.4 %s recorded HTTP %d and valid-second-applied=%v without assigning a malformed-sharee status or multi-sharee atomicity rule", profile.name, response.Status, fixture.applied)
	return nil
}

func strictResourceSharingInvalidRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil || t.Client3 == nil {
		return sharingUnsupported("second or third user is unavailable")
	}
	principals := []*strictResourceSharingEnforcementPrincipal{
		{name: "owner", cl: t.Client},
		{name: "second", cl: t.Client2},
		{name: "third", cl: t.Client3},
	}
	for _, principal := range principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingInvalidSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingInvalidSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingInvalidNotificationPath(ctx, t, principal); err != nil {
			return err
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingInvalidSetupError(t, err)
		}
		if principal.notifications != "" {
			principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
			if err != nil {
				return fmt.Errorf("19l.4 %s notification baseline: %w", principal.name, err)
			}
		}
	}
	for i, principal := range principals {
		for j := 0; j < i; j++ {
			other := principals[j]
			if strictHrefPath(principal.principal) == strictHrefPath(other.principal) || strictHrefPath(principal.home) == strictHrefPath(other.home) {
				return sharingUnsupported("owner, second, and third principals and homes must be distinct")
			}
		}
	}
	if strictHrefPath(principals[0].principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(principals[0].home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.4 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	for _, profile := range strictResourceSharingInvalidProfiles {
		if err := strictResourceSharingInvalidRunProfile(ctx, t, principals, profile, t.Fixtures.Namespace); err != nil {
			return err
		}
	}
	t.Notef("19l.4 completed %d missing/wrong-media and malformed-sharee profiles; actual statuses were recorded, invalid sharees received no valid invite, mount, or new direct read access, and mixed-validity atomicity was not asserted", len(strictResourceSharingInvalidProfiles))
	return nil
}
