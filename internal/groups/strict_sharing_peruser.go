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

type strictSharingPerUserProperty struct {
	name   strictSharingPropertyName
	owner  string
	sharee string
}

type strictSharingPerUserProfile struct {
	name string
	mode string
}

func strictSharingPerUserProperties() []strictSharingPerUserProperty {
	return []strictSharingPerUserProperty{
		{name: strictSharingPropertyName{space: davNamespace, local: "displayname"}, owner: "Owner calendar", sharee: "Sharee calendar"},
		{name: strictSharingPropertyName{space: caldavNamespace, local: "calendar-description"}, owner: "Owner description", sharee: "Sharee description"},
		{name: strictSharingPropertyName{space: caldavNamespace, local: "schedule-calendar-transp"}, owner: "opaque", sharee: "transparent"},
		{name: strictSharingPropertyName{space: appleICALNamespace, local: "calendar-color"}, owner: "#112233FF", sharee: "#445566FF"},
	}
}

func strictSharingPerUserSetXML(name strictSharingPropertyName, value string) string {
	prefix, namespace := strictSharingPropertyXMLName(name)
	if name.space == caldavNamespace && name.local == "schedule-calendar-transp" && (value == "opaque" || value == "transparent") {
		return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `"><` + prefix + `:` + value + `/></` + prefix + `:` + name.local + `>`
	}
	return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `">` + xmlEsc(value) + `</` + prefix + `:` + name.local + `>`
}

func strictSharingPerUserRead(ctx context.Context, cl *client.Client, path string, name strictSharingPropertyName) (string, bool, error) {
	property, err := strictSharingReadPropertyNode(ctx, cl, path, name, true)
	if err != nil {
		return "", false, err
	}
	if property == nil {
		return "", false, nil
	}
	if name.space == caldavNamespace && name.local == "schedule-calendar-transp" {
		if len(property.Children) != 1 || strings.TrimSpace(property.Text) != "" {
			return "", false, fmt.Errorf("%s must contain exactly one opaque or transparent element", strictSharingPropertyLabel(name))
		}
		child := property.Children[0]
		if child.Name.Space != caldavNamespace || child.Name.Local != "opaque" && child.Name.Local != "transparent" || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
			return "", false, fmt.Errorf("%s contains an invalid value", strictSharingPropertyLabel(name))
		}
		return child.Name.Local, true, nil
	}
	if len(property.Children) != 0 {
		return "", false, fmt.Errorf("%s contains child elements", strictSharingPropertyLabel(name))
	}
	return strings.TrimSpace(strictXMLText(property)), true, nil
}

func strictSharingPerUserWriteResponse(t *harness.T, response *client.Response, path string, name strictSharingPropertyName, label string) (bool, bool) {
	if response.Status == http.StatusMultiStatus {
		ms, err := dav.ParseMultistatus(response.Body)
		if err != nil {
			t.Errorf("%s: malformed multistatus: %v", label, err)
			return false, false
		}
		responseNode := strictResponse(t, ms, path, label)
		if responseNode == nil {
			return false, false
		}
		matches := 0
		code := 0
		for i := range responseNode.Propstats {
			candidate := &dav.Response{Propstats: []dav.Propstat{responseNode.Propstats[i]}}
			propstat := strictPropstat(candidate, name.space, name.local)
			if propstat == nil {
				continue
			}
			matches++
			code, err = dav.StatusCode(propstat.Status)
			if err != nil {
				t.Errorf("%s: %v", label, err)
				return false, false
			}
		}
		if matches != 1 {
			t.Errorf("%s: found %d propstats for %s, want one", label, matches, strictSharingPropertyLabel(name))
			return false, false
		}
		if code >= 200 && code < 300 {
			return true, false
		}
		if code >= 400 && code < 500 {
			return false, true
		}
		t.Errorf("%s: propstat HTTP %d is neither success nor a 4xx refusal", label, code)
		return false, false
	}
	if response.Status >= 400 && response.Status < 500 {
		return false, true
	}
	return false, false
}

func strictSharingPerUserWrite(ctx context.Context, t *harness.T, cl *client.Client, path, profile, actor string, property strictSharingPerUserProperty, value string) error {
	label := "19h.8 " + profile + " " + actor + " " + strictSharingPropertyLabel(property.name)
	return strictSharingPerUserWriteLabel(ctx, t, cl, path, label, property.name, value)
}

func strictSharingPerUserWriteLabel(ctx context.Context, t *harness.T, cl *client.Client, path, label string, name strictSharingPropertyName, value string) error {
	before, beforePresent, err := strictSharingPerUserRead(ctx, cl, path, name)
	if err != nil {
		return err
	}
	response, err := strictSharingRequest(ctx, cl, "PROPPATCH", path, dav.PropPatchSetBody(strictSharingPerUserSetXML(name, value)), "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPPATCH", response)
	accepted, refused := strictSharingPerUserWriteResponse(t, response, path, name, label)
	after, afterPresent, err := strictSharingPerUserRead(ctx, cl, path, name)
	if err != nil {
		return err
	}
	if accepted {
		if !afterPresent || after != value {
			t.Errorf("%s read-back = %q present=%v, want %q", label, after, afterPresent, value)
			return fmt.Errorf("property read-back differs")
		}
		return nil
	}
	if refused {
		if beforePresent != afterPresent || before != after {
			t.Errorf("%s refused PROPPATCH changed the property from %q present=%v to %q present=%v", label, before, beforePresent, after, afterPresent)
			return fmt.Errorf("refused property write mutated state")
		}
		t.Errorf("%s property write was refused", label)
		return fmt.Errorf("property write was refused")
	}
	t.Errorf("%s returned HTTP %d without a successful property result", label, response.Status)
	return fmt.Errorf("invalid property write response")
}

func strictSharingPerUserExpect(ctx context.Context, t *harness.T, cl *client.Client, path, profile, actor string, property strictSharingPerUserProperty, want string) error {
	value, present, err := strictSharingPerUserRead(ctx, cl, path, property.name)
	if err != nil {
		return err
	}
	if !present || value != want {
		t.Errorf("19h.8 %s %s %s = %q present=%v, want %q", profile, actor, strictSharingPropertyLabel(property.name), value, present, want)
		return fmt.Errorf("per-user property value differs")
	}
	return nil
}

func strictSharingPerUserInitialSharee(ctx context.Context, t *harness.T, cl *client.Client, path, profile string, property strictSharingPerUserProperty) error {
	value, present, err := strictSharingPerUserRead(ctx, cl, path, property.name)
	if err != nil {
		return err
	}
	if present && value == property.owner {
		t.Errorf("19h.8 %s sharee can read owner-created %s value %q", profile, strictSharingPropertyLabel(property.name), value)
		return fmt.Errorf("owner property value leaked")
	}
	if present {
		t.Notef("19h.8 %s sharee initial %s = %q", profile, strictSharingPropertyLabel(property.name), value)
	}
	return nil
}

func strictSharingPerUserAccept(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, uid, profile string) error {
	response, err := strictSharingRequest(ctx, t.Client2, "POST", flow.env.home, csInviteReplyBody(flow.env.sharee, uid, "/"+flow.calendar, "accept"), "")
	if err != nil {
		return err
	}
	label := "19h.8 " + profile + " invite-reply accept"
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d", label, response.Status)
		return fmt.Errorf("invite reply returned HTTP %d", response.Status)
	}
	sharedAs := csSharedAsHref(t, response)
	if sharedAs == "" {
		return fmt.Errorf("%s returned no shared-as href", label)
	}
	mount, ok := sharingMountHref(t, label+" shared-as", flow.env.home, sharedAs)
	if !ok {
		return fmt.Errorf("invalid shared-as href")
	}
	flow.mount = mount
	return nil
}

func strictSharingPerUserProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingPerUserProfile) error {
	name := "strict-sharing-peruser-" + profile.name
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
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
		env: env, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{},
		ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.8 %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", profile.mode), "19h.8 "+profile.name+" CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.8 %s owner invite omitted the sharee", profile.name)
		return fmt.Errorf("sharee invite is missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingPerUserAccept(ctx, t, flow, invitation.uid, profile.name); err != nil {
			return err
		}
	} else {
		t.Notef("19h.8 %s server uses instant-accepted sharing", profile.name)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	if flow.mount != "" {
		acceptedPath, resolveErr := strictSharingResolvePath(t.Client2, flow.env.home, flow.mount)
		if resolveErr != nil || strictHrefPath(acceptedPath) != strictHrefPath(mount.path) {
			t.Errorf("19h.8 %s shared-as and discovered mount differ", profile.name)
			return fmt.Errorf("accepted mount differs")
		}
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
	resourceTypeName := strictSharingPropertyName{space: davNamespace, local: "resourcetype"}
	ownerResourceType, err := strictSharingReadPropertyNode(ctx, t.Client, ownerPath, resourceTypeName, false)
	if err != nil {
		return err
	}
	mountResourceType, err := strictSharingReadPropertyNode(ctx, t.Client2, mountPath, resourceTypeName, false)
	if err != nil {
		return err
	}
	t.Notef("19h.8 %s specification conflict: §5.5.3 names four live properties as per-user but also forbids per-user live properties; implementing the named-property profile without claiming the conflicting blanket rule", profile.name)
	properties := strictSharingPerUserProperties()
	for _, property := range properties {
		if err := strictSharingPerUserWrite(ctx, t, t.Client, ownerPath, profile.name, "owner", property, property.owner); err != nil {
			return err
		}
	}
	for _, property := range properties {
		if err := strictSharingPerUserInitialSharee(ctx, t, t.Client2, mountPath, profile.name, property); err != nil {
			return err
		}
	}
	for _, property := range properties {
		if err := strictSharingPerUserWrite(ctx, t, t.Client2, mountPath, profile.name, "sharee", property, property.sharee); err != nil {
			return err
		}
	}
	for _, property := range properties {
		if err := strictSharingPerUserExpect(ctx, t, t.Client, ownerPath, profile.name, "owner", property, property.owner); err != nil {
			return err
		}
		if err := strictSharingPerUserExpect(ctx, t, t.Client2, mountPath, profile.name, "sharee", property, property.sharee); err != nil {
			return err
		}
	}
	liveTarget := &strictSharingProtectedTarget{
		label: "19h.8 " + profile.name + " sharee other live property", cl: t.Client2, path: mountPath, name: resourceTypeName,
		setProperty: `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`,
		before:      strictSharingProtectedState{property: mountResourceType},
	}
	if err := liveTarget.attempt(ctx, t, false); err != nil {
		return err
	}
	ownerAfter, err := strictSharingReadPropertyNode(ctx, t.Client, ownerPath, resourceTypeName, false)
	if err != nil {
		return err
	}
	if !strictNotificationXMLEqual(ownerResourceType, ownerAfter) {
		t.Errorf("19h.8 %s named property writes changed owner DAV:resourcetype", profile.name)
		return fmt.Errorf("owner live property changed")
	}
	if err := strictSharingFlowCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.8 %s cleanup: %v", profile.name, err)
		return err
	}
	flow.cleaned = true
	return nil
}

func strictSharingPerUserRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range []strictSharingPerUserProfile{{name: "read-only", mode: "read"}, {name: "read-write", mode: "read-write"}} {
		if err := strictSharingPerUserProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
