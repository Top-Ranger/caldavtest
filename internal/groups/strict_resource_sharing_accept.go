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
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingAcceptProfile struct {
	name             string
	full             bool
	absoluteCreateIn bool
}

type strictResourceSharingAcceptFixture struct {
	base                   *strictResourceSharingEnforcementFixture
	invite                 *strictResourceSharingInviteFixture
	profile                strictResourceSharingAcceptProfile
	baselineBody           []byte
	replyComment           string
	mount                  string
	location               string
	initialInviteHref      string
	replyTarget            string
	ownerOwned             map[string]bool
	ownerBefore            map[string]strictResourceSharingInviteValue
	shareResourceURI       string
	shareResourceCanonical string
	ownerReplyEmitted      bool
	initialInviteRemoved   bool
	cleaned                bool
}

type strictResourceSharingAcceptUnsafeURL struct {
	value string
}

func (e *strictResourceSharingAcceptUnsafeURL) Error() string {
	return fmt.Sprintf("reply-url %q crosses the authenticated origin or contains unsafe components", e.value)
}

func strictResourceSharingAcceptRequired(f *discovery.Features) bool {
	return strictResourceSharingInviteRequired(f)
}

func strictResourceSharingAcceptSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.6 accept setup: %v", err)
	return err
}

func strictResourceSharingAcceptNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal, required bool) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		if required {
			return sharingUnsupported(principal.name + " notification collection is not discoverable; the resource-sharing draft defines no normative discovery property")
		}
		t.Notef("19l.6 %s notification collection is not advertised; owner reply observation and cleanup are reduced", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.6 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingAcceptValidateOwner(t *harness.T, fixture *strictResourceSharingAcceptFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.6 owner collection"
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

func strictResourceSharingAcceptCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture, label string) error {
	var first error
	second := fixture.base.principals[1]
	if fixture.mount != "" {
		if err := strictSharingDeleteVerified(ctx, second.cl, fixture.mount, label+" accepted mount "+fixture.mount); err != nil {
			first = err
		} else {
			fixture.mount = ""
		}
	}
	owner := fixture.base.principals[0]
	hrefs := []string{}
	for href := range fixture.ownerOwned {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	for _, href := range hrefs {
		if err := strictSharingDeleteVerified(ctx, owner.cl, href, label+" owner reply notification "+href); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		delete(fixture.ownerOwned, href)
	}
	if err := strictResourceSharingInviteCleanup(ctx, t, fixture.invite, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingAcceptReplyURL(cl *client.Client, notificationHref, value string) (string, error) {
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	base, err := url.Parse(strings.TrimSpace(notificationHref))
	if err != nil {
		return "", err
	}
	if !base.IsAbs() {
		base = root.ResolveReference(base)
	}
	reference, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	target := base.ResolveReference(reference)
	if target.Scheme != "http" && target.Scheme != "https" || target.Host == "" || strictAvailabilityOrigin(target) != strictAvailabilityOrigin(root) || target.User != nil || target.Fragment != "" {
		return "", &strictResourceSharingAcceptUnsafeURL{value: value}
	}
	if target.EscapedPath() == "" {
		target.Path = "/"
	}
	return target.String(), nil
}

func strictResourceSharingAcceptBody(fixture *strictResourceSharingAcceptFixture) []byte {
	second := fixture.base.principals[1]
	createIn := second.home
	if fixture.profile.absoluteCreateIn {
		createIn = strings.TrimSuffix(second.cl.Root(), "/") + second.home
	}
	body := `<?xml version="1.0" encoding="utf-8"?><D:invite-reply xmlns:D="DAV:"><D:invite-accepted/><D:create-in><D:href>` + xmlEsc(createIn) + `</D:href></D:create-in>`
	fixture.replyComment = ""
	if fixture.profile.full {
		fixture.replyComment = fixture.base.token + "-" + fixture.profile.name + " comment"
		body += `<D:slug>Tech meetups</D:slug><D:comment>` + xmlEsc(fixture.replyComment) + `</D:comment>`
	}
	body += `</D:invite-reply>`
	return []byte(body)
}

func strictResourceSharingAcceptLocation(t *harness.T, fixture *strictResourceSharingAcceptFixture, response *client.Response) (string, error) {
	label := "19l.6 " + fixture.profile.name + " accept Location"
	values := response.Headers.Values("Location")
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
		t.Errorf("%s contains %d values, want exactly one nonempty full URL", label, len(values))
		return "", fmt.Errorf("Location cardinality differs")
	}
	value := strings.TrimSpace(values[0])
	parsed, err := url.Parse(value)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		t.Errorf("%s = %q, want an absolute HTTP(S) URL", label, value)
		return "", fmt.Errorf("Location is not a full URL")
	}
	mount, ok := sharingMountHref(t, label, fixture.base.principals[1].home, value)
	if !ok {
		return "", fmt.Errorf("Location mount href is invalid")
	}
	return mount, nil
}

func strictResourceSharingAcceptObjectURL(location, name string) (string, error) {
	parsed, err := url.Parse(location)
	if err != nil {
		return "", err
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/") + "/" + name
	parsed.RawPath = ""
	return parsed.String(), nil
}

func strictResourceSharingAcceptPropfind(ctx context.Context, t *harness.T, cl *client.Client, location, label string, properties ...string) (*strictXMLNode, error) {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: location, Body: dav.PropfindBody(false, properties...), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" PROPFIND", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s PROPFIND returned HTTP %d, want 207", label, response.Status)
		return nil, fmt.Errorf("%s PROPFIND status differs", label)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s PROPFIND returned malformed XML: %v", label, err)
		return nil, err
	}
	responseNode := strictXMLResponse(root, location)
	if responseNode == nil {
		t.Errorf("%s PROPFIND omitted %s", label, location)
		return nil, fmt.Errorf("%s PROPFIND omitted the mount", label)
	}
	return responseNode, nil
}

func strictResourceSharingAcceptReadObject(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture, location, label string) error {
	objectURL, err := strictResourceSharingAcceptObjectURL(location, "baseline.ics")
	if err != nil {
		return err
	}
	response, err := fixture.base.principals[1].cl.Do(ctx, client.Request{Method: "GET", Path: objectURL, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s status differs", label)
	}
	got, err := strictPrivateEventsCanonical(response.Body)
	if err != nil {
		t.Errorf("%s returned invalid iCalendar: %v", label, err)
		return err
	}
	want, err := strictPrivateEventsCanonical(fixture.baselineBody)
	if err != nil {
		return err
	}
	if got != want {
		t.Errorf("%s returned different calendar data from the owner baseline", label)
		return fmt.Errorf("%s data differs", label)
	}
	return nil
}

func strictResourceSharingAcceptMount(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture) error {
	second := fixture.base.principals[1]
	locationPath := strictHrefPath(fixture.location)
	if _, exists := second.originalHome[locationPath]; exists {
		t.Errorf("19l.6 %s Location identifies preexisting home member %s", fixture.profile.name, locationPath)
		return fmt.Errorf("Location is not a new mount")
	}
	for attempt := 0; attempt < 3; attempt++ {
		current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
		if err != nil {
			return err
		}
		added := []string{}
		matched := []string{}
		for path := range current {
			if _, exists := second.originalHome[path]; exists {
				continue
			}
			added = append(added, path)
			if strictHrefPath(path) == locationPath {
				matched = append(matched, path)
			}
		}
		if len(added) == 1 && len(matched) == 1 {
			fixture.mount = matched[0]
			return nil
		}
		if len(matched) == 1 {
			fixture.mount = matched[0]
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	t.Errorf("19l.6 %s Location %s did not identify exactly one new home member", fixture.profile.name, locationPath)
	return fmt.Errorf("accepted mount is missing or ambiguous")
}

func strictResourceSharingAcceptShareURI(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture, final bool) error {
	label := "19l.6 " + fixture.profile.name + " mount"
	response, err := strictResourceSharingAcceptPropfind(ctx, t, fixture.base.principals[1].cl, fixture.location, label+" share-resource-uri", "<D:share-resource-uri/>")
	if err != nil {
		return err
	}
	property, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-resource-uri", label+" share-resource-uri", false)
	if err != nil {
		return err
	}
	if !found {
		if fixture.shareResourceURI != "" {
			t.Errorf("%s removed previously emitted DAV:share-resource-uri during the share", label)
			return fmt.Errorf("share-resource-uri was not stable")
		}
		t.Notef("19l.6 %s SHOULD: DAV:share-resource-uri is absent on the accepted mount", fixture.profile.name)
		return nil
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		t.Errorf("%s DAV:share-resource-uri must contain one nonempty DAV:href", label)
		return fmt.Errorf("share-resource-uri shape differs")
	}
	value := strings.TrimSpace(strictXMLText(hrefs[0]))
	if final && fixture.shareResourceURI != "" && value != fixture.shareResourceURI {
		t.Errorf("%s DAV:share-resource-uri changed from %q to %q during the share", label, fixture.shareResourceURI, value)
		return fmt.Errorf("share-resource-uri was not stable")
	}
	canonical, err := strictResourceSharingInviteResourceURI(fixture.base.principals[1].cl, fixture.base.calendar, value)
	if err != nil {
		t.Errorf("%s DAV:share-resource-uri: %v", label, err)
		return err
	}
	if canonical != fixture.invite.resourceURI {
		t.Errorf("%s DAV:share-resource-uri = %q, want stable invitation identifier %q", label, canonical, fixture.invite.resourceURI)
		return fmt.Errorf("share-resource-uri does not identify the original resource")
	}
	if final && fixture.shareResourceURI == "" {
		t.Notef("19l.6 %s DAV:share-resource-uri appeared on the final mount read", fixture.profile.name)
	}
	fixture.shareResourceURI = value
	fixture.shareResourceCanonical = canonical
	t.Notef("19l.6 %s DAV:share-resource-uri = %s", fixture.profile.name, value)
	return nil
}

func strictResourceSharingAcceptMountProperties(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture) error {
	label := "19l.6 " + fixture.profile.name + " accepted mount"
	response, err := strictResourceSharingAcceptPropfind(ctx, t, fixture.base.principals[1].cl, fixture.location, label, "<D:resourcetype/>", "<D:share-access/>")
	if err != nil {
		return err
	}
	resourcetype, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", label+" resourcetype", true)
	if err != nil {
		return err
	}
	if strictXMLFirst(resourcetype, davNamespace, "collection") == nil || strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
		t.Errorf("%s is not a CALDAV calendar collection", label)
		return fmt.Errorf("accepted mount resourcetype differs")
	}
	access, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" share-access", false)
	if err != nil {
		return err
	}
	if found {
		value := strictXMLText(access)
		if len(access.Children) == 1 {
			value = access.Children[0].Name.Local
		}
		t.Notef("%s DAV:share-access = %s", label, value)
	}
	if err := strictResourceSharingAcceptReadObject(ctx, t, fixture, fixture.location, label+" baseline object"); err != nil {
		return err
	}
	return strictResourceSharingAcceptShareURI(ctx, t, fixture, false)
}

func strictResourceSharingAcceptOwnerReplyDocument(fixture *strictResourceSharingAcceptFixture, value strictResourceSharingInviteValue) error {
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
	expectedSharee := fixture.base.principals[1].principal
	if !strictSameHref(sharee, expectedSharee) {
		return fmt.Errorf("owner reply sharee = %q, want %q", sharee, expectedSharee)
	}
	statuses := []string{}
	for _, child := range sharees[0].Children {
		if child.Name.Space == davNamespace && strings.HasPrefix(child.Name.Local, "invite-") {
			statuses = append(statuses, child.Name.Local)
		}
	}
	if len(statuses) != 1 || statuses[0] != "invite-accepted" {
		return fmt.Errorf("owner reply statuses = %v, want exactly one invite-accepted", statuses)
	}
	resourceHrefs := strictXMLChildren(reply, davNamespace, "href")
	if len(resourceHrefs) != 1 || strings.TrimSpace(strictXMLText(resourceHrefs[0])) == "" {
		return fmt.Errorf("owner reply contains %d resource hrefs, want one nonempty href", len(resourceHrefs))
	}
	resource := strings.TrimSpace(strictXMLText(resourceHrefs[0]))
	if !strictSameHref(resource, fixture.base.calendar) {
		return fmt.Errorf("owner reply resource href = %q, want original %q", resource, fixture.base.calendar)
	}
	comments := strictXMLChildren(reply, davNamespace, "comment")
	if len(comments) > 1 {
		return fmt.Errorf("owner reply contains %d comments, want at most one", len(comments))
	}
	if len(comments) == 1 && strings.TrimSpace(strictXMLText(comments[0])) != fixture.replyComment {
		return fmt.Errorf("owner reply comment = %q, want %q", strings.TrimSpace(strictXMLText(comments[0])), fixture.replyComment)
	}
	return nil
}

func strictResourceSharingAcceptOwnerReply(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture) error {
	owner := fixture.base.principals[0]
	if owner.notifications == "" {
		t.Notef("19l.6 %s SHOULD: owner share-reply-notification observation is unavailable", fixture.profile.name)
		return nil
	}
	after, err := strictResourceSharingInviteCaptureChange(ctx, owner.cl, owner.notifications, fixture.ownerBefore)
	if err != nil {
		return fmt.Errorf("19l.6 %s owner reply capture: %w", fixture.profile.name, err)
	}
	if strictResourceSharingInviteStatesEqual(fixture.ownerBefore, after) {
		t.Notef("19l.6 %s SHOULD: owner share-reply-notification was not emitted", fixture.profile.name)
		return nil
	}
	tracker := &strictResourceSharingInviteFixture{owned: fixture.ownerOwned}
	href, value, err := strictResourceSharingInviteDelta(tracker, fixture.ownerBefore, after, "19l.6 "+fixture.profile.name+" owner reply")
	if err != nil {
		t.Errorf("%v", err)
		return err
	}
	mediaType := value.contentType
	if mediaType == "" {
		mediaType = "(absent)"
	}
	t.Notef("19l.6 %s owner reply %s actual Content-Type = %s", fixture.profile.name, href, mediaType)
	if err := strictResourceSharingAcceptOwnerReplyDocument(fixture, value); err != nil {
		t.Errorf("19l.6 %s owner reply %s: %v", fixture.profile.name, href, err)
		return err
	}
	fixture.ownerReplyEmitted = true
	t.Notef("19l.6 %s owner share-reply-notification validated with accepted sharee and original resource href", fixture.profile.name)
	return nil
}

func strictResourceSharingAcceptPreserveInvite(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture, before map[string]strictResourceSharingInviteValue) error {
	second := fixture.base.principals[1]
	after, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return err
	}
	for href, old := range before {
		current, exists := after[href]
		if href == fixture.initialInviteHref {
			if !exists {
				fixture.initialInviteRemoved = true
				t.Notef("19l.6 %s server removed the initial invite notification", fixture.profile.name)
				continue
			}
			t.Notef("19l.6 %s SHOULD: server retained the initial invite notification after accept", fixture.profile.name)
			continue
		}
		if !exists || !strictResourceSharingInviteValuesEqual(old, current) {
			t.Errorf("19l.6 %s changed or removed unrelated sharee notification %s", fixture.profile.name, href)
			return fmt.Errorf("unrelated sharee notification changed")
		}
	}
	for href := range after {
		if _, exists := before[href]; !exists {
			t.Errorf("19l.6 %s added unexpected sharee notification %s during accept", fixture.profile.name, href)
			return fmt.Errorf("unexpected sharee notification added")
		}
	}
	return nil
}

func strictResourceSharingAcceptOwnerState(ctx context.Context, t *harness.T, fixture *strictResourceSharingAcceptFixture) error {
	var sharee strictResourceSharingMutationSharee
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		sharee, err = strictResourceSharingInviteReadSharee(ctx, t, fixture.invite, "19l.6 "+fixture.profile.name+" owner invite read-back")
		if err != nil {
			return err
		}
		if sharee.status == "invite-accepted" && sharee.access == "read" {
			break
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	if sharee.status != "invite-accepted" {
		t.Errorf("19l.6 %s owner invite status = %q, want invite-accepted", fixture.profile.name, sharee.status)
		return fmt.Errorf("owner status did not change to accepted")
	}
	if sharee.access != "read" {
		t.Errorf("19l.6 %s owner invite access = %q, want retained read", fixture.profile.name, sharee.access)
		return fmt.Errorf("owner access changed during accept")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, fixture.base.object, "19l.6 "+fixture.profile.name+" owner object preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	return strictResourceSharingAcceptShareURI(ctx, t, fixture, true)
}

func strictResourceSharingAcceptRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAcceptProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	fixture := &strictResourceSharingAcceptFixture{base: base, invite: invite, profile: profile, ownerOwned: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingAcceptCleanup(cleanupCtx, t, fixture, "19l.6 "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.6 %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingAcceptSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingAcceptSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingAcceptNotificationPath(ctx, t, principal, principal.name == "second"); err != nil {
			return strictResourceSharingAcceptSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingAcceptSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.6 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-accept-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-accept-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.6 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.6 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingAcceptSetupError(t, err)
	}
	if err := strictResourceSharingAcceptValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-accept-"+profile.name)+"@caldavtest.local", "20260808T090000Z", "20260808T100000Z", "Resource sharing accept "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.6 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.6 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.6 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.6 "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.6 %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	before, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return fmt.Errorf("19l.6 %s invitation before capture: %w", profile.name, err)
	}
	shareBody := strictResourceSharingInviteBody(invite, "addition", "read")
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), shareBody, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.6 "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.6 "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		after, captureErr := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if captureErr == nil {
			strictResourceSharingInviteTrackNew(invite, before, after)
		}
		t.Notef("19l.6 %s server applied instant sharing; accept reply is not applicable", profile.name)
		return sharingUnsupported("server uses instant sharing rather than the invitation process")
	}
	if addition.status != "invite-noresponse" || addition.access != "read" {
		t.Errorf("19l.6 %s initial invite status/access = %s/%s, want invite-noresponse/read", profile.name, addition.status, addition.access)
		return fmt.Errorf("initial invitation state differs")
	}
	after, err := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, before)
	if err != nil {
		return fmt.Errorf("19l.6 %s invitation capture: %w", profile.name, err)
	}
	href, value, err := strictResourceSharingInviteDelta(invite, before, after, "19l.6 "+profile.name+" invitation")
	if err != nil {
		t.Errorf("%v", err)
		return err
	}
	document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", "read", true)
	if err != nil {
		t.Errorf("19l.6 %s invitation %s: %v", profile.name, href, err)
		return err
	}
	fixture.initialInviteHref = href
	fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
	if err != nil {
		var unsafe *strictResourceSharingAcceptUnsafeURL
		if errors.As(err, &unsafe) {
			t.Notef("19l.6 %s %v; the target is not followed", profile.name, err)
			return sharingUnsupported("reply-url is outside the authenticated origin")
		}
		t.Errorf("19l.6 %s reply-url: %v", profile.name, err)
		return err
	}
	invite.resourceURI = document.resourceURI
	for _, element := range document.elements {
		invite.resourceElements[element] = true
	}
	mediaType := value.contentType
	if mediaType == "" {
		mediaType = "(absent)"
	}
	t.Notef("19l.6 %s invitation %s actual Content-Type = %s; reply target = %s", profile.name, href, mediaType, fixture.replyTarget)
	currentHome, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if !strictResourceSharingEnforcementHomesEqual(currentHome, second.originalHome) {
		t.Notef("19l.6 %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
		return sharingUnsupported("a sharee home member already exists before accept")
	}
	if owner.notifications != "" {
		fixture.ownerBefore, err = strictResourceSharingInviteCapture(ctx, owner.cl, owner.notifications)
		if err != nil {
			return fmt.Errorf("19l.6 %s owner before capture: %w", profile.name, err)
		}
	}
	acceptBody := strictResourceSharingAcceptBody(fixture)
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPost, Path: fixture.replyTarget, Body: acceptBody, Headers: map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.6 "+profile.name+" accept POST", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19l.6 %s accept returned HTTP %d, want successful creation", profile.name, response.Status)
		return fmt.Errorf("accept response status differs")
	}
	if response.Status != http.StatusCreated {
		t.Notef("19l.6 %s SHOULD: accept returned HTTP %d instead of 201", profile.name, response.Status)
	}
	fixture.location, err = strictResourceSharingAcceptLocation(t, fixture, response)
	if err != nil {
		return err
	}
	if err := strictResourceSharingAcceptMount(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingAcceptMountProperties(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingAcceptOwnerState(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingAcceptOwnerReply(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictResourceSharingAcceptPreserveInvite(ctx, t, fixture, after); err != nil {
		return err
	}
	t.Notef("19l.6 %s completed accept with Location %s, mount %s, owner-reply-emitted=%t, initial-invite-removed=%t, share-resource-uri-present=%t", profile.name, fixture.location, fixture.mount, fixture.ownerReplyEmitted, fixture.initialInviteRemoved, fixture.shareResourceURI != "")
	cleanupErr := strictResourceSharingAcceptCleanup(ctx, t, fixture, "19l.6 "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	if cleanupErr != nil {
		return cleanupErr
	}
	return nil
}

func strictResourceSharingAcceptRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.6 accept status 201 is SHOULD, but a successful response MUST have one full Location URL identifying the new mount")
	t.Notef("19l.6 share-resource-uri presence is SHOULD; every emitted value must stably identify the original resource")
	t.Notef("19l.6 owner share-reply-notification and initial-invite removal are SHOULD; absence or retention is recorded without failure")
	t.Notef("19l.6 full and minimal requests cover optional slug/comment and absolute/relative create-in; decline and invalid replies remain later work")
	for _, profile := range []strictResourceSharingAcceptProfile{{name: "full", full: true, absoluteCreateIn: true}, {name: "minimal", full: false, absoluteCreateIn: false}} {
		if err := strictResourceSharingAcceptRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
