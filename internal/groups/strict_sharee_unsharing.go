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
	"caldavtest/internal/ical"
)

type strictShareeUnsharingProfile struct {
	name     string
	multiple bool
	accept   bool
}

type strictShareeUnsharingSubject struct {
	recipient *strictShareeRecipient
	mode      string
	mount     string
	accepted  bool
}

func strictShareeUnsharingFlowNew(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications, profile string) (*strictShareeProfileFlow, error) {
	name := "strict-sharee-unsharing-" + profile
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return nil, err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return nil, err
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return nil, err
	}
	flow := &strictShareeProfileFlow{label: "19h.7", calendar: calendar, token: t.Fixtures.Path(name), ownerPath: ownerPath, ownerNotifications: ownerNotifications, ownerOwned: map[string]bool{}, recipients: recipients, inviteUIDs: map[string]map[string]bool{}}
	ready := false
	defer func() {
		if !ready {
			strictShareeUnsharingCleanup(ctx, t, flow)
		}
	}()
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, ownerNotifications)
	if err != nil {
		return nil, err
	}
	flow.ownerBaseline = strictSharingNotificationBaseline(ownerResources)
	for _, recipient := range flow.recipients {
		recipient.owned = map[string]bool{}
		resources, err := strictSharingNotificationResources(ctx, recipient.cl, recipient.notifications)
		if err != nil {
			return nil, err
		}
		recipient.baseline = strictSharingNotificationBaseline(resources)
		recipient.homeBaseline, err = strictShareeHomeMembers(ctx, recipient.cl, recipient.home)
		if err != nil {
			return nil, err
		}
	}
	ready = true
	return flow, nil
}

func strictShareeUnsharingCleanup(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow) {
	if flow.cleaned {
		return
	}
	cleanupCtx, cancel := harness.CleanupContext(ctx, 20*time.Second)
	defer cancel()
	if err := strictShareeCleanup(cleanupCtx, t, flow); err != nil {
		t.Errorf("19h.7 deferred cleanup: %v", err)
	}
}

func strictShareeUnsharingOwnerObjectPath(flow *strictShareeProfileFlow) string {
	return strings.TrimSuffix(flow.ownerPath, "/") + "/owner.ics"
}

func strictShareeUnsharingMountObjectPath(mount string) string {
	return strings.TrimSuffix(mount, "/") + "/owner.ics"
}

func strictShareeUnsharingEvent(profile, summary string) []byte {
	return icalEvent("share-19h-7-"+profile+"@caldavtest.local", "20260601T100000Z", "20260601T110000Z", summary)
}

func strictShareeUnsharingMarker(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, want bool) error {
	_, response, err := strictSharingOwnerPropertyRoot(ctx, t, flow.calendar)
	if err != nil {
		return err
	}
	label := fmt.Sprintf("19h.7 %s owner resourcetype shared-owner=%v", flow.token, want)
	return strictSharingCheckResourceType(t, label, strictXMLProperty(response, davNamespace, "resourcetype", 200), want, false)
}

func strictShareeUnsharingOwnerObject(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, want []byte) error {
	path := strictShareeUnsharingOwnerObjectPath(flow)
	response, err := strictSharingRequest(ctx, t.Client, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.7 "+flow.token+" owner object GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("19h.7 owner object GET returned HTTP %d, want 200", response.Status)
		return fmt.Errorf("owner object returned HTTP %d", response.Status)
	}
	if !ical.EqualUnordered(response.Body, want) {
		t.Errorf("19h.7 owner unsharing changed the owner's calendar data")
		return fmt.Errorf("owner data changed")
	}
	return nil
}

func strictShareeUnsharingRememberInvite(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject) (strictShareeInviteState, error) {
	recipient := subject.recipient
	state, err := strictShareeReadInviteState(ctx, t, flow.calendar, recipient)
	if err != nil {
		return state, err
	}
	if !state.found {
		t.Errorf("19h.7 owner invite omitted %s after CS:set", recipient.name)
		return state, fmt.Errorf("missing new invite")
	}
	if state.access != subject.mode {
		t.Errorf("19h.7 %s invite access = %q, want %q", recipient.name, state.access, subject.mode)
		return state, fmt.Errorf("wrong invite access")
	}
	switch state.status {
	case "invite-noresponse", "invite-accepted", "invite-declined":
	default:
		t.Errorf("19h.7 %s initial invite status = %q", recipient.name, state.status)
		return state, fmt.Errorf("invalid initial invite status")
	}
	notifications, err := strictShareeSnapshot(ctx, t, flow, recipient)
	if err != nil {
		return state, err
	}
	uids := map[string]bool{}
	for _, notification := range notifications {
		if notification.status == state.status && notification.access == state.access && notification.uid != "" {
			uids[notification.uid] = true
		}
	}
	if len(uids) == 0 {
		t.Errorf("19h.7 could not correlate the initial invite UID for %s", recipient.name)
		return state, fmt.Errorf("missing initial invite UID")
	}
	if len(uids) > 1 {
		t.Notef("19h.7 multiple initial invite UIDs observed for %s; deletion may correlate to any of them", recipient.name)
	}
	flow.inviteUIDs[recipient.name] = uids
	return state, nil
}

func strictShareeUnsharingAccept(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject) error {
	recipient := subject.recipient
	notifications, err := strictShareeSnapshot(ctx, t, flow, recipient)
	if err != nil {
		return err
	}
	uid := ""
	for _, notification := range notifications {
		if flow.inviteUIDs[recipient.name][notification.uid] {
			uid = notification.uid
			break
		}
	}
	if uid == "" {
		return fmt.Errorf("19h.7 accept fixture has no correlated invite UID for %s", recipient.name)
	}
	response, err := strictSharingRequest(ctx, recipient.cl, "POST", recipient.home, csInviteReplyBody(recipient.address, uid, flow.ownerPath, "accept"), "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.7 "+flow.token+" "+recipient.name+" invite-reply accept", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19h.7 %s invite-reply accept returned HTTP %d", recipient.name, response.Status)
		return fmt.Errorf("invite reply returned HTTP %d", response.Status)
	}
	sharedAs := csSharedAsHref(t, response)
	if sharedAs == "" {
		return fmt.Errorf("19h.7 %s accept returned no shared-as href", recipient.name)
	}
	mount, err := strictSharingResolvePath(recipient.cl, recipient.home, sharedAs)
	if err != nil {
		return err
	}
	home := strings.TrimSuffix(strictHrefPath(recipient.home), "/")
	if strictHrefPath(mount) == home || !strings.HasPrefix(strictHrefPath(mount), home+"/") {
		t.Errorf("19h.7 %s shared-as href %q is outside the calendar home", recipient.name, sharedAs)
		return fmt.Errorf("shared-as href is outside the calendar home")
	}
	state, err := strictShareeReadInviteState(ctx, t, flow.calendar, recipient)
	if err != nil {
		return err
	}
	if !state.found || state.status != "invite-accepted" || state.access != subject.mode {
		t.Errorf("19h.7 %s accepted invite state = %+v, want invite-accepted/%s", recipient.name, state, subject.mode)
		return fmt.Errorf("accept transition was not observed")
	}
	subject.accepted = true
	return nil
}

func strictShareeUnsharingDiscoverMount(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject) error {
	recipient := subject.recipient
	body := dav.PropfindBody(false, "<D:resourcetype/>", `<CS:shared-url xmlns:CS="`+csNS+`"/>`)
	root, err := strictSharingPropfindRoot(ctx, recipient.cl, recipient.home, body, "1")
	if err != nil {
		return err
	}
	var matches []string
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return fmt.Errorf("19h.7 %s home returned an empty href", recipient.name)
		}
		candidate, err := strictSharingResolvePath(recipient.cl, recipient.home, href)
		if err != nil {
			return err
		}
		if recipient.homeBaseline[candidate] || strictHrefPath(candidate) == strictHrefPath(recipient.home) {
			continue
		}
		raw, err := strictSharingSingleHref(strictXMLProperty(response, calendarserverNS, "shared-url", 200))
		if err != nil {
			continue
		}
		resolved, err := strictSharingResolvePath(recipient.cl, candidate, raw)
		if err != nil || strictHrefPath(resolved) != strictHrefPath(flow.ownerPath) {
			continue
		}
		if err := strictSharingCheckResourceType(t, "19h.7 "+recipient.name+" accepted mount", strictXMLProperty(response, davNamespace, "resourcetype", 200), false, true); err != nil {
			return err
		}
		matches = append(matches, candidate)
	}
	if len(matches) != 1 {
		t.Errorf("19h.7 found %d accepted mounts for %s, want one", len(matches), recipient.name)
		return fmt.Errorf("accepted mount count = %d", len(matches))
	}
	subject.mount = matches[0]
	return nil
}

func strictShareeUnsharingReadMount(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject, want []byte) error {
	path := strictShareeUnsharingMountObjectPath(subject.mount)
	response, err := strictSharingRequest(ctx, subject.recipient.cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.7 "+flow.token+" "+subject.recipient.name+" accepted mount object GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("19h.7 %s accepted mount object GET returned HTTP %d, want 200", subject.recipient.name, response.Status)
		return fmt.Errorf("accepted mount is not readable")
	}
	if !ical.EqualUnordered(response.Body, want) {
		t.Errorf("19h.7 %s accepted mount returned different owner data", subject.recipient.name)
		return fmt.Errorf("accepted mount data differs")
	}
	return nil
}

func strictShareeUnsharingProbeDirect(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject) {
	response, err := strictSharingRequest(ctx, subject.recipient.cl, "GET", strictShareeUnsharingOwnerObjectPath(flow), nil, "")
	if err != nil {
		t.Notef("19h.7 %s pre-remove direct access probe failed: %v", subject.recipient.name, err)
		return
	}
	strictNoteStatus(t, "19h.7 "+flow.token+" "+subject.recipient.name+" pre-remove direct object GET", response)
	if response.Status >= 200 && response.Status < 300 {
		t.Notef("19h.7 %s direct owner-object access is observable before removal", subject.recipient.name)
	} else {
		t.Notef("19h.7 %s direct owner-object access was already denied before removal; accepted-mount profiles provide the revocation control", subject.recipient.name)
	}
}

func strictShareeUnsharingReadDenied(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return true
	}
	return false
}

func strictShareeUnsharingWriteDenied(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusGone:
		return true
	}
	return false
}

func strictShareeUnsharingRequireReadDenied(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject, path, label string) error {
	response, err := strictSharingRequest(ctx, subject.recipient.cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.7 "+flow.token+" "+subject.recipient.name+" "+label, response)
	if !strictShareeUnsharingReadDenied(response.Status) {
		t.Errorf("19h.7 %s retained read access after CS:remove: %s returned HTTP %d", subject.recipient.name, label, response.Status)
		return fmt.Errorf("read access retained")
	}
	return nil
}

func strictShareeUnsharingAssertRevoked(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject, original []byte) error {
	if err := strictShareeUnsharingRequireReadDenied(ctx, t, flow, subject, strictShareeUnsharingOwnerObjectPath(flow), "post-remove direct object GET"); err != nil {
		return err
	}
	if subject.mount != "" {
		if err := strictShareeUnsharingRequireReadDenied(ctx, t, flow, subject, strictShareeUnsharingMountObjectPath(subject.mount), "post-remove mount object GET"); err != nil {
			return err
		}
	}
	if subject.mode == "read-write" {
		response, err := subject.recipient.cl.Do(ctx, client.Request{Method: "PUT", Path: strictShareeUnsharingOwnerObjectPath(flow), Body: strictShareeUnsharingEvent(strings.TrimPrefix(flow.token, "/")+"-write", "revoked write"), Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19h.7 "+flow.token+" "+subject.recipient.name+" post-remove direct object PUT", response)
		if !strictShareeUnsharingWriteDenied(response.Status) {
			t.Errorf("19h.7 %s retained write access after CS:remove: HTTP %d", subject.recipient.name, response.Status)
			return fmt.Errorf("write access retained")
		}
	}
	return strictShareeUnsharingOwnerObject(ctx, t, flow, original)
}

func strictShareeUnsharingAssertRemaining(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, subject *strictShareeUnsharingSubject, original []byte) error {
	if subject.mount != "" {
		if err := strictShareeUnsharingReadMount(ctx, t, flow, subject, original); err != nil {
			return err
		}
	} else {
		t.Notef("19h.7 %s has no accepted mount; remaining-invite and owner-marker checks provide the partial-removal control", subject.recipient.name)
	}
	return strictShareeUnsharingOwnerObject(ctx, t, flow, original)
}

func strictShareeUnsharingProfileRun(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications string, profile strictShareeUnsharingProfile) error {
	flow, err := strictShareeUnsharingFlowNew(ctx, t, recipients, ownerNotifications, profile.name)
	if err != nil {
		return err
	}
	defer strictShareeUnsharingCleanup(ctx, t, flow)
	original := strictShareeUnsharingEvent(profile.name, "owner data")
	if err := strictAvailabilityPut(ctx, t, flow.calendar+"/owner.ics", original, "19h.7 "+profile.name+" owner object"); err != nil {
		return err
	}
	if err := strictShareeUnsharingMarker(ctx, t, flow, false); err != nil {
		return err
	}
	secondMode := "read-write"
	if profile.multiple {
		secondMode = "read"
	}
	subjects := []*strictShareeUnsharingSubject{{recipient: flow.recipients[0], mode: secondMode}}
	if profile.multiple {
		subjects = append(subjects, &strictShareeUnsharingSubject{recipient: flow.recipients[1], mode: "read-write"})
	}
	instructions := make([]strictShareeInstruction, 0, len(subjects))
	changes := make([]strictShareeChange, 0, len(subjects))
	for _, subject := range subjects {
		instructions = append(instructions, strictShareeInstruction{recipient: subject.recipient, mode: subject.mode})
		changes = append(changes, strictShareeChange{recipient: subject.recipient, kind: "add"})
	}
	if err := strictShareeApply(ctx, t, flow, instructions, changes, nil); err != nil {
		return err
	}
	if err := strictShareeUnsharingMarker(ctx, t, flow, true); err != nil {
		return err
	}
	for _, subject := range subjects {
		state, err := strictShareeUnsharingRememberInvite(ctx, t, flow, subject)
		if err != nil {
			return err
		}
		subject.accepted = state.status == "invite-accepted"
		if profile.accept && state.status == "invite-noresponse" {
			if err := strictShareeUnsharingAccept(ctx, t, flow, subject); err != nil {
				return err
			}
		} else if profile.accept && state.status == "invite-declined" {
			t.Notef("19h.7 %s accepted profile cannot establish an accepted fixture from an initially declined invite; removal assertions still run", subject.recipient.name)
		} else if subject.accepted {
			t.Notef("19h.7 %s server uses instant-accepted sharing for %s", flow.token, subject.recipient.name)
		}
		if subject.accepted {
			if err := strictShareeUnsharingDiscoverMount(ctx, t, flow, subject); err != nil {
				return err
			}
			if err := strictShareeUnsharingReadMount(ctx, t, flow, subject, original); err != nil {
				return err
			}
		} else {
			strictShareeUnsharingProbeDirect(ctx, t, flow, subject)
		}
	}
	if profile.multiple {
		second, third := subjects[0], subjects[1]
		partial := []strictShareeInstruction{{recipient: second.recipient, remove: true}, {recipient: third.recipient, mode: third.mode}}
		if err := strictShareeApply(ctx, t, flow, partial, []strictShareeChange{{recipient: second.recipient, kind: "remove"}}, []*strictShareeRecipient{third.recipient}); err != nil {
			return err
		}
		if err := strictShareeUnsharingMarker(ctx, t, flow, true); err != nil {
			return err
		}
		if err := strictShareeUnsharingAssertRevoked(ctx, t, flow, second, original); err != nil {
			return err
		}
		if err := strictShareeUnsharingAssertRemaining(ctx, t, flow, third, original); err != nil {
			return err
		}
		if err := strictShareeApply(ctx, t, flow, []strictShareeInstruction{{recipient: third.recipient, remove: true}}, []strictShareeChange{{recipient: third.recipient, kind: "remove"}}, nil); err != nil {
			return err
		}
	} else if err := strictShareeApply(ctx, t, flow, []strictShareeInstruction{{recipient: subjects[0].recipient, remove: true}}, []strictShareeChange{{recipient: subjects[0].recipient, kind: "remove"}}, nil); err != nil {
		return err
	}
	if err := strictShareeUnsharingMarker(ctx, t, flow, false); err != nil {
		return err
	}
	for _, subject := range subjects {
		if err := strictShareeUnsharingAssertRevoked(ctx, t, flow, subject, original); err != nil {
			return err
		}
	}
	if err := strictShareeCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.7 %s cleanup: %v", profile.name, err)
		return err
	}
	return nil
}

func strictShareeUnsharingRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	recipients, err := strictShareeRecipients(ctx, t, env)
	if err != nil {
		return err
	}
	for _, profile := range []strictShareeUnsharingProfile{{name: "pending-single"}, {name: "accepted-single", accept: true}, {name: "pending-multiple", multiple: true}, {name: "accepted-multiple", multiple: true, accept: true}} {
		if err := strictShareeUnsharingProfileRun(ctx, t, recipients, env.ownerNotifications, profile); err != nil {
			return err
		}
	}
	return nil
}
