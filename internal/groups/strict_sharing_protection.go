package groups

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictSharingPropertyName struct {
	space string
	local string
}

type strictSharingProtectedState struct {
	property *strictXMLNode
	document *strictXMLNode
}

type strictSharingNotificationURLGuard struct {
	cl               *client.Client
	path             string
	originalHref     string
	originalResolved string
	dirty            bool
}

type strictSharingProtectedTarget struct {
	label              string
	cl                 *client.Client
	path               string
	name               strictSharingPropertyName
	setProperty        string
	document           bool
	optional           bool
	should             bool
	preservationShould bool
	guard              *strictSharingNotificationURLGuard
	before             strictSharingProtectedState
	skip               bool
}

func strictSharingPropertyXMLName(name strictSharingPropertyName) (string, string) {
	switch name.space {
	case davNamespace:
		return "D", davNamespace
	case caldavNamespace:
		return "C", caldavNamespace
	case appleICALNamespace:
		return "ICAL", appleICALNamespace
	default:
		return "CS", calendarserverNS
	}
}

func strictSharingPropertyLabel(name strictSharingPropertyName) string {
	switch name.space {
	case davNamespace:
		return "DAV:" + name.local
	case caldavNamespace:
		return "CALDAV:" + name.local
	case appleICALNamespace:
		return "ICAL:" + name.local
	default:
		return "CS:" + name.local
	}
}

func strictSharingEmptyProperty(name strictSharingPropertyName) string {
	prefix, namespace := strictSharingPropertyXMLName(name)
	return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `"/>`
}

func strictSharingSuccessfulProperties(response *strictXMLNode, name strictSharingPropertyName) ([]*strictXMLNode, error) {
	var properties []*strictXMLNode
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		code, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			continue
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		properties = append(properties, strictXMLChildren(prop, name.space, name.local)...)
	}
	return properties, nil
}

func strictSharingReadPropertyNode(ctx context.Context, cl *client.Client, path string, name strictSharingPropertyName, allowAbsent bool) (*strictXMLNode, error) {
	root, err := strictSharingPropfindRoot(ctx, cl, path, dav.PropfindBody(false, strictSharingEmptyProperty(name)), "0")
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return nil, fmt.Errorf("PROPFIND %s omitted the resource", path)
	}
	properties, err := strictSharingSuccessfulProperties(response, name)
	if err != nil {
		return nil, err
	}
	if len(properties) > 1 {
		return nil, fmt.Errorf("PROPFIND %s returned %d %s values", path, len(properties), strictSharingPropertyLabel(name))
	}
	if len(properties) == 0 {
		if allowAbsent {
			return nil, nil
		}
		return nil, fmt.Errorf("PROPFIND %s omitted %s", path, strictSharingPropertyLabel(name))
	}
	return properties[0], nil
}

func (target *strictSharingProtectedTarget) read(ctx context.Context, allowAbsent bool) (strictSharingProtectedState, error) {
	state := strictSharingProtectedState{}
	property, err := strictSharingReadPropertyNode(ctx, target.cl, target.path, target.name, allowAbsent)
	if err != nil {
		return state, err
	}
	state.property = property
	if target.document {
		response, err := strictSharingRequest(ctx, target.cl, "GET", target.path, nil, "")
		if err != nil {
			return state, err
		}
		if response.Status != http.StatusOK {
			return state, fmt.Errorf("GET %s returned HTTP %d", target.path, response.Status)
		}
		state.document, err = strictParseXML(response.Body)
		if err != nil {
			return state, err
		}
	}
	return state, nil
}

func strictSharingAllprop(ctx context.Context, t *harness.T, cl *client.Client, path, label string, names ...strictSharingPropertyName) error {
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(true), "0")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" allprop", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s allprop returned HTTP %d", label, response.Status)
		return fmt.Errorf("%s allprop returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		t.Errorf("%s allprop omitted %s", label, path)
		return fmt.Errorf("%s allprop omitted the resource", label)
	}
	for _, name := range names {
		properties, err := strictSharingSuccessfulProperties(responseNode, name)
		if err != nil {
			return err
		}
		if len(properties) != 0 {
			t.Notef("SHOULD NOT: %s allprop returned %s on %s", label, strictSharingPropertyLabel(name), path)
		}
	}
	return nil
}

func strictSharingProtectedResponse(t *harness.T, target *strictSharingProtectedTarget, response *client.Response, remove bool) (bool, bool) {
	action := "set"
	if remove {
		action = "remove"
	}
	label := target.label + " " + action
	if response.Status == http.StatusMultiStatus {
		ms, err := dav.ParseMultistatus(response.Body)
		if err != nil {
			t.Errorf("%s: malformed multistatus: %v", label, err)
			return false, false
		}
		responseNode := strictResponse(t, ms, target.path, label)
		if responseNode == nil {
			return false, false
		}
		propstat := strictPropstat(responseNode, target.name.space, target.name.local)
		if propstat == nil {
			t.Errorf("%s: missing propstat for %s", label, strictSharingPropertyLabel(target.name))
			return false, false
		}
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return false, false
		}
		accepted := code >= 200 && code < 300
		if target.should {
			if accepted {
				t.Notef("SHOULD: %s accepted %s with propstat HTTP %d", label, strictSharingPropertyLabel(target.name), code)
			} else if code >= 400 && code < 500 {
				t.Notef("SHOULD: %s refused %s with propstat HTTP %d", label, strictSharingPropertyLabel(target.name), code)
			} else {
				t.Errorf("%s: propstat HTTP %d is neither success nor a 4xx refusal", label, code)
				return false, false
			}
			return accepted, true
		}
		valid := true
		if accepted {
			t.Errorf("%s: %s unexpectedly succeeded with propstat HTTP %d", label, strictSharingPropertyLabel(target.name), code)
		} else if code < 400 || code >= 500 {
			t.Errorf("%s: propstat HTTP %d is not a 4xx failure", label, code)
			valid = false
		} else if code != http.StatusForbidden {
			t.Notef("%s: failing propstat used HTTP %d instead of the usual 403", label, code)
		}
		for _, candidate := range responseNode.Propstats {
			candidateCode, statusErr := dav.StatusCode(candidate.Status)
			if statusErr == nil && candidateCode >= 200 && candidateCode < 300 {
				t.Errorf("%s contains successful propstat HTTP %d", label, candidateCode)
				valid = false
			}
		}
		return accepted, valid
	}
	strictNoteStatus(t, label+" high-level response", response)
	if response.Status >= 400 && response.Status < 500 {
		if target.should {
			t.Notef("SHOULD: %s refused %s with HTTP %d", label, strictSharingPropertyLabel(target.name), response.Status)
		}
		return false, true
	}
	if target.should && response.Status >= 200 && response.Status < 300 {
		t.Notef("SHOULD: %s accepted %s with HTTP %d", label, strictSharingPropertyLabel(target.name), response.Status)
		return true, true
	}
	t.Errorf("%s: status %d, want 207 property failure or high-level 4xx rejection", label, response.Status)
	return response.Status >= 200 && response.Status < 300, false
}

func (target *strictSharingProtectedTarget) attempt(ctx context.Context, t *harness.T, remove bool) error {
	body := dav.PropPatchSetBody(target.setProperty)
	if remove {
		body = dav.PropPatchRemoveBody(strictSharingEmptyProperty(target.name))
	}
	response, err := strictSharingRequest(ctx, target.cl, "PROPPATCH", target.path, body, "")
	if err != nil {
		return err
	}
	accepted, valid := strictSharingProtectedResponse(t, target, response, remove)
	after, err := target.read(ctx, true)
	if err != nil {
		t.Errorf("%s read-back: %v", target.label, err)
		return err
	}
	changed := !strictNotificationXMLEqual(target.before.property, after.property) || target.document && !strictNotificationXMLEqual(target.before.document, after.document)
	if target.should && changed {
		t.Notef("SHOULD: %s changed %s", target.label, strictSharingPropertyLabel(target.name))
		if target.guard == nil {
			return fmt.Errorf("%s changed without a restoration guard", target.label)
		}
		target.guard.dirty = true
		if err := target.guard.restore(ctx, t); err != nil {
			t.Errorf("%s restoration: %v", target.label, err)
			return err
		}
	}
	if changed && !target.should {
		t.Errorf("%s changed protected state", target.label)
		return fmt.Errorf("%s changed protected state", target.label)
	}
	if !valid {
		return fmt.Errorf("%s returned an invalid protection response", target.label)
	}
	if accepted && !target.should {
		return fmt.Errorf("%s unexpectedly succeeded", target.label)
	}
	return nil
}

func (guard *strictSharingNotificationURLGuard) restore(ctx context.Context, t *harness.T) error {
	name := strictSharingPropertyName{space: calendarserverNS, local: "notification-URL"}
	property := `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(guard.originalHref) + `</D:href></CS:notification-URL>`
	response, err := strictSharingRequest(ctx, guard.cl, "PROPPATCH", guard.path, dav.PropPatchSetBody(property), "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.4a notification-URL restoration", response)
	valid := response.Status >= 200 && response.Status < 300
	if response.Status == http.StatusMultiStatus {
		valid = false
		ms, parseErr := dav.ParseMultistatus(response.Body)
		if parseErr != nil {
			return parseErr
		}
		responseNode := strictResponse(t, ms, guard.path, "19h.4a notification-URL restoration")
		if responseNode != nil {
			propstat := strictPropstat(responseNode, name.space, name.local)
			if propstat != nil {
				code, statusErr := dav.StatusCode(propstat.Status)
				valid = statusErr == nil && code >= 200 && code < 300
			}
		}
	}
	if !valid {
		return fmt.Errorf("restoration returned HTTP %d without a successful property result", response.Status)
	}
	propertyNode, err := strictSharingReadPropertyNode(ctx, guard.cl, guard.path, name, false)
	if err != nil {
		return err
	}
	href, err := strictSharingSingleHref(propertyNode)
	if err != nil {
		return err
	}
	resolved, err := strictSharingResolvePath(guard.cl, guard.path, href)
	if err != nil {
		return err
	}
	if strictHrefPath(resolved) != strictHrefPath(guard.originalResolved) {
		return fmt.Errorf("restored notification-URL = %q, want %q", resolved, guard.originalResolved)
	}
	guard.dirty = false
	return nil
}

func strictSharingProtectionRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharing-protection", "VEVENT")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.shareeNotifications)
	if err != nil {
		return err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, env.home)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{
		env: env, calendar: calendar, token: t.Fixtures.Path("strict-sharing-protection"),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{},
		ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	guard := &strictSharingNotificationURLGuard{}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if guard.dirty {
			if err := guard.restore(cleanupCtx, t); err != nil {
				t.Errorf("19h.4a deferred notification-URL restoration: %v", err)
			}
		}
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.4a deferred cleanup: %v", err)
		}
	}()
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read-write"), "19h.4a fixture CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.4a owner invite does not list the sharee")
		return fmt.Errorf("19h.4a owner invite is missing the sharee")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, notificationHref, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("19h.4a fixture notification: %v", err)
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingReply(ctx, t, flow, invitation.uid, "accept"); err != nil {
			return err
		}
	} else {
		t.Notef("19h.4a server uses the instant-accepted profile")
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	flow.mount = mount.href
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return err
	}
	mountPath, err := strictSharingResolvePath(t.Client2, flow.env.home, flow.mount)
	if err != nil {
		return err
	}
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil {
		return err
	}
	principalPath, err := strictSharingResolvePath(t.Client2, "/", principal)
	if err != nil {
		return err
	}
	homePath, err := strictSharingResolvePath(t.Client2, "/", env.home)
	if err != nil {
		return err
	}
	inviteName := strictSharingPropertyName{space: calendarserverNS, local: "invite"}
	modesName := strictSharingPropertyName{space: calendarserverNS, local: "allowed-sharing-modes"}
	sharedURLName := strictSharingPropertyName{space: calendarserverNS, local: "shared-url"}
	notificationTypeName := strictSharingPropertyName{space: calendarserverNS, local: "notificationtype"}
	notificationURLName := strictSharingPropertyName{space: calendarserverNS, local: "notification-URL"}
	emptyInvite := strictSharingEmptyProperty(inviteName)
	emptyModes := strictSharingEmptyProperty(modesName)
	sharedURLSet := `<CS:shared-url xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(homePath) + `</D:href></CS:shared-url>`
	notificationTypeSet := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`
	notificationURLSet := `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(ownerPath) + `</D:href></CS:notification-URL>`
	targets := []*strictSharingProtectedTarget{
		{label: "19h.4a owner invite", cl: t.Client, path: ownerPath, name: inviteName, setProperty: emptyInvite},
		{label: "19h.4a owner allowed-sharing-modes", cl: t.Client, path: ownerPath, name: modesName, setProperty: emptyModes},
		{label: "19h.4a sharee invite", cl: t.Client2, path: mountPath, name: inviteName, setProperty: emptyInvite},
		{label: "19h.4a sharee allowed-sharing-modes", cl: t.Client2, path: mountPath, name: modesName, setProperty: emptyModes, optional: true},
		{label: "19h.4a sharee shared-url", cl: t.Client2, path: mountPath, name: sharedURLName, setProperty: sharedURLSet},
		{label: "19h.4a notificationtype", cl: t.Client2, path: notificationHref, name: notificationTypeName, setProperty: notificationTypeSet, document: true},
		{label: "19h.4a notification-URL", cl: t.Client2, path: principalPath, name: notificationURLName, setProperty: notificationURLSet, should: true, guard: guard},
	}
	for _, target := range targets {
		before, err := target.read(ctx, target.optional)
		if err != nil {
			t.Errorf("%s initial read: %v", target.label, err)
			return err
		}
		target.before = before
		if target.optional && before.property == nil {
			target.skip = true
			t.Notef("%s is absent; sharee resharing is not assumed", target.label)
		}
	}
	guard.cl = t.Client2
	guard.path = principalPath
	guard.originalHref, err = strictSharingSingleHref(targets[len(targets)-1].before.property)
	if err != nil {
		return err
	}
	guard.originalResolved, err = strictSharingResolvePath(t.Client2, principalPath, guard.originalHref)
	if err != nil {
		return err
	}
	if err := strictSharingAllprop(ctx, t, t.Client, ownerPath, "19h.4a owner calendar", inviteName, modesName); err != nil {
		return err
	}
	if err := strictSharingAllprop(ctx, t, t.Client2, mountPath, "19h.4a sharee calendar", inviteName, modesName, sharedURLName); err != nil {
		return err
	}
	if err := strictSharingAllprop(ctx, t, t.Client2, notificationHref, "19h.4a notification", notificationTypeName); err != nil {
		return err
	}
	if err := strictSharingAllprop(ctx, t, t.Client2, principalPath, "19h.4a principal", notificationURLName); err != nil {
		return err
	}
	for _, target := range targets {
		if target.skip {
			continue
		}
		for _, remove := range []bool{false, true} {
			if err := target.attempt(ctx, t, remove); err != nil {
				return err
			}
		}
	}
	if guard.dirty {
		if err := guard.restore(ctx, t); err != nil {
			t.Errorf("19h.4a final notification-URL restoration: %v", err)
			return err
		}
	}
	if err := strictSharingFlowCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.4a cleanup: %v", err)
		return err
	}
	flow.cleaned = true
	return nil
}
