package groups

import (
	"context"
	"fmt"
	"net/http"
	pathpkg "path"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictSharingTransferCleanup struct {
	flow          *strictSharingNotificationFlow
	owner         []string
	mounts        []string
	notifications []string
	principals    []string
	guards        []*strictSharingNotificationURLGuard
	cleaned       bool
}

type strictSharingTransferResource struct {
	label      string
	kind       string
	cl         *client.Client
	source     string
	parent     string
	collection bool
	required   bool
	should     bool
	targets    []*strictSharingProtectedTarget
}

func (cleanup *strictSharingTransferCleanup) addGuard(guard *strictSharingNotificationURLGuard) {
	cleanup.guards = append(cleanup.guards, guard)
}

func (cleanup *strictSharingTransferCleanup) track(t *harness.T, kind, path string) {
	switch kind {
	case "owner":
		t.Fixtures.Track(path)
		cleanup.owner = append(cleanup.owner, path)
	case "mount":
		cleanup.mounts = append(cleanup.mounts, path)
	case "notification":
		cleanup.flow.shareeOwned[path] = true
		cleanup.notifications = append(cleanup.notifications, path)
	case "principal":
		cleanup.principals = append(cleanup.principals, path)
	}
}

func (cleanup *strictSharingTransferCleanup) destination(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, method string) (string, bool, error) {
	name := cleanup.flow.token + "-" + resource.kind + "-" + strings.ToLower(method)
	path := fixtures.JoinPath(resource.parent, name)
	path, err := strictSharingResolvePath(resource.cl, "/", path)
	if err != nil {
		return "", false, err
	}
	if err := strictNotificationAbsent(ctx, resource.cl, path); err != nil {
		if resource.kind == "principal" {
			response, probeErr := strictSharingRequest(ctx, resource.cl, "GET", path, nil, "")
			if probeErr == nil && response.Status == http.StatusForbidden {
				t.Notef("SHOULD: 19h.4b %s %s destination namespace refused the preflight with HTTP 403", resource.label, method)
				return "", false, nil
			}
		}
		t.Errorf("19h.4b %s %s destination preflight: %v", resource.label, method, err)
		return "", false, err
	}
	cleanup.track(t, resource.kind, path)
	return path, true, nil
}

func strictSharingTransferDeletePaths(ctx context.Context, cl *client.Client, paths *[]string, label string) error {
	var first error
	remaining := (*paths)[:0]
	for _, path := range *paths {
		if err := strictSharingDeleteVerified(ctx, cl, path, label+" "+path); err != nil {
			if first == nil {
				first = err
			}
			remaining = append(remaining, path)
		}
	}
	*paths = remaining
	return first
}

func (cleanup *strictSharingTransferCleanup) cleanupResources(ctx context.Context, t *harness.T) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, guard := range cleanup.guards {
		if guard.dirty {
			record(guard.restore(ctx, t))
		}
	}
	record(strictSharingTransferDeletePaths(ctx, t.Client2, &cleanup.principals, "19h.4b principal destination"))
	record(strictSharingTransferDeletePaths(ctx, t.Client2, &cleanup.notifications, "19h.4b notification destination"))
	record(strictSharingTransferDeletePaths(ctx, t.Client2, &cleanup.mounts, "19h.4b mount destination"))
	record(strictSharingTransferDeletePaths(ctx, t.Client, &cleanup.owner, "19h.4b owner destination"))
	if !cleanup.flow.cleaned {
		err := strictSharingFlowCleanup(ctx, t, cleanup.flow)
		record(err)
		if err == nil {
			cleanup.flow.cleaned = true
		}
	}
	if first == nil && cleanup.flow.cleaned {
		cleanup.cleaned = true
	}
	return first
}

func strictSharingTransferDo(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, method, source, destination string) (*client.Response, error) {
	headers := map[string]string{
		"Destination": strings.TrimSuffix(resource.cl.Root(), "/") + "/" + strings.TrimPrefix(destination, "/"),
		"Overwrite":   "F",
	}
	if resource.collection {
		headers["Depth"] = "infinity"
		if method == "COPY" {
			headers["Depth"] = "0"
		}
	}
	response, err := resource.cl.Do(ctx, client.Request{Method: method, Path: source, Headers: headers, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, "19h.4b "+resource.label+" "+method, response)
	return response, nil
}

func strictSharingTransferRefused(t *harness.T, resource *strictSharingTransferResource, method string, response *client.Response) bool {
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		if resource.should {
			t.Notef("SHOULD: %s %s was refused with HTTP %d", resource.label, method, response.Status)
		} else {
			t.Notef("%s %s refusal recorded with HTTP %d; verifying rollback for this profile", resource.label, method, response.Status)
		}
		return true
	}
	return false
}

func strictSharingTransferSuccess(t *harness.T, resource *strictSharingTransferResource, method string, response *client.Response) bool {
	if response.Status == http.StatusCreated || response.Status == http.StatusNoContent {
		return true
	}
	t.Errorf("19h.4b %s %s returned HTTP %d, want 201 or 204", resource.label, method, response.Status)
	return false
}

func strictSharingTransferStatesEqual(before, after strictSharingProtectedState, document bool) bool {
	return strictNotificationXMLEqual(before.property, after.property) && (!document || strictNotificationXMLEqual(before.document, after.document))
}

func strictSharingTransferCheckSource(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, path, label string, guard *strictSharingNotificationURLGuard) error {
	for _, target := range resource.targets {
		if target.skip {
			continue
		}
		current := *target
		current.path = path
		state, err := current.read(ctx, true)
		if err != nil {
			return err
		}
		if strictSharingTransferStatesEqual(target.before, state, target.document) {
			continue
		}
		t.Errorf("%s changed source %s", label, strictSharingPropertyLabel(target.name))
		if guard != nil {
			guard.dirty = true
			if err := guard.restore(ctx, t); err != nil {
				t.Errorf("%s source restoration: %v", label, err)
			}
		}
		return fmt.Errorf("%s changed source %s", label, strictSharingPropertyLabel(target.name))
	}
	return nil
}

func strictSharingTransferCheckRefusal(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, method, source, destination string, guard *strictSharingNotificationURLGuard) error {
	if err := strictNotificationAbsent(ctx, resource.cl, destination); err != nil {
		t.Errorf("19h.4b %s refused %s destination absence: %v", resource.label, method, err)
		return err
	}
	return strictSharingTransferCheckSource(ctx, t, resource, source, "19h.4b "+resource.label+" refused "+method+" source", guard)
}

func strictSharingTransferDeadControl(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, path, label, token string) (bool, error) {
	name := strictSharingPropertyName{space: testNamespace, local: "sharing-transfer-probe"}
	property := `<X:sharing-transfer-probe xmlns:X="` + testNamespace + `">` + xmlEsc(token) + `</X:sharing-transfer-probe>`
	response, err := strictSharingRequest(ctx, resource.cl, "PROPPATCH", path, dav.PropPatchSetBody(property), "")
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" dead-property control", response)
	accepted := false
	if response.Status == http.StatusMultiStatus {
		ms, err := dav.ParseMultistatus(response.Body)
		if err != nil {
			return false, err
		}
		responseNode := strictResponse(t, ms, path, label+" dead-property control")
		if responseNode == nil {
			return false, fmt.Errorf("dead-property control response omitted %s", path)
		}
		propstat := strictPropstat(responseNode, name.space, name.local)
		if propstat == nil {
			return false, fmt.Errorf("dead-property control response omitted %s", name.local)
		}
		code, err := dav.StatusCode(propstat.Status)
		if err != nil {
			return false, err
		}
		if code >= 200 && code < 300 {
			accepted = true
		} else if code < 400 || code >= 500 {
			return false, fmt.Errorf("dead-property control propstat returned HTTP %d", code)
		}
	} else if response.Status >= 200 && response.Status < 300 {
		accepted = true
	} else if response.Status < 400 || response.Status >= 500 {
		return false, fmt.Errorf("dead-property control returned HTTP %d", response.Status)
	}
	if !accepted {
		return false, nil
	}
	root, err := strictSharingPropfindRoot(ctx, resource.cl, path, dav.PropfindBody(false, `<X:sharing-transfer-probe xmlns:X="`+testNamespace+`"/>`), "0")
	if err != nil {
		return false, err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		return false, fmt.Errorf("dead-property control read-back omitted %s", path)
	}
	properties, err := strictSharingSuccessfulProperties(responseNode, name)
	if err != nil {
		return false, err
	}
	if len(properties) != 1 || strictXMLText(properties[0]) != token {
		return false, fmt.Errorf("dead-property control read-back did not preserve its value")
	}
	return true, nil
}

func strictSharingTransferCheckDestination(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, path, label string, cleanup *strictSharingTransferCleanup) error {
	var destinations []*strictSharingProtectedTarget
	for _, target := range resource.targets {
		if target.skip {
			continue
		}
		destination := *target
		destination.path = path
		destination.label = label + " " + strictSharingPropertyLabel(target.name)
		destination.before = strictSharingProtectedState{}
		destination.guard = nil
		state, err := destination.read(ctx, true)
		if err != nil {
			t.Errorf("%s read-back: %v", destination.label, err)
			return err
		}
		preserved := strictSharingTransferStatesEqual(target.before, state, target.document)
		preservationShould := resource.should || target.preservationShould
		if !preserved {
			if !preservationShould {
				t.Errorf("%s did not preserve %s", label, strictSharingPropertyLabel(target.name))
				return fmt.Errorf("%s did not preserve %s", label, strictSharingPropertyLabel(target.name))
			}
			t.Notef("SHOULD: %s did not preserve %s", label, strictSharingPropertyLabel(target.name))
		}
		if state.property == nil {
			if preservationShould {
				continue
			}
			t.Errorf("%s omitted %s", label, strictSharingPropertyLabel(target.name))
			return fmt.Errorf("%s omitted %s", label, strictSharingPropertyLabel(target.name))
		}
		destination.before = state
		destinations = append(destinations, &destination)
	}
	control, err := strictSharingTransferDeadControl(ctx, t, resource, path, label, cleanup.flow.token)
	if err != nil {
		t.Errorf("%s dead-property control: %v", label, err)
		return err
	}
	if !control {
		t.Notef("%s dead-property control was refused; protected-property write behavior was not assessed", label)
		return nil
	}
	for _, destination := range destinations {
		if resource.should {
			guard := &strictSharingNotificationURLGuard{cl: resource.cl, path: path}
			guard.originalHref, err = strictSharingSingleHref(destination.before.property)
			if err != nil {
				return err
			}
			guard.originalResolved, err = strictSharingResolvePath(resource.cl, path, guard.originalHref)
			if err != nil {
				return err
			}
			destination.guard = guard
			cleanup.addGuard(guard)
		}
		if err := destination.attempt(ctx, t, true); err != nil {
			return err
		}
	}
	return nil
}

func strictSharingTransferResourceRun(ctx context.Context, t *harness.T, resource *strictSharingTransferResource, cleanup *strictSharingTransferCleanup) (int, error) {
	for _, target := range resource.targets {
		before, err := target.read(ctx, target.optional)
		if err != nil {
			t.Errorf("19h.4b %s initial read: %v", resource.label, err)
			return 0, err
		}
		target.before = before
		if target.optional && before.property == nil {
			target.skip = true
			t.Notef("19h.4b %s %s is absent; no preservation profile is assumed", resource.label, strictSharingPropertyLabel(target.name))
		}
	}
	var sourceGuard *strictSharingNotificationURLGuard
	if resource.should {
		for _, target := range resource.targets {
			if target.name.local != "notification-URL" || target.before.property == nil {
				continue
			}
			sourceGuard = &strictSharingNotificationURLGuard{cl: resource.cl, path: resource.source}
			var err error
			sourceGuard.originalHref, err = strictSharingSingleHref(target.before.property)
			if err != nil {
				return 0, err
			}
			sourceGuard.originalResolved, err = strictSharingResolvePath(resource.cl, resource.source, sourceGuard.originalHref)
			if err != nil {
				return 0, err
			}
			cleanup.addGuard(sourceGuard)
		}
	}
	copyPath, usable, err := cleanup.destination(ctx, t, resource, "COPY")
	if err != nil {
		return 0, err
	}
	if !usable {
		return 0, nil
	}
	response, err := strictSharingTransferDo(ctx, t, resource, "COPY", resource.source, copyPath)
	if err != nil {
		return 0, err
	}
	if strictSharingTransferRefused(t, resource, "COPY", response) {
		if err := strictSharingTransferCheckRefusal(ctx, t, resource, "COPY", resource.source, copyPath, sourceGuard); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if !strictSharingTransferSuccess(t, resource, "COPY", response) {
		return 0, fmt.Errorf("%s COPY failed", resource.label)
	}
	if err := strictSharingTransferCheckSource(ctx, t, resource, resource.source, "19h.4b "+resource.label+" COPY", sourceGuard); err != nil {
		return 0, err
	}
	if err := strictSharingTransferCheckDestination(ctx, t, resource, copyPath, "19h.4b "+resource.label+" COPY destination", cleanup); err != nil {
		return 0, err
	}
	verified := 0
	if resource.required {
		verified = 1
	}
	movePath, usable, err := cleanup.destination(ctx, t, resource, "MOVE")
	if err != nil {
		return verified, err
	}
	if !usable {
		return verified, nil
	}
	response, err = strictSharingTransferDo(ctx, t, resource, "MOVE", copyPath, movePath)
	if err != nil {
		return verified, err
	}
	if strictSharingTransferRefused(t, resource, "MOVE", response) {
		if err := strictSharingTransferCheckRefusal(ctx, t, resource, "MOVE", copyPath, movePath, nil); err != nil {
			return verified, err
		}
		return verified, nil
	}
	if !strictSharingTransferSuccess(t, resource, "MOVE", response) {
		return verified, fmt.Errorf("%s MOVE failed", resource.label)
	}
	if err := strictNotificationAbsent(ctx, resource.cl, copyPath); err != nil {
		t.Errorf("19h.4b %s MOVE source remains: %v", resource.label, err)
		return verified, err
	}
	if err := strictSharingTransferCheckSource(ctx, t, resource, resource.source, "19h.4b "+resource.label+" MOVE original", sourceGuard); err != nil {
		return verified, err
	}
	if err := strictSharingTransferCheckDestination(ctx, t, resource, movePath, "19h.4b "+resource.label+" MOVE destination", cleanup); err != nil {
		return verified, err
	}
	if resource.required {
		verified++
	}
	return verified, nil
}

func strictSharingTransferRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharing-transfer", "VEVENT")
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
		env: env, calendar: calendar, token: t.Fixtures.Path("strict-sharing-transfer"),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{},
		ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	cleanup := &strictSharingTransferCleanup{flow: flow}
	defer func() {
		if cleanup.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := cleanup.cleanupResources(cleanupCtx, t); err != nil {
			t.Errorf("19h.4b deferred cleanup: %v", err)
		}
	}()
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read-write"), "19h.4b fixture CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.4b owner invite does not list the sharee")
		return fmt.Errorf("19h.4b owner invite is missing the sharee")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, notificationHref, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("19h.4b fixture notification: %v", err)
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingReply(ctx, t, flow, invitation.uid, "accept"); err != nil {
			return err
		}
	} else {
		t.Notef("19h.4b server uses the instant-accepted profile")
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
	ownerParent, err := strictSharingResolvePath(t.Client, "/", t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	mountParent, err := strictSharingResolvePath(t.Client2, "/", env.home)
	if err != nil {
		return err
	}
	notificationParent, err := strictSharingResolvePath(t.Client2, "/", env.shareeNotifications)
	if err != nil {
		return err
	}
	principalParent := pathpkg.Dir(strings.TrimSuffix(principalPath, "/"))
	inviteName := strictSharingPropertyName{space: calendarserverNS, local: "invite"}
	modesName := strictSharingPropertyName{space: calendarserverNS, local: "allowed-sharing-modes"}
	sharedURLName := strictSharingPropertyName{space: calendarserverNS, local: "shared-url"}
	notificationTypeName := strictSharingPropertyName{space: calendarserverNS, local: "notificationtype"}
	notificationURLName := strictSharingPropertyName{space: calendarserverNS, local: "notification-URL"}
	resources := []*strictSharingTransferResource{
		{label: "owner calendar", kind: "owner", cl: t.Client, source: ownerPath, parent: ownerParent, collection: true, required: true, targets: []*strictSharingProtectedTarget{
			{cl: t.Client, path: ownerPath, name: inviteName, preservationShould: true},
			{cl: t.Client, path: ownerPath, name: modesName},
		}},
		{label: "sharee mount", kind: "mount", cl: t.Client2, source: mountPath, parent: mountParent, collection: true, required: true, targets: []*strictSharingProtectedTarget{
			{cl: t.Client2, path: mountPath, name: inviteName},
			{cl: t.Client2, path: mountPath, name: modesName, optional: true},
			{cl: t.Client2, path: mountPath, name: sharedURLName},
		}},
		{label: "notification", kind: "notification", cl: t.Client2, source: notificationHref, parent: notificationParent, required: true, targets: []*strictSharingProtectedTarget{
			{cl: t.Client2, path: notificationHref, name: notificationTypeName, document: true},
		}},
		{label: "principal notification-URL", kind: "principal", cl: t.Client2, source: principalPath, parent: principalParent, collection: true, should: true, targets: []*strictSharingProtectedTarget{
			{cl: t.Client2, path: principalPath, name: notificationURLName, should: true},
		}},
	}
	verified := 0
	for _, resource := range resources {
		count, err := strictSharingTransferResourceRun(ctx, t, resource, cleanup)
		if err != nil {
			return err
		}
		verified += count
	}
	if verified == 0 {
		return sharingUnsupported("all required COPY/MOVE fixture profiles were refused")
	}
	t.Notef("19h.4b verified %d required COPY/MOVE destination profiles", verified)
	if err := cleanup.cleanupResources(ctx, t); err != nil {
		t.Errorf("19h.4b cleanup: %v", err)
		return err
	}
	return nil
}
