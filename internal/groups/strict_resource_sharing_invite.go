package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingInviteValue struct {
	body        []byte
	xml         *strictXMLNode
	property    *strictXMLNode
	contentType string
}

type strictResourceSharingInviteDocument struct {
	status          string
	access          string
	resourceURI     string
	replyURL        string
	elements        []string
	hasResourceType bool
}

type strictResourceSharingInviteFixture struct {
	base             *strictResourceSharingEnforcementFixture
	owned            map[string]bool
	resourceURI      string
	resourceElements map[string]bool
	acceptedObserved bool
}

func strictResourceSharingInviteRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingInviteSetupError(t *harness.T, err error) error {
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
	t.Errorf("19l.5 invitation notification setup: %v", err)
	return err
}

func strictResourceSharingInviteNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal, required bool) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		if required {
			return sharingUnsupported(principal.name + " notification collection is not discoverable; the resource-sharing draft defines no normative discovery property")
		}
		t.Notef("19l.5 %s notification collection is not advertised; owner notification observation and cleanup are reduced", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.5 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingInviteValidateOwner(t *harness.T, fixture *strictResourceSharingInviteFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.5 owner collection"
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

func strictResourceSharingInviteBody(fixture *strictResourceSharingInviteFixture, stage, access string) []byte {
	marker := fixture.base.token + "-" + stage
	sharee := fixture.base.principals[1].principal
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:share-resource xmlns:D="DAV:">` +
		`<D:sharee><D:href>` + xmlEsc(sharee) + `</D:href>` +
		`<D:prop><D:displayname>` + xmlEsc(marker) + `</D:displayname></D:prop>` +
		`<D:comment>` + xmlEsc(marker) + `</D:comment>` +
		`<D:share-access><D:` + access + `/></D:share-access></D:sharee></D:share-resource>`)
}

func strictResourceSharingInviteCapture(ctx context.Context, cl *client.Client, collection string) (map[string]strictResourceSharingInviteValue, error) {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return nil, err
	}
	state := map[string]strictResourceSharingInviteValue{}
	for _, resource := range resources {
		response, err := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("notification %s GET returned HTTP %d", resource.href, response.Status)
		}
		value := strictResourceSharingInviteValue{body: append([]byte(nil), response.Body...), property: resource.property, contentType: response.Headers.Get("Content-Type")}
		value.xml, _ = strictParseXML(response.Body)
		state[resource.href] = value
	}
	return state, nil
}

func strictResourceSharingInviteValuesEqual(a, b strictResourceSharingInviteValue) bool {
	bodyEqual := bytes.Equal(a.body, b.body)
	if a.xml != nil && b.xml != nil {
		bodyEqual = strictNotificationXMLEqual(a.xml, b.xml)
	}
	return bodyEqual && strictNotificationXMLEqual(a.property, b.property)
}

func strictResourceSharingInviteStatesEqual(a, b map[string]strictResourceSharingInviteValue) bool {
	if len(a) != len(b) {
		return false
	}
	for href, before := range a {
		after, ok := b[href]
		if !ok || !strictResourceSharingInviteValuesEqual(before, after) {
			return false
		}
	}
	return true
}

func strictResourceSharingInviteDelta(fixture *strictResourceSharingInviteFixture, before, after map[string]strictResourceSharingInviteValue, label string) (string, strictResourceSharingInviteValue, error) {
	var candidates []string
	for href, old := range before {
		current, ok := after[href]
		if !ok {
			if fixture.owned[href] {
				delete(fixture.owned, href)
				continue
			}
			return "", strictResourceSharingInviteValue{}, fmt.Errorf("%s removed unrelated notification %s", label, href)
		}
		if strictResourceSharingInviteValuesEqual(old, current) {
			continue
		}
		if !fixture.owned[href] {
			return "", strictResourceSharingInviteValue{}, fmt.Errorf("%s changed unrelated notification %s", label, href)
		}
		candidates = append(candidates, href)
	}
	for href := range after {
		if _, ok := before[href]; !ok {
			candidates = append(candidates, href)
		}
	}
	if len(candidates) != 1 {
		return "", strictResourceSharingInviteValue{}, fmt.Errorf("%s produced %d added or changed notifications, want exactly one", label, len(candidates))
	}
	href := candidates[0]
	fixture.owned[href] = true
	return href, after[href], nil
}

func strictResourceSharingInviteTrackNew(fixture *strictResourceSharingInviteFixture, before, after map[string]strictResourceSharingInviteValue) {
	for href := range after {
		if _, ok := before[href]; !ok {
			fixture.owned[href] = true
		}
	}
}

func strictResourceSharingInviteResourceURI(cl *client.Client, calendar, value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("invalid resource identifier %q", value)
	}
	if parsed.IsAbs() {
		if parsed.Scheme == "http" || parsed.Scheme == "https" {
			resolved, err := strictSharingResolvePath(cl, calendar, value)
			if err == nil && strictHrefPath(resolved) == strictHrefPath(calendar) {
				return "original:" + strictHrefPath(resolved), nil
			}
		}
		if parsed.Scheme == "" {
			return "", fmt.Errorf("resource identifier %q has no scheme", value)
		}
		return "opaque:" + value, nil
	}
	resolved, err := strictSharingResolvePath(cl, calendar, value)
	if err != nil {
		return "", err
	}
	if strictHrefPath(resolved) != strictHrefPath(calendar) {
		return "", fmt.Errorf("resource identifier %q does not identify the shared resource %s", value, calendar)
	}
	return "original:" + strictHrefPath(resolved), nil
}

func strictResourceSharingInviteParseDocument(cl *client.Client, calendar, owner string, value strictResourceSharingInviteValue, expectedStatus, expectedAccess string, addition bool) (strictResourceSharingInviteDocument, error) {
	document := strictResourceSharingInviteDocument{}
	root, err := strictParseXML(value.body)
	if err != nil {
		return document, err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "notification" {
		return document, fmt.Errorf("notification root = {%s}%s, want DAV:notification", root.Name.Space, root.Name.Local)
	}
	types := strictXMLChildren(root, davNamespace, "share-invite-notification")
	if len(types) != 1 {
		return document, fmt.Errorf("notification contains %d DAV:share-invite-notification children, want one", len(types))
	}
	invite := types[0]
	principals := strictXMLChildren(invite, davNamespace, "principal")
	if len(principals) != 1 {
		return document, fmt.Errorf("invite notification contains %d principals, want one", len(principals))
	}
	hrefs := strictXMLChildren(principals[0], davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return document, fmt.Errorf("invite notification principal has %d hrefs, want one nonempty href", len(hrefs))
	}
	principal := strings.TrimSpace(strictXMLText(hrefs[0]))
	if !strictSameHref(principal, owner) {
		return document, fmt.Errorf("invite notification principal = %q, want sharer %q", principal, owner)
	}
	statuses := []string{}
	for _, child := range invite.Children {
		if child.Name.Space == davNamespace && strings.HasPrefix(child.Name.Local, "invite-") {
			statuses = append(statuses, child.Name.Local)
		}
	}
	if len(statuses) != 1 || statuses[0] != "invite-accepted" && statuses[0] != "invite-noresponse" {
		return document, fmt.Errorf("invite notification statuses = %v, want exactly one DAV:invite-accepted or DAV:invite-noresponse", statuses)
	}
	document.status = statuses[0]
	if document.status != expectedStatus {
		return document, fmt.Errorf("invite notification status = %q, want retained status %q", document.status, expectedStatus)
	}
	accessNodes := strictXMLChildren(invite, davNamespace, "share-access")
	if len(accessNodes) != 1 || len(accessNodes[0].Children) != 1 {
		return document, fmt.Errorf("invite notification has an invalid DAV:share-access shape")
	}
	access := accessNodes[0].Children[0]
	if access.Name.Space != davNamespace || access.Name.Local != "read" && access.Name.Local != "read-write" && access.Name.Local != "no-access" {
		return document, fmt.Errorf("invite notification access = {%s}%s", access.Name.Space, access.Name.Local)
	}
	document.access = access.Name.Local
	if document.access != expectedAccess {
		return document, fmt.Errorf("invite notification access = %q, want %q", document.access, expectedAccess)
	}
	var resourceNodes []*strictXMLNode
	for _, child := range invite.Children {
		if child.Name.Space == davNamespace && (child.Name.Local == "sharer-resource-uri" || child.Name.Local == "share-resource-uri") {
			resourceNodes = append(resourceNodes, child)
			document.elements = append(document.elements, child.Name.Local)
		}
	}
	if len(resourceNodes) == 0 {
		return document, fmt.Errorf("invite notification has no DAV:sharer-resource-uri or DAV:share-resource-uri")
	}
	for _, node := range resourceNodes {
		identifier := strings.TrimSpace(strictXMLText(node))
		if identifier == "" {
			return document, fmt.Errorf("invite notification %s is empty", node.Name.Local)
		}
		canonical, err := strictResourceSharingInviteResourceURI(cl, calendar, identifier)
		if err != nil {
			return document, err
		}
		if document.resourceURI == "" {
			document.resourceURI = canonical
		} else if document.resourceURI != canonical {
			return document, fmt.Errorf("invite notification resource identifiers disagree: %q and %q", document.resourceURI, canonical)
		}
	}
	replies := strictXMLChildren(invite, davNamespace, "reply-url")
	if len(replies) > 1 {
		return document, fmt.Errorf("invite notification contains %d reply-url values, want at most one", len(replies))
	}
	if len(replies) == 1 {
		document.replyURL = strings.TrimSpace(strictXMLText(replies[0]))
		if document.replyURL == "" {
			return document, fmt.Errorf("invite notification reply-url is empty")
		}
	}
	if document.status != "invite-noresponse" || document.access == "no-access" {
		if document.replyURL != "" {
			return document, fmt.Errorf("invite notification with status %s and access %s contains forbidden reply-url", document.status, document.access)
		}
	}
	if addition && document.replyURL == "" {
		return document, fmt.Errorf("new invite notification has no reply-url")
	}
	for _, prop := range strictXMLChildren(invite, davNamespace, "prop") {
		if strictXMLFirst(prop, davNamespace, "resourcetype") != nil {
			document.hasResourceType = true
		}
	}
	return document, nil
}

func strictResourceSharingInviteReadSharee(ctx context.Context, t *harness.T, fixture *strictResourceSharingInviteFixture, label string) (strictResourceSharingMutationSharee, error) {
	state, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, label)
	if err != nil {
		return strictResourceSharingMutationSharee{}, err
	}
	sharees, err := strictResourceSharingMutationParseInvite(t, label, state)
	if err != nil {
		return strictResourceSharingMutationSharee{}, err
	}
	if len(sharees) != 1 {
		t.Errorf("%s DAV:invite contains %d sharees, want one", label, len(sharees))
		return strictResourceSharingMutationSharee{}, fmt.Errorf("%s invite cardinality differs", label)
	}
	expected := fixture.base.principals[1].principal
	if !strictSameHref(sharees[0].href, expected) {
		t.Errorf("%s DAV:invite sharee = %q, want %q", label, sharees[0].href, expected)
		return strictResourceSharingMutationSharee{}, fmt.Errorf("%s sharee differs", label)
	}
	return sharees[0], nil
}

func strictResourceSharingInvitePost(ctx context.Context, t *harness.T, fixture *strictResourceSharingInviteFixture, stage, access string) error {
	body := strictResourceSharingInviteBody(fixture, stage, access)
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(fixture.base.calendar, "/"), body, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	return strictResourceSharingMutationResponse(t, "19l.5 "+stage+" POST", response)
}

func strictResourceSharingInviteCaptureChange(ctx context.Context, cl *client.Client, collection string, before map[string]strictResourceSharingInviteValue) (map[string]strictResourceSharingInviteValue, error) {
	var after map[string]strictResourceSharingInviteValue
	for attempt := 0; attempt < 3; attempt++ {
		var err error
		after, err = strictResourceSharingInviteCapture(ctx, cl, collection)
		if err != nil {
			return nil, err
		}
		if !strictResourceSharingInviteStatesEqual(before, after) || attempt == 2 {
			return after, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return after, nil
}

func strictResourceSharingInviteVerifyNotification(t *harness.T, fixture *strictResourceSharingInviteFixture, before, after map[string]strictResourceSharingInviteValue, stage, expectedStatus, expectedAccess string, addition bool) error {
	principal := fixture.base.principals[1]
	href, value, err := strictResourceSharingInviteDelta(fixture, before, after, "19l.5 "+stage)
	if err != nil {
		t.Errorf("%v", err)
		return err
	}
	mediaType := value.contentType
	if mediaType == "" {
		mediaType = "(absent)"
	}
	t.Notef("19l.5 %s notification %s actual Content-Type = %s", stage, href, mediaType)
	document, err := strictResourceSharingInviteParseDocument(principal.cl, fixture.base.calendar, fixture.base.principals[0].principal, value, expectedStatus, expectedAccess, addition)
	if err != nil {
		t.Errorf("19l.5 %s notification %s: %v", stage, href, err)
		return err
	}
	if fixture.resourceURI == "" {
		fixture.resourceURI = document.resourceURI
	} else if fixture.resourceURI != document.resourceURI {
		t.Errorf("19l.5 %s resource identifier changed from %q to %q", stage, fixture.resourceURI, document.resourceURI)
		return fmt.Errorf("resource identifier is not stable")
	}
	for _, element := range document.elements {
		fixture.resourceElements[element] = true
	}
	if !document.hasResourceType {
		t.Notef("19l.5 %s SHOULD: invite notification does not expose DAV:resourcetype in DAV:prop", stage)
	}
	t.Notef("19l.5 %s notification status=%s access=%s reply-url-present=%t resource-elements=%s", stage, document.status, document.access, document.replyURL != "", strings.Join(document.elements, ","))
	return nil
}

func strictResourceSharingInviteCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingInviteFixture, label string) error {
	var first error
	principal := fixture.base.principals[1]
	hrefs := []string{}
	for href := range fixture.owned {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	for _, href := range hrefs {
		if err := strictSharingDeleteVerified(ctx, principal.cl, href, label+" notification "+href); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		delete(fixture.owned, href)
	}
	if err := strictResourceSharingEnforcementCleanup(ctx, t, fixture.base, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictResourceSharingInviteRun(ctx context.Context, t *harness.T) (returnErr error) {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.5 specification note: section 4.4.3 uses DAV:share-resource-uri while section 4.6.1 uses DAV:sharer-resource-uri; either spelling or consistent both are accepted, and both are not required")
	t.Notef("19l.5 specification note: application/davnotification+xml is an example media type, so the actual GET Content-Type is recorded rather than universally required")
	t.Notef("19l.5 coalescing is SHOULD rather than MUST; new, replaced, and updated fixture notification resources are accepted")
	t.Notef("19l.5 no accept or invite-reply request is sent; accepted-status update coverage requires independently observing invite-accepted")
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	fixture := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	defer func() {
		if base.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingInviteCleanup(cleanupCtx, t, fixture, "19l.5 deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.5 deferred cleanup: %v", err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingInviteSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingInviteSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingInviteNotificationPath(ctx, t, principal, principal.name == "second"); err != nil {
			return strictResourceSharingInviteSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingInviteSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.5 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-invite-notifications")
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-invite-notifications", "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.5 collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.5 initial owner collection", true)
	if err != nil {
		return strictResourceSharingInviteSetupError(t, err)
	}
	if err := strictResourceSharingInviteValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	objectBody := icalEvent(t.Fixtures.Path("resource-sharing-invite-notifications")+"@caldavtest.local", "20260707T090000Z", "20260707T100000Z", "Resource sharing invite notifications")
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), objectBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.5 baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.5 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.5 baseline PUT returned HTTP %d, want 201", created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.5 baseline read-back", objectBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.5 %s notification baseline: %w", principal.name, err)
		}
	}
	before, err := strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
	if err != nil {
		return fmt.Errorf("19l.5 addition before capture: %w", err)
	}
	if err := strictResourceSharingInvitePost(ctx, t, fixture, "addition", "read"); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, fixture, "19l.5 addition invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" {
		t.Errorf("19l.5 new sharee status = %q, want invite-noresponse or instant invite-accepted", addition.status)
		return fmt.Errorf("initial invitation status differs")
	}
	if addition.access != "read" {
		t.Errorf("19l.5 addition access = %q, want read", addition.access)
		return fmt.Errorf("addition access differs")
	}
	afterAddition, captureErr := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, before)
	if captureErr != nil {
		return fmt.Errorf("19l.5 addition after capture: %w", captureErr)
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(fixture, before, afterAddition)
		t.Notef("19l.5 server applied instant sharing with invite-accepted; invitation notifications are not required by section 4.5.2")
		return sharingUnsupported("server uses instant sharing rather than the invitation process")
	}
	err = strictResourceSharingInviteVerifyNotification(t, fixture, before, afterAddition, "addition", "invite-noresponse", "read", true)
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.5 addition object preservation", objectBody, false); err != nil {
		return err
	}
	current, err := strictResourceSharingInviteReadSharee(ctx, t, fixture, "19l.5 pre-update current invite")
	if err != nil {
		return err
	}
	if current.access != "read" {
		t.Errorf("19l.5 pre-update access changed from read to %q without a mutation", current.access)
		return fmt.Errorf("pre-update access differs")
	}
	if current.status != "invite-noresponse" && current.status != "invite-accepted" {
		t.Notef("19l.5 specification note: retained %s has no allowed section 4.6.1 notification status; accepted/noresponse update validation is reduced", current.status)
		return sharingUnsupported("current invitation status cannot be represented by the invite-notification prose")
	}
	fixture.acceptedObserved = current.status == "invite-accepted"
	if fixture.acceptedObserved {
		t.Notef("19l.5 independently observed invite-accepted before update; no accept or reply flow was performed")
	} else {
		t.Notef("19l.5 invite-noresponse retained before update; accepted-specific update coverage was not observable without the later reply flow")
	}
	if err := strictResourceSharingInvitePost(ctx, t, fixture, "modification", "read-write"); err != nil {
		return err
	}
	updated, err := strictResourceSharingInviteReadSharee(ctx, t, fixture, "19l.5 modification invite read-back")
	if err != nil {
		return err
	}
	if updated.status != current.status {
		t.Errorf("19l.5 modification changed status from %q to %q", current.status, updated.status)
		return fmt.Errorf("modification did not retain status")
	}
	if updated.access != "read-write" {
		t.Errorf("19l.5 modification access = %q, want read-write", updated.access)
		return fmt.Errorf("modification access differs")
	}
	afterModification, err := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, afterAddition)
	if err != nil {
		return fmt.Errorf("19l.5 modification notification capture: %w", err)
	}
	err = strictResourceSharingInviteVerifyNotification(t, fixture, afterAddition, afterModification, "modification", current.status, "read-write", false)
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.5 modification object preservation", objectBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingInvitePost(ctx, t, fixture, "revocation", "no-access"); err != nil {
		return err
	}
	revoked, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, "19l.5 revocation invite read-back")
	if err != nil {
		return err
	}
	if _, err := strictResourceSharingMutationExpect(t, "19l.5 revocation", revoked, nil); err != nil {
		return err
	}
	afterRevocation, err := strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, afterModification)
	if err != nil {
		return fmt.Errorf("19l.5 revocation notification capture: %w", err)
	}
	err = strictResourceSharingInviteVerifyNotification(t, fixture, afterModification, afterRevocation, "revocation", current.status, "no-access", false)
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.5 revocation object preservation", objectBody, false); err != nil {
		return err
	}
	cleanupErr := strictResourceSharingInviteCleanup(ctx, t, fixture, "19l.5 explicit cleanup")
	base.cleaned = true
	if cleanupErr != nil {
		return cleanupErr
	}
	elements := []string{}
	for element := range fixture.resourceElements {
		elements = append(elements, element)
	}
	sort.Strings(elements)
	t.Notef("19l.5 completed addition/modification/revocation notifications with retained status %s, accepted-update-observed=%t, stable resource identifier %s, elements %s", current.status, fixture.acceptedObserved, fixture.resourceURI, strings.Join(elements, ","))
	return nil
}
