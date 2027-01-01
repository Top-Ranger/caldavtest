package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictShareeRecipient struct {
	name          string
	cl            *client.Client
	address       string
	principal     string
	home          string
	notifications string
	baseline      map[string]bool
	homeBaseline  map[string]bool
	owned         map[string]bool
}

type strictShareeNotification struct {
	href   string
	body   string
	uid    string
	status string
	access string
}

type strictShareeInstruction struct {
	recipient *strictShareeRecipient
	mode      string
	remove    bool
}

type strictShareeChange struct {
	recipient *strictShareeRecipient
	kind      string
}

type strictShareeExpectation struct {
	recipient *strictShareeRecipient
	status    string
	access    string
	uids      map[string]bool
}

type strictShareeProfileFlow struct {
	label              string
	calendar           string
	token              string
	ownerPath          string
	ownerNotifications string
	ownerBaseline      map[string]bool
	ownerOwned         map[string]bool
	recipients         []*strictShareeRecipient
	inviteUIDs         map[string]map[string]bool
	cleaned            bool
}

func strictShareeOperationLabel(flow *strictShareeProfileFlow) string {
	if flow.label != "" {
		return flow.label
	}
	return "19h.5a"
}

type strictShareeInviteState struct {
	status string
	access string
	found  bool
}

func strictShareePrincipalProperty(ctx context.Context, cl *client.Client, principal, space, local, body string) (string, error) {
	root, err := strictSharingPropfindRoot(ctx, cl, principal, dav.PropfindBody(false, body), "0")
	if err != nil {
		return "", err
	}
	response := strictXMLResponse(root, principal)
	if response == nil {
		return "", fmt.Errorf("principal PROPFIND omitted %s", principal)
	}
	property := strictXMLProperty(response, space, local, 200)
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) == 0 {
		return "", nil
	}
	value := strings.TrimSpace(strictXMLText(hrefs[0]))
	if value == "" {
		return "", fmt.Errorf("principal %s contains an empty href", local)
	}
	return value, nil
}

func strictShareeThirdDiscovery(ctx context.Context, t *harness.T) (*strictShareeRecipient, error) {
	if t.Client3 == nil {
		return nil, sharingUnsupported("third user is unavailable")
	}
	basePath, err := strictSharingBasePath(t.Client3)
	if err != nil {
		return nil, err
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client3, basePath, dav.PropfindBody(false, "<D:current-user-principal/>"), "0")
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, basePath)
	if response == nil {
		return nil, fmt.Errorf("third-user principal discovery omitted %s", basePath)
	}
	principal, err := strictSharingSingleHref(strictXMLProperty(response, davNamespace, "current-user-principal", 200))
	if err != nil {
		return nil, err
	}
	principalPath, err := strictSharingResolvePath(t.Client3, "/", principal)
	if err != nil {
		return nil, err
	}
	address, err := strictShareePrincipalProperty(ctx, t.Client3, principalPath, caldavNamespace, "calendar-user-address-set", `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, err
	}
	home, err := strictShareePrincipalProperty(ctx, t.Client3, principalPath, caldavNamespace, "calendar-home-set", `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, err
	}
	notifications, err := strictSharingNotificationURL(ctx, t.Client3, principalPath)
	if err != nil {
		return nil, err
	}
	if address == "" || home == "" || notifications == "" {
		return nil, sharingUnsupported("third-user address, home, or notification collection is unavailable")
	}
	homePath, err := strictSharingResolvePath(t.Client3, "/", home)
	if err != nil {
		return nil, err
	}
	return &strictShareeRecipient{name: "third", cl: t.Client3, address: address, principal: principalPath, home: homePath, notifications: notifications, owned: map[string]bool{}}, nil
}

func strictShareeRecipients(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment) ([]*strictShareeRecipient, error) {
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil {
		return nil, err
	}
	principalPath, err := strictSharingResolvePath(t.Client2, "/", principal)
	if err != nil {
		return nil, err
	}
	homePath, err := strictSharingResolvePath(t.Client2, "/", env.home)
	if err != nil {
		return nil, err
	}
	second := &strictShareeRecipient{name: "second", cl: t.Client2, address: env.sharee, principal: principalPath, home: homePath, notifications: env.shareeNotifications, owned: map[string]bool{}}
	third, err := strictShareeThirdDiscovery(ctx, t)
	if err != nil {
		return nil, err
	}
	if strictSameHref(second.address, third.address) || strictHrefPath(second.principal) == strictHrefPath(third.principal) || strictHrefPath(second.home) == strictHrefPath(third.home) || strictHrefPath(second.notifications) == strictHrefPath(third.notifications) {
		return nil, sharingUnsupported("second and third user discovery are not distinct")
	}
	return []*strictShareeRecipient{second, third}, nil
}

func strictShareeHomeMembers(ctx context.Context, cl *client.Client, home string) (map[string]bool, error) {
	root, err := strictSharingPropfindRoot(ctx, cl, home, dav.PropfindBody(false, "<D:resourcetype/>", `<CS:shared-url xmlns:CS="`+csNS+`"/>`), "1")
	if err != nil {
		return nil, err
	}
	members := map[string]bool{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("sharee home returned an empty href")
		}
		candidate, err := strictSharingResolvePath(cl, home, href)
		if err != nil {
			return nil, err
		}
		members[candidate] = true
	}
	return members, nil
}

func strictShareeAccess(document *strictSharingNotificationDocument) (string, error) {
	access := strictXMLFirst(document.typeChild, calendarserverNS, "access")
	if access == nil || len(access.Children) != 1 || strings.TrimSpace(access.Text) != "" {
		return "", fmt.Errorf("invite-notification has an invalid access shape")
	}
	child := access.Children[0]
	if child.Name.Space != calendarserverNS || child.Name.Local != "read" && child.Name.Local != "read-write" || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return "", fmt.Errorf("invite-notification has an invalid access value")
	}
	return child.Name.Local, nil
}

func strictShareeSnapshot(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, recipient *strictShareeRecipient) ([]strictShareeNotification, error) {
	resources, err := strictSharingNotificationResources(ctx, recipient.cl, recipient.notifications)
	if err != nil {
		return nil, err
	}
	var notifications []strictShareeNotification
	for _, resource := range resources {
		if recipient.baseline[resource.href] {
			continue
		}
		response, err := strictSharingRequest(ctx, recipient.cl, "GET", resource.href, nil, "")
		if err != nil {
			return nil, err
		}
		if response.Status == http.StatusNotFound {
			continue
		}
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("notification GET %s returned HTTP %d", resource.href, response.Status)
		}
		body := string(response.Body)
		if !strings.Contains(body, flow.token) {
			continue
		}
		recipient.owned[resource.href] = true
		document, err := strictSharingParseNotification(response.Body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", resource.href, err)
		}
		if document.typeName != "invite-notification" {
			continue
		}
		if err := strictSharingCompareNotificationType(document, resource.property); err != nil {
			return nil, fmt.Errorf("%s: %w", resource.href, err)
		}
		host, err := strictSharingResolvePath(recipient.cl, recipient.notifications, document.hostURL)
		if err != nil || strictHrefPath(host) != strictHrefPath(flow.ownerPath) {
			return nil, fmt.Errorf("%s has a different hosturl %q", resource.href, document.hostURL)
		}
		hrefs := strictXMLChildren(document.typeChild, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return nil, fmt.Errorf("%s has an invalid sharee href", resource.href)
		}
		if !strictSameHref(strictXMLText(hrefs[0]), recipient.address) {
			t.Notef("%s server canonicalized %s recipient address to %s", flow.token, recipient.name, strictXMLText(hrefs[0]))
		}
		access, err := strictShareeAccess(document)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", resource.href, err)
		}
		notifications = append(notifications, strictShareeNotification{href: resource.href, body: body, uid: document.uid, status: document.status, access: access})
	}
	return notifications, nil
}

func strictShareeNotificationMap(notifications []strictShareeNotification) map[string]string {
	out := map[string]string{}
	for _, notification := range notifications {
		out[notification.href] = notification.body
	}
	return out
}

func strictShareeNewNotifications(before map[string]string, after []strictShareeNotification) []strictShareeNotification {
	var out []strictShareeNotification
	for _, notification := range after {
		if body, ok := before[notification.href]; !ok || body != notification.body {
			out = append(out, notification)
		}
	}
	return out
}

func strictShareeMatches(notification strictShareeNotification, expectation strictShareeExpectation) bool {
	if notification.status != expectation.status || expectation.access != "" && notification.access != expectation.access {
		return false
	}
	return len(expectation.uids) == 0 || expectation.uids[notification.uid]
}

func strictShareeInstructionBody(instructions []strictShareeInstruction) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><CS:share xmlns:CS="` + csNS + `" xmlns:D="DAV:">`)
	for _, instruction := range instructions {
		if instruction.remove {
			body.WriteString(`<CS:remove><D:href>` + xmlEsc(instruction.recipient.address) + `</D:href></CS:remove>`)
			continue
		}
		body.WriteString(`<CS:set><D:href>` + xmlEsc(instruction.recipient.address) + `</D:href><CS:common-name>` + xmlEsc(instruction.recipient.name) + `</CS:common-name><CS:` + instruction.mode + `/></CS:set>`)
	}
	body.WriteString(`</CS:share>`)
	return []byte(body.String())
}

func strictShareeReadInviteState(ctx context.Context, t *harness.T, calendar string, recipient *strictShareeRecipient) (strictShareeInviteState, error) {
	status, access, found, err := csInviteUserState(ctx, t, calendar, recipient.address)
	return strictShareeInviteState{status: status, access: access, found: found}, err
}

func strictShareeApply(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, instructions []strictShareeInstruction, changes []strictShareeChange, unchanged []*strictShareeRecipient) error {
	label := strictShareeOperationLabel(flow)
	beforeNotifications := map[string]map[string]string{}
	beforeStates := map[string]strictShareeInviteState{}
	for _, recipient := range flow.recipients {
		notifications, err := strictShareeSnapshot(ctx, t, flow, recipient)
		if err != nil {
			return err
		}
		beforeNotifications[recipient.name] = strictShareeNotificationMap(notifications)
	}
	for _, instruction := range instructions {
		if _, ok := beforeStates[instruction.recipient.name]; ok {
			continue
		}
		state, err := strictShareeReadInviteState(ctx, t, flow.calendar, instruction.recipient)
		if err != nil {
			return err
		}
		beforeStates[instruction.recipient.name] = state
	}
	if err := strictSharingPostOwner(ctx, t, flow.calendar, strictShareeInstructionBody(instructions), strictShareeOperationLabel(flow)+" "+flow.token+" CS:share"); err != nil {
		return err
	}
	expectations := []strictShareeExpectation{}
	for _, change := range changes {
		before := beforeStates[change.recipient.name]
		after, err := strictShareeReadInviteState(ctx, t, flow.calendar, change.recipient)
		if err != nil {
			return err
		}
		switch change.kind {
		case "add":
			if before.found || !after.found {
				t.Errorf("%s add transition for %s was not observed", label, change.recipient.name)
				return fmt.Errorf("invalid add transition")
			}
			expectations = append(expectations, strictShareeExpectation{recipient: change.recipient, status: after.status, access: after.access})
		case "modify":
			if !before.found || !after.found || before.status == after.status && before.access == after.access {
				t.Errorf("%s modify transition for %s was not observed", label, change.recipient.name)
				return fmt.Errorf("invalid modify transition")
			}
			expectations = append(expectations, strictShareeExpectation{recipient: change.recipient, status: after.status, access: after.access})
		case "remove":
			if !before.found || after.found {
				t.Errorf("%s remove transition for %s was not observed", label, change.recipient.name)
				return fmt.Errorf("invalid remove transition")
			}
			expectations = append(expectations, strictShareeExpectation{recipient: change.recipient, status: "invite-deleted", uids: flow.inviteUIDs[change.recipient.name]})
		}
	}
	for _, recipient := range unchanged {
		before := beforeStates[recipient.name]
		after, err := strictShareeReadInviteState(ctx, t, flow.calendar, recipient)
		if err != nil {
			return err
		}
		if before != after {
			t.Errorf("%s unchanged profile changed %s invite state", label, recipient.name)
			return fmt.Errorf("unchanged profile changed invite state")
		}
	}
	var afterNotifications map[string][]strictShareeNotification
	for attempt := 0; attempt < 3; attempt++ {
		afterNotifications = map[string][]strictShareeNotification{}
		for _, recipient := range flow.recipients {
			notifications, err := strictShareeSnapshot(ctx, t, flow, recipient)
			if err != nil {
				return err
			}
			afterNotifications[recipient.name] = notifications
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	for _, recipient := range flow.recipients {
		events := strictShareeNewNotifications(beforeNotifications[recipient.name], afterNotifications[recipient.name])
		matched := map[int]bool{}
		for _, expectation := range expectations {
			if expectation.recipient != recipient {
				continue
			}
			count := 0
			for eventIndex, event := range events {
				if strictShareeMatches(event, expectation) {
					count++
					matched[eventIndex] = true
				}
			}
			if count == 0 {
				t.Errorf("%s MUST notification missing for %s status %s access %s", label, recipient.name, expectation.status, expectation.access)
				return fmt.Errorf("missing changed-sharee notification")
			}
			if count > 1 {
				t.Notef("%s duplicate changed-sharee notifications for %s status %s: %d", label, recipient.name, expectation.status, count)
			}
		}
		for eventIndex, event := range events {
			if matched[eventIndex] {
				continue
			}
			t.Notef("%s SHOULD NOT/unmatched notification for %s status %s access %s href %s", label, recipient.name, event.status, event.access, event.href)
		}
	}
	return nil
}

func strictShareeCleanupHome(ctx context.Context, flow *strictShareeProfileFlow, recipient *strictShareeRecipient) error {
	label := strictShareeOperationLabel(flow)
	root, err := strictSharingPropfindRoot(ctx, recipient.cl, recipient.home, dav.PropfindBody(false, "<D:resourcetype/>", `<CS:shared-url xmlns:CS="`+csNS+`"/>`), "1")
	if err != nil {
		return err
	}
	var first error
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return fmt.Errorf("sharee home cleanup returned an empty href")
		}
		candidate, err := strictSharingResolvePath(recipient.cl, recipient.home, href)
		if err != nil {
			return err
		}
		if recipient.homeBaseline[candidate] || strictHrefPath(candidate) == strictHrefPath(recipient.home) {
			continue
		}
		sharedURL := strictXMLProperty(response, calendarserverNS, "shared-url", 200)
		raw, err := strictSharingSingleHref(sharedURL)
		if err != nil {
			if strictXMLFirst(strictXMLProperty(response, davNamespace, "resourcetype", 200), calendarserverNS, "shared") != nil {
				if first == nil {
					first = fmt.Errorf("new shared mount %s has no correlated shared-url", candidate)
				}
			}
			continue
		}
		resolved, err := strictSharingResolvePath(recipient.cl, candidate, raw)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if strictHrefPath(resolved) != strictHrefPath(flow.ownerPath) && !strings.Contains(raw, flow.token) {
			continue
		}
		if err := strictSharingDeleteVerified(ctx, recipient.cl, candidate, label+" instant mount "+candidate); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func strictShareeCleanup(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow) error {
	label := strictShareeOperationLabel(flow)
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, recipient := range flow.recipients {
		record(strictShareeCleanupHome(ctx, flow, recipient))
	}
	record(strictSharingDeleteVerified(ctx, t.Client, flow.ownerPath, label+" owner calendar"))
	record(strictSharingCleanupNotifications(ctx, t.Client, flow.ownerNotifications, flow.ownerBaseline, flow.ownerOwned, flow.token, label+" owner"))
	for _, recipient := range flow.recipients {
		record(strictSharingCleanupNotifications(ctx, recipient.cl, recipient.notifications, recipient.baseline, recipient.owned, flow.token, label+" "+recipient.name))
	}
	if first == nil {
		flow.cleaned = true
	}
	return first
}

func strictShareeProfileRun(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications string, profile string) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharee-notifications-"+profile, "VEVENT")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return err
	}
	flow := &strictShareeProfileFlow{calendar: calendar, token: t.Fixtures.Path("strict-sharee-notifications-" + profile), ownerPath: ownerPath, ownerNotifications: ownerNotifications, ownerOwned: map[string]bool{}, recipients: recipients}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := harness.CleanupContext(ctx, 20*time.Second)
		defer cancel()
		if err := strictShareeCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.5a deferred cleanup: %v", err)
		}
	}()
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, ownerNotifications)
	if err != nil {
		return err
	}
	flow.ownerBaseline = strictSharingNotificationBaseline(ownerResources)
	for _, recipient := range flow.recipients {
		recipient.owned = map[string]bool{}
		resources, err := strictSharingNotificationResources(ctx, recipient.cl, recipient.notifications)
		if err != nil {
			return err
		}
		recipient.baseline = strictSharingNotificationBaseline(resources)
		recipient.homeBaseline, err = strictShareeHomeMembers(ctx, recipient.cl, recipient.home)
		if err != nil {
			return err
		}
	}
	second, third := flow.recipients[0], flow.recipients[1]
	addBoth := []strictShareeInstruction{{recipient: second, mode: "read-write"}, {recipient: third, mode: "read-write"}}
	changes := []strictShareeChange{{recipient: second, kind: "add"}, {recipient: third, kind: "add"}}
	if err := strictShareeApply(ctx, t, flow, addBoth, changes, nil); err != nil {
		return err
	}
	var unchanged []strictShareeInstruction
	if profile == "multi-add" {
		unchanged = []strictShareeInstruction{{recipient: second, mode: "read-write"}, {recipient: third, mode: "read-write"}}
		if err := strictShareeApply(ctx, t, flow, unchanged, nil, []*strictShareeRecipient{second, third}); err != nil {
			return err
		}
	} else {
		modifyRemove := []strictShareeInstruction{{recipient: second, mode: "read"}, {recipient: third, remove: true}}
		changes = []strictShareeChange{{recipient: second, kind: "modify"}, {recipient: third, kind: "remove"}}
		if err := strictShareeApply(ctx, t, flow, modifyRemove, changes, nil); err != nil {
			return err
		}
		unchanged = []strictShareeInstruction{{recipient: second, mode: "read"}, {recipient: third, remove: true}}
		if err := strictShareeApply(ctx, t, flow, unchanged, nil, []*strictShareeRecipient{second, third}); err != nil {
			return err
		}
	}
	if err := strictShareeCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.5a cleanup: %v", err)
		return err
	}
	return nil
}

func strictShareeNotificationsRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	recipients, err := strictShareeRecipients(ctx, t, env)
	if err != nil {
		return err
	}
	for _, profile := range []string{"multi-add", "modify-remove"} {
		if err := strictShareeProfileRun(ctx, t, recipients, env.ownerNotifications, profile); err != nil {
			return err
		}
	}
	return nil
}
